// Package avsignal 提供音视频通话信令状态机与媒体面 Token 签发（S12）。
package avsignal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

// Pusher 定义向在线用户投递信令下行的最小接口。
type Pusher interface {
	PushToUser(sdkAppID, userID, cmd, pushID string, body any) int
}

// OtherConnPusher 定义排除指定连接的多端推送能力。
type OtherConnPusher interface {
	PushToUserExcept(sdkAppID, userID, excludeConnID, cmd, pushID string, body any) int
}

// RelationGuard 定义呼叫权限校验（黑名单 / 好友）。
type RelationGuard interface {
	IsBlocked(ctx context.Context, sdkAppID, fromID, toID string) (bool, error)
	IsFriend(ctx context.Context, sdkAppID, userA, userB string) (bool, error)
}

// Service 编排通话信令与媒体适配器。
type Service struct {
	cfg      *config.Config
	store    DataStore
	media    MediaAdapter
	pusher   Pusher
	relation RelationGuard
	log      *slog.Logger
	metrics  *metrics.Counters

	timeoutWG sync.WaitGroup
}

// New 创建音视频信令服务。
func New(cfg *config.Config, store DataStore, media MediaAdapter, pusher Pusher, log *slog.Logger, m *metrics.Counters) *Service {
	if media == nil {
		media = MockAdapter{}
	}
	return &Service{
		cfg:     cfg,
		store:   store,
		media:   media,
		pusher:  pusher,
		log:     log,
		metrics: m,
	}
}

// SetRelationGuard 注入关系链校验（可选；friends_only / 黑名单拦截）。
func (s *Service) SetRelationGuard(g RelationGuard) {
	s.relation = g
}

// Start 启动分布式振铃超时扫描协程。
func (s *Service) Start(ctx context.Context) {
	if !s.cfg.AV.Enabled {
		return
	}
	s.timeoutWG.Add(1)
	go func() {
		defer s.timeoutWG.Done()
		interval := s.cfg.AV.TimeoutScanInterval
		if interval <= 0 {
			interval = time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.scanTimeouts(ctx)
			}
		}
	}()
}

// Wait 等待超时扫描协程退出。
func (s *Service) Wait() {
	s.timeoutWG.Wait()
}

