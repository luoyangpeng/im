// Package c2c 实现单聊（C2C）消息发送、漫游、撤回、已读回执、幂等去重、持久化及在线推送编排。
package c2c

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

const (
	// MsgText 表示单聊纯文本消息类型，对应协议枚举 MSG_TEXT = 1。
	MsgText = 1
	// MsgImage 表示图片消息类型，对应协议枚举 MSG_IMAGE = 2。
	MsgImage = 2
	// MsgSound 表示语音消息类型，对应协议枚举 MSG_SOUND = 3。
	MsgSound = 3
	// MsgVideo 表示视频消息类型，对应协议枚举 MSG_VIDEO = 4。
	MsgVideo = 4
	// MsgFile 表示文件消息类型，对应协议枚举 MSG_FILE = 5。
	MsgFile = 5
	// MsgLocation 表示位置消息类型，对应协议枚举 MSG_LOCATION = 6。
	MsgLocation = 6
	// MsgFace 表示表情消息类型，对应协议枚举 MSG_FACE = 7。
	MsgFace = 7
	// MsgCustom 表示业务自定义消息类型，对应协议枚举 MSG_CUSTOM = 8。
	MsgCustom = 8
	// MsgDeskTips 表示客服系统提示（排队/转接/结束），对应协议枚举 MSG_DESK_TIPS = 11。
	MsgDeskTips = 11

	maxClientMsgIDBytes = 128
)

type senderConnCtxKey struct{}

// WithSenderConnID 将发起请求的连接 ID 写入上下文，用于发送方多端回显时排除本端。
func WithSenderConnID(ctx context.Context, connID string) context.Context {
	if connID == "" {
		return ctx
	}
	return context.WithValue(ctx, senderConnCtxKey{}, connID)
}

func senderConnIDFromCtx(ctx context.Context) string {
	v, _ := ctx.Value(senderConnCtxKey{}).(string)
	return v
}

// Pusher 定义业务层向在线用户下行推送的最小抽象，由接入层（gateway）实现。
type Pusher interface {
	// PushToUser 向指定租户下目标用户的在线连接投递下行帧，返回成功入队的连接数。
	// 实现方必须保证非阻塞，遇到慢连接时直接丢弃。
	PushToUser(sdkAppID, userID, cmd, pushID string, body any) int
}

// OtherConnPusher 定义可选的多端回显接口，用于排除发起方当前连接后推送给发送方其他在线端。
type OtherConnPusher interface {
	PushToUserExcept(sdkAppID, userID, excludeConnID, cmd, pushID string, body any) int
}

// RelationChecker 定义单聊发送前的黑名单检查最小接口，由 profile 领域实现并注入。
type RelationChecker interface {
	IsBlocked(ctx context.Context, sdkAppID, fromID, toID string) (bool, error)
}

// AccountChecker 定义单聊发送前校验接收方账号是否已导入且 active 的最小接口，由 admin 存储实现并注入。
type AccountChecker interface {
	IsActiveAccount(ctx context.Context, sdkAppID, userID string) (bool, error)
}

// BeforeSendDecision 表示发前同步回调（BeforeSendMsg）的裁决结果。
type BeforeSendDecision struct {
	Action          string
	ModifiedContent map[string]any
}

// BeforeSendHook 定义发前同步回调抽象（S7）。
type BeforeSendHook interface {
	BeforeSendC2C(ctx context.Context, sdkAppID, fromID, toID string, msgType int, content map[string]any) (*BeforeSendDecision, error)
}

// ModerationChecker 定义发送前同步审核与落库后异步送审的最小接口（S11）。
// CheckC2CSend 返回替换后的 content（无替换则为 nil）与业务错误码。
type ModerationChecker interface {
	CheckC2CSend(ctx context.Context, sdkAppID, fromID, toID string, msgType int, content map[string]any) (map[string]any, int)
	PublishC2CAudit(ctx context.Context, sdkAppID, msgID, fromID, toID string, msgType int, content map[string]any) error
}

// AfterSendEvent 表示单聊消息落库成功后的异步事件（供 S7 回调与双轨桥接消费）。
type AfterSendEvent struct {
	SDKAppID     string
	MsgID        string
	ClientMsgID  string
	FromID       string
	ToID         string
	MsgSeq       int64
	MsgType      int
	Content      map[string]any
	CreatedAt    time.Time
	BridgeOrigin string // 非空表示来自外部桥接（如 "tencent"），用于防环
}

// AfterRevokeEvent 表示单聊消息撤回成功后的异步事件。
type AfterRevokeEvent struct {
	SDKAppID     string
	MsgID        string
	MsgSeq       int64
	FromID       string
	ToID         string
	RevokedAt    time.Time
	BridgeOrigin string
}

// AfterSendHook 定义发后与撤回异步通知抽象（支持注册多个监听者：业务回调 + 双轨桥接）。
type AfterSendHook interface {
	OnC2CAfterSend(ctx context.Context, ev AfterSendEvent)
}

// AfterRevokeHook 定义撤回后异步通知抽象（供双轨桥接同步撤回）。
type AfterRevokeHook interface {
	OnC2CAfterRevoke(ctx context.Context, ev AfterRevokeEvent)
}

// MsgPushPublisher 定义单聊发送成功后投递 im.msg.push 的最小接口（S9c）。
type MsgPushPublisher interface {
	PublishMsgPush(ctx context.Context, sdkAppID, pushID, cmd string, targets []MsgPushTarget, body any) error
}

