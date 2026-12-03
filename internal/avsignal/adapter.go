package avsignal

import (
	"context"
	"fmt"
	"time"
)

// MediaAdapter 定义外部 RTC 媒体面抽象；实现方可替换为 LiveKit / TRTC / Agora 等。
type MediaAdapter interface {
	CreateRoom(ctx context.Context, sdkAppID string, roomMeta map[string]string) (mediaRoomID string, err error)
	MintToken(ctx context.Context, mediaRoomID, userID, role string, ttl time.Duration) (token string, err error)
	RevokeToken(ctx context.Context, mediaRoomID, userID string) error
	CloseRoom(ctx context.Context, mediaRoomID string) error
}

// MockAdapter 为本地联调用的媒体面 Mock：不依赖外部 RTC，签发可辨识的 mock Token。
type MockAdapter struct{}

// CreateRoom 生成 mock 媒体房间 ID。
func (MockAdapter) CreateRoom(_ context.Context, sdkAppID string, roomMeta map[string]string) (string, error) {
	callID := roomMeta["call_id"]
	if callID == "" {
		callID = fmt.Sprintf("%d", time.Now().UTC().UnixNano())
	}
	return fmt.Sprintf("rtc_%s_%s", sdkAppID, callID), nil
}

// MintToken 签发绑定 room+user+role 的 mock Token。
func (MockAdapter) MintToken(_ context.Context, mediaRoomID, userID, role string, ttl time.Duration) (string, error) {
	if mediaRoomID == "" || userID == "" {
		return "", fmt.Errorf("mint token: empty room or user")
	}
	if role == "" {
		role = "publisher"
	}
	expire := time.Now().UTC().Add(ttl).Unix()
	return fmt.Sprintf("mock_%s_%s_%s_%d", mediaRoomID, userID, role, expire), nil
}

// RevokeToken Mock 下为无操作。
func (MockAdapter) RevokeToken(_ context.Context, _, _ string) error {
	return nil
}

// CloseRoom Mock 下为无操作。
func (MockAdapter) CloseRoom(_ context.Context, _ string) error {
	return nil
}
