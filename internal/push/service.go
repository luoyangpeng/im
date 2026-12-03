// Package push 管理离线推送设备 Token 的注册、解绑与 Admin 查询。
package push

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
	maxDeviceIDLen = 64
	maxTokenLen    = 512
	maxListLimit   = 100
)

var (
	allowedPlatforms = map[string]struct{}{
		"ios": {}, "android": {}, "web": {}, "windows": {}, "macos": {}, "harmony": {},
	}
	allowedVendors = map[string]struct{}{
		"apns": {}, "fcm": {}, "huawei": {}, "xiaomi": {}, "oppo": {}, "vivo": {},
		"honor": {}, "getui": {}, "jpush": {}, "mock": {},
	}
)

// Service 编排推送设备 Token、运营推送与用户标签。
type Service struct {
	cfg           *config.Config
	store         DataStore
	campaignStore CampaignStore
	broker        Broker
	pusher        OnlinePusher
	log           *slog.Logger
	metrics       *metrics.Counters
}

// New 创建推送业务服务。
func New(cfg *config.Config, store DataStore, log *slog.Logger, m *metrics.Counters) *Service {
	svc := &Service{cfg: cfg, store: store, log: log, metrics: m}
	if cs, ok := store.(CampaignStore); ok {
		svc.campaignStore = cs
	}
	return svc
}

// RegisterToken 处理 push.token.register。
func (s *Service) RegisterToken(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		DeviceID string `json:"device_id"`
		Platform string `json:"platform"`
		Vendor   string `json:"vendor"`
		Token    string `json:"token"`
	}
	if len(body) == 0 || json.Unmarshal(body, &req) != nil {
		s.metrics.PushTokenFail.Add(1)
		return nil, errcode.PushInvalidParam
	}
	deviceID := strings.TrimSpace(req.DeviceID)
	platform := strings.ToLower(strings.TrimSpace(req.Platform))
	vendor := strings.ToLower(strings.TrimSpace(req.Vendor))
	token := strings.TrimSpace(req.Token)

	if !validID(deviceID) || utf8.RuneCountInString(deviceID) > maxDeviceIDLen {
		s.metrics.PushTokenFail.Add(1)
		return nil, errcode.PushInvalidParam
	}
	if _, ok := allowedPlatforms[platform]; !ok {
		s.metrics.PushTokenFail.Add(1)
		return nil, errcode.PushInvalidParam
	}
	if _, ok := allowedVendors[vendor]; !ok {
		s.metrics.PushTokenFail.Add(1)
		return nil, errcode.PushInvalidParam
	}
	if token == "" || strings.Contains(token, ":") || utf8.RuneCountInString(token) > maxTokenLen {
		s.metrics.PushTokenFail.Add(1)
		return nil, errcode.PushInvalidParam
	}

	now := time.Now().UTC()
	d := &Device{
		SDKAppID:  sdkAppID,
		UserID:    userID,
		DeviceID:  deviceID,
		Platform:  platform,
		Vendor:    vendor,
		Token:     token,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.UpsertDevice(ctx, d); err != nil {
		s.log.Error("push.token.register failed", "sdk_app_id", sdkAppID, "user", userID, "device_id", deviceID, "err", err)
		s.metrics.PushTokenFail.Add(1)
		return nil, errcode.Internal
	}
	s.metrics.PushTokenOK.Add(1)
	return map[string]any{
		"device_id":  d.DeviceID,
		"platform":   d.Platform,
		"vendor":     d.Vendor,
		"updated_at": d.UpdatedAt.Format(time.RFC3339Nano),
	}, errcode.OK
}

// UnregisterToken 处理 push.token.unregister（幂等）。
func (s *Service) UnregisterToken(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		DeviceID string `json:"device_id"`
	}
	if len(body) == 0 || json.Unmarshal(body, &req) != nil {
		s.metrics.PushTokenFail.Add(1)
		return nil, errcode.PushInvalidParam
	}
	deviceID := strings.TrimSpace(req.DeviceID)
	if !validID(deviceID) {
		s.metrics.PushTokenFail.Add(1)
		return nil, errcode.PushInvalidParam
	}
	removed, err := s.store.DeleteDevice(ctx, sdkAppID, userID, deviceID)
	if err != nil {
		s.log.Error("push.token.unregister failed", "sdk_app_id", sdkAppID, "user", userID, "device_id", deviceID, "err", err)
		s.metrics.PushTokenFail.Add(1)
		return nil, errcode.Internal
	}
	s.metrics.PushTokenOK.Add(1)
	return map[string]any{
		"device_id": deviceID,
		"removed":   removed,
	}, errcode.OK
}

// ListDevicesByAdmin 供 Admin GET /push/devices 查询；返回脱敏后的设备列表。
func (s *Service) ListDevicesByAdmin(ctx context.Context, sdkAppID, userID string) (any, int) {
	userID = strings.TrimSpace(userID)
	if !validID(userID) {
		return nil, errcode.PushInvalidParam
	}
	devices, err := s.store.ListDevices(ctx, sdkAppID, userID, maxListLimit)
	if err != nil {
		s.log.Error("admin list push devices failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		return nil, errcode.Internal
	}
	out := make([]map[string]any, 0, len(devices))
	for _, d := range devices {
		out = append(out, map[string]any{
			"user_id":    d.UserID,
			"device_id":  d.DeviceID,
			"platform":   d.Platform,
			"vendor":     d.Vendor,
			"token_tail": tokenTail(d.Token),
			"updated_at": d.UpdatedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	return map[string]any{"devices": out}, errcode.OK
}

// OfflineDevice 表示离线推送 stub 使用的设备摘要。
type OfflineDevice struct {
	DeviceID  string
	Platform  string
	Vendor    string
	TokenTail string
}

// ListOfflineDevices 实现 worker.OfflineDeviceSource：列举用户已绑定推送设备。
func (s *Service) ListOfflineDevices(ctx context.Context, sdkAppID, userID string) ([]OfflineDevice, error) {
	devices, err := s.store.ListDevices(ctx, sdkAppID, userID, maxListLimit)
	if err != nil {
		return nil, err
	}
	out := make([]OfflineDevice, 0, len(devices))
	for _, d := range devices {
		out = append(out, OfflineDevice{
			DeviceID:  d.DeviceID,
			Platform:  d.Platform,
			Vendor:    d.Vendor,
			TokenTail: tokenTail(d.Token),
		})
	}
	return out, nil
}

// DeleteDeviceByAdmin 供 Admin DELETE /push/devices/{device_id} 解绑。
func (s *Service) DeleteDeviceByAdmin(ctx context.Context, sdkAppID, userID, deviceID string) (any, int) {
	userID = strings.TrimSpace(userID)
	deviceID = strings.TrimSpace(deviceID)
	if !validID(userID) || !validID(deviceID) {
		return nil, errcode.PushInvalidParam
	}
	removed, err := s.store.DeleteDevice(ctx, sdkAppID, userID, deviceID)
	if err != nil {
		s.log.Error("admin delete push device failed", "sdk_app_id", sdkAppID, "user", userID, "device_id", deviceID, "err", err)
		return nil, errcode.Internal
	}
	if !removed {
		return nil, errcode.PushDeviceNotFound
	}
	return map[string]any{
		"user_id":   userID,
		"device_id": deviceID,
		"removed":   true,
	}, errcode.OK
}

func validID(id string) bool {
	return id != "" && !strings.Contains(id, ":") && !strings.Contains(id, "/")
}

func tokenTail(token string) string {
	r := []rune(token)
	if len(r) <= 4 {
		return string(r)
	}
	return string(r[len(r)-4:])
}
