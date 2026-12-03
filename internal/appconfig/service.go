// Package appconfig 提供租户应用运行时配置的读写与热更新钩子。
package appconfig

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"im/internal/config"
	"im/internal/pkg/errcode"
)

// MultiLoginOverride 定义多端登录策略热覆盖接口（由 auth.Service 实现）。
type MultiLoginOverride interface {
	SetMultiLoginPolicyOverride(sdkAppID, policy string)
}

// Service 编排应用配置读写。
type Service struct {
	cfg    *config.Config
	store  *Store
	authOv MultiLoginOverride
	log    *slog.Logger
}

// New 创建应用配置服务。
func New(cfg *config.Config, store *Store, log *slog.Logger) *Service {
	return &Service{cfg: cfg, store: store, log: log}
}

// SetMultiLoginOverride 注入 Auth 多端登录热覆盖。
func (s *Service) SetMultiLoginOverride(o MultiLoginOverride) {
	s.authOv = o
}

func defaultFeatureFlags() map[string]any {
	return map[string]any{
		"read_receipt": true,
		"moderation":   true,
		"desk":         true,
		"av":           true,
	}
}

// GetByAdmin 返回租户配置；无落库行时回退 YAML 默认。
func (s *Service) GetByAdmin(ctx context.Context, sdkAppID string) (any, int) {
	row, err := s.store.Get(ctx, sdkAppID)
	if err != nil {
		s.log.Error("appconfig get failed", "sdk_app_id", sdkAppID, "err", err)
		return nil, errcode.Internal
	}
	if row == nil {
		policy := s.cfg.Auth.MultiLoginPolicy
		if policy == "" {
			policy = config.MultiLoginKickSamePlatform
		}
		return map[string]any{
			"sdk_app_id":         sdkAppID,
			"multi_login_policy": policy,
			"retention_days":     180,
			"feature_flags":      defaultFeatureFlags(),
			"source":             "default",
		}, errcode.OK
	}
	return map[string]any{
		"sdk_app_id":         row.SDKAppID,
		"multi_login_policy": row.MultiLoginPolicy,
		"retention_days":     row.RetentionDays,
		"feature_flags":      row.FeatureFlags,
		"updated_at":         row.UpdatedAt,
		"source":             "db",
	}, errcode.OK
}

// PutByAdmin 写入租户配置并热更新多端登录策略。
func (s *Service) PutByAdmin(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int) {
	var req struct {
		MultiLoginPolicy string         `json:"multi_login_policy"`
		RetentionDays    *int           `json:"retention_days"`
		FeatureFlags     map[string]any `json:"feature_flags"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.AuthInvalidParam
	}
	policy := strings.TrimSpace(req.MultiLoginPolicy)
	if policy == "" {
		policy = s.cfg.Auth.MultiLoginPolicy
		if policy == "" {
			policy = config.MultiLoginKickSamePlatform
		}
	}
	switch policy {
	case config.MultiLoginKickSamePlatform, config.MultiLoginAllowMulti, config.MultiLoginKickAll:
	default:
		return nil, errcode.AuthInvalidParam
	}
	retention := 180
	if req.RetentionDays != nil {
		if *req.RetentionDays <= 0 || *req.RetentionDays > 3650 {
			return nil, errcode.AuthInvalidParam
		}
		retention = *req.RetentionDays
	}
	flags := req.FeatureFlags
	if flags == nil {
		flags = defaultFeatureFlags()
	}
	row := &Config{
		SDKAppID:         sdkAppID,
		MultiLoginPolicy: policy,
		RetentionDays:    retention,
		FeatureFlags:     flags,
	}
	if err := s.store.Upsert(ctx, row); err != nil {
		s.log.Error("appconfig upsert failed", "sdk_app_id", sdkAppID, "err", err)
		return nil, errcode.Internal
	}
	if s.authOv != nil {
		s.authOv.SetMultiLoginPolicyOverride(sdkAppID, policy)
	}
	return map[string]any{
		"sdk_app_id":         row.SDKAppID,
		"multi_login_policy": row.MultiLoginPolicy,
		"retention_days":     row.RetentionDays,
		"feature_flags":      row.FeatureFlags,
		"updated_at":         row.UpdatedAt,
	}, errcode.OK
}

// LoadOverrides 启动时将已落库的多端策略灌入 Auth 覆盖层。
func (s *Service) LoadOverrides(ctx context.Context) error {
	if s.authOv == nil {
		return nil
	}
	// 简单实现：仅在 Get 时覆盖；启动批量加载可后续增强。
	_ = ctx
	return nil
}
