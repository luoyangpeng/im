// Package errcode 定义 IM 协议层统一业务错误码与默认提示文案。
// 错误码分段严格对齐 docs/architecture/04-protocol-api.md。
package errcode

const (
	// OK 表示请求处理成功。
	OK = 0

	// 鉴权 / 登录 1000–1099
	AuthInvalidSig         = 1001 // UserSig 签名无效或格式错误
	AuthExpired            = 1002 // UserSig 已过期
	AuthUnauthorized       = 1003 // 连接未完成登录即发起业务请求
	AuthAlreadyLogin       = 1004 // 当前连接已完成登录，禁止重复登录或切换账号
	AuthInvalidParam       = 1005 // 鉴权参数缺失或非法
	AuthKicked             = 1006 // 连接已被同账号其他端踢下线
	AuthUnknownCommand     = 1007 // 未识别的协议命令
	AuthAccountInvalidated = 1008 // 账号登录态已失效或被封禁

	// 限流 / 过载 1100–1199
	RateLimited = 1100 // 请求触发限流

	// 单聊 2000–2099
	C2CInvalidParam     = 2001 // 单聊请求参数缺失、格式错误或超限
	C2CSendFailed       = 2002 // 单聊消息持久化失败
	C2CNotSupported     = 2003 // 当前切片不支持的消息类型
	C2CMsgNotFound      = 2004 // 目标消息不存在或不属于当前会话参与方
	C2CRevokeExpired    = 2005 // 撤回超过允许时限
	C2CRevokeDenied     = 2006 // 非消息发送方，无权撤回
	C2CBlocked          = 2007 // 双方存在黑名单关系，禁止发送单聊消息
	C2CCallbackRejected = 2008 // 发前回调拒绝发送
	C2CUserNotFound     = 2009 // 接收方账号未导入或不存在，或状态非 active

	// 群聊 2100–2199
	GroupInvalidParam        = 2101 // 群请求参数缺失、格式错误或超限
	GroupNotFound            = 2102 // 群不存在或已解散
	GroupNotMember           = 2103 // 非群成员，无权操作
	GroupPermissionDenied    = 2104 // 权限不足（非群主执行踢人/禁言/解散等）
	GroupAlreadyMember       = 2105 // 目标用户已是群成员
	GroupMemberFull          = 2106 // 群成员已达上限
	GroupMuted               = 2107 // 发送方当前被禁言
	GroupMsgNotFound         = 2108 // 群消息不存在
	GroupRevokeExpired       = 2109 // 撤回超过允许时限
	GroupRevokeDenied        = 2110 // 非消息发送方，无权撤回
	GroupSendFailed          = 2111 // 群消息持久化失败
	GroupOwnerCannotQuit     = 2112 // 群主不可直接退群（需先解散或转让）
	GroupJoinRequestNotFound = 2113 // 入群申请不存在或已处理
	GroupJoinRequestDenied   = 2114 // 无权审批入群申请
	GroupTypeNotSupported    = 2115 // 当前群类型不支持该操作
	GroupRoamNotAllowed      = 2116 // 直播群禁止漫游历史

	// 关系链 2200–2299
	RelationInvalidParam   = 2201 // 资料或关系链请求参数非法
	FriendRequestNotFound  = 2202 // 好友申请不存在或已处理
	FriendRequestDenied    = 2203 // 无权处理该好友申请
	RelationSelfNotAllowed = 2204 // 不能对自己执行好友或黑名单操作

	// 会话未读 2300–2399
	ConvInvalidParam = 2301 // 会话请求参数缺失、格式错误或超限
	ConvNotFound     = 2302 // 会话不存在或已软删且尚未复活

	// Presence / 在线状态 2400–2499
	PresenceInvalidParam = 2401 // Presence 请求参数缺失、格式错误或超限

	// 推送 / 媒体上传 3000–3099（媒体 3001–3003；推送设备 3011+）
	MediaInvalidParam        = 3001 // 媒体上传参数非法、MIME 不支持或超大小上限
	MediaUploadNotFound      = 3002 // 媒体上传票据不存在、已过期或无权确认
	MediaStorageFailed       = 3003 // 媒体存储签名或校验失败
	PushInvalidParam         = 3011 // 推送设备 Token 参数非法
	PushDeviceNotFound       = 3012 // 推送设备不存在
	PushCampaignInvalidParam = 3013 // 运营推送 / 用户标签参数非法
	PushCampaignNotFound     = 3014 // 运营推送任务不存在
	PushCampaignDisabled     = 3015 // 运营推送功能开关关闭

	// 音视频信令 4000–4099
	AVInvalidParam     = 4001 // 信令参数缺失、格式错误或超限
	AVCallNotFound     = 4002 // 通话不存在或已过期
	AVPermissionDenied = 4003 // 无权执行该信令操作（如非主叫取消）
	AVBusy             = 4004 // 主叫或被叫处于其他进行中通话
	AVStateConflict    = 4005 // 通话/参与者状态不允许当前操作
	AVNotParticipant   = 4006 // 当前用户不是该通话参与者
	AVFriendsOnly      = 4007 // 配置仅好友可呼叫，且双方非好友
	AVMediaFailed      = 4008 // 媒体房创建或 Token 签发失败

	// 审核 5000–5099
	ModerationBlocked      = 5001 // 同步敏感词/规则拦截，拒绝发送
	ModerationInvalidParam = 5002 // 审核管理接口参数非法
	ModerationNotFound     = 5003 // 审核词条或命中记录不存在

	// 管理后台运维 7000–7099
	AdminOpsInvalidParam = 7001 // 管理运维接口参数缺失、格式错误或超限
	AdminOpsNotFound     = 7002 // 管理运维目标资源不存在

	// 智能客服 Desk 6000–6099
	DeskInvalidParam     = 6001 // Desk 请求参数缺失、格式错误或超限
	DeskNotFound         = 6002 // 客服会话、坐席或技能组不存在
	DeskStateConflict    = 6003 // 会话/坐席状态不允许当前操作
	DeskPermissionDenied = 6004 // 无权操作该客服会话
	DeskQueueFull        = 6005 // 技能组排队已满
	DeskAgentBusy        = 6006 // 无就绪坐席或已达并发上限
	DeskDisabled         = 6007 // Desk 功能开关关闭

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
	case AuthAccountInvalidated:
		return "account invalidated"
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
	case C2CBlocked:
		return "blocked by blacklist"
	case C2CCallbackRejected:
		return "rejected by before-send callback"
	case C2CUserNotFound:
		return "c2c peer account not found or inactive"
	case GroupInvalidParam:
		return "invalid group param"
	case GroupNotFound:
		return "group not found"
	case GroupNotMember:
		return "not a group member"
	case GroupPermissionDenied:
		return "group permission denied"
	case GroupAlreadyMember:
		return "already a group member"
	case GroupMemberFull:
		return "group member full"
	case GroupMuted:
		return "sender muted in group"
	case GroupMsgNotFound:
		return "group message not found"
	case GroupRevokeExpired:
		return "group revoke window expired"
	case GroupRevokeDenied:
		return "group revoke denied"
	case GroupSendFailed:
		return "group send failed"
	case GroupOwnerCannotQuit:
		return "group owner cannot quit"
	case GroupJoinRequestNotFound:
		return "group join request not found"
	case GroupJoinRequestDenied:
		return "group join request denied"
	case GroupTypeNotSupported:
		return "group type does not support this operation"
	case GroupRoamNotAllowed:
		return "group roam not allowed"
	case RelationInvalidParam:
		return "invalid relation or profile param"
	case FriendRequestNotFound:
		return "friend request not found"
	case FriendRequestDenied:
		return "friend request denied"
	case RelationSelfNotAllowed:
		return "self relation operation not allowed"
	case ConvInvalidParam:
		return "invalid conversation param"
	case ConvNotFound:
		return "conversation not found"
	case PresenceInvalidParam:
		return "invalid presence param"
	case MediaInvalidParam:
		return "invalid media param"
	case MediaUploadNotFound:
		return "media upload ticket not found"
	case MediaStorageFailed:
		return "media storage failed"
	case PushInvalidParam:
		return "invalid push device param"
	case PushDeviceNotFound:
		return "push device not found"
	case PushCampaignInvalidParam:
		return "invalid push campaign or tag param"
	case PushCampaignNotFound:
		return "push campaign not found"
	case PushCampaignDisabled:
		return "push campaign disabled"
	case AVInvalidParam:
		return "invalid av signaling param"
	case AVCallNotFound:
		return "av call not found"
	case AVPermissionDenied:
		return "av permission denied"
	case AVBusy:
		return "av user busy"
	case AVStateConflict:
		return "av call state conflict"
	case AVNotParticipant:
		return "not an av call participant"
	case AVFriendsOnly:
		return "av call friends only"
	case AVMediaFailed:
		return "av media room or token failed"
	case ModerationBlocked:
		return "message blocked by moderation"
	case ModerationInvalidParam:
		return "invalid moderation param"
	case ModerationNotFound:
		return "moderation resource not found"
	case AdminOpsInvalidParam:
		return "invalid admin ops param"
	case AdminOpsNotFound:
		return "admin ops resource not found"
	case DeskInvalidParam:
		return "invalid desk param"
	case DeskNotFound:
		return "desk resource not found"
	case DeskStateConflict:
		return "desk session state conflict"
	case DeskPermissionDenied:
		return "desk permission denied"
	case DeskQueueFull:
		return "desk queue full"
	case DeskAgentBusy:
		return "desk agent unavailable"
	case DeskDisabled:
		return "desk disabled"
	case Internal:
		return "internal error"
	default:
		return "error"
	}
}
