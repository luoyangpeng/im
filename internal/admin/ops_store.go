package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// onlinePFIdxKeyFmt 为在线平台索引键：online:pf:idx:{sdk_app_id}（Set，成员为 platform）。
	onlinePFIdxKeyFmt = "online:pf:idx:%s"
	// onlinePFKeyFmt 为在线平台计数键：online:pf:{sdk_app_id}:{platform}（String Int）。
	onlinePFKeyFmt = "online:pf:%s:%s"
	// nodeIndexKey 为进程节点索引键（Set，成员为 node_id）。
	nodeIndexKey = "node:index"
	// nodeKeyFmt 为进程节点自上报键：node:{node_id}（String JSON，TTL 续约）。
	nodeKeyFmt = "node:%s"
)

// OpsStore 提供管理后台运维数据面（S17）的 MySQL/Redis 只读查询。
type OpsStore struct {
	db  *sql.DB
	rdb *redis.Client
}

// NewOpsStore 创建运维数据面存储实例。
func NewOpsStore(db *sql.DB, rdb *redis.Client) *OpsStore {
	return &OpsStore{db: db, rdb: rdb}
}

// ListAccounts 按 user_id 升序游标分页列出租户账号；q 非空时按子串过滤（先命中 app 范围索引再过滤）。
func (s *OpsStore) ListAccounts(ctx context.Context, sdkAppID, q, afterUserID string, limit int) ([]Account, bool, error) {
	query := `
SELECT sdk_app_id, user_id, status, created_at, updated_at
FROM im_accounts
WHERE sdk_app_id = ? AND user_id > ?`
	args := []any{sdkAppID, afterUserID}
	if q != "" {
		query += ` AND user_id LIKE ?`
		args = append(args, "%"+q+"%")
	}
	query += ` ORDER BY user_id ASC LIMIT ?`
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, fmt.Errorf("list accounts: %w", err)
	}
	defer rows.Close()

	out := make([]Account, 0, limit)
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.SDKAppID, &a.UserID, &a.Status, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, false, fmt.Errorf("scan account: %w", err)
		}
		a.CreatedAt = a.CreatedAt.UTC()
		a.UpdatedAt = a.UpdatedAt.UTC()
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("list accounts rows: %w", err)
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

// CountAccounts 统计租户账号总数。
func (s *OpsStore) CountAccounts(ctx context.Context, sdkAppID string) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM im_accounts WHERE sdk_app_id = ?`, sdkAppID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count accounts: %w", err)
	}
	return n, nil
}

// countSince 统计指定表在 since 之后的行数；table 仅允许白名单内的标识符，禁止外部输入拼接。
func (s *OpsStore) countSince(ctx context.Context, table, sdkAppID string, since time.Time) (int64, error) {
	var query string
	switch table {
	case "im_c2c_messages":
		query = `SELECT COUNT(*) FROM im_c2c_messages WHERE sdk_app_id = ? AND created_at >= ?`
	case "im_group_messages":
		query = `SELECT COUNT(*) FROM im_group_messages WHERE sdk_app_id = ? AND created_at >= ?`
	case "im_accounts":
		query = `SELECT COUNT(*) FROM im_accounts WHERE sdk_app_id = ? AND created_at >= ?`
	case "im_moderation_hits":
		query = `SELECT COUNT(*) FROM im_moderation_hits WHERE sdk_app_id = ? AND created_at >= ?`
	default:
		return 0, fmt.Errorf("count since: unsupported table %q", table)
	}
	var n int64
	if err := s.db.QueryRowContext(ctx, query, sdkAppID, since.UTC()).Scan(&n); err != nil {
		return 0, fmt.Errorf("count since %s: %w", table, err)
	}
	return n, nil
}

// CountActiveGroupsSince 统计 since 之后有消息产生的活跃群数量。
func (s *OpsStore) CountActiveGroupsSince(ctx context.Context, sdkAppID string, since time.Time) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(DISTINCT group_id) FROM im_group_messages WHERE sdk_app_id = ? AND created_at >= ?`,
		sdkAppID, since.UTC()).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count active groups: %w", err)
	}
	return n, nil
}

