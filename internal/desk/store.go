package desk

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	queueKeyFmt   = "desk:queue:%s:%s"    // desk:queue:{sdk_app_id}:{skill_group_id}
	agentKeyFmt   = "desk:agent:%s:%s"    // desk:agent:{sdk_app_id}:{agent_id}
	sessionKeyFmt = "desk:session:%s:%s"  // desk:session:{sdk_app_id}:{session_id}
	botMissKeyFmt = "desk:bot:miss:%s:%s" // desk:bot:miss:{sdk_app_id}:{session_id}
)

// DataStore 定义 Desk 持久化与排队热路径最小接口。
type DataStore interface {
	UpsertSkillGroup(ctx context.Context, g *SkillGroup) error
	GetSkillGroup(ctx context.Context, sdkAppID, skillGroupID string) (*SkillGroup, error)

	UpsertAgent(ctx context.Context, a *Agent) error
	GetAgent(ctx context.Context, sdkAppID, agentID string) (*Agent, error)
	GetAgentByUserID(ctx context.Context, sdkAppID, userID string) (*Agent, error)
	ListAgentsBySkillGroup(ctx context.Context, sdkAppID, skillGroupID string) ([]*Agent, error)
	UpdateAgentStatus(ctx context.Context, sdkAppID, agentID, status string, now time.Time) error

	InsertSession(ctx context.Context, s *Session) error
	UpdateSession(ctx context.Context, s *Session) error
	GetSession(ctx context.Context, sdkAppID, sessionID string) (*Session, error)
	FindOpenSessionByUser(ctx context.Context, sdkAppID, userID string) (*Session, error)
	ListSessions(ctx context.Context, sdkAppID, userID, agentID, state string, limit int) ([]*Session, error)
	ListSessionsByAgentState(ctx context.Context, sdkAppID, agentID, state string, limit int) ([]*Session, error)

	UpsertBot(ctx context.Context, b *Bot) error
	GetBot(ctx context.Context, sdkAppID, botID string) (*Bot, error)
	ListBots(ctx context.Context, sdkAppID string, limit int) ([]*Bot, error)

	UpsertKnowledgeDoc(ctx context.Context, d *KnowledgeDoc) error
	ListKnowledgeDocs(ctx context.Context, sdkAppID, botID, status string, limit int) ([]*KnowledgeDoc, error)

	Enqueue(ctx context.Context, sdkAppID, skillGroupID, sessionID string, joinedAt time.Time) error
	Dequeue(ctx context.Context, sdkAppID, skillGroupID, sessionID string) error
	QueuePosition(ctx context.Context, sdkAppID, skillGroupID, sessionID string) (int, error)
	QueueLen(ctx context.Context, sdkAppID, skillGroupID string) (int64, error)
	PeekQueue(ctx context.Context, sdkAppID, skillGroupID string, limit int64) ([]string, error)
	PopQueueHead(ctx context.Context, sdkAppID, skillGroupID string) (string, error)

	SaveSessionCache(ctx context.Context, s *Session, ttl time.Duration) error
	DeleteSessionCache(ctx context.Context, sdkAppID, sessionID string) error
	IncrAgentConcurrent(ctx context.Context, sdkAppID, agentID string, delta int64, ttl time.Duration) (int64, error)
	GetAgentConcurrent(ctx context.Context, sdkAppID, agentID string) (int64, error)
	IncrBotMiss(ctx context.Context, sdkAppID, sessionID string, ttl time.Duration) (int64, error)
	ResetBotMiss(ctx context.Context, sdkAppID, sessionID string) error
}

// Store 基于 MySQL + Redis 实现 Desk 存储。
type Store struct {
	db  *sql.DB
	rdb *redis.Client
}

// NewStore 创建 Desk 存储。
func NewStore(db *sql.DB, rdb *redis.Client) *Store {
	return &Store{db: db, rdb: rdb}
}

