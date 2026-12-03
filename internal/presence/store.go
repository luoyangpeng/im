package presence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	presenceKeyFmt = "presence:%s:%s" // presence:{sdk_app_id}:{user_id}

	fieldCustomStatus = "custom_status"
	fieldCustomText   = "custom_text"
	fieldUpdatedAt    = "updated_at"
)

// Record 表示用户自定义 Presence 状态。
type Record struct {
	CustomStatus string // busy / invisible / custom；空表示无自定义状态
	CustomText   string // 自定义文案
	UpdatedAt    string // UTC RFC3339Nano
}

// DataStore 定义 Presence 持久化最小接口（便于单测替换）。
type DataStore interface {
	Get(ctx context.Context, sdkAppID, userID string) (*Record, error)
	MGet(ctx context.Context, sdkAppID string, userIDs []string) (map[string]*Record, error)
	Set(ctx context.Context, sdkAppID, userID string, rec *Record, ttl time.Duration) error
	Delete(ctx context.Context, sdkAppID, userID string) error
}

// Store 基于 Redis Hash 管理用户自定义 Presence 状态。
type Store struct {
	rdb *redis.Client
}

// NewStore 创建基于 Redis 的 Presence 存储。
func NewStore(rdb *redis.Client) *Store {
	return &Store{rdb: rdb}
}

// Get 读取单个用户的自定义状态；不存在时返回 nil, nil。
func (s *Store) Get(ctx context.Context, sdkAppID, userID string) (*Record, error) {
	key := fmt.Sprintf(presenceKeyFmt, sdkAppID, userID)
	m, err := s.rdb.HGetAll(ctx, key).Result()
	if err != nil {
		return nil, fmt.Errorf("get presence: %w", err)
	}
	if len(m) == 0 {
		return nil, nil
	}
	return recordFromHash(m), nil
}

// MGet 批量读取多个用户的自定义状态；缺失用户不出现在结果 map 中。
func (s *Store) MGet(ctx context.Context, sdkAppID string, userIDs []string) (map[string]*Record, error) {
	out := make(map[string]*Record, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	pipe := s.rdb.Pipeline()
	cmds := make([]*redis.MapStringStringCmd, len(userIDs))
	for i, uid := range userIDs {
		key := fmt.Sprintf(presenceKeyFmt, sdkAppID, uid)
		cmds[i] = pipe.HGetAll(ctx, key)
	}
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		return nil, fmt.Errorf("mget presence: %w", err)
	}
	for i, uid := range userIDs {
		m, err := cmds[i].Result()
		if err != nil && !errors.Is(err, redis.Nil) {
			return nil, fmt.Errorf("mget presence item: %w", err)
		}
		if len(m) == 0 {
			continue
		}
		out[uid] = recordFromHash(m)
	}
	return out, nil
}

// Set 写入自定义状态并刷新 TTL。
func (s *Store) Set(ctx context.Context, sdkAppID, userID string, rec *Record, ttl time.Duration) error {
	key := fmt.Sprintf(presenceKeyFmt, sdkAppID, userID)
	pipe := s.rdb.Pipeline()
	pipe.HSet(ctx, key, map[string]any{
		fieldCustomStatus: rec.CustomStatus,
		fieldCustomText:   rec.CustomText,
		fieldUpdatedAt:    rec.UpdatedAt,
	})
	if ttl > 0 {
		pipe.Expire(ctx, key, ttl)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("set presence: %w", err)
	}
	return nil
}

// Delete 删除用户自定义状态键。
func (s *Store) Delete(ctx context.Context, sdkAppID, userID string) error {
	key := fmt.Sprintf(presenceKeyFmt, sdkAppID, userID)
	if err := s.rdb.Del(ctx, key).Err(); err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("delete presence: %w", err)
	}
	return nil
}

func recordFromHash(m map[string]string) *Record {
	return &Record{
		CustomStatus: m[fieldCustomStatus],
		CustomText:   m[fieldCustomText],
		UpdatedAt:    m[fieldUpdatedAt],
	}
}
