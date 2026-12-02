// txmigrate 为腾讯云 IM 到自建 IM 的一次性/可重跑历史数据迁移工具。
// 支持幂等迁移：用户账号与资料、好友与黑名单关系链、最近 N 天历史单聊消息、
// 媒体对象转存至自有 S3/COS/OSS，以及 Redis 会话 seq 对齐与 conversations 摘要重建。
//
// 用法示例：
//
//	go run ./cmd/txmigrate -config configs/config.yaml -sdk-app-id 10001 \
//	  -tx-app-id 1400000001 -tx-secret xxx -users-file users.txt -days 30 -mode all
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"im/internal/admin"
	"im/internal/c2c"
	"im/internal/config"
	"im/internal/conversation"
	"im/internal/media"
	applog "im/internal/pkg/log"
	"im/internal/profile"
	"im/internal/tencentim"
)

// raiseSeqScript 仅在目标值大于当前值时推进 Redis 序列号，防止历史迁移覆盖线上更高 seq。
var raiseSeqScript = redis.NewScript(`
local cur = tonumber(redis.call("GET", KEYS[1]) or "0")
local target = tonumber(ARGV[1])
if target > cur then
	redis.call("SET", KEYS[1], target)
	return target
end
return cur
`)

type txHistoryRecord struct {
	FromAccount string              `json:"From_Account"`
	ToAccount   string              `json:"To_Account"`
	MsgSeq      int64               `json:"MsgSeq"`
	MsgRandom   int64               `json:"MsgRandom"`
	MsgTime     int64               `json:"MsgTime"`
	MsgKey      string              `json:"MsgKey"`
	MsgBody     []tencentim.MsgElem `json:"MsgBody"`
}

func main() {
	cfgPath := flag.String("config", "configs/config.yaml", "自建 IM 配置文件路径")
	sdkAppID := flag.String("sdk-app-id", "10001", "目标自建 IM 租户 sdk_app_id")
	txAppID := flag.String("tx-app-id", "", "腾讯云 IM SDKAppID（为空时回退配置文件 bridge.tencent_sdk_app_id）")
	txSecret := flag.String("tx-secret", "", "腾讯云 IM 密钥（为空时回退配置文件 bridge.tencent_secret_key）")
	txAdmin := flag.String("tx-admin", "", "腾讯云 IM 管理员账号")
	txBaseURL := flag.String("tx-base-url", "", "腾讯云 IM REST API Base URL")
	mode := flag.String("mode", "all", "迁移模式：all | profiles | relations | messages")
	usersFile := flag.String("users-file", "", "待迁移 user_id 列表文件（每行一个）")
	days := flag.Int("days", 30, "迁移最近 N 天历史单聊记录")
	rehostMedia := flag.Bool("rehost-media", false, "是否将历史消息中的腾讯云媒体 URL 转存到自有对象存储")
	dryRun := flag.Bool("dry-run", false, "演练模式：仅拉取并转换统计，不写入 MySQL/Redis")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config failed: %v\n", err)
		os.Exit(1)
	}
	logger := applog.New(cfg.Log.Level)

	resolvedTxAppID := firstNonEmpty(*txAppID, cfg.Bridge.TencentSDKAppID)
	resolvedTxSecret := firstNonEmpty(*txSecret, cfg.Bridge.TencentSecretKey)
	resolvedTxAdmin := firstNonEmpty(*txAdmin, cfg.Bridge.TencentAdminUser, "administrator")
	resolvedTxBase := firstNonEmpty(*txBaseURL, cfg.Bridge.TencentAPIBaseURL, "https://console.tim.qq.com")
	if resolvedTxAppID == "" || resolvedTxSecret == "" {
		fmt.Fprintln(os.Stderr, "tx-app-id and tx-secret are required")
		os.Exit(2)
	}

	txClient := tencentim.NewClient(resolvedTxBase, resolvedTxAppID, resolvedTxSecret, resolvedTxAdmin)

	var (
		db  *sql.DB
		rdb *redis.Client
	)
	if !*dryRun {
		db, err = sql.Open("mysql", cfg.MySQL.DSN)
		if err != nil {
			logger.Error("open mysql failed", "err", err)
			os.Exit(1)
		}
		defer db.Close()
		pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := db.PingContext(pingCtx); err != nil {
			cancel()
			logger.Error("ping mysql failed", "err", err)
			os.Exit(1)
		}
		cancel()

		rdb = redis.NewClient(&redis.Options{
			Addr:     cfg.Redis.Addr,
			Password: cfg.Redis.Password,
			DB:       cfg.Redis.DB,
		})
		defer rdb.Close()
		rCtx, rCancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := rdb.Ping(rCtx).Err(); err != nil {
			rCancel()
			logger.Error("ping redis failed", "err", err)
			os.Exit(1)
		}
		rCancel()
	}

	ctx := context.Background()
	users, err := loadUserList(*usersFile)
	if err != nil {
		logger.Error("load users file failed", "err", err)
		os.Exit(1)
	}

	switch *mode {
	case "all", "profiles":
		if err := migrateProfiles(ctx, logger, txClient, db, rdb, *sdkAppID, users, *dryRun); err != nil {
			logger.Error("migrate profiles failed", "err", err)
			os.Exit(1)
		}
		if *mode == "profiles" {
			return
		}
		fallthrough
	case "relations":
		if err := migrateRelations(ctx, logger, txClient, db, *sdkAppID, users, *dryRun); err != nil {
			logger.Error("migrate relations failed", "err", err)
			os.Exit(1)
		}
		if *mode == "relations" {
			return
		}
		fallthrough
	case "messages":
		if err := migrateRecentC2CMessages(ctx, logger, cfg, txClient, db, rdb, *sdkAppID, *days, *rehostMedia, *dryRun); err != nil {
			logger.Error("migrate messages failed", "err", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "unsupported mode %q\n", *mode)
		os.Exit(2)
	}

	logger.Info("txmigrate completed", "sdk_app_id", *sdkAppID, "mode", *mode, "dry_run", *dryRun)
}

