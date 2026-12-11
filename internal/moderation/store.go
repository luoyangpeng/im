package moderation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
)

// ErrDuplicateWord 表示同一租户下敏感词已存在。
var ErrDuplicateWord = errors.New("moderation: duplicate word")

// Store 封装审核策略、词库与命中记录的 MySQL/Redis 访问。
type Store struct {
	db  *sql.DB
	rdb *redis.Client
}

// NewStore 创建审核存储。
func NewStore(db *sql.DB, rdb *redis.Client) *Store {
	return &Store{db: db, rdb: rdb}
}

// GetStrategy 按租户读取策略；不存在返回 nil。
func (s *Store) GetStrategy(ctx context.Context, sdkAppID string) (*Strategy, error) {
	var (
		syncRaw, asyncRaw, actionsRaw []byte
		failMode                      string
		enabled                       int
		updatedAt                     time.Time
	)
	err := s.db.QueryRowContext(ctx, `
SELECT sync_json, async_json, actions_json, fail_mode, enabled, updated_at
FROM im_moderation_strategies
WHERE sdk_app_id = ?
LIMIT 1`, sdkAppID).Scan(&syncRaw, &asyncRaw, &actionsRaw, &failMode, &enabled, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get strategy: %w", err)
	}
	st := &Strategy{
		SDKAppID:  sdkAppID,
		FailMode:  failMode,
		Enabled:   enabled == 1,
		UpdatedAt: updatedAt.UTC(),
	}
	if err := json.Unmarshal(syncRaw, &st.Sync); err != nil {
		return nil, fmt.Errorf("decode sync_json: %w", err)
	}
	if err := json.Unmarshal(asyncRaw, &st.Async); err != nil {
		return nil, fmt.Errorf("decode async_json: %w", err)
	}
	if err := json.Unmarshal(actionsRaw, &st.Actions); err != nil {
		return nil, fmt.Errorf("decode actions_json: %w", err)
	}
	return st, nil
}

// UpsertStrategy 写入或更新租户策略。
func (s *Store) UpsertStrategy(ctx context.Context, st *Strategy) error {
	syncRaw, err := json.Marshal(st.Sync)
	if err != nil {
		return fmt.Errorf("marshal sync: %w", err)
	}
	asyncRaw, err := json.Marshal(st.Async)
	if err != nil {
		return fmt.Errorf("marshal async: %w", err)
	}
	actionsRaw, err := json.Marshal(st.Actions)
	if err != nil {
		return fmt.Errorf("marshal actions: %w", err)
	}
	enabled := 0
	if st.Enabled {
		enabled = 1
	}
	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
INSERT INTO im_moderation_strategies
  (sdk_app_id, sync_json, async_json, actions_json, fail_mode, enabled, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE
  sync_json = VALUES(sync_json),
  async_json = VALUES(async_json),
  actions_json = VALUES(actions_json),
  fail_mode = VALUES(fail_mode),
  enabled = VALUES(enabled),
  updated_at = VALUES(updated_at)`,
		st.SDKAppID, syncRaw, asyncRaw, actionsRaw, st.FailMode, enabled, now)
	if err != nil {
		return fmt.Errorf("upsert strategy: %w", err)
	}
	st.UpdatedAt = now
	return nil
}

// ListEnabledWords 列出租户启用的敏感词。
func (s *Store) ListEnabledWords(ctx context.Context, sdkAppID string) ([]Word, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, sdk_app_id, word, match_mode, label, action, version, enabled, created_at, updated_at
FROM im_moderation_words
WHERE sdk_app_id = ? AND enabled = 1
ORDER BY id ASC
LIMIT 10000`, sdkAppID)
	if err != nil {
		return nil, fmt.Errorf("list words: %w", err)
	}
	defer rows.Close()
	out := make([]Word, 0)
	for rows.Next() {
		var (
			w       Word
			enabled int
		)
		if err := rows.Scan(
			&w.ID, &w.SDKAppID, &w.Word, &w.MatchMode, &w.Label, &w.Action,
			&w.Version, &enabled, &w.CreatedAt, &w.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan word: %w", err)
		}
		w.Enabled = enabled == 1
		w.CreatedAt = w.CreatedAt.UTC()
		w.UpdatedAt = w.UpdatedAt.UTC()
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list words rows: %w", err)
	}
	return out, nil
}