// Invite 处理 av.invite：创建通话、签发主叫 Token、推送被叫。
func (s *Service) Invite(ctx context.Context, sdkAppID, callerID string, body json.RawMessage) (any, int) {
	if !s.cfg.AV.Enabled {
		s.metrics.AVInviteFail.Add(1)
		return nil, errcode.Internal
	}
	var req struct {
		Callees    []string       `json:"callees"`
		MediaType  string         `json:"media_type"`
		TimeoutSec int            `json:"timeout_sec"`
		Extra      map[string]any `json:"extra"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.AVInviteFail.Add(1)
		return nil, errcode.AVInvalidParam
	}
	mediaType := strings.TrimSpace(req.MediaType)
	if mediaType == "" {
		mediaType = MediaTypeVideo
	}
	if mediaType != MediaTypeAudio && mediaType != MediaTypeVideo {
		s.metrics.AVInviteFail.Add(1)
		return nil, errcode.AVInvalidParam
	}
	callees, code := s.normalizeCallees(callerID, req.Callees)
	if code != errcode.OK {
		s.metrics.AVInviteFail.Add(1)
		return nil, code
	}
	timeoutSec := req.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = s.cfg.AV.DefaultTimeoutSec
	}
	if timeoutSec > 300 {
		timeoutSec = 300
	}

	busy, err := s.store.GetUserCall(ctx, sdkAppID, callerID)
	if err != nil {
		s.log.Error("av.invite get caller busy", "sdk_app_id", sdkAppID, "user", callerID, "err", err)
		s.metrics.AVInviteFail.Add(1)
		return nil, errcode.Internal
	}
	if busy != "" {
		s.metrics.AVInviteFail.Add(1)
		return nil, errcode.AVBusy
	}

	for _, peer := range callees {
		if code := s.checkRelation(ctx, sdkAppID, callerID, peer); code != errcode.OK {
			s.metrics.AVInviteFail.Add(1)
			return nil, code
		}
	}

	callID := "call_" + randomHex(16)
	now := time.Now().UTC()
	timeoutAt := now.Add(time.Duration(timeoutSec) * time.Second)

	roomID, err := s.media.CreateRoom(ctx, sdkAppID, map[string]string{
		"call_id":    callID,
		"media_type": mediaType,
		"caller":     callerID,
	})
	if err != nil {
		s.log.Error("av.invite create room", "sdk_app_id", sdkAppID, "err", err)
		s.metrics.AVInviteFail.Add(1)
		return nil, errcode.AVMediaFailed
	}
	token, err := s.media.MintToken(ctx, roomID, callerID, RoleCaller, s.cfg.AV.TokenTTL)
	if err != nil {
		_ = s.media.CloseRoom(ctx, roomID)
		s.log.Error("av.invite mint token", "sdk_app_id", sdkAppID, "err", err)
		s.metrics.AVInviteFail.Add(1)
		return nil, errcode.AVMediaFailed
	}

	parts := []Participant{{
		UserID:    callerID,
		Role:      RoleCaller,
		State:     PartStateAccepted,
		UpdatedAt: now.Format(time.RFC3339Nano),
	}}
	ringingCallees := make([]string, 0, len(callees))
	busyCallees := make([]string, 0)
	for _, peer := range callees {
		peerBusy, err := s.store.GetUserCall(ctx, sdkAppID, peer)
		if err != nil {
			s.log.Error("av.invite get callee busy", "sdk_app_id", sdkAppID, "user", peer, "err", err)
			_ = s.media.CloseRoom(ctx, roomID)
			s.metrics.AVInviteFail.Add(1)
			return nil, errcode.Internal
		}
		st := PartStateRinging
		if peerBusy != "" {
			st = PartStateBusy
			busyCallees = append(busyCallees, peer)
		} else {
			ringingCallees = append(ringingCallees, peer)
		}
		parts = append(parts, Participant{
			UserID:    peer,
			Role:      RoleCallee,
			State:     st,
			UpdatedAt: now.Format(time.RFC3339Nano),
		})
	}

	call := &Call{
		SDKAppID:     sdkAppID,
		CallID:       callID,
		MediaType:    mediaType,
		CallerID:     callerID,
		Callees:      callees,
		Participants: parts,
		State:        CallStateCalling,
		MediaRoomID:  roomID,
		TimeoutSec:   timeoutSec,
		TimeoutAt:    timeoutAt.Format(time.RFC3339Nano),
		Extra:        req.Extra,
		CreatedAt:    now.Format(time.RFC3339Nano),
		UpdatedAt:    now.Format(time.RFC3339Nano),
	}

	// 1v1 或全体被叫忙线：立即失败并回收媒体房。
	if len(ringingCallees) == 0 {
		call.State = CallStateFailed
		call.EndReason = EndReasonBusy
		call.EndedAt = now.Format(time.RFC3339Nano)
		_ = s.media.CloseRoom(ctx, roomID)
		if err := s.persistCreate(ctx, call); err != nil {
			s.log.Error("av.invite persist busy fail", "sdk_app_id", sdkAppID, "call_id", callID, "err", err)
		}
		s.metrics.AVInviteFail.Add(1)
		return nil, errcode.AVBusy
	}

	ttl := s.cfg.AV.CallTTL
	if err := s.store.SaveCall(ctx, call, ttl); err != nil {
		_ = s.media.CloseRoom(ctx, roomID)
		s.log.Error("av.invite save call", "sdk_app_id", sdkAppID, "err", err)
		s.metrics.AVInviteFail.Add(1)
		return nil, errcode.Internal
	}
	if err := s.store.SetUserCall(ctx, sdkAppID, callerID, callID, ttl); err != nil {
		_ = s.rollbackInvite(ctx, call)
		s.log.Error("av.invite set caller busy", "err", err)
		s.metrics.AVInviteFail.Add(1)
		return nil, errcode.Internal
	}
	for _, peer := range ringingCallees {
		if err := s.store.SetUserCall(ctx, sdkAppID, peer, callID, ttl); err != nil {
			_ = s.rollbackInvite(ctx, call)
			s.log.Error("av.invite set callee busy", "user", peer, "err", err)
			s.metrics.AVInviteFail.Add(1)
			return nil, errcode.Internal
		}
		if err := s.store.ScheduleTimeout(ctx, sdkAppID, callID, peer, timeoutAt); err != nil {
			_ = s.rollbackInvite(ctx, call)
			s.log.Error("av.invite schedule timeout", "user", peer, "err", err)
			s.metrics.AVInviteFail.Add(1)
			return nil, errcode.Internal
		}
	}
	if err := s.persistCreate(ctx, call); err != nil {
		_ = s.rollbackInvite(ctx, call)
		s.log.Error("av.invite insert record", "err", err)
		s.metrics.AVInviteFail.Add(1)
		return nil, errcode.Internal
	}

	inviteBody := map[string]any{
		"call_id":     call.CallID,
		"media_type":  call.MediaType,
		"caller":      call.CallerID,
		"callees":     call.Callees,
		"room_id":     call.MediaRoomID,
		"timeout_sec": call.TimeoutSec,
		"timeout_at":  call.TimeoutAt,
		"extra":       call.Extra,
	}
	for _, peer := range ringingCallees {
		s.pusher.PushToUser(sdkAppID, peer, "push.av.invite", "p_av_inv_"+callID+"_"+peer, inviteBody)
	}
	for _, peer := range busyCallees {
		s.pusher.PushToUser(sdkAppID, callerID, "push.av.busy", "p_av_busy_"+callID+"_"+peer, map[string]any{
			"call_id": callID,
			"user_id": peer,
			"state":   CallStateCalling,
		})
	}

	s.metrics.AVInviteOK.Add(1)
	s.log.Info("av.invite ok", "sdk_app_id", sdkAppID, "call_id", callID, "caller", callerID, "callees", len(callees))
	return map[string]any{
		"call_id":     call.CallID,
		"media_type":  call.MediaType,
		"room_id":     call.MediaRoomID,
		"token":       token,
		"timeout_sec": call.TimeoutSec,
		"timeout_at":  call.TimeoutAt,
		"callees":     call.Callees,
	}, errcode.OK
}

// Accept 处理 av.accept：被叫接听并签发 Token。
func (s *Service) Accept(ctx context.Context, sdkAppID, userID, connID string, body json.RawMessage) (any, int) {
	call, code := s.loadMutableCall(ctx, sdkAppID, body)
	if code != errcode.OK {
		s.metrics.AVSignalFail.Add(1)
		return nil, code
	}
	part := call.participant(userID)
	if part == nil || part.Role != RoleCallee {
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVNotParticipant
	}
	if call.State != CallStateCalling && call.State != CallStateActive {
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVStateConflict
	}
	if part.State != PartStateRinging {
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVStateConflict
	}

	token, err := s.media.MintToken(ctx, call.MediaRoomID, userID, RoleCallee, s.cfg.AV.TokenTTL)
	if err != nil {
		s.log.Error("av.accept mint token", "call_id", call.CallID, "err", err)
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVMediaFailed
	}

	now := time.Now().UTC()
	part.State = PartStateAccepted
	part.UpdatedAt = now.Format(time.RFC3339Nano)
	call.State = CallStateActive
	call.UpdatedAt = now.Format(time.RFC3339Nano)
	_ = s.store.RemoveTimeout(ctx, sdkAppID, call.CallID, userID)

	if err := s.store.SaveCall(ctx, call, s.cfg.AV.CallTTL); err != nil {
		s.log.Error("av.accept save", "err", err)
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.Internal
	}
	_ = s.persistUpdate(ctx, call)

	acceptBody := map[string]any{
		"call_id":    call.CallID,
		"user_id":    userID,
		"media_type": call.MediaType,
		"room_id":    call.MediaRoomID,
		"state":      call.State,
	}
	s.pusher.PushToUser(sdkAppID, call.CallerID, "push.av.accepted", "p_av_acc_"+call.CallID, acceptBody)
	if connID != "" {
		if other, ok := s.pusher.(OtherConnPusher); ok {
			other.PushToUserExcept(sdkAppID, userID, connID, "push.av.accepted_by_other", "p_av_acc_other_"+call.CallID, acceptBody)
		}
	}

	s.metrics.AVAcceptOK.Add(1)
	return map[string]any{
		"call_id":    call.CallID,
		"room_id":    call.MediaRoomID,
		"token":      token,
		"media_type": call.MediaType,
		"caller":     call.CallerID,
		"state":      call.State,
	}, errcode.OK
}

// Reject 处理 av.reject。
func (s *Service) Reject(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	call, code := s.loadMutableCall(ctx, sdkAppID, body)
	if code != errcode.OK {
		s.metrics.AVSignalFail.Add(1)
		return nil, code
	}
	part := call.participant(userID)
	if part == nil || part.Role != RoleCallee {
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVNotParticipant
	}
	if call.State != CallStateCalling {
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVStateConflict
	}
	if part.State != PartStateRinging {
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVStateConflict
	}

	now := time.Now().UTC()
	part.State = PartStateRejected
	part.UpdatedAt = now.Format(time.RFC3339Nano)
	call.UpdatedAt = now.Format(time.RFC3339Nano)
	_ = s.store.RemoveTimeout(ctx, sdkAppID, call.CallID, userID)
	_ = s.store.ClearUserCall(ctx, sdkAppID, userID, call.CallID)

	s.pusher.PushToUser(sdkAppID, call.CallerID, "push.av.rejected", "p_av_rej_"+call.CallID+"_"+userID, map[string]any{
		"call_id": call.CallID,
		"user_id": userID,
		"state":   call.State,
	})

	if call.allCalleesTerminal() && !call.anyCalleeAccepted() {
		s.finalizeCall(ctx, call, CallStateFailed, EndReasonReject, now)
	} else if err := s.store.SaveCall(ctx, call, s.cfg.AV.CallTTL); err != nil {
		s.log.Error("av.reject save", "err", err)
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.Internal
	} else {
		_ = s.persistUpdate(ctx, call)
	}

	s.metrics.AVRejectOK.Add(1)
	return map[string]any{"call_id": call.CallID, "state": call.State}, errcode.OK
}

// Cancel 处理 av.cancel：主叫在无人接通前取消。
func (s *Service) Cancel(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	call, code := s.loadMutableCall(ctx, sdkAppID, body)
	if code != errcode.OK {
		s.metrics.AVSignalFail.Add(1)
		return nil, code
	}
	if call.CallerID != userID {
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVPermissionDenied
	}
	if call.State != CallStateCalling {
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVStateConflict
	}
	if call.anyCalleeAccepted() {
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVStateConflict
	}

	now := time.Now().UTC()
	for i := range call.Participants {
		p := &call.Participants[i]
		if p.Role == RoleCallee && p.State == PartStateRinging {
			p.State = PartStateCanceled
			p.UpdatedAt = now.Format(time.RFC3339Nano)
			_ = s.store.RemoveTimeout(ctx, sdkAppID, call.CallID, p.UserID)
			s.pusher.PushToUser(sdkAppID, p.UserID, "push.av.canceled", "p_av_can_"+call.CallID+"_"+p.UserID, map[string]any{
				"call_id": call.CallID,
				"user_id": userID,
				"state":   CallStateCanceled,
			})
		}
	}
	s.finalizeCall(ctx, call, CallStateCanceled, EndReasonCancel, now)
	s.metrics.AVCancelOK.Add(1)
	return map[string]any{"call_id": call.CallID, "state": call.State}, errcode.OK
}

// Hangup 处理 av.hangup：接通后挂断并结束整场通话。
func (s *Service) Hangup(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	call, code := s.loadMutableCall(ctx, sdkAppID, body)
	if code != errcode.OK {
		s.metrics.AVSignalFail.Add(1)
		return nil, code
	}
	part := call.participant(userID)
	if part == nil {
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVNotParticipant
	}
	if call.State != CallStateActive && call.State != CallStateCalling {
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVStateConflict
	}
	// calling 阶段仅主叫可用 cancel；被叫用 reject。此处允许 active 挂断，
	// 以及 active 后任一方挂断。
	if call.State == CallStateCalling {
		s.metrics.AVSignalFail.Add(1)
		return nil, errcode.AVStateConflict
	}

	now := time.Now().UTC()
	part.State = PartStateLeft
	part.UpdatedAt = now.Format(time.RFC3339Nano)

	hangupBody := map[string]any{
		"call_id": call.CallID,
		"user_id": userID,
		"state":   CallStateEnded,
	}
	for _, p := range call.Participants {
		if p.UserID == userID {
			continue
		}
		if p.State == PartStateAccepted || p.State == PartStateJoined || p.State == PartStateRinging {
			s.pusher.PushToUser(sdkAppID, p.UserID, "push.av.hangup", "p_av_hang_"+call.CallID+"_"+p.UserID, hangupBody)
		}
	}
	s.finalizeCall(ctx, call, CallStateEnded, EndReasonHangup, now)
	s.metrics.AVHangupOK.Add(1)
	return map[string]any{"call_id": call.CallID, "state": call.State}, errcode.OK
}

func (s *Service) scanTimeouts(parent context.Context) {
	// 扫描已知配置中的租户；无 secrets 时跳过。
	apps := make([]string, 0, len(s.cfg.Auth.Secrets))
	for appID := range s.cfg.Auth.Secrets {
		apps = append(apps, appID)
	}
	if len(apps) == 0 {
		return
	}
	now := time.Now().UTC()
	for _, sdkAppID := range apps {
		ctx, cancel := context.WithTimeout(parent, 3*time.Second)
		items, err := s.store.PopDueTimeouts(ctx, sdkAppID, now, 64)
		cancel()
		if err != nil {
			if parent.Err() != nil {
				return
			}
			s.log.Warn("av timeout pop failed", "sdk_app_id", sdkAppID, "err", err)
			continue
		}
		for _, it := range items {
			ctx2, cancel2 := context.WithTimeout(parent, 3*time.Second)
			s.applyTimeout(ctx2, sdkAppID, it.CallID, it.UserID, now)
			cancel2()
		}
	}
}

func (s *Service) applyTimeout(ctx context.Context, sdkAppID, callID, userID string, now time.Time) {
	call, err := s.store.GetCall(ctx, sdkAppID, callID)
	if err != nil || call == nil || isTerminalCallState(call.State) {
		return
	}
	part := call.participant(userID)
	if part == nil || part.Role != RoleCallee || part.State != PartStateRinging {
		return
	}
	part.State = PartStateTimeout
	part.UpdatedAt = now.Format(time.RFC3339Nano)
	call.UpdatedAt = now.Format(time.RFC3339Nano)
	_ = s.store.ClearUserCall(ctx, sdkAppID, userID, callID)

	s.pusher.PushToUser(sdkAppID, call.CallerID, "push.av.timeout", "p_av_to_"+callID+"_"+userID, map[string]any{
		"call_id": callID,
		"user_id": userID,
		"state":   call.State,
	})
	s.pusher.PushToUser(sdkAppID, userID, "push.av.timeout", "p_av_to_self_"+callID, map[string]any{
		"call_id": callID,
		"user_id": userID,
		"state":   call.State,
	})

	if call.allCalleesTerminal() && !call.anyCalleeAccepted() {
		s.finalizeCall(ctx, call, CallStateFailed, EndReasonTimeout, now)
	} else {
		_ = s.store.SaveCall(ctx, call, s.cfg.AV.CallTTL)
		_ = s.persistUpdate(ctx, call)
	}
	s.metrics.AVTimeoutOK.Add(1)
}

func (s *Service) finalizeCall(ctx context.Context, call *Call, state, reason string, now time.Time) {
	call.State = state
	call.EndReason = reason
	call.EndedAt = now.Format(time.RFC3339Nano)
	call.UpdatedAt = now.Format(time.RFC3339Nano)

	_ = s.store.ClearUserCall(ctx, call.SDKAppID, call.CallerID, call.CallID)
	for _, p := range call.Participants {
		_ = s.store.ClearUserCall(ctx, call.SDKAppID, p.UserID, call.CallID)
		if p.Role == RoleCallee {
			_ = s.store.RemoveTimeout(ctx, call.SDKAppID, call.CallID, p.UserID)
		}
	}
	if call.MediaRoomID != "" {
		_ = s.media.CloseRoom(ctx, call.MediaRoomID)
	}
	_ = s.store.DeleteCall(ctx, call.SDKAppID, call.CallID)
	_ = s.persistUpdate(ctx, call)
	s.log.Info("av call finalized",
		"sdk_app_id", call.SDKAppID,
		"call_id", call.CallID,
		"state", state,
		"reason", reason,
	)
}

func (s *Service) rollbackInvite(ctx context.Context, call *Call) error {
	_ = s.store.ClearUserCall(ctx, call.SDKAppID, call.CallerID, call.CallID)
	for _, p := range call.Participants {
		_ = s.store.ClearUserCall(ctx, call.SDKAppID, p.UserID, call.CallID)
		if p.Role == RoleCallee {
			_ = s.store.RemoveTimeout(ctx, call.SDKAppID, call.CallID, p.UserID)
		}
	}
	_ = s.store.DeleteCall(ctx, call.SDKAppID, call.CallID)
	if call.MediaRoomID != "" {
		_ = s.media.CloseRoom(ctx, call.MediaRoomID)
	}
	return nil
}

func (s *Service) persistCreate(ctx context.Context, call *Call) error {
	rec, err := callToRecord(call)
	if err != nil {
		return err
	}
	return s.store.InsertCallRecord(ctx, rec)
}

func (s *Service) persistUpdate(ctx context.Context, call *Call) error {
	rec, err := callToRecord(call)
	if err != nil {
		return err
	}
	if err := s.store.UpdateCallRecord(ctx, rec); err != nil {
		s.log.Warn("av persist update", "call_id", call.CallID, "err", err)
		return err
	}
	return nil
}

func (s *Service) loadMutableCall(ctx context.Context, sdkAppID string, body json.RawMessage) (*Call, int) {
	if !s.cfg.AV.Enabled {
		return nil, errcode.Internal
	}
	var req struct {
		CallID string `json:"call_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil || strings.TrimSpace(req.CallID) == "" {
		return nil, errcode.AVInvalidParam
	}
	call, err := s.store.GetCall(ctx, sdkAppID, strings.TrimSpace(req.CallID))
	if err != nil {
		s.log.Error("av get call", "sdk_app_id", sdkAppID, "call_id", req.CallID, "err", err)
		return nil, errcode.Internal
	}
	if call == nil || isTerminalCallState(call.State) {
		return nil, errcode.AVCallNotFound
	}
	return call, errcode.OK
}