// MsgPushTarget 描述推送目标用户及可选排除连接。
type MsgPushTarget struct {
	UserID        string
	ExcludeConnID string
}

// C2CSentEvent 表示单聊消息首次落库成功后的会话联动事件。
type C2CSentEvent struct {
	SDKAppID  string
	FromID    string
	ToID      string
	MsgID     string
	MsgSeq    int64
	MsgType   int
	Content   map[string]any
	Status    string
	CreatedAt time.Time
}

// C2CReadEvent 表示单聊已读游标实际推进后的会话联动事件。
type C2CReadEvent struct {
	SDKAppID string
	UserID   string
	PeerID   string
	ReadSeq  int64
}

// C2CRevokedEvent 表示单聊撤回成功后的会话联动事件。
type C2CRevokedEvent struct {
	SDKAppID  string
	FromID    string
	ToID      string
	MsgID     string
	MsgSeq    int64
	MsgType   int
	Content   map[string]any
	RevokedAt time.Time
}

// ConversationHook 定义单聊成功路径对会话域的最小联动接口，由 conversation 实现并在 cmd/im 注入。
type ConversationHook interface {
	OnC2CSent(ctx context.Context, ev C2CSentEvent) error
	OnC2CRead(ctx context.Context, ev C2CReadEvent) error
	OnC2CRevoked(ctx context.Context, ev C2CRevokedEvent) error
}

// MessageStore 定义单聊服务依赖的最小持久化、幂等与已读游标存储接口。
type MessageStore interface {
	GetIdem(ctx context.Context, sdkAppID, fromID, toID, clientMsgID string) (*IdemResult, error)
	SetIdem(ctx context.Context, sdkAppID, fromID, toID, clientMsgID string, res IdemResult, ttl time.Duration) error
	FindByClientMsgID(ctx context.Context, sdkAppID, fromID, toID, clientMsgID string) (*Message, error)
	FindByMsgID(ctx context.Context, sdkAppID, msgID string) (*Message, error)
	NextSeq(ctx context.Context, sdkAppID, convKey string) (int64, error)
	Insert(ctx context.Context, msg *Message) error
	ListByConvSeq(ctx context.Context, sdkAppID, convKey string, lastSeq int64, limit int, direction string) ([]*Message, error)
	MarkRevoked(ctx context.Context, sdkAppID, msgID string, revokedAt time.Time) (int64, error)
	GetReadSeq(ctx context.Context, sdkAppID, userID, peerID string) (int64, error)
	AdvanceReadSeq(ctx context.Context, sdkAppID, userID, peerID string, readSeq int64, ttl time.Duration) (int64, error)
}

// Service 编排单聊消息核心业务流程。
type Service struct {
	cfg           *config.Config
	store         MessageStore
	pusher        Pusher
	msgPush       MsgPushPublisher
	conv          ConversationHook
	relations     RelationChecker
	accounts      AccountChecker
	beforeSend    BeforeSendHook
	moderation    ModerationChecker
	afterSendList []AfterSendHook
	afterRevoke   []AfterRevokeHook
	log           *slog.Logger
	metrics       *metrics.Counters
}

// New 创建单聊业务服务实例。
func New(cfg *config.Config, store MessageStore, pusher Pusher, log *slog.Logger, m *metrics.Counters) *Service {
	return &Service{cfg: cfg, store: store, pusher: pusher, log: log, metrics: m}
}

// SetConversationHook 注入会话联动钩子（由 cmd/im 在装配阶段调用；可为空）。
func (s *Service) SetConversationHook(hook ConversationHook) {
	s.conv = hook
}

// SetRelationChecker 注入黑名单检查器（由 cmd/im 在装配阶段调用；可为空）。
func (s *Service) SetRelationChecker(checker RelationChecker) {
	s.relations = checker
}

// SetAccountChecker 注入接收方账号存在性检查器（由 cmd/im 在装配阶段调用；可为空）。
func (s *Service) SetAccountChecker(checker AccountChecker) {
	s.accounts = checker
}

// SetModerationChecker 注入内容审核钩子（S11；可为空）。
func (s *Service) SetModerationChecker(m ModerationChecker) {
	s.moderation = m
}

// SetBeforeSendHook 注入发前同步回调钩子（由 cmd/im 在装配阶段调用；可为空）。
func (s *Service) SetBeforeSendHook(hook BeforeSendHook) {
	s.beforeSend = hook
}

// AddAfterSendHook 追加发后异步事件监听者（如业务回调与双轨桥接）。
func (s *Service) AddAfterSendHook(hook AfterSendHook) {
	if hook != nil {
		s.afterSendList = append(s.afterSendList, hook)
	}
}

// AddAfterRevokeHook 追加撤回后异步事件监听者。
func (s *Service) AddAfterRevokeHook(hook AfterRevokeHook) {
	if hook != nil {
		s.afterRevoke = append(s.afterRevoke, hook)
	}
}

// SetMsgPushPublisher 注入 im.msg.push 发布器（S9c；可为空）。
func (s *Service) SetMsgPushPublisher(p MsgPushPublisher) {
	s.msgPush = p
}

// SendReq 表示客户端 c2c.send 命令的请求体。
type SendReq struct {
	To          string         `json:"to"`
	Type        int            `json:"type"`
	Content     map[string]any `json:"content"`
	ClientMsgID string         `json:"client_msg_id"`
}