// ListWords 按 word 升序游标分页列出租户词库（含禁用词，供管理后台回显）。
func (s *Store) ListWords(ctx context.Context, sdkAppID, afterWord string, limit int) ([]Word, bool, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, sdk_app_id, word, match_mode, label, action, version, enabled, created_at, updated_at
FROM im_moderation_words
WHERE sdk_app_id = ? AND word > ?
ORDER BY word ASC
LIMIT ?`, sdkAppID, afterWord, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("list words page: %w", err)
	}
	defer rows.Close()

	out := make([]Word, 0, limit)
	for rows.Next() {
		var (
			w       Word
			enabled int
		)
		if err := rows.Scan(
			&w.ID, &w.SDKAppID, &w.Word, &w.MatchMode, &w.Label, &w.Action,
			&w.Version, &enabled, &w.CreatedAt, &w.UpdatedAt,
		); err != nil {
			return nil, false, fmt.Errorf("scan word: %w", err)
		}
		w.Enabled = enabled == 1
		w.CreatedAt = w.CreatedAt.UTC()
		w.UpdatedAt = w.UpdatedAt.UTC()
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("list words page rows: %w", err)
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

// UpsertWord 新增或更新敏感词；version 自动递增。
func (s *Store) UpsertWord(ctx context.Context, w *Word) error {
	now := time.Now().UTC()
	enabled := 0
	if w.Enabled {
		enabled = 1
	}
	res, err := s.db.ExecContext(ctx, `
INSERT INTO im_moderation_words
  (sdk_app_id, word, match_mode, label, action, version, enabled, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?)
ON DUPLICATE KEY UPDATE
  match_mode = VALUES(match_mode),
  label = VALUES(label),
  action = VALUES(action),
  enabled = VALUES(enabled),
  version = version + 1,
  updated_at = VALUES(updated_at)`,
		w.SDKAppID, w.Word, w.MatchMode, w.Label, w.Action, enabled, now, now)
	if err != nil {
		var me *mysql.MySQLError
		if errors.As(err, &me) && me.Number == 1062 {
			return ErrDuplicateWord
		}
		return fmt.Errorf("upsert word: %w", err)
	}
	_ = res
	if err := s.bumpWordsVersion(ctx, w.SDKAppID); err != nil {
		return err
	}
	w.UpdatedAt = now
	if w.CreatedAt.IsZero() {
		w.CreatedAt = now
	}
	return nil
}

// DeleteWord 删除敏感词；不存在返回 false。
func (s *Store) DeleteWord(ctx context.Context, sdkAppID, word string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
DELETE FROM im_moderation_words WHERE sdk_app_id = ? AND word = ?`, sdkAppID, word)
	if err != nil {
		return false, fmt.Errorf("delete word: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("delete word rows: %w", err)
	}
	if n == 0 {
		return false, nil
	}
	if err := s.bumpWordsVersion(ctx, sdkAppID); err != nil {
		return true, err
	}
	return true, nil
}

// InsertHit 写入命中记录。
func (s *Store) InsertHit(ctx context.Context, h *Hit) error {
	labelsRaw, err := json.Marshal(h.Labels)
	if err != nil {
		return fmt.Errorf("marshal labels: %w", err)
	}
	if labelsRaw == nil {
		labelsRaw = []byte("[]")
	}
	now := time.Now().UTC()
	res, err := s.db.ExecContext(ctx, `
INSERT INTO im_moderation_hits
  (sdk_app_id, msg_id, chat_type, from_id, target_id, scene, labels_json, action, operator, detail, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		h.SDKAppID, h.MsgID, h.ChatType, h.FromID, h.TargetID, h.Scene,
		labelsRaw, h.Action, h.Operator, h.Detail, now)
	if err != nil {
		return fmt.Errorf("insert hit: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("insert hit id: %w", err)
	}
	h.ID = id
	h.CreatedAt = now
	return nil
}

// HasHitForMsgAction 判断同一消息是否已执行过指定处置（异步幂等）。
func (s *Store) HasHitForMsgAction(ctx context.Context, sdkAppID, msgID, action string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
SELECT 1 FROM im_moderation_hits
WHERE sdk_app_id = ? AND msg_id = ? AND action = ?
LIMIT 1`, sdkAppID, msgID, action).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("has hit: %w", err)
	}
	return true, nil
}

// ListHits 按租户分页查询命中记录（时间倒序）。
func (s *Store) ListHits(ctx context.Context, sdkAppID, fromID string, limit int) ([]Hit, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var (
		rows *sql.Rows
		err  error
	)
	if strings.TrimSpace(fromID) != "" {
		rows, err = s.db.QueryContext(ctx, `
SELECT id, sdk_app_id, msg_id, chat_type, from_id, target_id, scene, labels_json, action, operator, detail, created_at
FROM im_moderation_hits
WHERE sdk_app_id = ? AND from_id = ?
ORDER BY created_at DESC, id DESC
LIMIT ?`, sdkAppID, fromID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT id, sdk_app_id, msg_id, chat_type, from_id, target_id, scene, labels_json, action, operator, detail, created_at
FROM im_moderation_hits
WHERE sdk_app_id = ?
ORDER BY created_at DESC, id DESC
LIMIT ?`, sdkAppID, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list hits: %w", err)
	}
	defer rows.Close()
	out := make([]Hit, 0)
	for rows.Next() {
		var (
			h         Hit
			labelsRaw []byte
		)
		if err := rows.Scan(
			&h.ID, &h.SDKAppID, &h.MsgID, &h.ChatType, &h.FromID, &h.TargetID,
			&h.Scene, &labelsRaw, &h.Action, &h.Operator, &h.Detail, &h.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan hit: %w", err)
		}
		if len(labelsRaw) > 0 {
			_ = json.Unmarshal(labelsRaw, &h.Labels)
		}
		if h.Labels == nil {
			h.Labels = []string{}
		}
		h.CreatedAt = h.CreatedAt.UTC()
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list hits rows: %w", err)
	}
	return out, nil
}

func (s *Store) bumpWordsVersion(ctx context.Context, sdkAppID string) error {
	if s.rdb == nil {
		return nil
	}
	key := fmt.Sprintf(redisWordsVerKeyFmt, sdkAppID)
	if err := s.rdb.Incr(ctx, key).Err(); err != nil {
		return fmt.Errorf("bump words version: %w", err)
	}
	_ = s.rdb.Expire(ctx, key, 90*24*time.Hour).Err()
	return nil
}

// WordsVersion 返回词库版本；不存在返回 0。
func (s *Store) WordsVersion(ctx context.Context, sdkAppID string) (int64, error) {
	if s.rdb == nil {
		return 0, nil
	}
	key := fmt.Sprintf(redisWordsVerKeyFmt, sdkAppID)
	n, err := s.rdb.Get(ctx, key).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get words version: %w", err)
	}
	return n, nil
}
