// Package conversation 实现云端会话镜像、未读热路径与会话列表能力。
package conversation

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"
)

const (
	unreadKeyFmt      = "unread:%s:%s:%s"    // unread:{sdk_app_id}:{user_id}:{conv_id}
	unreadTotalKeyFmt = "unread_total:%s:%s" // unread_total:{sdk_app_id}:{user_id}

	// ConvTypeC2C 表示单聊会话类型。
	ConvTypeC2C = "c2c"
	// ConvTypeGroup 表示群聊会话类型（S4 字段预留，业务能力在后续切片）。
	ConvTypeGroup = "group"

	summaryTextMaxRunes = 64

	listDefaultLimit = 20
)

var (
	// incrUnreadScript 原子递增会话未读与总未读，并刷新 TTL；返回 [sessionUnread, totalUnread]。
	incrUnreadScript = redis.NewScript(`
local u = redis.call("INCR", KEYS[1])
local t = redis.call("INCR", KEYS[2])
redis.call("PEXPIRE", KEYS[1], ARGV[1])
redis.call("PEXPIRE", KEYS[2], ARGV[1])
return {u, t}
`)

	// decrUnreadScript 在会话未读与总未读均不低于 0 的前提下各减 delta，并刷新 TTL；返回 [sessionUnread, totalUnread]。
	decrUnreadScript = redis.NewScript(`
local delta = tonumber(ARGV[1])
local ttl = tonumber(ARGV[2])
local cur = tonumber(redis.call("GET", KEYS[1]) or "0")
local total = tonumber(redis.call("GET", KEYS[2]) or "0")
if cur < delta then
	delta = cur
end
if total < delta then
	delta = total
end
if delta <= 0 then
	redis.call("SET", KEYS[1], cur, "PX", ttl)
	redis.call("SET", KEYS[2], total, "PX", ttl)
	return {cur, total}
end
cur = cur - delta
total = total - delta
redis.call("SET", KEYS[1], cur, "PX", ttl)
redis.call("SET", KEYS[2], total, "PX", ttl)
return {cur, total}
`)

	// clearUnreadScript 清零会话未读并从总未读中扣减原值（下限 0），刷新 TTL；返回 [0, totalUnread]。
	clearUnreadScript = redis.NewScript(`
local ttl = tonumber(ARGV[1])
local cur = tonumber(redis.call("GET", KEYS[1]) or "0")
local total = tonumber(redis.call("GET", KEYS[2]) or "0")
if cur > total then
	cur = total
end
total = total - cur
if total < 0 then
	total = 0
end
redis.call("SET", KEYS[1], 0, "PX", ttl)
redis.call("SET", KEYS[2], total, "PX", ttl)
return {0, total}
`)
)

// MsgSummary 表示会话列表最近消息摘要（文本已截断，禁止写入完整长文）。
type MsgSummary struct {
	MsgType int    `json:"msg_type"`
	Text    string `json:"text,omitempty"`
	FromID  string `json:"from_id"`
	Status  string `json:"status"`
}

