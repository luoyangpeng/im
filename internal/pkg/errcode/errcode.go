// Package errcode 定义 IM 协议层统一业务错误码与默认提示文案。
// 错误码分段严格对齐 docs/architecture/04-protocol-api.md。
package errcode

const (
	// OK 表示请求处理成功。
	OK = 0

	// 鉴权 / 登录 1000–1099
	AuthInvalidSig     = 1001 // UserSig 签名无效或格式错误
	AuthExpired        = 1002 // UserSig 已过期
	AuthUnauthorized   = 1003 // 连接未完成登录即发起业务请求
	AuthAlreadyLogin   = 1004 // 当前连接已完成登录，禁止重复登录或切换账号
	AuthInvalidParam   = 1005 // 鉴权参数缺失或非法
	AuthKicked         = 1006 // 连接已被同账号其他端踢下线
	AuthUnknownCommand = 1007 // 未识别的协议命令

	// 限流 / 过载 1100–1199
	RateLimited = 1100 // 请求触发限流

	// 单聊 2000–2099
	C2CInvalidParam  = 2001 // 单聊请求参数缺失、格式错误或超限
	C2CSendFailed    = 2002 // 单聊消息持久化失败
	C2CNotSupported  = 2003 // 当前切片不支持的消息类型
	C2CMsgNotFound   = 2004 // 目标消息不存在或不属于当前会话参与方
	C2CRevokeExpired = 2005 // 撤回超过允许时限
	C2CRevokeDenied  = 2006 // 非消息发送方，无权撤回

	// 内部错误 9000–9099
	Internal = 9000 // 服务端内部错误
)

// Message 返回业务错误码对应的默认英文描述文案。
func Message(code int) string {
	switch code {
	case OK:
		return "ok"
	case AuthInvalidSig:
		return "invalid usersig"
	case AuthExpired:
		return "usersig expired"
	case AuthUnauthorized:
		return "unauthorized"
	case AuthAlreadyLogin:
		return "already logged in"
	case AuthInvalidParam:
		return "invalid auth param"
	case AuthKicked:
		return "kicked"
	case AuthUnknownCommand:
		return "unknown command"
	case RateLimited:
		return "rate limited"
	case C2CInvalidParam:
		return "invalid c2c param"
	case C2CSendFailed:
		return "c2c send failed"
	case C2CNotSupported:
		return "message type not supported"
	case C2CMsgNotFound:
		return "c2c message not found"
	case C2CRevokeExpired:
		return "c2c revoke window expired"
	case C2CRevokeDenied:
		return "c2c revoke denied"
	case Internal:
		return "internal error"
	default:
		return "error"
	}
}