// SendResp 表示服务端对 c2c.send 命令的响应体。
type SendResp struct {
	MsgID     string    `json:"msg_id"`
	MsgSeq    int64     `json:"msg_seq"`
	CreatedAt time.Time `json:"created_at"`
	Duplicate bool      `json:"duplicate,omitempty"`
}

// SystemSendOptions 控制管理员代发或双轨桥接转发时的行为选项。
type SystemSendOptions struct {
	SkipBlacklist      bool   // 是否跳过黑名单校验
	SkipAccountCheck   bool   // 是否跳过接收方账号存在性校验
	SkipBeforeCallback bool   // 是否跳过 BeforeSendMsg 同步回调
	SkipModeration     bool   // 是否跳过内容审核（同步+异步送审）
	BridgeOrigin       string // 来源标识（如 "tencent"），用于发后桥接防环
}

// Send 处理单聊消息发送请求：执行参数校验、接收方账号与黑名单及发前回调检查、client_msg_id 幂等去重、
// 分配会话 seq、持久化至 MySQL 并触发在线推送与多端回显。
// 返回响应体及 internal/pkg/errcode 中定义的业务错误码；重复发送返回 errcode.OK 并标记 Duplicate。
func (s *Service) Send(ctx context.Context, sdkAppID, fromID string, body json.RawMessage) (any, int) {
	var req SendReq
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.C2CSendFail.Add(1)
		return nil, errcode.C2CInvalidParam
	}
	return s.sendInternal(ctx, sdkAppID, fromID, &req, SystemSendOptions{})
}

// SendFromConn 供接入层携带发起方 connID 调用，发送成功后向发送方其他在线端同步回显。
func (s *Service) SendFromConn(ctx context.Context, sdkAppID, fromID, connID string, body json.RawMessage) (any, int) {
	return s.Send(WithSenderConnID(ctx, connID), sdkAppID, fromID, body)
}

// SendSystem 供 Admin REST 代发或双轨桥接调用，支持按需跳过发前回调并携带防环来源标记。
func (s *Service) SendSystem(ctx context.Context, sdkAppID, fromID string, req SendReq, opts SystemSendOptions) (*SendResp, int) {
	respAny, code := s.sendInternal(ctx, sdkAppID, fromID, &req, opts)
	if respAny == nil {
		return nil, code
	}
	return respAny.(*SendResp), code
}