// Conversation 表示归属某用户的一条云端会话镜像。
type Conversation struct {
	SDKAppID       string      `json:"sdk_app_id"`
	UserID         string      `json:"user_id"`
	ConvID         string      `json:"conv_id"`
	ConvType       string      `json:"conv_type"`
	PeerID         string      `json:"peer_id,omitempty"`
	LastMsgID      string      `json:"last_msg_id,omitempty"`
	LastMsgSeq     int64       `json:"last_msg_seq"`
	LastMsgSummary *MsgSummary `json:"last_msg_summary,omitempty"`
	LastTime       *time.Time  `json:"last_time,omitempty"`
	SelfReadSeq    int64       `json:"self_read_seq"`
	PeerReadSeq    int64       `json:"peer_read_seq"`
	Unread         int64       `json:"unread"`
	Pinned         bool        `json:"pinned"`
	Muted          bool        `json:"muted"`
	DeletedAt      *time.Time  `json:"deleted_at,omitempty"`
	CreatedAt      time.Time   `json:"created_at"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

// Store 封装会话 MySQL 镜像与 Redis 未读热路径。
type Store struct {
	db  *sql.DB
	rdb *redis.Client
}

// NewStore 创建会话存储实例。
func NewStore(db *sql.DB, rdb *redis.Client) *Store {
	return &Store{db: db, rdb: rdb}
}

// C2CConvID 根据双方用户 ID 生成稳定单聊 conv_id：c2c:{min}:{max}。
func C2CConvID(a, b string) string {
	if a < b {
		return "c2c:" + a + ":" + b
	}
	return "c2c:" + b + ":" + a
}

// GroupConvID 根据群 ID 生成群聊 conv_id：group:{group_id}。
func GroupConvID(groupID string) string {
	return "group:" + groupID
}

// BuildSummary 根据消息类型与内容构造列表摘要，文本截断至 summaryTextMaxRunes。
func BuildSummary(msgType int, fromID, status string, content map[string]any) MsgSummary {
	sum := MsgSummary{MsgType: msgType, FromID: fromID, Status: status}
	switch msgType {
	case 1: // MsgText
		if text, ok := content["text"].(string); ok {
			sum.Text = truncateRunes(text, summaryTextMaxRunes)
		}
	case 2: // MsgImage
		sum.Text = "[图片]"
	case 3: // MsgSound
		sum.Text = "[语音]"
	case 4: // MsgVideo
		sum.Text = "[视频]"
	case 5: // MsgFile
		if name, ok := content["name"].(string); ok && name != "" {
			sum.Text = truncateRunes("[文件] "+name, summaryTextMaxRunes)
		} else {
			sum.Text = "[文件]"
		}
	case 6: // MsgLocation
		if desc, ok := content["desc"].(string); ok && desc != "" {
			sum.Text = truncateRunes("[位置] "+desc, summaryTextMaxRunes)
		} else {
			sum.Text = "[位置]"
		}
	case 7: // MsgFace
		sum.Text = "[表情]"
	case 8: // MsgCustom
		if desc, ok := content["desc"].(string); ok && desc != "" {
			sum.Text = truncateRunes(desc, summaryTextMaxRunes)
		} else {
			sum.Text = "[自定义消息]"
		}
	case 9: // MsgGroupTips
		sum.Text = "[群提示]"
	default:
		if text, ok := content["text"].(string); ok {
			sum.Text = truncateRunes(text, summaryTextMaxRunes)
		}
	}
	return sum
}

func truncateRunes(s string, max int) string {
	if max <= 0 || s == "" {
		return s
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max])
}

func unreadKey(sdkAppID, userID, convID string) string {
	return fmt.Sprintf(unreadKeyFmt, sdkAppID, userID, convID)
}

func unreadTotalKey(sdkAppID, userID string) string {
	return fmt.Sprintf(unreadTotalKeyFmt, sdkAppID, userID)
}

// UpsertLastMessage 写入/更新用户侧会话最近消息字段，并清空 soft-delete 以复活会话。
// 不修改 unread / pinned / muted / self_read_seq；peer_read_seq 可选单调推进（传 <=0 表示不改）。
func (s *Store) UpsertLastMessage(ctx context.Context, c *Conversation) error {
	summaryJSON, err := marshalSummary(c.LastMsgSummary)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	createdAt := c.CreatedAt
	if createdAt.IsZero() {
		createdAt = now
	}
	updatedAt := c.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = now
	}
	var lastTime any
	if c.LastTime != nil {
		lastTime = c.LastTime.UTC()
	}

	_, err = s.db.ExecContext(ctx, `
INSERT INTO im_conversations (
	sdk_app_id, user_id, conv_id, conv_type, peer_id,
	last_msg_id, last_msg_seq, last_msg_summary, last_time,
	self_read_seq, peer_read_seq, unread, pinned, muted,
	deleted_at, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, 0, 0, 0, NULL, ?, ?)
ON DUPLICATE KEY UPDATE
	conv_type = VALUES(conv_type),
	peer_id = VALUES(peer_id),
	last_msg_id = VALUES(last_msg_id),
	last_msg_seq = VALUES(last_msg_seq),
	last_msg_summary = VALUES(last_msg_summary),
	last_time = VALUES(last_time),
	peer_read_seq = IF(VALUES(peer_read_seq) > peer_read_seq, VALUES(peer_read_seq), peer_read_seq),
	deleted_at = NULL,
	updated_at = VALUES(updated_at)`,
		c.SDKAppID, c.UserID, c.ConvID, c.ConvType, nullIfEmpty(c.PeerID),
		nullIfEmpty(c.LastMsgID), c.LastMsgSeq, summaryJSON, lastTime,
		c.PeerReadSeq, createdAt, updatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert last message: %w", err)
	}
	return nil
}

// UpdateSummaryIfLast 当会话 last_msg_id 仍等于指定消息时刷新摘要与 updated_at。
func (s *Store) UpdateSummaryIfLast(ctx context.Context, sdkAppID, userID, convID, msgID string, summary MsgSummary, updatedAt time.Time) (bool, error) {
	summaryJSON, err := marshalSummary(&summary)
	if err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE im_conversations
SET last_msg_summary = ?, updated_at = ?
WHERE sdk_app_id = ? AND user_id = ? AND conv_id = ? AND last_msg_id = ?`,
		summaryJSON, updatedAt.UTC(), sdkAppID, userID, convID, msgID,
	)
	if err != nil {
		return false, fmt.Errorf("update summary if last: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("update summary rows: %w", err)
	}
	return n > 0, nil
}

