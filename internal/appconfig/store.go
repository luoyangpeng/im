package appconfig

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Config 表示 im_app_configs 行。
type Config struct {
	SDKAppID         string         `json:"sdk_app_id"`
	MultiLoginPolicy string         `json:"multi_login_policy"`
	RetentionDays    int            `json:"retention_days"`
	FeatureFlags     map[string]any `json:"feature_flags"`
	UpdatedAt        time.Time      `json:"updated_at"`
	CreatedAt        time.Time      `json:"created_at"`
}

// Store 封装应用配置持久化。
type Store struct {
	db *sql.DB
}

// NewStore 创建应用配置存储。
func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// Get 按 sdk_app_id 查询配置；未命中返回 (nil, nil)。
func (s *Store) Get(ctx context.Context, sdkAppID string) (*Config, error) {
	var (
		c         Config
		flagsRaw  []byte
		updatedAt time.Time
		createdAt time.Time
	)
	err := s.db.QueryRowContext(ctx, `
SELECT sdk_app_id, multi_login_policy, retention_days, feature_flags_json, updated_at, created_at
FROM im_app_configs
WHERE sdk_app_id = ?
LIMIT 1`, sdkAppID,
	).Scan(&c.SDKAppID, &c.MultiLoginPolicy, &c.RetentionDays, &flagsRaw, &updatedAt, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get app config: %w", err)
	}
	if len(flagsRaw) > 0 {
		if err := json.Unmarshal(flagsRaw, &c.FeatureFlags); err != nil {
			return nil, fmt.Errorf("unmarshal feature_flags: %w", err)
		}
	}
	if c.FeatureFlags == nil {
		c.FeatureFlags = map[string]any{}
	}
	c.UpdatedAt = updatedAt.UTC()
	c.CreatedAt = createdAt.UTC()
	return &c, nil
}

// Upsert 写入或更新应用配置。
func (s *Store) Upsert(ctx context.Context, c *Config) error {
	flagsRaw, err := json.Marshal(c.FeatureFlags)
	if err != nil {
		return fmt.Errorf("marshal feature_flags: %w", err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	c.UpdatedAt = now
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO im_app_configs (
	sdk_app_id, multi_login_policy, retention_days, feature_flags_json, updated_at, created_at
) VALUES (?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE
	multi_login_policy = VALUES(multi_login_policy),
	retention_days = VALUES(retention_days),
	feature_flags_json = VALUES(feature_flags_json),
	updated_at = VALUES(updated_at)`,
		c.SDKAppID, c.MultiLoginPolicy, c.RetentionDays, flagsRaw, c.UpdatedAt, c.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert app config: %w", err)
	}
	return nil
}