func (s *Service) sendInternal(ctx context.Context, sdkAppID, fromID string, req *SendReq, opts SystemSendOptions) (any, int) {
	if code := s.validateSendReq(fromID, req); code != errcode.OK {
		s.metrics.C2CSendFail.Add(1)
		return nil, code
	}

	// 1. Redis 幂等快路径检查
	if idem, err := s.store.GetIdem(ctx, sdkAppID, fromID, req.To, req.ClientMsgID); err != nil {
		s.log.Error("c2c idem get failed", "sdk_app_id", sdkAppID, "from", fromID, "to", req.To, "err", err)
		s.metrics.C2CSendFail.Add(1)
		return nil, errcode.Internal
	} else if idem != nil {
		s.metrics.C2CSendOK.Add(1)
		return &SendResp{
			MsgID:     idem.MsgID,
			MsgSeq:    idem.MsgSeq,
			CreatedAt: idem.CreatedAt,
			Duplicate: true,
		}, errcode.OK
	}

	// 2. MySQL 幂等兜底检查（防止 Redis 过期后客户端重试造成双写）
	if exist, err := s.store.FindByClientMsgID(ctx, sdkAppID, fromID, req.To, req.ClientMsgID); err != nil {
		s.log.Error("c2c find client_msg_id failed", "sdk_app_id", sdkAppID, "from", fromID, "to", req.To, "err", err)
		s.metrics.C2CSendFail.Add(1)
		return nil, errcode.Internal
	} else if exist != nil {
		// 幂等缓存回填失败不影响消息主流程，后续重复请求仍可由 MySQL 唯一索引兜底。
		if err := s.store.SetIdem(ctx, sdkAppID, fromID, req.To, req.ClientMsgID, IdemResult{
			MsgID:     exist.MsgID,
			MsgSeq:    exist.MsgSeq,
			CreatedAt: exist.CreatedAt,
		}, s.cfg.C2C.IdemTTL); err != nil {
			s.log.Warn("c2c idem backfill failed", "sdk_app_id", sdkAppID, "from", fromID, "to", req.To, "err", err)
		}
		s.metrics.C2CSendOK.Add(1)
		return &SendResp{
			MsgID:     exist.MsgID,
			MsgSeq:    exist.MsgSeq,
			CreatedAt: exist.CreatedAt,
			Duplicate: true,
		}, errcode.OK
	}

	// 2.4 接收方账号必须已导入且 status=active（可按系统代发选项跳过）
	if !opts.SkipAccountCheck && s.accounts != nil {
		active, err := s.accounts.IsActiveAccount(ctx, sdkAppID, req.To)
		if err != nil {
			s.log.Error("c2c account check failed", "sdk_app_id", sdkAppID, "from", fromID, "to", req.To, "err", err)
			s.metrics.C2CSendFail.Add(1)
			return nil, errcode.Internal
		}
		if !active {
			s.metrics.C2CSendFail.Add(1)
			return nil, errcode.C2CUserNotFound
		}
	}

	// 2.5 黑名单拦截（S8）
	if !opts.SkipBlacklist && s.relations != nil {
		blocked, err := s.relations.IsBlocked(ctx, sdkAppID, fromID, req.To)
		if err != nil {
			s.log.Error("c2c blacklist check failed", "sdk_app_id", sdkAppID, "from", fromID, "to", req.To, "err", err)
			s.metrics.C2CSendFail.Add(1)
			return nil, errcode.Internal
		}
		if blocked {
			s.metrics.C2CSendFail.Add(1)
			return nil, errcode.C2CBlocked
		}
	}

	// 2.55 同步内容审核（S11：业务校验后、发前回调前）
	if !opts.SkipModeration && s.moderation != nil {
		replaced, code := s.moderation.CheckC2CSend(ctx, sdkAppID, fromID, req.To, req.Type, req.Content)
		if code != errcode.OK {
			s.metrics.C2CSendFail.Add(1)
			return nil, code
		}
		if replaced != nil {
			req.Content = replaced
		}
	}

	// 2.6 发前同步回调（S7）
	if !opts.SkipBeforeCallback && s.beforeSend != nil {
		decision, err := s.beforeSend.BeforeSendC2C(ctx, sdkAppID, fromID, req.To, req.Type, req.Content)
		if err != nil {
			s.log.Warn("c2c before-send callback error", "sdk_app_id", sdkAppID, "from", fromID, "to", req.To, "err", err)
			if !s.cfg.Callback.FailOpen {
				s.metrics.C2CSendFail.Add(1)
				return nil, errcode.C2CCallbackRejected
			}
		} else if decision != nil {
			switch decision.Action {
			case "reject":
				s.metrics.C2CSendFail.Add(1)
				return nil, errcode.C2CCallbackRejected
			case "replace":
				if decision.ModifiedContent != nil {
					req.Content = decision.ModifiedContent
				}
			}
		}
	}

	// 3. 分配会话递增 seq 并持久化消息
	convKey := ConvKey(fromID, req.To)
	seq, err := s.store.NextSeq(ctx, sdkAppID, convKey)
	if err != nil {
		s.log.Error("c2c next seq failed", "sdk_app_id", sdkAppID, "from", fromID, "to", req.To, "err", err)
		s.metrics.C2CSendFail.Add(1)
		return nil, errcode.Internal
	}

	// 截断至微秒精度，与 MySQL DATETIME(6) 保持一致，避免 Redis 幂等缓存与回库查询时间差纳秒。
	now := time.Now().UTC().Truncate(time.Microsecond)
	msg := &Message{
		SDKAppID:    sdkAppID,
		MsgID:       "m_" + uuid.NewString(),
		ClientMsgID: req.ClientMsgID,
		FromID:      fromID,
		ToID:        req.To,
		ConvKey:     convKey,
		MsgSeq:      seq,
		MsgType:     req.Type,
		Content:     req.Content,
		Status:      "normal",
		CreatedAt:   now,
	}
	if err := s.store.Insert(ctx, msg); err != nil {
		// 高并发重复发送时可能同时穿透前置幂等检查，依赖 MySQL 唯一索引拦截并回查返回一致结果。
		if errors.Is(err, ErrDuplicateKey) {
			if exist, e2 := s.store.FindByClientMsgID(ctx, sdkAppID, fromID, req.To, req.ClientMsgID); e2 == nil && exist != nil {
				_ = s.store.SetIdem(ctx, sdkAppID, fromID, req.To, req.ClientMsgID, IdemResult{
					MsgID:     exist.MsgID,
					MsgSeq:    exist.MsgSeq,
					CreatedAt: exist.CreatedAt,
				}, s.cfg.C2C.IdemTTL)
				s.metrics.C2CSendOK.Add(1)
				return &SendResp{
					MsgID:     exist.MsgID,
					MsgSeq:    exist.MsgSeq,
					CreatedAt: exist.CreatedAt,
					Duplicate: true,
				}, errcode.OK
			}
		}
		s.log.Error("c2c insert msg failed", "sdk_app_id", sdkAppID, "from", fromID, "to", req.To, "err", err)
		s.metrics.C2CSendFail.Add(1)
		return nil, errcode.C2CSendFailed
	}

	// 幂等缓存写入失败不阻断已落库消息的推送与应答，由 MySQL 唯一索引兜底。
	if err := s.store.SetIdem(ctx, sdkAppID, fromID, req.To, req.ClientMsgID, IdemResult{
		MsgID:     msg.MsgID,
		MsgSeq:    msg.MsgSeq,
		CreatedAt: msg.CreatedAt,
	}, s.cfg.C2C.IdemTTL); err != nil {
		s.log.Warn("c2c idem set failed", "sdk_app_id", sdkAppID, "from", fromID, "to", req.To, "msg_id", msg.MsgID, "err", err)
	}

	// 4. 本机 Hub 快路径推送；同时投递 MQ im.msg.push 供 Worker 补偿与离线 stub。
	pushBody := map[string]any{
		"msg_id":        msg.MsgID,
		"client_msg_id": msg.ClientMsgID,
		"from_id":       msg.FromID,
		"to_id":         msg.ToID,
		"msg_seq":       msg.MsgSeq,
		"msg_type":      msg.MsgType,
		"content":       msg.Content,
		"created_at":    msg.CreatedAt,
	}
	pushID := fmt.Sprintf("p_%s", msg.MsgID)
	excludeConnID := senderConnIDFromCtx(ctx)
	n := s.pusher.PushToUser(sdkAppID, req.To, "push.c2c.msg", pushID, pushBody)
	if otherPusher, ok := s.pusher.(OtherConnPusher); ok {
		otherPusher.PushToUserExcept(sdkAppID, fromID, excludeConnID, "push.c2c.msg", pushID+"_sync", pushBody)
	}
	if s.msgPush != nil {
		targets := []MsgPushTarget{{UserID: req.To}}
		if fromID != req.To {
			targets = append(targets, MsgPushTarget{UserID: fromID, ExcludeConnID: excludeConnID})
		}
		if err := s.msgPush.PublishMsgPush(ctx, sdkAppID, pushID, "push.c2c.msg", targets, pushBody); err != nil {
			s.log.Warn("c2c msg push mq publish failed",
				"sdk_app_id", sdkAppID, "from", fromID, "to", req.To, "msg_id", msg.MsgID, "err", err)
		}
	}
	if !opts.SkipModeration && s.moderation != nil {
		if err := s.moderation.PublishC2CAudit(ctx, sdkAppID, msg.MsgID, fromID, req.To, msg.MsgType, msg.Content); err != nil {
			s.log.Warn("c2c audit mq publish failed",
				"sdk_app_id", sdkAppID, "from", fromID, "to", req.To, "msg_id", msg.MsgID, "err", err)
		}
	}
	s.log.Info("c2c.send",
		"sdk_app_id", sdkAppID,
		"from", fromID,
		"to", req.To,
		"msg_id", msg.MsgID,
		"msg_type", msg.MsgType,
		"seq", msg.MsgSeq,
		"pushed", n,
	)
	if s.conv != nil {
		if err := s.conv.OnC2CSent(ctx, C2CSentEvent{
			SDKAppID:  sdkAppID,
			FromID:    fromID,
			ToID:      req.To,
			MsgID:     msg.MsgID,
			MsgSeq:    msg.MsgSeq,
			MsgType:   msg.MsgType,
			Content:   msg.Content,
			Status:    msg.Status,
			CreatedAt: msg.CreatedAt,
		}); err != nil {
			s.log.Warn("c2c conversation hook on sent failed",
				"sdk_app_id", sdkAppID, "from", fromID, "to", req.To, "msg_id", msg.MsgID, "err", err)
		}
	}
	if len(s.afterSendList) > 0 {
		ev := AfterSendEvent{
			SDKAppID:     sdkAppID,
			MsgID:        msg.MsgID,
			ClientMsgID:  msg.ClientMsgID,
			FromID:       msg.FromID,
			ToID:         msg.ToID,
			MsgSeq:       msg.MsgSeq,
			MsgType:      msg.MsgType,
			Content:      msg.Content,
			CreatedAt:    msg.CreatedAt,
			BridgeOrigin: opts.BridgeOrigin,
		}
		for _, hook := range s.afterSendList {
			hook.OnC2CAfterSend(ctx, ev)
		}
	}
	s.metrics.C2CSendOK.Add(1)
	return &SendResp{MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, CreatedAt: msg.CreatedAt}, errcode.OK
}