// SetSelfReadSeq 单调推进本端已读游标。
func (s *Store) SetSelfReadSeq(ctx context.Context, sdkAppID, userID, convID string, readSeq int64, updatedAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE im_conversations
SET self_read_seq = IF(? > self_read_seq, ?, self_read_seq), updated_at = ?
WHERE sdk_app_id = ? AND user_id = ? AND conv_id = ?`,
		readSeq, readSeq, updatedAt.UTC(), sdkAppID, userID, convID,
	)
	if err != nil {
		return fmt.Errorf("set self_read_seq: %w", err)
	}
	return nil
}

// SetPeerReadSeq 单调推进对端已读游标（写入本端会话镜像的 peer_read_seq）。
func (s *Store) SetPeerReadSeq(ctx context.Context, sdkAppID, userID, convID string, readSeq int64, updatedAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE im_conversations
SET peer_read_seq = IF(? > peer_read_seq, ?, peer_read_seq), updated_at = ?
WHERE sdk_app_id = ? AND user_id = ? AND conv_id = ?`,
		readSeq, readSeq, updatedAt.UTC(), sdkAppID, userID, convID,
	)
	if err != nil {
		return fmt.Errorf("set peer_read_seq: %w", err)
	}
	return nil
}

// MirrorUnread 将 Redis 会话未读镜像写回 MySQL。
func (s *Store) MirrorUnread(ctx context.Context, sdkAppID, userID, convID string, unread int64, updatedAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE im_conversations
SET unread = ?, updated_at = ?
WHERE sdk_app_id = ? AND user_id = ? AND conv_id = ?`,
		unread, updatedAt.UTC(), sdkAppID, userID, convID,
	)
	if err != nil {
		return fmt.Errorf("mirror unread: %w", err)
	}
	return nil
}

// SetPinned 设置置顶标记。
func (s *Store) SetPinned(ctx context.Context, sdkAppID, userID, convID string, pinned bool, updatedAt time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE im_conversations
SET pinned = ?, updated_at = ?
WHERE sdk_app_id = ? AND user_id = ? AND conv_id = ? AND deleted_at IS NULL`,
		boolToTiny(pinned), updatedAt.UTC(), sdkAppID, userID, convID,
	)
	if err != nil {
		return 0, fmt.Errorf("set pinned: %w", err)
	}
	return res.RowsAffected()
}