func (s *Service) normalizeCallees(callerID string, raw []string) ([]string, int) {
	if len(raw) == 0 {
		return nil, errcode.AVInvalidParam
	}
	max := s.cfg.AV.MaxCallees
	if max <= 0 {
		max = 9
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, c := range raw {
		uid := strings.TrimSpace(c)
		if uid == "" || uid == callerID {
			continue
		}
		if strings.Contains(uid, ":") {
			return nil, errcode.AVInvalidParam
		}
		if _, ok := seen[uid]; ok {
			continue
		}
		seen[uid] = struct{}{}
		out = append(out, uid)
	}
	if len(out) == 0 {
		return nil, errcode.AVInvalidParam
	}
	if len(out) > max {
		return nil, errcode.AVInvalidParam
	}
	return out, errcode.OK
}

func (s *Service) checkRelation(ctx context.Context, sdkAppID, fromID, toID string) int {
	if s.relation == nil {
		return errcode.OK
	}
	blocked, err := s.relation.IsBlocked(ctx, sdkAppID, fromID, toID)
	if err != nil {
		s.log.Error("av check blocked", "err", err)
		return errcode.Internal
	}
	if blocked {
		return errcode.AVPermissionDenied
	}
	if !s.cfg.AV.FriendsOnly {
		return errcode.OK
	}
	ok, err := s.relation.IsFriend(ctx, sdkAppID, fromID, toID)
	if err != nil {
		s.log.Error("av check friend", "err", err)
		return errcode.Internal
	}
	if !ok {
		return errcode.AVFriendsOnly
	}
	return errcode.OK
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UTC().UnixNano())
	}
	return hex.EncodeToString(b)
}