// countByDay 按日（UTC）聚合指定表自 startDay 起的行数；table 白名单同 countSince。
func (s *OpsStore) countByDay(ctx context.Context, table, sdkAppID string, startDay time.Time) (map[string]int64, error) {
	var query string
	switch table {
	case "im_c2c_messages":
		query = `SELECT DATE(created_at) d, COUNT(*) FROM im_c2c_messages WHERE sdk_app_id = ? AND created_at >= ? GROUP BY DATE(created_at)`
	case "im_group_messages":
		query = `SELECT DATE(created_at) d, COUNT(*) FROM im_group_messages WHERE sdk_app_id = ? AND created_at >= ? GROUP BY DATE(created_at)`
	case "im_accounts":
		query = `SELECT DATE(created_at) d, COUNT(*) FROM im_accounts WHERE sdk_app_id = ? AND created_at >= ? GROUP BY DATE(created_at)`
	default:
		return nil, fmt.Errorf("count by day: unsupported table %q", table)
	}
	rows, err := s.db.QueryContext(ctx, query, sdkAppID, startDay.UTC())
	if err != nil {
		return nil, fmt.Errorf("count by day %s: %w", table, err)
	}
	defer rows.Close()

	out := make(map[string]int64)
	for rows.Next() {
		var d string
		var n int64
		if err := rows.Scan(&d, &n); err != nil {
			return nil, fmt.Errorf("scan day count: %w", err)
		}
		out[d] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("count by day rows: %w", err)
	}
	return out, nil
}

// CallRow 表示一条音视频通话详单（基于 im_av_calls）。
type CallRow struct {
	ID        int64      `json:"-"`
	CallID    string     `json:"call_id"`
	MediaType string     `json:"media_type"`
	CallerID  string     `json:"caller_id"`
	Callees   []string   `json:"callees"`
	State     string     `json:"state"`
	EndReason string     `json:"end_reason"`
	Duration  int64      `json:"duration_sec"` // 通话时长秒（ended_at - created_at）；未结束为 0
	CreatedAt time.Time  `json:"created_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
}

// ListCalls 按 id 倒序游标分页查询通话详单；mediaType/q 可选过滤。
func (s *OpsStore) ListCalls(ctx context.Context, sdkAppID, mediaType, q string, afterID int64, limit int) ([]CallRow, bool, error) {
	query := `
SELECT id, call_id, media_type, caller_id, callees_json, state, end_reason, created_at, ended_at
FROM im_av_calls
WHERE sdk_app_id = ?`
	args := []any{sdkAppID}
	if afterID > 0 {
		query += ` AND id < ?`
		args = append(args, afterID)
	}
	if mediaType != "" {
		query += ` AND media_type = ?`
		args = append(args, mediaType)
	}
	if q != "" {
		query += ` AND (call_id LIKE ? OR caller_id LIKE ?)`
		like := "%" + q + "%"
		args = append(args, like, like)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, fmt.Errorf("list calls: %w", err)
	}
	defer rows.Close()

	out := make([]CallRow, 0, limit)
	for rows.Next() {
		var (
			c          CallRow
			calleesRaw []byte
			endedAt    sql.NullTime
		)
		if err := rows.Scan(&c.ID, &c.CallID, &c.MediaType, &c.CallerID, &calleesRaw, &c.State, &c.EndReason, &c.CreatedAt, &endedAt); err != nil {
			return nil, false, fmt.Errorf("scan call: %w", err)
		}
		if len(calleesRaw) > 0 {
			_ = json.Unmarshal(calleesRaw, &c.Callees)
		}
		c.CreatedAt = c.CreatedAt.UTC()
		if endedAt.Valid {
			t := endedAt.Time.UTC()
			c.EndedAt = &t
			c.Duration = int64(t.Sub(c.CreatedAt).Seconds())
			if c.Duration < 0 {
				c.Duration = 0
			}
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("list calls rows: %w", err)
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

// CallStats 表示一段时间内的通话统计。
type CallStats struct {
	Total          int64   `json:"total"`            // 通话总数
	Connected      int64   `json:"connected"`        // 接通数（end_reason=hangup）
	ConnectRate    float64 `json:"connect_rate"`     // 接通率百分比（0-100，保留 1 位小数）
	AvgDurationSec float64 `json:"avg_duration_sec"` // 已接通通话平均时长秒
	Failed         int64   `json:"failed"`           // 异常中断数（end_reason=failed）
}

// CallStatsSince 聚合 since 之后的通话统计（单条条件聚合 SQL，避免拉全量行）。
func (s *OpsStore) CallStatsSince(ctx context.Context, sdkAppID string, since time.Time) (*CallStats, error) {
	var (
		st          CallStats
		connected   sql.NullInt64
		failed      sql.NullInt64
		avgDuration sql.NullFloat64
	)
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*),
	SUM(end_reason = 'hangup'),
	SUM(end_reason = 'failed'),
	AVG(IF(end_reason = 'hangup' AND ended_at IS NOT NULL, TIMESTAMPDIFF(SECOND, created_at, ended_at), NULL))
FROM im_av_calls
WHERE sdk_app_id = ? AND created_at >= ?`, sdkAppID, since.UTC()).Scan(&st.Total, &connected, &failed, &avgDuration)
	if err != nil {
		return nil, fmt.Errorf("call stats: %w", err)
	}
	st.Connected = connected.Int64
	st.Failed = failed.Int64
	st.AvgDurationSec = avgDuration.Float64
	if st.Total > 0 {
		st.ConnectRate = float64(st.Connected) / float64(st.Total) * 100
	}
	return &st, nil
}

