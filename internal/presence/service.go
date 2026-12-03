// Package presence 提供用户自定义在线状态（忙/隐身/自定义文案）与 online:* 合并查询。
package presence

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

const (
	// StatusBusy 表示忙碌。
	StatusBusy = "busy"
	// StatusInvisible 表示隐身（对他人显示离线）。
	StatusInvisible = "invisible"
	// StatusCustom 表示自定义文案状态。
	StatusCustom = "custom"

	maxQueryBatchSize = 100
	maxCustomTextLen  = 64
)

// OnlineReader 定义读取连接在线态的最小接口（由 gateway.RouteStore 实现）。
type OnlineReader interface {
	IsOnline(ctx context.Context, sdkAppID, userID string) (bool, error)
}

// Service 编排 Presence 设置与批量查询。
type Service struct {
	cfg     *config.Config
	store   DataStore
	online  OnlineReader
	log     *slog.Logger
	metrics *metrics.Counters
}

// New 创建 Presence 业务服务。
func New(cfg *config.Config, store DataStore, online OnlineReader, log *slog.Logger, m *metrics.Counters) *Service {
	return &Service{
		cfg:     cfg,
		store:   store,
		online:  online,
		log:     log,
		metrics: m,
	}
}

// SetPresence 处理 presence.set：设置或清空当前用户的自定义状态。
func (s *Service) SetPresence(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		CustomStatus string `json:"custom_status"`
		CustomText   string `json:"custom_text"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			s.metrics.PresenceFail.Add(1)
			return nil, errcode.PresenceInvalidParam
		}
	}
	status := strings.TrimSpace(req.CustomStatus)
	text := strings.TrimSpace(req.CustomText)

	if status == "" {
		if err := s.store.Delete(ctx, sdkAppID, userID); err != nil {
			s.log.Error("presence.set clear failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
			s.metrics.PresenceFail.Add(1)
			return nil, errcode.Internal
		}
		s.metrics.PresenceOK.Add(1)
		return map[string]any{
			"custom_status": "",
			"custom_text":   "",
			"updated_at":    "",
		}, errcode.OK
	}

	switch status {
	case StatusBusy, StatusInvisible, StatusCustom:
	default:
		s.metrics.PresenceFail.Add(1)
		return nil, errcode.PresenceInvalidParam
	}
	if utf8.RuneCountInString(text) > maxCustomTextLen {
		s.metrics.PresenceFail.Add(1)
		return nil, errcode.PresenceInvalidParam
	}
	if status == StatusInvisible {
		text = ""
	}

	now := time.Now().UTC()
	rec := &Record{
		CustomStatus: status,
		CustomText:   text,
		UpdatedAt:    now.Format(time.RFC3339Nano),
	}
	ttl := s.cfg.Presence.TTL
	if err := s.store.Set(ctx, sdkAppID, userID, rec, ttl); err != nil {
		s.log.Error("presence.set failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.PresenceFail.Add(1)
		return nil, errcode.Internal
	}
	s.metrics.PresenceOK.Add(1)
	return map[string]any{
		"custom_status": rec.CustomStatus,
		"custom_text":   rec.CustomText,
		"updated_at":    rec.UpdatedAt,
	}, errcode.OK
}

// QueryPresence 处理 presence.query：批量合并 online:* 与 presence:*，并对隐身做脱敏。
func (s *Service) QueryPresence(ctx context.Context, sdkAppID, viewerID string, body json.RawMessage) (any, int) {
	var req struct {
		UserIDs []string `json:"user_ids"`
	}
	if len(body) == 0 {
		s.metrics.PresenceFail.Add(1)
		return nil, errcode.PresenceInvalidParam
	}
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.PresenceFail.Add(1)
		return nil, errcode.PresenceInvalidParam
	}
	if len(req.UserIDs) == 0 || len(req.UserIDs) > maxQueryBatchSize {
		s.metrics.PresenceFail.Add(1)
		return nil, errcode.PresenceInvalidParam
	}

	ids := make([]string, 0, len(req.UserIDs))
	seen := make(map[string]struct{}, len(req.UserIDs))
	for _, id := range req.UserIDs {
		id = strings.TrimSpace(id)
		if id == "" || strings.Contains(id, ":") {
			s.metrics.PresenceFail.Add(1)
			return nil, errcode.PresenceInvalidParam
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		s.metrics.PresenceFail.Add(1)
		return nil, errcode.PresenceInvalidParam
	}

	records, err := s.store.MGet(ctx, sdkAppID, ids)
	if err != nil {
		s.log.Error("presence.query store failed", "sdk_app_id", sdkAppID, "viewer", viewerID, "err", err)
		s.metrics.PresenceFail.Add(1)
		return nil, errcode.Internal
	}

	presences := make([]map[string]any, 0, len(ids))
	for _, uid := range ids {
		online, err := s.online.IsOnline(ctx, sdkAppID, uid)
		if err != nil {
			s.log.Error("presence.query online failed", "sdk_app_id", sdkAppID, "user", uid, "err", err)
			s.metrics.PresenceFail.Add(1)
			return nil, errcode.Internal
		}
		rec := records[uid]
		item := map[string]any{
			"user_id":       uid,
			"online":        online,
			"custom_status": "",
			"custom_text":   "",
			"updated_at":    "",
		}
		if rec != nil {
			self := uid == viewerID
			if rec.CustomStatus == StatusInvisible && !self {
				item["online"] = false
			} else {
				item["custom_status"] = rec.CustomStatus
				item["custom_text"] = rec.CustomText
				item["updated_at"] = rec.UpdatedAt
			}
		}
		presences = append(presences, item)
	}

	s.metrics.PresenceOK.Add(1)
	return map[string]any{"presences": presences}, errcode.OK
}