func migrateProfiles(ctx context.Context, logger *slog.Logger, tx *tencentim.Client, db *sql.DB, rdb *redis.Client, sdkAppID string, users []string, dryRun bool) error {
	if len(users) == 0 {
		logger.Info("skip profiles migration: empty users list")
		return nil
	}
	var (
		accStore  *admin.Store
		profStore *profile.Store
	)
	if !dryRun {
		accStore = admin.NewStore(db, rdb)
		profStore = profile.NewStore(db)
	}

	const batchSize = 100
	total := 0
	for i := 0; i < len(users); i += batchSize {
		end := i + batchSize
		if end > len(users) {
			end = len(users)
		}
		batch := users[i:end]
		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		items, err := tx.GetPortraits(reqCtx, batch, nil)
		cancel()
		if err != nil {
			return fmt.Errorf("portrait_get batch %d: %w", i, err)
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		if !dryRun {
			wCtx, wCancel := context.WithTimeout(ctx, 15*time.Second)
			if _, err := accStore.UpsertAccounts(wCtx, sdkAppID, batch, now); err != nil {
				wCancel()
				return err
			}
			wCancel()
		}
		for _, item := range items {
			if item.ResultCode != 0 || item.ToAccount == "" {
				continue
			}
			p := portraitToProfile(sdkAppID, item, now)
			total++
			if !dryRun {
				pCtx, pCancel := context.WithTimeout(ctx, 5*time.Second)
				err := profStore.UpsertProfile(pCtx, p)
				pCancel()
				if err != nil {
					return err
				}
			}
		}
	}
	logger.Info("migrated accounts and profiles", "sdk_app_id", sdkAppID, "users", len(users), "profiles", total, "dry_run", dryRun)
	return nil
}

func portraitToProfile(sdkAppID string, item tencentim.PortraitItem, now time.Time) *profile.Profile {
	p := &profile.Profile{
		SDKAppID:  sdkAppID,
		UserID:    item.ToAccount,
		Custom:    map[string]any{},
		UpdatedAt: now,
	}
	for _, field := range item.ProfileItem {
		switch field.Tag {
		case "Tag_Profile_IM_Nick":
			p.Nick, _ = field.Value.(string)
		case "Tag_Profile_IM_Image":
			p.Avatar, _ = field.Value.(string)
		case "Tag_Profile_IM_SelfSignature":
			p.Signature, _ = field.Value.(string)
		case "Tag_Profile_IM_Gender":
			switch v, _ := field.Value.(string); v {
			case "Gender_Type_Male":
				p.Gender = 1
			case "Gender_Type_Female":
				p.Gender = 2
			}
		default:
			if strings.HasPrefix(field.Tag, "Tag_Profile_Custom_") {
				p.Custom[strings.TrimPrefix(field.Tag, "Tag_Profile_Custom_")] = field.Value
			}
		}
	}
	if len(p.Custom) == 0 {
		p.Custom = nil
	}
	return p
}

func migrateRelations(ctx context.Context, logger *slog.Logger, tx *tencentim.Client, db *sql.DB, sdkAppID string, users []string, dryRun bool) error {
	if len(users) == 0 {
		logger.Info("skip relations migration: empty users list")
		return nil
	}
	var profStore *profile.Store
	if !dryRun {
		profStore = profile.NewStore(db)
	}
	friendCount := 0
	blackCount := 0
	now := time.Now().UTC().Truncate(time.Microsecond)

	for _, uid := range users {
		fCtx, fCancel := context.WithTimeout(ctx, 15*time.Second)
		friends, err := tx.GetFriends(fCtx, uid)
		fCancel()
		if err != nil {
			return fmt.Errorf("friend_get user=%s: %w", uid, err)
		}
		for _, f := range friends {
			if f.ToAccount == "" || f.ToAccount == uid {
				continue
			}
			friendCount++
			if !dryRun {
				wCtx, wCancel := context.WithTimeout(ctx, 5*time.Second)
				err := upsertFriendOneWay(wCtx, db, sdkAppID, uid, f.ToAccount, f.Remark, now)
				wCancel()
				if err != nil {
					return err
				}
			}
		}

		bCtx, bCancel := context.WithTimeout(ctx, 15*time.Second)
		blist, err := tx.GetBlacklist(bCtx, uid)
		bCancel()
		if err != nil {
			return fmt.Errorf("black_list_get user=%s: %w", uid, err)
		}
		for _, peer := range blist {
			if peer == "" || peer == uid {
				continue
			}
			blackCount++
			if !dryRun {
				wCtx, wCancel := context.WithTimeout(ctx, 5*time.Second)
				err := profStore.AddBlacklist(wCtx, sdkAppID, uid, peer, now)
				wCancel()
				if err != nil {
					return err
				}
			}
		}
	}
	logger.Info("migrated relations", "sdk_app_id", sdkAppID, "friends", friendCount, "blacklist", blackCount, "dry_run", dryRun)
	return nil
}

func upsertFriendOneWay(ctx context.Context, db *sql.DB, sdkAppID, userID, peerID, remark string, now time.Time) error {
	_, err := db.ExecContext(ctx, `
INSERT INTO im_relations (sdk_app_id, user_id, peer_id, type, remark, status, created_at, updated_at)
VALUES (?, ?, ?, 'friend', ?, 'normal', ?, ?)
ON DUPLICATE KEY UPDATE
	remark = VALUES(remark),
	status = 'normal',
	updated_at = VALUES(updated_at)`,
		sdkAppID, userID, peerID, remark, now, now)
	if err != nil {
		return fmt.Errorf("upsert friend %s->%s: %w", userID, peerID, err)
	}
	return nil
}

func migrateRecentC2CMessages(
	ctx context.Context,
	logger *slog.Logger,
	cfg *config.Config,
	tx *tencentim.Client,
	db *sql.DB,
	rdb *redis.Client,
	sdkAppID string,
	days int,
	rehostMedia bool,
	dryRun bool,
) error {
	if days <= 0 {
		days = 30
	}
	endHour := time.Now().UTC().Truncate(time.Hour)
	startHour := endHour.Add(-time.Duration(days) * 24 * time.Hour)

	var allRecords []txHistoryRecord
	httpClient := &http.Client{Timeout: 60 * time.Second}

	for h := startHour; !h.After(endHour); h = h.Add(time.Hour) {
		hourStr := h.Format("2006010215")
		hCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		files, err := tx.GetHistoryFiles(hCtx, hourStr)
		cancel()
		if err != nil {
			logger.Warn("get_history failed for hour, skipping", "hour", hourStr, "err", err)
			continue
		}
		for _, f := range files {
			if f.URL == "" {
				continue
			}
			dCtx, dCancel := context.WithTimeout(ctx, 60*time.Second)
			recs, err := downloadAndParseHistoryFile(dCtx, httpClient, f.URL)
			dCancel()
			if err != nil {
				logger.Warn("download history file failed", "hour", hourStr, "err", err)
				continue
			}
			allRecords = append(allRecords, recs...)
		}
	}

	return importParsedRecords(ctx, logger, cfg, db, rdb, sdkAppID, allRecords, rehostMedia, dryRun)
}

func downloadAndParseHistoryFile(ctx context.Context, client *http.Client, fileURL string) ([]txHistoryRecord, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download status %d", resp.StatusCode)
	}
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("gzip reader: %w", err)
	}
	defer gz.Close()
	return parseHistoryLines(gz)
}