// PlatformCounts 读取各平台在线连接计数（gateway 登录/登出维护）。
func (s *OpsStore) PlatformCounts(ctx context.Context, sdkAppID string) (map[string]int64, error) {
	platforms, err := s.rdb.SMembers(ctx, fmt.Sprintf(onlinePFIdxKeyFmt, sdkAppID)).Result()
	if err != nil {
		return nil, fmt.Errorf("platform index: %w", err)
	}
	out := make(map[string]int64, len(platforms))
	for _, p := range platforms {
		key := fmt.Sprintf(onlinePFKeyFmt, sdkAppID, p)
		n, err := s.rdb.Get(ctx, key).Int64()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("platform count %s: %w", p, err)
		}
		if n > 0 {
			out[p] = n
		}
	}
	return out, nil
}

// NodeInfo 表示一个进程节点的自上报信息。
type NodeInfo struct {
	NodeID      string    `json:"node_id"`
	Role        string    `json:"role"` // im / conn / worker
	RegionID    string    `json:"region_id"`
	MemBytes    uint64    `json:"mem_bytes"`
	Goroutines  int       `json:"goroutines"`
	Connections int64     `json:"connections"` // 当前 WS 长连接数（非接入进程为 0）
	StartedAt   time.Time `json:"started_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ListNodes 读取全部存活节点自上报（索引内键已过期视为下线并清理索引）。
func (s *OpsStore) ListNodes(ctx context.Context) ([]NodeInfo, error) {
	ids, err := s.rdb.SMembers(ctx, nodeIndexKey).Result()
	if err != nil {
		return nil, fmt.Errorf("node index: %w", err)
	}
	out := make([]NodeInfo, 0, len(ids))
	var stale []string
	for _, id := range ids {
		raw, err := s.rdb.Get(ctx, fmt.Sprintf(nodeKeyFmt, id)).Result()
		if errors.Is(err, redis.Nil) {
			stale = append(stale, id)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("get node %s: %w", id, err)
		}
		var n NodeInfo
		if err := json.Unmarshal([]byte(raw), &n); err != nil {
			stale = append(stale, id)
			continue
		}
		out = append(out, n)
	}
	if len(stale) > 0 {
		_ = s.rdb.SRem(ctx, nodeIndexKey, stale).Err()
	}
	return out, nil
}
