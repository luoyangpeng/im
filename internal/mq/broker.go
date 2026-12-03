// Package mq 提供 IM 异步消息队列抽象（S9c 默认 Redis Streams，预留其它驱动）。
package mq

import (
	"context"
	"encoding/json"
)

const (
	// TopicMsgPush 为在线/离线推送任务逻辑 topic。
	TopicMsgPush = "im.msg.push"
	// TopicCallback 为异步第三方回调逻辑 topic。
	TopicCallback = "im.callback"
	// TopicMsgAudit 为异步内容审核逻辑 topic。
	TopicMsgAudit = "im.msg.audit"
	// TopicDeskBot 为 Desk 机器人异步回复逻辑 topic。
	TopicDeskBot = "im.desk.bot"
	// TopicPushCampaign 为运营推送分批扇出逻辑 topic（与 im.msg.push 隔离）。
	TopicPushCampaign = "im.push.campaign"
)

// Envelope 为跨 topic 统一消息信封，序列化进 Stream 字段。
type Envelope struct {
	Topic    string          `json:"topic"`
	SDKAppID string          `json:"sdk_app_id"`
	TraceID  string          `json:"trace_id"`
	Retry    int             `json:"retry"`
	Payload  json.RawMessage `json:"payload"`
}

// Handler 处理单条消费消息；返回 error 时由 Broker 按 retry 策略重试或入 DLQ。
type Handler func(ctx context.Context, env Envelope) error

// Broker 定义最小发布/订阅接口。
type Broker interface {
	// Publish 写入指定逻辑 topic 对应的物理队列。
	Publish(ctx context.Context, env Envelope) error
	// Consume 阻塞消费直到 ctx 取消；内部完成 ACK / 重试 / DLQ。
	Consume(ctx context.Context, topic, group, consumer string, h Handler) error
	Close() error
}

// MsgPushPayload 为 im.msg.push 的业务载荷。
type MsgPushPayload struct {
	Cmd     string          `json:"cmd"`
	PushID  string          `json:"push_id"`
	Targets []PushTarget    `json:"targets"`
	Body    json.RawMessage `json:"body"`
}

// PushTarget 描述一次下行推送目标用户及可选排除连接。
type PushTarget struct {
	UserID        string `json:"user_id"`
	ExcludeConnID string `json:"exclude_conn_id,omitempty"`
}

// CallbackPayload 为 im.callback 的业务载荷。
type CallbackPayload struct {
	Event string         `json:"event"`
	Data  map[string]any `json:"data"`
}

// MsgAuditPayload 为 im.msg.audit 的业务载荷。
type MsgAuditPayload struct {
	ChatType  string         `json:"chat_type"` // c2c | group
	MsgID     string         `json:"msg_id"`
	FromID    string         `json:"from_id"`
	TargetID  string         `json:"target_id"` // 单聊对端或群 ID
	MsgType   int            `json:"msg_type"`
	Content   map[string]any `json:"content"`
	CreatedAt string         `json:"created_at"` // RFC3339 UTC
}

// DeskBotPayload 为 im.desk.bot 的业务载荷（用户发往虚拟客服号后的 Bot 任务）。
type DeskBotPayload struct {
	SessionID string         `json:"session_id"`
	BotID     string         `json:"bot_id"`
	UserID    string         `json:"user_id"`
	ImPeerID  string         `json:"im_peer_id"`
	MsgID     string         `json:"msg_id"`
	MsgType   int            `json:"msg_type"`
	Content   map[string]any `json:"content"`
	CreatedAt string         `json:"created_at"` // RFC3339 UTC
}

// CampaignPayload 为 im.push.campaign 的业务载荷（按 campaign_id 分批续跑）。
type CampaignPayload struct {
	CampaignID string `json:"campaign_id"`
}
