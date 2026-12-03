// Package metrics 提供 IM 进程内轻量级原子指标计数器，满足各切片 DoD 可观测性要求。
package metrics

import "sync/atomic"

// Counters 保存网关连接、登录、踢下线及单聊关键路径的核心计数器，所有字段均并发安全。
type Counters struct {
	Connections          atomic.Int64 // 当前存活的 WebSocket 连接数
	LoginOK              atomic.Int64 // 登录成功累计次数
	LoginFail            atomic.Int64 // 登录失败累计次数
	C2CSendOK            atomic.Int64 // 单聊发送成功（含幂等命中）累计次数
	C2CSendFail          atomic.Int64 // 单聊发送失败累计次数
	C2CRoamOK            atomic.Int64 // 单聊漫游成功累计次数
	C2CRoamFail          atomic.Int64 // 单聊漫游失败累计次数
	C2CRevokeOK          atomic.Int64 // 单聊撤回成功（含幂等）累计次数
	C2CRevokeFail        atomic.Int64 // 单聊撤回失败累计次数
	C2CReadOK            atomic.Int64 // 单聊已读上报成功累计次数
	C2CReadFail          atomic.Int64 // 单聊已读上报失败累计次数
	ConvListOK           atomic.Int64 // 会话列表成功累计次数
	ConvListFail         atomic.Int64 // 会话列表失败累计次数
	ConvMutateOK         atomic.Int64 // 会话置顶/免打扰/删除/清未读成功累计次数
	ConvMutateFail       atomic.Int64 // 会话变更失败累计次数
	SyncPullOK           atomic.Int64 // 断网增量同步成功累计次数
	SyncPullFail         atomic.Int64 // 断网增量同步失败累计次数
	MediaPrepareOK       atomic.Int64 // 媒体预签名成功累计次数
	MediaPrepareFail     atomic.Int64 // 媒体预签名失败累计次数
	MediaFinishOK        atomic.Int64 // 媒体确认成功累计次数
	MediaFinishFail      atomic.Int64 // 媒体确认失败累计次数
	AdminReqOK           atomic.Int64 // Admin REST 成功累计次数
	AdminReqFail         atomic.Int64 // Admin REST 失败累计次数
	CallbackBeforeOK     atomic.Int64 // 发前回调放行或替换次数
	CallbackBeforeReject atomic.Int64 // 发前回调拒绝次数
	CallbackBeforeFail   atomic.Int64 // 发前回调异常或超时次数
	CallbackAfterOK      atomic.Int64 // 发后异步回调成功次数
	CallbackAfterFail    atomic.Int64 // 发后异步回调失败次数
	ProfileOK            atomic.Int64 // 资料读写成功次数
	ProfileFail          atomic.Int64 // 资料读写失败次数
	RelationOK           atomic.Int64 // 好友/黑名单操作成功次数
	RelationFail         atomic.Int64 // 好友/黑名单操作失败次数
	BridgeTxToSelfOK     atomic.Int64 // 双轨桥接腾讯转自建成功次数
	BridgeTxToSelfFail   atomic.Int64 // 双轨桥接腾讯转自建失败次数
	BridgeSelfToTxOK     atomic.Int64 // 双轨桥接自建转腾讯成功次数
	BridgeSelfToTxFail   atomic.Int64 // 双轨桥接自建转腾讯失败次数
	GroupCreateOK        atomic.Int64 // 建群成功累计次数
	GroupCreateFail      atomic.Int64 // 建群失败累计次数
	GroupMutateOK        atomic.Int64 // 邀请/退群/踢人/禁言/解散成功累计次数
	GroupMutateFail      atomic.Int64 // 群成员变更失败累计次数
	GroupSendOK          atomic.Int64 // 群消息发送成功（含幂等）累计次数
	GroupSendFail        atomic.Int64 // 群消息发送失败累计次数
	GroupRoamOK          atomic.Int64 // 群漫游成功累计次数
	GroupRoamFail        atomic.Int64 // 群漫游失败累计次数
	GroupRevokeOK        atomic.Int64 // 群撤回成功累计次数
	GroupRevokeFail      atomic.Int64 // 群撤回失败累计次数
	PresenceOK           atomic.Int64 // Presence 设置/查询成功累计次数
	PresenceFail         atomic.Int64 // Presence 设置/查询失败累计次数
	PushTokenOK          atomic.Int64 // 推送设备 Token 注册/解绑成功累计次数
	PushTokenFail        atomic.Int64 // 推送设备 Token 注册/解绑失败累计次数
	MQPublishOK          atomic.Int64 // MQ 发布成功累计次数
	MQConsumeOK          atomic.Int64 // MQ 消费成功累计次数
	MQConsumeFail        atomic.Int64 // MQ 消费失败累计次数
	MQRetry              atomic.Int64 // MQ 重试入队累计次数
	MQDLQ                atomic.Int64 // MQ 进入死信累计次数
	OfflinePushStub      atomic.Int64 // 离线推送 stub 触发累计次数
	CampaignCreateOK     atomic.Int64 // 运营推送任务创建成功累计次数
	CampaignCreateFail   atomic.Int64 // 运营推送任务创建失败累计次数
	CampaignBatchOK      atomic.Int64 // 运营推送分批扇出成功累计次数
	CampaignBatchFail    atomic.Int64 // 运营推送分批扇出失败累计次数
	CampaignDeliverOK    atomic.Int64 // 运营推送单用户投递成功累计次数
	CampaignDeliverFail  atomic.Int64 // 运营推送单用户投递失败累计次数
	UserTagOK            atomic.Int64 // 用户标签写入成功累计次数
	UserTagFail          atomic.Int64 // 用户标签写入失败累计次数
	Kick                 atomic.Int64 // 触发踢下线累计次数
	RoutePushOK          atomic.Int64 // 本机处理 RoutePush 成功次数
	RoutePushDelivered   atomic.Int64 // RoutePush 成功入队连接数累计
	RoutePushFail        atomic.Int64 // 远端 RoutePush 调用失败次数
	RemoteKickOK         atomic.Int64 // 本机处理远端 Kick 成功次数
	ModerationSyncBlock  atomic.Int64 // 同步敏感词拦截累计次数
	ModerationSyncPass   atomic.Int64 // 同步审核放行累计次数
	ModerationAsyncOK    atomic.Int64 // 异步审核通过累计次数
	ModerationAsyncBlock atomic.Int64 // 异步审核违规处置累计次数
	ModerationAsyncFail  atomic.Int64 // 异步审核失败累计次数
	AVInviteOK           atomic.Int64 // 音视频邀请成功累计次数
	AVInviteFail         atomic.Int64 // 音视频邀请失败累计次数
	AVAcceptOK           atomic.Int64 // 音视频接听成功累计次数
	AVRejectOK           atomic.Int64 // 音视频拒绝成功累计次数
	AVCancelOK           atomic.Int64 // 音视频取消成功累计次数
	AVHangupOK           atomic.Int64 // 音视频挂断成功累计次数
	AVTimeoutOK          atomic.Int64 // 音视频超时推进累计次数
	AVSignalFail         atomic.Int64 // 音视频信令其他失败累计次数
	DeskSessionStartOK   atomic.Int64 // Desk 进线成功累计次数
	DeskSessionStartFail atomic.Int64 // Desk 进线失败累计次数
	DeskAssignOK         atomic.Int64 // Desk 分配坐席成功累计次数
	DeskAssignFail       atomic.Int64 // Desk 分配失败累计次数
	DeskReplyOK          atomic.Int64 // Desk 坐席回复成功累计次数
	DeskReplyFail        atomic.Int64 // Desk 坐席回复失败累计次数
	DeskCloseOK          atomic.Int64 // Desk 会话结束成功累计次数
	DeskRateOK           atomic.Int64 // Desk 满意度评价成功累计次数
	DeskReqFail          atomic.Int64 // Desk 其他请求失败累计次数
	DeskBotReplyOK       atomic.Int64 // Desk Bot FAQ/知识库回复成功累计次数
	DeskBotReplyFail     atomic.Int64 // Desk Bot 回复失败累计次数
	DeskBotTransferOK    atomic.Int64 // Desk Bot 自动/规则转人工累计次数
	DeskBotPublishOK     atomic.Int64 // Desk Bot 任务投递 MQ 成功累计次数
	DeskBotPublishFail   atomic.Int64 // Desk Bot 任务投递 MQ 失败累计次数
}

