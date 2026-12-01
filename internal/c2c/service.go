// Package c2c 实现单聊（C2C）消息发送、幂等去重、持久化及在线推送编排。
package c2c

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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

	maxClientMsgIDBytes = 128
)

// Pusher 定义业务层向在线用户下行推送的最小抽象，由接入层（gateway）实现。
type Pusher interface {
	// PushToUser 向指定租户下目标用户的在线连接投递下行帧，返回成功入队的连接数。
	// 实现方必须保证非阻塞，遇到慢连接时直接丢弃。
	PushToUser(sdkAppID, userID, cmd, pushID string, body any) int
}

// MessageStore 定义单聊服务依赖的最小持久化与幂等存储接口。
type MessageStore interface {
	GetIdem(ctx context.Context, sdkAppID, fromID, toID, clientMsgID string) (*IdemResult, error)
	SetIdem(ctx context.Context, sdkAppID, fromID, toID, clientMsgID string, res IdemResult, ttl time.Duration) error
	FindByClientMsgID(ctx context.Context, sdkAppID, fromID, toID, clientMsgID string) (*Message, error)
	NextSeq(ctx context.Context, sdkAppID, convKey string) (int64, error)
	Insert(ctx context.Context, msg *Message) error
}

// Service 编排单聊消息核心业务流程。
type Service struct {
	cfg     *config.Config
	store   MessageStore
	pusher  Pusher
	log     *slog.Logger
	metrics *metrics.Counters
}

// New 创建单聊业务服务实例。
func New(cfg *config.Config, store MessageStore, pusher Pusher, log *slog.Logger, m *metrics.Counters) *Service {
	return &Service{cfg: cfg, store: store, pusher: pusher, log: log, metrics: m}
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

// Send 处理单聊消息发送请求：执行参数校验、client_msg_id 幂等去重、分配会话 seq、
// 持久化至 MySQL 并触发在线推送。
// 返回响应体及 internal/pkg/errcode 中定义的业务错误码；重复发送返回 errcode.OK 并标记 Duplicate。
func (s *Service) Send(ctx context.Context, sdkAppID, fromID string, body json.RawMessage) (any, int) {
	var req SendReq
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.C2CSendFail.Add(1)
		return nil, errcode.C2CInvalidParam
	}
	if code := s.validateSendReq(fromID, &req); code != errcode.OK {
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

	// 4. 在线推送给接收方
	// TODO(S9): 跨节点推送与离线推送需改为投递 MQ im.msg.push，当前仅推本机 Hub。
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
	n := s.pusher.PushToUser(sdkAppID, req.To, "push.c2c.msg", fmt.Sprintf("p_%s", msg.MsgID), pushBody)
	s.log.Info("c2c.send",
		"sdk_app_id", sdkAppID,
		"from", fromID,
		"to", req.To,
		"msg_id", msg.MsgID,
		"seq", msg.MsgSeq,
		"pushed", n,
	)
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
	if req.Type != MsgText {
		return errcode.C2CNotSupported
	}
	text, ok := req.Content["text"].(string)
	if !ok || len(text) == 0 || len(text) > s.cfg.C2C.MaxTextBytes {
		return errcode.C2CInvalidParam
	}
	return errcode.OK
}
