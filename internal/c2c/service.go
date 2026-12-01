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

	maxClientMsgIDBytes = 128
)

// Pusher 定义业务层向在线用户下行推送的最小抽象，由接入层（gateway）实现。
type Pusher interface {
	// PushToUser 向指定租户下目标用户的在线连接投递下行帧，返回成功入队的连接数。
	// 实现方必须保证非阻塞，遇到慢连接时直接丢弃。
	PushToUser(sdkAppID, userID, cmd, pushID string, body any) int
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
// TODO(S4): 撤回后刷新会话摘要，并按配置决定是否回退未读。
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
	s.metrics.C2CRevokeOK.Add(1)
	return &RevokeResp{MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, Peer: peer, RevokedAt: now}, errcode.OK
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

// Read 上报单聊已读游标：单调推进 Redis 游标并向对端下行 push.c2c.read。
// TODO(S4): 联动清理会话未读并写 MySQL conversations 镜像。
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
	}

	s.metrics.C2CReadOK.Add(1)
	return &ReadResp{Peer: req.Peer, ReadSeq: finalSeq}, errcode.OK
}
