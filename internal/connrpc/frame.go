package connrpc

import "im/internal/gateway"

// GatewayFrames 使用 gateway 包编解码下行推送帧。
type GatewayFrames struct{}

// BuildPushFrame 实现 FrameBuilder。
func (GatewayFrames) BuildPushFrame(cmd, sdkAppID, userID, pushID string, body any) ([]byte, error) {
	frame, err := gateway.Push(cmd, sdkAppID, userID, pushID, body)
	if err != nil {
		return nil, err
	}
	return gateway.EncodeFrame(frame)
}

// NoopLocal 无本机 Hub 时的占位实现（独立 cmd/worker 使用）。
type NoopLocal struct{}

// DeliverFrame 始终返回 0。
func (NoopLocal) DeliverFrame(_, _, _, _ string, _ []byte) int { return 0 }

// KickLocal 始终返回 0。
func (NoopLocal) KickLocal(_, _, _, _ string) int { return 0 }