// Snapshot 返回当前各指标计数器的瞬时快照，键名统一使用 snake_case。
func (c *Counters) Snapshot() map[string]int64 {
	return map[string]int64{
		"connections":             c.Connections.Load(),
		"login_ok":                c.LoginOK.Load(),
		"login_fail":              c.LoginFail.Load(),
		"c2c_send_ok":             c.C2CSendOK.Load(),
		"c2c_send_fail":           c.C2CSendFail.Load(),
		"c2c_roam_ok":             c.C2CRoamOK.Load(),
		"c2c_roam_fail":           c.C2CRoamFail.Load(),
		"c2c_revoke_ok":           c.C2CRevokeOK.Load(),
		"c2c_revoke_fail":         c.C2CRevokeFail.Load(),
		"c2c_read_ok":             c.C2CReadOK.Load(),
		"c2c_read_fail":           c.C2CReadFail.Load(),
		"conv_list_ok":            c.ConvListOK.Load(),
		"conv_list_fail":          c.ConvListFail.Load(),
		"conv_mutate_ok":          c.ConvMutateOK.Load(),
		"conv_mutate_fail":        c.ConvMutateFail.Load(),
		"sync_pull_ok":            c.SyncPullOK.Load(),
		"sync_pull_fail":          c.SyncPullFail.Load(),
		"media_prepare_ok":        c.MediaPrepareOK.Load(),
		"media_prepare_fail":      c.MediaPrepareFail.Load(),
		"media_finish_ok":         c.MediaFinishOK.Load(),
		"media_finish_fail":       c.MediaFinishFail.Load(),
		"admin_req_ok":            c.AdminReqOK.Load(),
		"admin_req_fail":          c.AdminReqFail.Load(),
		"callback_before_ok":      c.CallbackBeforeOK.Load(),
		"callback_before_reject":  c.CallbackBeforeReject.Load(),
		"callback_before_fail":    c.CallbackBeforeFail.Load(),
		"callback_after_ok":       c.CallbackAfterOK.Load(),
		"callback_after_fail":     c.CallbackAfterFail.Load(),
		"profile_ok":              c.ProfileOK.Load(),
		"profile_fail":            c.ProfileFail.Load(),
		"relation_ok":             c.RelationOK.Load(),
		"relation_fail":           c.RelationFail.Load(),
		"bridge_tx_to_self_ok":    c.BridgeTxToSelfOK.Load(),
		"bridge_tx_to_self_fail":  c.BridgeTxToSelfFail.Load(),
		"bridge_self_to_tx_ok":    c.BridgeSelfToTxOK.Load(),
		"bridge_self_to_tx_fail":  c.BridgeSelfToTxFail.Load(),
		"group_create_ok":         c.GroupCreateOK.Load(),
		"group_create_fail":       c.GroupCreateFail.Load(),
		"group_mutate_ok":         c.GroupMutateOK.Load(),
		"group_mutate_fail":       c.GroupMutateFail.Load(),
		"group_send_ok":           c.GroupSendOK.Load(),
		"group_send_fail":         c.GroupSendFail.Load(),
		"group_roam_ok":           c.GroupRoamOK.Load(),
		"group_roam_fail":         c.GroupRoamFail.Load(),
		"group_revoke_ok":         c.GroupRevokeOK.Load(),
		"group_revoke_fail":       c.GroupRevokeFail.Load(),
		"presence_ok":             c.PresenceOK.Load(),
		"presence_fail":           c.PresenceFail.Load(),
		"push_token_ok":           c.PushTokenOK.Load(),
		"push_token_fail":         c.PushTokenFail.Load(),
		"mq_publish_ok":           c.MQPublishOK.Load(),
		"mq_consume_ok":           c.MQConsumeOK.Load(),
		"mq_consume_fail":         c.MQConsumeFail.Load(),
		"mq_retry":                c.MQRetry.Load(),
		"mq_dlq":                  c.MQDLQ.Load(),
		"offline_push_stub":       c.OfflinePushStub.Load(),
		"campaign_create_ok":      c.CampaignCreateOK.Load(),
		"campaign_create_fail":    c.CampaignCreateFail.Load(),
		"campaign_batch_ok":       c.CampaignBatchOK.Load(),
		"campaign_batch_fail":     c.CampaignBatchFail.Load(),
		"campaign_deliver_ok":     c.CampaignDeliverOK.Load(),
		"campaign_deliver_fail":   c.CampaignDeliverFail.Load(),
		"user_tag_ok":             c.UserTagOK.Load(),
		"user_tag_fail":           c.UserTagFail.Load(),
		"kick":                    c.Kick.Load(),
		"route_push_ok":           c.RoutePushOK.Load(),
		"route_push_delivered":    c.RoutePushDelivered.Load(),
		"route_push_fail":         c.RoutePushFail.Load(),
		"remote_kick_ok":          c.RemoteKickOK.Load(),
		"moderation_sync_block":   c.ModerationSyncBlock.Load(),
		"moderation_sync_pass":    c.ModerationSyncPass.Load(),
		"moderation_async_ok":     c.ModerationAsyncOK.Load(),
		"moderation_async_block":  c.ModerationAsyncBlock.Load(),
		"moderation_async_fail":   c.ModerationAsyncFail.Load(),
		"av_invite_ok":            c.AVInviteOK.Load(),
		"av_invite_fail":          c.AVInviteFail.Load(),
		"av_accept_ok":            c.AVAcceptOK.Load(),
		"av_reject_ok":            c.AVRejectOK.Load(),
		"av_cancel_ok":            c.AVCancelOK.Load(),
		"av_hangup_ok":            c.AVHangupOK.Load(),
		"av_timeout_ok":           c.AVTimeoutOK.Load(),
		"av_signal_fail":          c.AVSignalFail.Load(),
		"desk_session_start_ok":   c.DeskSessionStartOK.Load(),
		"desk_session_start_fail": c.DeskSessionStartFail.Load(),
		"desk_assign_ok":          c.DeskAssignOK.Load(),
		"desk_assign_fail":        c.DeskAssignFail.Load(),
		"desk_reply_ok":           c.DeskReplyOK.Load(),
		"desk_reply_fail":         c.DeskReplyFail.Load(),
		"desk_close_ok":           c.DeskCloseOK.Load(),
		"desk_rate_ok":            c.DeskRateOK.Load(),
		"desk_req_fail":           c.DeskReqFail.Load(),
		"desk_bot_reply_ok":       c.DeskBotReplyOK.Load(),
		"desk_bot_reply_fail":     c.DeskBotReplyFail.Load(),
		"desk_bot_transfer_ok":    c.DeskBotTransferOK.Load(),
		"desk_bot_publish_ok":     c.DeskBotPublishOK.Load(),
		"desk_bot_publish_fail":   c.DeskBotPublishFail.Load(),
	}
}