// UpsertSkillGroup 幂等写入技能组。
func (s *Store) UpsertSkillGroup(ctx context.Context, g *SkillGroup) error {
	extraRaw, err := marshalExtra(g.Extra)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO im_desk_skill_groups (
  sdk_app_id, skill_group_id, name, im_peer_id, queue_timeout_sec, extra_json, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE
  name=VALUES(name), im_peer_id=VALUES(im_peer_id), queue_timeout_sec=VALUES(queue_timeout_sec),
  extra_json=VALUES(extra_json), updated_at=VALUES(updated_at)`,
		g.SDKAppID, g.SkillGroupID, g.Name, g.ImPeerID, g.QueueTimeoutSec, extraRaw, g.CreatedAt, g.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert skill group: %w", err)
	}
	return nil
}

// GetSkillGroup 按 ID 读取技能组；不存在返回 nil, nil。
func (s *Store) GetSkillGroup(ctx context.Context, sdkAppID, skillGroupID string) (*SkillGroup, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT sdk_app_id, skill_group_id, name, im_peer_id, queue_timeout_sec, extra_json, created_at, updated_at
FROM im_desk_skill_groups WHERE sdk_app_id=? AND skill_group_id=? LIMIT 1`, sdkAppID, skillGroupID)
	var g SkillGroup
	var extraRaw sql.NullString
	if err := row.Scan(&g.SDKAppID, &g.SkillGroupID, &g.Name, &g.ImPeerID, &g.QueueTimeoutSec, &extraRaw, &g.CreatedAt, &g.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get skill group: %w", err)
	}
	extra, err := unmarshalExtra(extraRaw)
	if err != nil {
		return nil, err
	}
	g.Extra = extra
	return &g, nil
}