// SetMuted 设置免打扰标记。
func (s *Store) SetMuted(ctx context.Context, sdkAppID, userID, convID string, muted bool, updatedAt time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE im_conversations
SET muted = ?, updated_at = ?
WHERE sdk_app_id = ? AND user_id = ? AND conv_id = ? AND deleted_at IS NULL`,
		boolToTiny(muted), updatedAt.UTC(), sdkAppID, userID, convID,
	)
	if err != nil {
		return 0, fmt.Errorf("set muted: %w", err)
	}
	return res.RowsAffected()
}

// SoftDelete 软删会话。
func (s *Store) SoftDelete(ctx context.Context, sdkAppID, userID, convID string, deletedAt time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE im_conversations
SET deleted_at = ?, updated_at = ?, unread = 0
WHERE sdk_app_id = ? AND user_id = ? AND conv_id = ? AND deleted_at IS NULL`,
		deletedAt.UTC(), deletedAt.UTC(), sdkAppID, userID, convID,
	)
	if err != nil {
		return 0, fmt.Errorf("soft delete: %w", err)
	}
	return res.RowsAffected()
}

// Get 按用户与 conv_id 查询会话；notFoundAsNil 为 true 时未命中返回 (nil, nil)。
func (s *Store) Get(ctx context.Context, sdkAppID, userID, convID string, includeDeleted bool) (*Conversation, error) {
	query := `
SELECT sdk_app_id, user_id, conv_id, conv_type, peer_id,
       last_msg_id, last_msg_seq, last_msg_summary, last_time,
       self_read_seq, peer_read_seq, unread, pinned, muted,
       deleted_at, created_at, updated_at
FROM im_conversations
WHERE sdk_app_id = ? AND user_id = ? AND conv_id = ?`
	if !includeDeleted {
		query += ` AND deleted_at IS NULL`
	}
	query += ` LIMIT 1`

	row := s.db.QueryRowContext(ctx, query, sdkAppID, userID, convID)
	c, err := scanConversation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get conversation: %w", err)
	}
	return c, nil
}

// GetSelfReadSeq 读取本端已读游标；会话不存在时返回 0。
func (s *Store) GetSelfReadSeq(ctx context.Context, sdkAppID, userID, convID string) (int64, error) {
	var seq int64
	err := s.db.QueryRowContext(ctx, `
SELECT self_read_seq FROM im_conversations
WHERE sdk_app_id = ? AND user_id = ? AND conv_id = ?
LIMIT 1`, sdkAppID, userID, convID).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get self_read_seq: %w", err)
	}
	return seq, nil
}

// List 按置顶与最近时间游标分页拉取未删除会话；limit 为服务端已夹紧值；多取 1 条用于判断 has_more。
func (s *Store) List(ctx context.Context, sdkAppID, userID string, limit int, cursor *listCursor) ([]*Conversation, error) {
	args := []any{sdkAppID, userID}
	var b strings.Builder
	b.WriteString(`
SELECT sdk_app_id, user_id, conv_id, conv_type, peer_id,
       last_msg_id, last_msg_seq, last_msg_summary, last_time,
       self_read_seq, peer_read_seq, unread, pinned, muted,
       deleted_at, created_at, updated_at
FROM im_conversations
WHERE sdk_app_id = ? AND user_id = ? AND deleted_at IS NULL`)
	if cursor != nil {
		b.WriteString(`
AND (
	pinned < ?
	OR (pinned = ? AND last_time < ?)
	OR (pinned = ? AND last_time = ? AND conv_id < ?)
)`)
		args = append(args,
			cursor.Pinned,
			cursor.Pinned, cursor.LastTime,
			cursor.Pinned, cursor.LastTime, cursor.ConvID,
		)
	}
	b.WriteString(`
ORDER BY pinned DESC, last_time DESC, conv_id DESC
LIMIT ?`)
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer rows.Close()

	out := make([]*Conversation, 0, limit)
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list conversations rows: %w", err)
	}
	return out, nil
}