func (s *Service) validateSendReq(fromID string, req *SendReq) int {
	if req.To == "" || strings.Contains(req.To, ":") || req.To == fromID {
		return errcode.C2CInvalidParam
	}
	if req.ClientMsgID == "" || strings.Contains(req.ClientMsgID, ":") || len(req.ClientMsgID) > maxClientMsgIDBytes {
		return errcode.C2CInvalidParam
	}
	if req.Content == nil {
		return errcode.C2CInvalidParam
	}
	if req.Type == 0 {
		req.Type = MsgText
	}
	switch req.Type {
	case MsgText:
		text, ok := req.Content["text"].(string)
		if !ok || len(text) == 0 || len(text) > s.cfg.C2C.MaxTextBytes {
			return errcode.C2CInvalidParam
		}
	case MsgImage, MsgSound, MsgVideo, MsgFile:
		urlStr, _ := req.Content["url"].(string)
		objKey, _ := req.Content["object_key"].(string)
		if strings.TrimSpace(urlStr) == "" && strings.TrimSpace(objKey) == "" {
			return errcode.C2CInvalidParam
		}
	case MsgLocation:
		_, okLat := req.Content["lat"].(float64)
		_, okLng := req.Content["lng"].(float64)
		if !okLat || !okLng {
			return errcode.C2CInvalidParam
		}
	case MsgFace:
		if _, okData := req.Content["data"].(string); !okData {
			if _, okIdx := req.Content["index"].(float64); !okIdx {
				return errcode.C2CInvalidParam
			}
		}
	case MsgCustom:
		raw, err := json.Marshal(req.Content)
		if err != nil || len(raw) == 0 || len(raw) > s.cfg.C2C.MaxCustomBytes {
			return errcode.C2CInvalidParam
		}
	case MsgDeskTips:
		text, ok := req.Content["text"].(string)
		if !ok || len(text) == 0 || len(text) > s.cfg.C2C.MaxTextBytes {
			return errcode.C2CInvalidParam
		}
	default:
		return errcode.C2CNotSupported
	}
	return errcode.OK
}

// RoamReq 表示客户端 c2c.roam 命令的请求体。
type RoamReq struct {
	Peer      string `json:"peer"`
	LastSeq   int64  `json:"last_seq"`
	Count     int    `json:"count"`
	Direction string `json:"direction"`
}

