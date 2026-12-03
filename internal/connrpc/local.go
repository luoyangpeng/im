package connrpc

// LocalHub 定义本机连接下行与踢下线能力，由 gateway.Server 实现。
type LocalHub interface {
	// DeliverFrame 将已编码帧投递到本机目标连接；connID 为空投递该用户全部连接。
	DeliverFrame(sdkAppID, userID, connID, excludeConnID string, frame []byte) int
	// KickLocal 踢掉本机目标连接；connID 为空踢该用户全部连接。
	KickLocal(sdkAppID, userID, connID, reason string) int
}