func parseHistoryLines(r io.Reader) ([]txHistoryRecord, error) {
	var out []txHistoryRecord
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec txHistoryRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		if rec.FromAccount == "" || rec.ToAccount == "" || rec.FromAccount == rec.ToAccount || len(rec.MsgBody) == 0 {
			continue
		}
		if strings.Contains(rec.FromAccount, ":") || strings.Contains(rec.ToAccount, ":") {
			continue
		}
		out = append(out, rec)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func importParsedRecords(
	ctx context.Context,
	logger *slog.Logger,
	cfg *config.Config,
	db *sql.DB,
	rdb *redis.Client,
	sdkAppID string,
	records []txHistoryRecord,
	rehostMedia bool,
	dryRun bool,
) error {
	// 按会话分组，并在会话内严格按原始 MsgTime + MsgSeq 升序排序，保证连续 seq。
	byConv := make(map[string][]txHistoryRecord)
	for _, r := range records {
		ck := c2c.ConvKey(r.FromAccount, r.ToAccount)
		byConv[ck] = append(byConv[ck], r)
	}

	var (
		c2cStore  *c2c.Store
		convStore *conversation.Store
		rehoster  *mediaRehoster
	)
	if !dryRun {
		c2cStore = c2c.NewStore(db, rdb)
		convStore = conversation.NewStore(db, rdb)
		if rehostMedia {
			rehoster = newMediaRehoster(cfg)
		}
	}

	inserted := 0
	skipped := 0
	for convKey, list := range byConv {
		sort.Slice(list, func(i, j int) bool {
			if list[i].MsgTime != list[j].MsgTime {
				return list[i].MsgTime < list[j].MsgTime
			}
			return list[i].MsgSeq < list[j].MsgSeq
		})

		var maxSeq int64
		if !dryRun {
			sCtx, sCancel := context.WithTimeout(ctx, 5*time.Second)
			var err error
			maxSeq, err = queryConvMaxSeq(sCtx, db, sdkAppID, convKey)
			sCancel()
			if err != nil {
				return err
			}
		}

		var lastMsg *c2c.Message
		for _, rec := range list {
			msgType, content, err := tencentim.ConvertTxMsgBodyToSelf(rec.MsgBody)
			if err != nil {
				continue
			}
			clientMsgID := buildMigratedClientMsgID(rec)
			createdAt := time.Unix(rec.MsgTime, 0).UTC().Truncate(time.Microsecond)
			if dryRun {
				inserted++
				continue
			}

			if rehoster != nil {
				rCtx, rCancel := context.WithTimeout(ctx, 30*time.Second)
				rehoster.RehostContent(rCtx, sdkAppID, msgType, content)
				rCancel()
			}

			// 幂等检查：已迁移则跳过并推进 lastMsg 视图
			fCtx, fCancel := context.WithTimeout(ctx, 5*time.Second)
			exist, err := c2cStore.FindByClientMsgID(fCtx, sdkAppID, rec.FromAccount, rec.ToAccount, clientMsgID)
			fCancel()
			if err != nil {
				return err
			}
			if exist != nil {
				skipped++
				if lastMsg == nil || exist.MsgSeq > lastMsg.MsgSeq {
					lastMsg = exist
				}
				if exist.MsgSeq > maxSeq {
					maxSeq = exist.MsgSeq
				}
				continue
			}

			maxSeq++
			msg := &c2c.Message{
				SDKAppID:    sdkAppID,
				MsgID:       "m_tx_" + strings.ReplaceAll(uuid.NewString(), "-", ""),
				ClientMsgID: clientMsgID,
				FromID:      rec.FromAccount,
				ToID:        rec.ToAccount,
				ConvKey:     convKey,
				MsgSeq:      maxSeq,
				MsgType:     msgType,
				Content:     content,
				Status:      "normal",
				CreatedAt:   createdAt,
			}
			iCtx, iCancel := context.WithTimeout(ctx, 5*time.Second)
			err = c2cStore.Insert(iCtx, msg)
			iCancel()
			if errors.Is(err, c2c.ErrDuplicateKey) {
				skipped++
				continue
			}
			if err != nil {
				return fmt.Errorf("insert migrated msg conv=%s: %w", convKey, err)
			}
			inserted++
			lastMsg = msg
		}

		if !dryRun && maxSeq > 0 {
			// 原子推高 Redis seq:c2c:{app}:{conv_key}，杜绝后续新消息 seq 与迁移记录冲突。
			seqKey := fmt.Sprintf("seq:c2c:%s:%s", sdkAppID, convKey)
			qCtx, qCancel := context.WithTimeout(ctx, 5*time.Second)
			if err := raiseSeqScript.Run(qCtx, rdb, []string{seqKey}, maxSeq).Err(); err != nil {
				qCancel()
				return fmt.Errorf("raise redis seq %s: %w", seqKey, err)
			}
			qCancel()
		}

		if !dryRun && lastMsg != nil {
			// 重建双方云端会话列表镜像
			convID := conversation.C2CConvID(lastMsg.FromID, lastMsg.ToID)
			summary := conversation.BuildSummary(lastMsg.MsgType, lastMsg.FromID, lastMsg.Status, lastMsg.Content)
			lt := lastMsg.CreatedAt
			for _, pair := range [][2]string{{lastMsg.FromID, lastMsg.ToID}, {lastMsg.ToID, lastMsg.FromID}} {
				uCtx, uCancel := context.WithTimeout(ctx, 5*time.Second)
				err := convStore.UpsertLastMessage(uCtx, &conversation.Conversation{
					SDKAppID:       sdkAppID,
					UserID:         pair[0],
					ConvID:         convID,
					ConvType:       conversation.ConvTypeC2C,
					PeerID:         pair[1],
					LastMsgID:      lastMsg.MsgID,
					LastMsgSeq:     lastMsg.MsgSeq,
					LastMsgSummary: &summary,
					LastTime:       &lt,
					UpdatedAt:      lt,
					CreatedAt:      lt,
				})
				uCancel()
				if err != nil {
					return fmt.Errorf("rebuild conversation %s/%s: %w", pair[0], convID, err)
				}
			}
		}
	}

	logger.Info("migrated c2c history",
		"sdk_app_id", sdkAppID,
		"conversations", len(byConv),
		"inserted", inserted,
		"skipped", skipped,
		"dry_run", dryRun,
	)
	return nil
}

func buildMigratedClientMsgID(rec txHistoryRecord) string {
	raw := rec.MsgKey
	if raw == "" {
		raw = fmt.Sprintf("%d_%d_%d", rec.MsgTime, rec.MsgSeq, rec.MsgRandom)
	}
	raw = strings.ReplaceAll(raw, ":", "_")
	id := "tx_" + raw
	if len(id) > 120 {
		id = id[:120]
	}
	return id
}

func queryConvMaxSeq(ctx context.Context, db *sql.DB, sdkAppID, convKey string) (int64, error) {
	var maxSeq sql.NullInt64
	err := db.QueryRowContext(ctx, `
SELECT MAX(msg_seq) FROM im_c2c_messages
WHERE sdk_app_id = ? AND conv_key = ?`, sdkAppID, convKey).Scan(&maxSeq)
	if err != nil {
		return 0, fmt.Errorf("query max seq: %w", err)
	}
	if maxSeq.Valid {
		return maxSeq.Int64, nil
	}
	return 0, nil
}

type mediaRehoster struct {
	cfg    *config.Config
	client *http.Client
}

func newMediaRehoster(cfg *config.Config) *mediaRehoster {
	return &mediaRehoster{
		cfg:    cfg,
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

func (m *mediaRehoster) RehostContent(ctx context.Context, sdkAppID string, msgType int, content map[string]any) {
	if msgType != c2c.MsgImage && msgType != c2c.MsgSound && msgType != c2c.MsgVideo && msgType != c2c.MsgFile {
		return
	}
	srcURL, _ := content["url"].(string)
	if !strings.HasPrefix(srcURL, "http://") && !strings.HasPrefix(srcURL, "https://") {
		return
	}
	newURL, objKey, err := m.copyToOwnOSS(ctx, sdkAppID, srcURL)
	if err != nil {
		return
	}
	content["tx_origin_url"] = srcURL
	content["url"] = newURL
	content["object_key"] = objKey
}

func (m *mediaRehoster) copyToOwnOSS(ctx context.Context, sdkAppID, srcURL string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srcURL, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("fetch media status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, m.cfg.Media.MaxFileBytes))
	if err != nil {
		return "", "", err
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	ext := strings.TrimPrefix(path.Ext(req.URL.Path), ".")
	if ext == "" || len(ext) > 8 {
		ext = "bin"
	}
	now := time.Now().UTC()
	objKey := fmt.Sprintf("media/%s/migrated/%s/%s.%s", sdkAppID, now.Format("2006/01/02"), strings.ReplaceAll(uuid.NewString(), "-", ""), ext)
	putURL, headers, err := media.PresignPUT(media.PresignInput{
		Endpoint:     m.cfg.Media.Endpoint,
		Bucket:       m.cfg.Media.Bucket,
		Region:       m.cfg.Media.Region,
		AccessKey:    m.cfg.Media.AccessKey,
		SecretKey:    m.cfg.Media.SecretKey,
		UsePathStyle: m.cfg.Media.UsePathStyle,
		ObjectKey:    objKey,
		ContentType:  ct,
		Expires:      10 * time.Minute,
		Now:          now,
	})
	if err != nil {
		return "", "", err
	}
	putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, putURL, bytes.NewReader(data))
	if err != nil {
		return "", "", err
	}
	for k, v := range headers {
		putReq.Header.Set(k, v)
	}
	putResp, err := m.client.Do(putReq)
	if err != nil {
		return "", "", err
	}
	defer putResp.Body.Close()
	if putResp.StatusCode < 200 || putResp.StatusCode >= 300 {
		return "", "", fmt.Errorf("put media status %d", putResp.StatusCode)
	}
	base := strings.TrimRight(m.cfg.Media.PublicBaseURL, "/")
	if base == "" {
		base = strings.TrimRight(m.cfg.Media.Endpoint, "/") + "/" + m.cfg.Media.Bucket
	}
	return base + "/" + objKey, objKey, nil
}

func loadUserList(filePath string) ([]string, error) {
	if strings.TrimSpace(filePath) == "" {
		return nil, nil
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	seen := make(map[string]struct{})
	var out []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		uid := strings.TrimSpace(scanner.Text())
		if uid == "" || strings.HasPrefix(uid, "#") || strings.Contains(uid, ":") {
			continue
		}
		if _, ok := seen[uid]; ok {
			continue
		}
		seen[uid] = struct{}{}
		out = append(out, uid)
	}
	return out, scanner.Err()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