// RoamMsg 表示漫游响应中的单条消息视图。
type RoamMsg struct {
	MsgID       string         `json:"msg_id"`
	ClientMsgID string         `json:"client_msg_id"`
	FromID      string         `json:"from_id"`
	ToID        string         `json:"to_id"`
	MsgSeq      int64          `json:"msg_seq"`
	MsgType     int            `json:"msg_type"`
	Content     map[string]any `json:"content"`
	Status      string         `json:"status"`
	CreatedAt   time.Time      `json:"created_at"`
	RevokedAt   *time.Time     `json:"revoked_at,omitempty"`
}

// RoamResp 表示服务端对 c2c.roam 命令的响应体。
type RoamResp struct {
	Peer     string    `json:"peer"`
	Messages []RoamMsg `json:"messages"`
	HasMore  bool      `json:"has_more"`
}

// Roam 按会话游标拉取历史消息，供断线重连与本地空洞补齐。
func (s *Service) Roam(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req RoamReq
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.C2CRoamFail.Add(1)
		return nil, errcode.C2CInvalidParam
	}
	if code := s.validateRoamReq(userID, &req); code != errcode.OK {
		s.metrics.C2CRoamFail.Add(1)
		return nil, code
	}

	limit := req.Count
	if limit <= 0 {
		limit = 20
	}
	if limit > s.cfg.C2C.MaxRoamCount {
		limit = s.cfg.C2C.MaxRoamCount
	}

	convKey := ConvKey(userID, req.Peer)
	rows, err := s.store.ListByConvSeq(ctx, sdkAppID, convKey, req.LastSeq, limit, req.Direction)
	if err != nil {
		s.log.Error("c2c roam list failed", "sdk_app_id", sdkAppID, "user", userID, "peer", req.Peer, "err", err)
		s.metrics.C2CRoamFail.Add(1)
		return nil, errcode.Internal
	}

	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	msgs := make([]RoamMsg, 0, len(rows))
	for _, m := range rows {
		msgs = append(msgs, RoamMsg{
			MsgID:       m.MsgID,
			ClientMsgID: m.ClientMsgID,
			FromID:      m.FromID,
			ToID:        m.ToID,
			MsgSeq:      m.MsgSeq,
			MsgType:     m.MsgType,
			Content:     m.Content,
			Status:      m.Status,
			CreatedAt:   m.CreatedAt,
			RevokedAt:   m.RevokedAt,
		})
	}

	s.metrics.C2CRoamOK.Add(1)
	return &RoamResp{Peer: req.Peer, Messages: msgs, HasMore: hasMore}, errcode.OK
}

func (s *Service) validateRoamReq(userID string, req *RoamReq) int {
	if req.Peer == "" || strings.Contains(req.Peer, ":") || req.Peer == userID {
		return errcode.C2CInvalidParam
	}
	if req.LastSeq < 0 {
		return errcode.C2CInvalidParam
	}
	if req.Direction == "" {
		req.Direction = RoamOlder
	}
	if req.Direction != RoamOlder && req.Direction != RoamNewer {
		return errcode.C2CInvalidParam
	}
	return errcode.OK
}

// RevokeReq 表示客户端 c2c.revoke 命令的请求体。
type RevokeReq struct {
	MsgID string `json:"msg_id"`
}

// RevokeResp 表示服务端对 c2c.revoke 命令的响应体。
type RevokeResp struct {
	MsgID     string    `json:"msg_id"`
	MsgSeq    int64     `json:"msg_seq"`
	Peer      string    `json:"peer"`
	RevokedAt time.Time `json:"revoked_at"`
	Duplicate bool      `json:"duplicate,omitempty"`
}