// ListUpdatedAfter 按 updated_at 增量拉取用户变更会话（命中 idx_user_updated 索引），供 sync.pull 断网补齐；
// 多取 1 条用于判断 has_more。
func (s *Store) ListUpdatedAfter(ctx context.Context, sdkAppID, userID string, updatedAfter time.Time, limit int) ([]*Conversation, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT sdk_app_id, user_id, conv_id, conv_type, peer_id,
       last_msg_id, last_msg_seq, last_msg_summary, last_time,
       self_read_seq, peer_read_seq, unread, pinned, muted,
       deleted_at, created_at, updated_at
FROM im_conversations
WHERE sdk_app_id = ? AND user_id = ? AND updated_at > ?
ORDER BY updated_at ASC, id ASC
LIMIT ?`, sdkAppID, userID, updatedAfter.UTC(), limit+1)
	if err != nil {
		return nil, fmt.Errorf("list conversations updated_after: %w", err)
	}
	defer rows.Close()

	out := make([]*Conversation, 0, limit)
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list conversations updated_after rows: %w", err)
	}
	return out, nil
}

type listCursor struct {
	Pinned   int       `json:"p"`
	LastTime time.Time `json:"t"`
	ConvID   string    `json:"c"`
}

func encodeCursor(c *listCursor) (string, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func decodeCursor(s string) (*listCursor, error) {
	if s == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("decode cursor: %w", err)
	}
	var c listCursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("unmarshal cursor: %w", err)
	}
	if c.ConvID == "" || c.LastTime.IsZero() {
		return nil, fmt.Errorf("invalid cursor fields")
	}
	if c.Pinned != 0 && c.Pinned != 1 {
		return nil, fmt.Errorf("invalid cursor pinned")
	}
	return &c, nil
}

func cursorFromConv(c *Conversation) *listCursor {
	pinned := 0
	if c.Pinned {
		pinned = 1
	}
	lastTime := time.Time{}
	if c.LastTime != nil {
		lastTime = *c.LastTime
	}
	return &listCursor{Pinned: pinned, LastTime: lastTime.UTC(), ConvID: c.ConvID}
}

// IncrUnread 会话未读与总未读各 +1，返回更新后的会话未读与总未读。
func (s *Store) IncrUnread(ctx context.Context, sdkAppID, userID, convID string, ttl time.Duration) (sessionUnread, totalUnread int64, err error) {
	vals, err := incrUnreadScript.Run(ctx, s.rdb, []string{
		unreadKey(sdkAppID, userID, convID),
		unreadTotalKey(sdkAppID, userID),
	}, ttl.Milliseconds()).Slice()
	if err != nil {
		return 0, 0, fmt.Errorf("incr unread: %w", err)
	}
	sessionUnread, err = redisInt(vals, 0)
	if err != nil {
		return 0, 0, err
	}
	totalUnread, err = redisInt(vals, 1)
	if err != nil {
		return 0, 0, err
	}
	return sessionUnread, totalUnread, nil
}

// DecrUnread 会话未读与总未读各减少 delta（下限 0）。
func (s *Store) DecrUnread(ctx context.Context, sdkAppID, userID, convID string, delta int64, ttl time.Duration) (sessionUnread, totalUnread int64, err error) {
	if delta <= 0 {
		u, err := s.GetUnread(ctx, sdkAppID, userID, convID)
		if err != nil {
			return 0, 0, err
		}
		t, err := s.GetUnreadTotal(ctx, sdkAppID, userID)
		if err != nil {
			return 0, 0, err
		}
		return u, t, nil
	}
	vals, err := decrUnreadScript.Run(ctx, s.rdb, []string{
		unreadKey(sdkAppID, userID, convID),
		unreadTotalKey(sdkAppID, userID),
	}, delta, ttl.Milliseconds()).Slice()
	if err != nil {
		return 0, 0, fmt.Errorf("decr unread: %w", err)
	}
	sessionUnread, err = redisInt(vals, 0)
	if err != nil {
		return 0, 0, err
	}
	totalUnread, err = redisInt(vals, 1)
	if err != nil {
		return 0, 0, err
	}
	return sessionUnread, totalUnread, nil
}

// ClearUnread 清零会话未读并从总未读扣减。
func (s *Store) ClearUnread(ctx context.Context, sdkAppID, userID, convID string, ttl time.Duration) (totalUnread int64, err error) {
	vals, err := clearUnreadScript.Run(ctx, s.rdb, []string{
		unreadKey(sdkAppID, userID, convID),
		unreadTotalKey(sdkAppID, userID),
	}, ttl.Milliseconds()).Slice()
	if err != nil {
		return 0, fmt.Errorf("clear unread: %w", err)
	}
	totalUnread, err = redisInt(vals, 1)
	if err != nil {
		return 0, err
	}
	return totalUnread, nil
}

// GetUnread 读取会话未读；键不存在视为 0。
func (s *Store) GetUnread(ctx context.Context, sdkAppID, userID, convID string) (int64, error) {
	val, err := s.rdb.Get(ctx, unreadKey(sdkAppID, userID, convID)).Result()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get unread: %w", err)
	}
	n, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse unread: %w", err)
	}
	return n, nil
}

// GetUnreadTotal 读取用户总未读；键不存在视为 0。
func (s *Store) GetUnreadTotal(ctx context.Context, sdkAppID, userID string) (int64, error) {
	val, err := s.rdb.Get(ctx, unreadTotalKey(sdkAppID, userID)).Result()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get unread total: %w", err)
	}
	n, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse unread total: %w", err)
	}
	return n, nil
}

// MGetUnread 批量读取多个会话未读。
func (s *Store) MGetUnread(ctx context.Context, sdkAppID, userID string, convIDs []string) (map[string]int64, error) {
	out := make(map[string]int64, len(convIDs))
	if len(convIDs) == 0 {
		return out, nil
	}
	keys := make([]string, len(convIDs))
	for i, id := range convIDs {
		keys[i] = unreadKey(sdkAppID, userID, id)
	}
	vals, err := s.rdb.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, fmt.Errorf("mget unread: %w", err)
	}
	for i, v := range vals {
		if v == nil {
			out[convIDs[i]] = 0
			continue
		}
		str, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("mget unread unexpected type %T", v)
		}
		n, err := strconv.ParseInt(str, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse mget unread: %w", err)
		}
		out[convIDs[i]] = n
	}
	return out, nil
}

type scannable interface {
	Scan(dest ...any) error
}

func scanConversation(row scannable) (*Conversation, error) {
	var (
		c          Conversation
		peerID     sql.NullString
		lastMsgID  sql.NullString
		summaryRaw []byte
		lastTime   sql.NullTime
		deletedAt  sql.NullTime
		pinned     int
		muted      int
		createdAt  time.Time
		updatedAt  time.Time
	)
	err := row.Scan(
		&c.SDKAppID, &c.UserID, &c.ConvID, &c.ConvType, &peerID,
		&lastMsgID, &c.LastMsgSeq, &summaryRaw, &lastTime,
		&c.SelfReadSeq, &c.PeerReadSeq, &c.Unread, &pinned, &muted,
		&deletedAt, &createdAt, &updatedAt,
	)
	if err != nil {
		return nil, err
	}
	if peerID.Valid {
		c.PeerID = peerID.String
	}
	if lastMsgID.Valid {
		c.LastMsgID = lastMsgID.String
	}
	if len(summaryRaw) > 0 && string(summaryRaw) != "null" {
		var sum MsgSummary
		if err := json.Unmarshal(summaryRaw, &sum); err != nil {
			return nil, fmt.Errorf("unmarshal last_msg_summary: %w", err)
		}
		c.LastMsgSummary = &sum
	}
	if lastTime.Valid {
		t := lastTime.Time.UTC()
		c.LastTime = &t
	}
	c.Pinned = pinned != 0
	c.Muted = muted != 0
	if deletedAt.Valid {
		t := deletedAt.Time.UTC()
		c.DeletedAt = &t
	}
	c.CreatedAt = createdAt.UTC()
	c.UpdatedAt = updatedAt.UTC()
	return &c, nil
}

func marshalSummary(sum *MsgSummary) (any, error) {
	if sum == nil {
		return nil, nil
	}
	b, err := json.Marshal(sum)
	if err != nil {
		return nil, fmt.Errorf("marshal summary: %w", err)
	}
	return b, nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func boolToTiny(v bool) int {
	if v {
		return 1
	}
	return 0
}

func redisInt(vals []any, idx int) (int64, error) {
	if idx < 0 || idx >= len(vals) {
		return 0, fmt.Errorf("redis script result index out of range")
	}
	switch v := vals[idx].(type) {
	case int64:
		return v, nil
	case string:
		return strconv.ParseInt(v, 10, 64)
	default:
		return 0, fmt.Errorf("unexpected redis script type %T", v)
	}
}
