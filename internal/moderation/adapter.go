package moderation

import (
	"context"
	"strings"
)

// Adapter 定义可插拔的内容审核引擎（本地规则或第三方云审核）。
type Adapter interface {
	CheckText(ctx context.Context, text string) (*Decision, error)
	CheckImage(ctx context.Context, url string) (*Decision, error)
	CheckAudio(ctx context.Context, url string) (*Decision, error)
	CheckVideo(ctx context.Context, url string) (*Decision, error)
}

// LocalAdapter 为本地/联调用 Mock 适配器。
// 约定：URL 或 object_key 含 `__audit_block__` 时判定违规，便于 e2e 与单测。
type LocalAdapter struct{}

// CheckText 实现 Adapter；文本异步模型默认放行（同步路径已走词库）。
func (LocalAdapter) CheckText(_ context.Context, _ string) (*Decision, error) {
	return &Decision{Action: actionPass}, nil
}

// CheckImage 实现 Adapter。
func (a LocalAdapter) CheckImage(ctx context.Context, url string) (*Decision, error) {
	return a.checkURL(url, sceneImage)
}

// CheckAudio 实现 Adapter。
func (a LocalAdapter) CheckAudio(ctx context.Context, url string) (*Decision, error) {
	return a.checkURL(url, sceneAudio)
}

// CheckVideo 实现 Adapter。
func (a LocalAdapter) CheckVideo(ctx context.Context, url string) (*Decision, error) {
	return a.checkURL(url, sceneVideo)
}

func (LocalAdapter) checkURL(url, scene string) (*Decision, error) {
	if strings.Contains(strings.ToLower(url), "__audit_block__") {
		return &Decision{
			Action: actionBlock,
			Labels: []string{"mock_block"},
			Detail: scene + ":url_marker",
		}, nil
	}
	return &Decision{Action: actionPass}, nil
}