// Revoke 处理发送方时限撤回：校验归属与窗口后更新 status，并向对端下行 push.c2c.revoke。
func (s *Service) Revoke(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req RevokeReq
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.C2CRevokeFail.Add(1)
		return nil, errcode.C2CInvalidParam
	}
	if req.MsgID == "" || strings.Contains(req.MsgID, ":") {
		s.metrics.C2CRevokeFail.Add(1)
		return nil, errcode.C2CInvalidParam
	}

	msg, err := s.store.FindByMsgID(ctx, sdkAppID, req.MsgID)
	if err != nil {
		s.log.Error("c2c revoke find failed", "sdk_app_id", sdkAppID, "user", userID, "msg_id", req.MsgID, "err", err)
		s.metrics.C2CRevokeFail.Add(1)
		return nil, errcode.Internal
	}
	if msg == nil || (msg.FromID != userID && msg.ToID != userID) {
		s.metrics.C2CRevokeFail.Add(1)
		return nil, errcode.C2CMsgNotFound
	}
	if msg.FromID != userID {
		s.metrics.C2CRevokeFail.Add(1)
		return nil, errcode.C2CRevokeDenied
	}

	peer := msg.ToID
	if msg.Status == statusRevoked && msg.RevokedAt != nil {
		s.metrics.C2CRevokeOK.Add(1)
		return &RevokeResp{
			MsgID:     msg.MsgID,
			MsgSeq:    msg.MsgSeq,
			Peer:      peer,
			RevokedAt: *msg.RevokedAt,
			Duplicate: true,
		}, errcode.OK
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	if now.Sub(msg.CreatedAt) > s.cfg.C2C.RevokeWindow {
		s.metrics.C2CRevokeFail.Add(1)
		return nil, errcode.C2CRevokeExpired
	}

	affected, err := s.store.MarkRevoked(ctx, sdkAppID, msg.MsgID, now)
	if err != nil {
		s.log.Error("c2c revoke update failed", "sdk_app_id", sdkAppID, "user", userID, "msg_id", msg.MsgID, "err", err)
		s.metrics.C2CRevokeFail.Add(1)
		return nil, errcode.Internal
	}
	if affected == 0 {
		// 并发下可能已被撤回，回查后按幂等成功返回。
		latest, e2 := s.store.FindByMsgID(ctx, sdkAppID, msg.MsgID)
		if e2 != nil {
			s.log.Error("c2c revoke refetch failed", "sdk_app_id", sdkAppID, "msg_id", msg.MsgID, "err", e2)
			s.metrics.C2CRevokeFail.Add(1)
			return nil, errcode.Internal
		}
		if latest != nil && latest.Status == statusRevoked && latest.RevokedAt != nil {
			s.metrics.C2CRevokeOK.Add(1)
			return &RevokeResp{
				MsgID:     latest.MsgID,
				MsgSeq:    latest.MsgSeq,
				Peer:      peer,
				RevokedAt: *latest.RevokedAt,
				Duplicate: true,
			}, errcode.OK
		}
		s.metrics.C2CRevokeFail.Add(1)
		return nil, errcode.C2CMsgNotFound
	}

	pushBody := map[string]any{
		"msg_id":     msg.MsgID,
		"msg_seq":    msg.MsgSeq,
		"from_id":    msg.FromID,
		"to_id":      msg.ToID,
		"peer":       msg.FromID, // 接收方视角的会话对方
		"revoked_at": now,
	}
	n := s.pusher.PushToUser(sdkAppID, peer, "push.c2c.revoke", fmt.Sprintf("p_rev_%s", msg.MsgID), pushBody)
	s.log.Info("c2c.revoke",
		"sdk_app_id", sdkAppID,
		"user", userID,
		"peer", peer,
		"msg_id", msg.MsgID,
		"seq", msg.MsgSeq,
		"pushed", n,
	)
	if s.conv != nil {
		if err := s.conv.OnC2CRevoked(ctx, C2CRevokedEvent{
			SDKAppID:  sdkAppID,
			FromID:    msg.FromID,
			ToID:      msg.ToID,
			MsgID:     msg.MsgID,
			MsgSeq:    msg.MsgSeq,
			MsgType:   msg.MsgType,
			Content:   msg.Content,
			RevokedAt: now,
		}); err != nil {
			s.log.Warn("c2c conversation hook on revoked failed",
				"sdk_app_id", sdkAppID, "user", userID, "msg_id", msg.MsgID, "err", err)
		}
	}
	for _, hook := range s.afterRevoke {
		hook.OnC2CAfterRevoke(ctx, AfterRevokeEvent{
			SDKAppID:  sdkAppID,
			MsgID:     msg.MsgID,
			MsgSeq:    msg.MsgSeq,
			FromID:    msg.FromID,
			ToID:      msg.ToID,
			RevokedAt: now,
		})
	}
	s.metrics.C2CRevokeOK.Add(1)
	return &RevokeResp{MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, Peer: peer, RevokedAt: now}, errcode.OK
}