// UpsertAgent 幂等写入坐席。
func (s *Store) UpsertAgent(ctx context.Context, a *Agent) error {
	sgRaw, err := json.Marshal(a.SkillGroupIDs)
	if err != nil {
		return fmt.Errorf("marshal skill_group_ids: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO im_desk_agents (
  sdk_app_id, agent_id, user_id, display_name, skill_group_ids, max_concurrent, status, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE
  user_id=VALUES(user_id), display_name=VALUES(display_name), skill_group_ids=VALUES(skill_group_ids),
  max_concurrent=VALUES(max_concurrent), status=VALUES(status), updated_at=VALUES(updated_at)`,
		a.SDKAppID, a.AgentID, a.UserID, a.DisplayName, sgRaw, a.MaxConcurrent, a.Status, a.CreatedAt, a.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert agent: %w", err)
	}
	return nil
}

// GetAgent 按 agent_id 读取坐席。
func (s *Store) GetAgent(ctx context.Context, sdkAppID, agentID string) (*Agent, error) {
	return s.scanAgent(ctx, `
SELECT sdk_app_id, agent_id, user_id, display_name, skill_group_ids, max_concurrent, status, created_at, updated_at
FROM im_desk_agents WHERE sdk_app_id=? AND agent_id=? LIMIT 1`, sdkAppID, agentID)
}

// GetAgentByUserID 按绑定 IM user_id 读取坐席。
func (s *Store) GetAgentByUserID(ctx context.Context, sdkAppID, userID string) (*Agent, error) {
	return s.scanAgent(ctx, `
SELECT sdk_app_id, agent_id, user_id, display_name, skill_group_ids, max_concurrent, status, created_at, updated_at
FROM im_desk_agents WHERE sdk_app_id=? AND user_id=? LIMIT 1`, sdkAppID, userID)
}

func (s *Store) scanAgent(ctx context.Context, query string, args ...any) (*Agent, error) {
	row := s.db.QueryRowContext(ctx, query, args...)
	var a Agent
	var sgRaw []byte
	if err := row.Scan(&a.SDKAppID, &a.AgentID, &a.UserID, &a.DisplayName, &sgRaw, &a.MaxConcurrent, &a.Status, &a.CreatedAt, &a.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get agent: %w", err)
	}
	if err := json.Unmarshal(sgRaw, &a.SkillGroupIDs); err != nil {
		return nil, fmt.Errorf("unmarshal skill_group_ids: %w", err)
	}
	return &a, nil
}

// ListAgentsBySkillGroup 列出归属指定技能组的坐席（进程内过滤 JSON 数组）。
func (s *Store) ListAgentsBySkillGroup(ctx context.Context, sdkAppID, skillGroupID string) ([]*Agent, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT sdk_app_id, agent_id, user_id, display_name, skill_group_ids, max_concurrent, status, created_at, updated_at
FROM im_desk_agents WHERE sdk_app_id=? LIMIT 500`, sdkAppID)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	defer rows.Close()
	out := make([]*Agent, 0)
	for rows.Next() {
		var a Agent
		var sgRaw []byte
		if err := rows.Scan(&a.SDKAppID, &a.AgentID, &a.UserID, &a.DisplayName, &sgRaw, &a.MaxConcurrent, &a.Status, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan agent: %w", err)
		}
		if err := json.Unmarshal(sgRaw, &a.SkillGroupIDs); err != nil {
			return nil, fmt.Errorf("unmarshal skill_group_ids: %w", err)
		}
		for _, id := range a.SkillGroupIDs {
			if id == skillGroupID {
				cp := a
				out = append(out, &cp)
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list agents rows: %w", err)
	}
	return out, nil
}

// UpdateAgentStatus 更新坐席状态。
func (s *Store) UpdateAgentStatus(ctx context.Context, sdkAppID, agentID, status string, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `
UPDATE im_desk_agents SET status=?, updated_at=? WHERE sdk_app_id=? AND agent_id=?`,
		status, now, sdkAppID, agentID)
	if err != nil {
		return fmt.Errorf("update agent status: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update agent status rows: %w", err)
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// InsertSession 写入新客服会话。
func (s *Store) InsertSession(ctx context.Context, sess *Session) error {
	extraRaw, err := marshalExtra(sess.Extra)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO im_desk_sessions (
  sdk_app_id, session_id, user_id, channel, skill_group_id, state, bot_id, agent_id, im_peer_id,
  queue_joined_at, assigned_at, closed_at, rate_score, rate_comment, extra_json, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sess.SDKAppID, sess.SessionID, sess.UserID, sess.Channel, sess.SkillGroupID, sess.State, sess.BotID, sess.AgentID, sess.ImPeerID,
		nullTime(sess.QueueJoinedAt), nullTime(sess.AssignedAt), nullTime(sess.ClosedAt), nullInt(sess.RateScore), sess.RateComment, extraRaw,
		sess.CreatedAt, sess.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert session: %w", err)
	}
	return nil
}

// UpdateSession 更新客服会话全量业务字段。
func (s *Store) UpdateSession(ctx context.Context, sess *Session) error {
	extraRaw, err := marshalExtra(sess.Extra)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
UPDATE im_desk_sessions SET
  channel=?, skill_group_id=?, state=?, bot_id=?, agent_id=?, im_peer_id=?,
  queue_joined_at=?, assigned_at=?, closed_at=?, rate_score=?, rate_comment=?, extra_json=?, updated_at=?
WHERE sdk_app_id=? AND session_id=?`,
		sess.Channel, sess.SkillGroupID, sess.State, sess.BotID, sess.AgentID, sess.ImPeerID,
		nullTime(sess.QueueJoinedAt), nullTime(sess.AssignedAt), nullTime(sess.ClosedAt), nullInt(sess.RateScore), sess.RateComment, extraRaw, sess.UpdatedAt,
		sess.SDKAppID, sess.SessionID,
	)
	if err != nil {
		return fmt.Errorf("update session: %w", err)
	}
	return nil
}

// GetSession 按 session_id 读取会话。
func (s *Store) GetSession(ctx context.Context, sdkAppID, sessionID string) (*Session, error) {
	return s.scanSession(ctx, `
SELECT sdk_app_id, session_id, user_id, channel, skill_group_id, state, bot_id, agent_id, im_peer_id,
  queue_joined_at, assigned_at, closed_at, rate_score, rate_comment, extra_json, created_at, updated_at
FROM im_desk_sessions WHERE sdk_app_id=? AND session_id=? LIMIT 1`, sdkAppID, sessionID)
}

// FindOpenSessionByUser 查找用户进行中的客服会话（最多一条）。
func (s *Store) FindOpenSessionByUser(ctx context.Context, sdkAppID, userID string) (*Session, error) {
	return s.scanSession(ctx, `
SELECT sdk_app_id, session_id, user_id, channel, skill_group_id, state, bot_id, agent_id, im_peer_id,
  queue_joined_at, assigned_at, closed_at, rate_score, rate_comment, extra_json, created_at, updated_at
FROM im_desk_sessions
WHERE sdk_app_id=? AND user_id=? AND state IN ('created','bot_serving','queuing','agent_serving')
ORDER BY created_at DESC LIMIT 1`, sdkAppID, userID)
}

// ListSessions 按过滤条件列出会话。
func (s *Store) ListSessions(ctx context.Context, sdkAppID, userID, agentID, state string, limit int) ([]*Session, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query := `
SELECT sdk_app_id, session_id, user_id, channel, skill_group_id, state, bot_id, agent_id, im_peer_id,
  queue_joined_at, assigned_at, closed_at, rate_score, rate_comment, extra_json, created_at, updated_at
FROM im_desk_sessions WHERE sdk_app_id=?`
	args := []any{sdkAppID}
	if userID != "" {
		query += ` AND user_id=?`
		args = append(args, userID)
	}
	if agentID != "" {
		query += ` AND agent_id=?`
		args = append(args, agentID)
	}
	if state != "" {
		query += ` AND state=?`
		args = append(args, state)
	}
	query += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	return s.querySessions(ctx, query, args...)
}

// ListSessionsByAgentState 列出坐席指定状态的会话。
func (s *Store) ListSessionsByAgentState(ctx context.Context, sdkAppID, agentID, state string, limit int) ([]*Session, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	return s.querySessions(ctx, `
SELECT sdk_app_id, session_id, user_id, channel, skill_group_id, state, bot_id, agent_id, im_peer_id,
  queue_joined_at, assigned_at, closed_at, rate_score, rate_comment, extra_json, created_at, updated_at
FROM im_desk_sessions WHERE sdk_app_id=? AND agent_id=? AND state=?
ORDER BY assigned_at DESC LIMIT ?`, sdkAppID, agentID, state, limit)
}

func (s *Store) querySessions(ctx context.Context, query string, args ...any) ([]*Session, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()
	out := make([]*Session, 0)
	for rows.Next() {
		sess, err := scanSessionRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list sessions rows: %w", err)
	}
	return out, nil
}

func (s *Store) scanSession(ctx context.Context, query string, args ...any) (*Session, error) {
	row := s.db.QueryRowContext(ctx, query, args...)
	return scanSessionRow(row)
}

type scannable interface {
	Scan(dest ...any) error
}

func scanSessionRow(row scannable) (*Session, error) {
	var sess Session
	var queueAt, assignedAt, closedAt sql.NullTime
	var rateScore sql.NullInt64
	var extraRaw sql.NullString
	if err := row.Scan(
		&sess.SDKAppID, &sess.SessionID, &sess.UserID, &sess.Channel, &sess.SkillGroupID, &sess.State,
		&sess.BotID, &sess.AgentID, &sess.ImPeerID, &queueAt, &assignedAt, &closedAt, &rateScore, &sess.RateComment,
		&extraRaw, &sess.CreatedAt, &sess.UpdatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("scan session: %w", err)
	}
	if queueAt.Valid {
		t := queueAt.Time.UTC()
		sess.QueueJoinedAt = &t
	}
	if assignedAt.Valid {
		t := assignedAt.Time.UTC()
		sess.AssignedAt = &t
	}
	if closedAt.Valid {
		t := closedAt.Time.UTC()
		sess.ClosedAt = &t
	}
	if rateScore.Valid {
		v := int(rateScore.Int64)
		sess.RateScore = &v
	}
	extra, err := unmarshalExtra(extraRaw)
	if err != nil {
		return nil, err
	}
	sess.Extra = extra
	return &sess, nil
}

// Enqueue 将会话加入技能组排队 ZSet。
func (s *Store) Enqueue(ctx context.Context, sdkAppID, skillGroupID, sessionID string, joinedAt time.Time) error {
	key := fmt.Sprintf(queueKeyFmt, sdkAppID, skillGroupID)
	if err := s.rdb.ZAdd(ctx, key, redis.Z{Score: float64(joinedAt.UnixMilli()), Member: sessionID}).Err(); err != nil {
		return fmt.Errorf("enqueue: %w", err)
	}
	return nil
}

// Dequeue 从排队 ZSet 移除会话。
func (s *Store) Dequeue(ctx context.Context, sdkAppID, skillGroupID, sessionID string) error {
	key := fmt.Sprintf(queueKeyFmt, sdkAppID, skillGroupID)
	if err := s.rdb.ZRem(ctx, key, sessionID).Err(); err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("dequeue: %w", err)
	}
	return nil
}

// QueuePosition 返回 1-based 排队位次；不在队列返回 0。
func (s *Store) QueuePosition(ctx context.Context, sdkAppID, skillGroupID, sessionID string) (int, error) {
	key := fmt.Sprintf(queueKeyFmt, sdkAppID, skillGroupID)
	rank, err := s.rdb.ZRank(ctx, key, sessionID).Result()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("queue position: %w", err)
	}
	return int(rank) + 1, nil
}

// QueueLen 返回技能组排队长度。
func (s *Store) QueueLen(ctx context.Context, sdkAppID, skillGroupID string) (int64, error) {
	key := fmt.Sprintf(queueKeyFmt, sdkAppID, skillGroupID)
	n, err := s.rdb.ZCard(ctx, key).Result()
	if err != nil {
		return 0, fmt.Errorf("queue len: %w", err)
	}
	return n, nil
}

// PeekQueue 按入队时间升序预览排队会话 ID。
func (s *Store) PeekQueue(ctx context.Context, sdkAppID, skillGroupID string, limit int64) ([]string, error) {
	if limit <= 0 {
		limit = 50
	}
	key := fmt.Sprintf(queueKeyFmt, sdkAppID, skillGroupID)
	ids, err := s.rdb.ZRange(ctx, key, 0, limit-1).Result()
	if err != nil {
		return nil, fmt.Errorf("peek queue: %w", err)
	}
	return ids, nil
}

// PopQueueHead 弹出队头会话 ID；空队列返回 ""。
func (s *Store) PopQueueHead(ctx context.Context, sdkAppID, skillGroupID string) (string, error) {
	key := fmt.Sprintf(queueKeyFmt, sdkAppID, skillGroupID)
	script := redis.NewScript(`
local items = redis.call("ZRANGE", KEYS[1], 0, 0)
if #items == 0 then
  return ""
end
redis.call("ZREM", KEYS[1], items[1])
return items[1]
`)
	res, err := script.Run(ctx, s.rdb, []string{key}).Result()
	if err != nil {
		return "", fmt.Errorf("pop queue head: %w", err)
	}
	id, _ := res.(string)
	return id, nil
}

// SaveSessionCache 写入会话热缓存。
func (s *Store) SaveSessionCache(ctx context.Context, sess *Session, ttl time.Duration) error {
	raw, err := json.Marshal(sess)
	if err != nil {
		return fmt.Errorf("marshal session cache: %w", err)
	}
	key := fmt.Sprintf(sessionKeyFmt, sess.SDKAppID, sess.SessionID)
	if err := s.rdb.Set(ctx, key, raw, ttl).Err(); err != nil {
		return fmt.Errorf("save session cache: %w", err)
	}
	return nil
}

// DeleteSessionCache 删除会话热缓存。
func (s *Store) DeleteSessionCache(ctx context.Context, sdkAppID, sessionID string) error {
	key := fmt.Sprintf(sessionKeyFmt, sdkAppID, sessionID)
	if err := s.rdb.Del(ctx, key).Err(); err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("delete session cache: %w", err)
	}
	return nil
}

// IncrAgentConcurrent 增减坐席当前接待数并刷新 TTL。
func (s *Store) IncrAgentConcurrent(ctx context.Context, sdkAppID, agentID string, delta int64, ttl time.Duration) (int64, error) {
	key := fmt.Sprintf(agentKeyFmt, sdkAppID, agentID)
	pipe := s.rdb.TxPipeline()
	incr := pipe.HIncrBy(ctx, key, "concurrent", delta)
	pipe.Expire(ctx, key, ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, fmt.Errorf("incr agent concurrent: %w", err)
	}
	n, err := incr.Result()
	if err != nil {
		return 0, fmt.Errorf("incr agent concurrent result: %w", err)
	}
	if n < 0 {
		_ = s.rdb.HSet(ctx, key, "concurrent", 0).Err()
		return 0, nil
	}
	return n, nil
}

// GetAgentConcurrent 读取坐席当前接待数。
func (s *Store) GetAgentConcurrent(ctx context.Context, sdkAppID, agentID string) (int64, error) {
	key := fmt.Sprintf(agentKeyFmt, sdkAppID, agentID)
	val, err := s.rdb.HGet(ctx, key, "concurrent").Result()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get agent concurrent: %w", err)
	}
	var n int64
	_, _ = fmt.Sscan(val, &n)
	if n < 0 {
		return 0, nil
	}
	return n, nil
}

// IncrBotMiss 递增会话 FAQ 连续未命中次数。
func (s *Store) IncrBotMiss(ctx context.Context, sdkAppID, sessionID string, ttl time.Duration) (int64, error) {
	key := fmt.Sprintf(botMissKeyFmt, sdkAppID, sessionID)
	n, err := s.rdb.Incr(ctx, key).Result()
	if err != nil {
		return 0, fmt.Errorf("incr bot miss: %w", err)
	}
	_ = s.rdb.Expire(ctx, key, ttl).Err()
	return n, nil
}

// ResetBotMiss 清零会话 FAQ 未命中计数。
func (s *Store) ResetBotMiss(ctx context.Context, sdkAppID, sessionID string) error {
	key := fmt.Sprintf(botMissKeyFmt, sdkAppID, sessionID)
	if err := s.rdb.Del(ctx, key).Err(); err != nil {
		return fmt.Errorf("reset bot miss: %w", err)
	}
	return nil
}

// UpsertBot 幂等写入机器人配置。
func (s *Store) UpsertBot(ctx context.Context, b *Bot) error {
	faqRaw, err := json.Marshal(b.FAQ)
	if err != nil {
		return fmt.Errorf("marshal faq: %w", err)
	}
	if b.FAQ == nil {
		faqRaw = []byte("[]")
	}
	trRaw, err := json.Marshal(b.TransferRules)
	if err != nil {
		return fmt.Errorf("marshal transfer rules: %w", err)
	}
	enabled := 0
	if b.Enabled {
		enabled = 1
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO im_desk_bots (
  sdk_app_id, bot_id, name, welcome, faq_json, transfer_rules_json,
  prompt_version, llm_quota_daily, enabled, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE
  name=VALUES(name), welcome=VALUES(welcome), faq_json=VALUES(faq_json),
  transfer_rules_json=VALUES(transfer_rules_json), prompt_version=VALUES(prompt_version),
  llm_quota_daily=VALUES(llm_quota_daily), enabled=VALUES(enabled), updated_at=VALUES(updated_at)`,
		b.SDKAppID, b.BotID, b.Name, b.Welcome, string(faqRaw), string(trRaw),
		b.PromptVersion, b.LLMQuotaDaily, enabled, b.CreatedAt, b.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert bot: %w", err)
	}
	return nil
}

// GetBot 按 ID 读取机器人；不存在返回 nil, nil。
func (s *Store) GetBot(ctx context.Context, sdkAppID, botID string) (*Bot, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT sdk_app_id, bot_id, name, welcome, faq_json, transfer_rules_json,
       prompt_version, llm_quota_daily, enabled, created_at, updated_at
FROM im_desk_bots WHERE sdk_app_id=? AND bot_id=? LIMIT 1`, sdkAppID, botID)
	b, err := scanBot(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get bot: %w", err)
	}
	return b, nil
}

// ListBots 列举应用下机器人配置。
func (s *Store) ListBots(ctx context.Context, sdkAppID string, limit int) ([]*Bot, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT sdk_app_id, bot_id, name, welcome, faq_json, transfer_rules_json,
       prompt_version, llm_quota_daily, enabled, created_at, updated_at
FROM im_desk_bots WHERE sdk_app_id=? ORDER BY updated_at DESC LIMIT ?`, sdkAppID, limit)
	if err != nil {
		return nil, fmt.Errorf("list bots: %w", err)
	}
	defer rows.Close()
	out := make([]*Bot, 0)
	for rows.Next() {
		b, err := scanBot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list bots rows: %w", err)
	}
	return out, nil
}

// UpsertKnowledgeDoc 幂等写入知识文档。
func (s *Store) UpsertKnowledgeDoc(ctx context.Context, d *KnowledgeDoc) error {
	kwRaw, err := json.Marshal(d.Keywords)
	if err != nil {
		return fmt.Errorf("marshal keywords: %w", err)
	}
	if d.Keywords == nil {
		kwRaw = []byte("[]")
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO im_desk_knowledge_docs (
  sdk_app_id, doc_id, bot_id, title, keywords_json, content, source, status, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE
  bot_id=VALUES(bot_id), title=VALUES(title), keywords_json=VALUES(keywords_json),
  content=VALUES(content), source=VALUES(source), status=VALUES(status), updated_at=VALUES(updated_at)`,
		d.SDKAppID, d.DocID, d.BotID, d.Title, string(kwRaw), d.Content, d.Source, d.Status, d.CreatedAt, d.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert knowledge: %w", err)
	}
	return nil
}

// ListKnowledgeDocs 按机器人列举知识文档；status 为空则不过滤。
func (s *Store) ListKnowledgeDocs(ctx context.Context, sdkAppID, botID, status string, limit int) ([]*KnowledgeDoc, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var (
		rows *sql.Rows
		err  error
	)
	if status != "" {
		rows, err = s.db.QueryContext(ctx, `
SELECT sdk_app_id, doc_id, bot_id, title, keywords_json, content, source, status, created_at, updated_at
FROM im_desk_knowledge_docs
WHERE sdk_app_id=? AND bot_id=? AND status=?
ORDER BY updated_at DESC LIMIT ?`, sdkAppID, botID, status, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT sdk_app_id, doc_id, bot_id, title, keywords_json, content, source, status, created_at, updated_at
FROM im_desk_knowledge_docs
WHERE sdk_app_id=? AND bot_id=?
ORDER BY updated_at DESC LIMIT ?`, sdkAppID, botID, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list knowledge: %w", err)
	}
	defer rows.Close()
	out := make([]*KnowledgeDoc, 0)
	for rows.Next() {
		d, err := scanKnowledge(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list knowledge rows: %w", err)
	}
	return out, nil
}

type botScanner interface {
	Scan(dest ...any) error
}

func scanBot(row botScanner) (*Bot, error) {
	var (
		b       Bot
		faqRaw  string
		trRaw   string
		enabled int
	)
	if err := row.Scan(
		&b.SDKAppID, &b.BotID, &b.Name, &b.Welcome, &faqRaw, &trRaw,
		&b.PromptVersion, &b.LLMQuotaDaily, &enabled, &b.CreatedAt, &b.UpdatedAt,
	); err != nil {
		return nil, err
	}
	b.Enabled = enabled == 1
	if strings.TrimSpace(faqRaw) != "" {
		if err := json.Unmarshal([]byte(faqRaw), &b.FAQ); err != nil {
			return nil, fmt.Errorf("unmarshal faq: %w", err)
		}
	}
	if strings.TrimSpace(trRaw) != "" {
		if err := json.Unmarshal([]byte(trRaw), &b.TransferRules); err != nil {
			return nil, fmt.Errorf("unmarshal transfer rules: %w", err)
		}
	}
	return &b, nil
}

func scanKnowledge(row botScanner) (*KnowledgeDoc, error) {
	var (
		d     KnowledgeDoc
		kwRaw string
	)
	if err := row.Scan(
		&d.SDKAppID, &d.DocID, &d.BotID, &d.Title, &kwRaw, &d.Content,
		&d.Source, &d.Status, &d.CreatedAt, &d.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if strings.TrimSpace(kwRaw) != "" {
		if err := json.Unmarshal([]byte(kwRaw), &d.Keywords); err != nil {
			return nil, fmt.Errorf("unmarshal keywords: %w", err)
		}
	}
	return &d, nil
}

func marshalExtra(extra map[string]any) (any, error) {
	if extra == nil {
		return nil, nil
	}
	raw, err := json.Marshal(extra)
	if err != nil {
		return nil, fmt.Errorf("marshal extra: %w", err)
	}
	return string(raw), nil
}

func unmarshalExtra(raw sql.NullString) (map[string]any, error) {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return nil, nil
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw.String), &out); err != nil {
		return nil, fmt.Errorf("unmarshal extra: %w", err)
	}
	return out, nil
}

func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC()
}

func nullInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}