// ForceRevoke 供 Admin REST 或双轨桥接强制撤回指定单聊消息（不受发送方身份与时间窗限制）。
func (s *Service) ForceRevoke(ctx context.Context, sdkAppID, msgID, bridgeOrigin string) (*RevokeResp, int) {
	if msgID == "" || strings.Contains(msgID, ":") {
		return nil, errcode.C2CInvalidParam
	}
	msg, err := s.store.FindByMsgID(ctx, sdkAppID, msgID)
	if err != nil {
		s.log.Error("c2c force revoke find failed", "sdk_app_id", sdkAppID, "msg_id", msgID, "err", err)
		return nil, errcode.Internal
	}
	if msg == nil {
		return nil, errcode.C2CMsgNotFound
	}
	if msg.Status == statusRevoked && msg.RevokedAt != nil {
		return &RevokeResp{
			MsgID:     msg.MsgID,
			MsgSeq:    msg.MsgSeq,
			Peer:      msg.ToID,
			RevokedAt: *msg.RevokedAt,
			Duplicate: true,
		}, errcode.OK
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	affected, err := s.store.MarkRevoked(ctx, sdkAppID, msg.MsgID, now)
	if err != nil {
		s.log.Error("c2c force revoke update failed", "sdk_app_id", sdkAppID, "msg_id", msg.MsgID, "err", err)
		return nil, errcode.Internal
	}
	if affected == 0 {
		return &RevokeResp{MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, Peer: msg.ToID, RevokedAt: now, Duplicate: true}, errcode.OK
	}
	pushID := fmt.Sprintf("p_frev_%s", msg.MsgID)
	s.pusher.PushToUser(sdkAppID, msg.ToID, "push.c2c.revoke", pushID+"_to", map[string]any{
		"msg_id": msg.MsgID, "msg_seq": msg.MsgSeq, "from_id": msg.FromID, "to_id": msg.ToID, "peer": msg.FromID, "revoked_at": now,
	})
	s.pusher.PushToUser(sdkAppID, msg.FromID, "push.c2c.revoke", pushID+"_from", map[string]any{
		"msg_id": msg.MsgID, "msg_seq": msg.MsgSeq, "from_id": msg.FromID, "to_id": msg.ToID, "peer": msg.ToID, "revoked_at": now,
	})
	if s.conv != nil {
		_ = s.conv.OnC2CRevoked(ctx, C2CRevokedEvent{
			SDKAppID: sdkAppID, FromID: msg.FromID, ToID: msg.ToID, MsgID: msg.MsgID,
			MsgSeq: msg.MsgSeq, MsgType: msg.MsgType, Content: msg.Content, RevokedAt: now,
		})
	}
	for _, hook := range s.afterRevoke {
		hook.OnC2CAfterRevoke(ctx, AfterRevokeEvent{
			SDKAppID: sdkAppID, MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, FromID: msg.FromID,
			ToID: msg.ToID, RevokedAt: now, BridgeOrigin: bridgeOrigin,
		})
	}
	s.metrics.C2CRevokeOK.Add(1)
	return &RevokeResp{MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, Peer: msg.ToID, RevokedAt: now}, errcode.OK
}

// QueryHistory 供 Admin REST 查询单聊历史消息（按 conv_key 升序分页）。
func (s *Service) QueryHistory(ctx context.Context, sdkAppID, convKey string, startSeq int64, limit int) ([]RoamMsg, bool, int) {
	if convKey == "" || startSeq < 0 {
		return nil, false, errcode.C2CInvalidParam
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > s.cfg.C2C.MaxRoamCount {
		limit = s.cfg.C2C.MaxRoamCount
	}
	msgs, err := s.store.ListByConvSeq(ctx, sdkAppID, convKey, startSeq, limit, RoamNewer)
	if err != nil {
		s.log.Error("c2c admin query history failed", "sdk_app_id", sdkAppID, "conv_key", convKey, "err", err)
		return nil, false, errcode.Internal
	}
	hasMore := len(msgs) > limit
	if hasMore {
		msgs = msgs[:limit]
	}
	items := make([]RoamMsg, 0, len(msgs))
	for _, m := range msgs {
		items = append(items, RoamMsg{
			MsgID: m.MsgID, ClientMsgID: m.ClientMsgID, FromID: m.FromID, ToID: m.ToID,
			MsgSeq: m.MsgSeq, MsgType: m.MsgType, Content: m.Content, Status: m.Status,
			CreatedAt: m.CreatedAt, RevokedAt: m.RevokedAt,
		})
	}
	return items, hasMore, errcode.OK
}

// ReadReq 表示客户端 c2c.read 命令的请求体。
type ReadReq struct {
	Peer    string `json:"peer"`
	ReadSeq int64  `json:"read_seq"`
}

// ReadResp 表示服务端对 c2c.read 命令的响应体。
type ReadResp struct {
	Peer    string `json:"peer"`
	ReadSeq int64  `json:"read_seq"`
}

// Read 上报单聊已读游标：单调推进 Redis 游标并向对端下行 push.c2c.read；
// 游标实际推进时联动会话未读清零与 MySQL 镜像。
func (s *Service) Read(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req ReadReq
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.C2CReadFail.Add(1)
		return nil, errcode.C2CInvalidParam
	}
	if req.Peer == "" || strings.Contains(req.Peer, ":") || req.Peer == userID {
		s.metrics.C2CReadFail.Add(1)
		return nil, errcode.C2CInvalidParam
	}
	if req.ReadSeq <= 0 || req.ReadSeq > math.MaxInt64/2 {
		s.metrics.C2CReadFail.Add(1)
		return nil, errcode.C2CInvalidParam
	}

	oldSeq, err := s.store.GetReadSeq(ctx, sdkAppID, userID, req.Peer)
	if err != nil {
		s.log.Error("c2c read get failed", "sdk_app_id", sdkAppID, "user", userID, "peer", req.Peer, "err", err)
		s.metrics.C2CReadFail.Add(1)
		return nil, errcode.Internal
	}

	finalSeq, err := s.store.AdvanceReadSeq(ctx, sdkAppID, userID, req.Peer, req.ReadSeq, s.cfg.C2C.ReadCursorTTL)
	if err != nil {
		s.log.Error("c2c read advance failed", "sdk_app_id", sdkAppID, "user", userID, "peer", req.Peer, "err", err)
		s.metrics.C2CReadFail.Add(1)
		return nil, errcode.Internal
	}

	// 仅在游标实际推进时通知对端，避免重复上报打扰。
	if finalSeq > oldSeq {
		pushBody := map[string]any{
			"from_id":  userID,
			"peer":     userID,
			"read_seq": finalSeq,
		}
		n := s.pusher.PushToUser(sdkAppID, req.Peer, "push.c2c.read", fmt.Sprintf("p_read_%s_%s_%d", userID, req.Peer, finalSeq), pushBody)
		s.log.Info("c2c.read",
			"sdk_app_id", sdkAppID,
			"user", userID,
			"peer", req.Peer,
			"read_seq", finalSeq,
			"pushed", n,
		)
		if s.conv != nil {
			if err := s.conv.OnC2CRead(ctx, C2CReadEvent{
				SDKAppID: sdkAppID,
				UserID:   userID,
				PeerID:   req.Peer,
				ReadSeq:  finalSeq,
			}); err != nil {
				s.log.Warn("c2c conversation hook on read failed",
					"sdk_app_id", sdkAppID, "user", userID, "peer", req.Peer, "err", err)
			}
		}
	}

	s.metrics.C2CReadOK.Add(1)
	return &ReadResp{Peer: req.Peer, ReadSeq: finalSeq}, errcode.OK
}
