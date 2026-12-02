package group

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"im/internal/config"
	"im/internal/pkg/errcode"
)

type groupDefaults struct {
	maxMember  int
	applyMode  string
	inviteMode string
}

func groupTypeDefaults(gType string, cfg *config.Config) (groupDefaults, bool) {
	switch gType {
	case TypeWork:
		return groupDefaults{maxMember: cfg.Group.MaxMember, applyMode: ApplyModeFree, inviteMode: InviteModeMember}, true
	case TypePublic:
		return groupDefaults{maxMember: cfg.Group.MaxMemberPublic, applyMode: ApplyModeNeedApprove, inviteMode: InviteModeMember}, true
	case TypeMeeting:
		return groupDefaults{maxMember: cfg.Group.MaxMemberMeeting, applyMode: ApplyModeFree, inviteMode: InviteModeMember}, true
	case TypeAVChatRoom:
		return groupDefaults{maxMember: cfg.Group.MaxMemberAVChatRoom, applyMode: ApplyModeFree, inviteMode: InviteModeAdminOnly}, true
	default:
		return groupDefaults{}, false
	}
}

func isOwnerOrAdmin(role string) bool {
	return role == RoleOwner || role == RoleAdmin
}

// Apply 处理 group.apply：Public 写审批申请；Meeting/AVChatRoom 免审直入；Work 不支持。
func (s *Service) Apply(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		GroupID string `json:"group_id"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &req); err != nil || !validGroupID(req.GroupID) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	msg := strings.TrimSpace(req.Message)
	if len(msg) > 256 {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	g, code := s.requireActiveGroup(ctx, sdkAppID, req.GroupID)
	if code != errcode.OK {
		s.metrics.GroupMutateFail.Add(1)
		return nil, code
	}
	exist, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, userID)
	if err != nil {
		s.log.Error("group.apply get member failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if exist != nil {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupAlreadyMember
	}
	switch g.Type {
	case TypeWork:
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupTypeNotSupported
	case TypePublic:
		return s.applyPublic(ctx, sdkAppID, userID, g, msg)
	case TypeMeeting, TypeAVChatRoom:
		return s.joinDirect(ctx, sdkAppID, userID, g)
	default:
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupTypeNotSupported
	}
}

func (s *Service) applyPublic(ctx context.Context, sdkAppID, userID string, g *Group, message string) (any, int) {
	pending, err := s.store.FindPendingJoinRequest(ctx, sdkAppID, g.GroupID, userID)
	if err != nil {
		s.log.Error("group.apply find pending failed", "sdk_app_id", sdkAppID, "group_id", g.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if pending != nil {
		s.metrics.GroupMutateOK.Add(1)
		return map[string]any{
			"group_id":   g.GroupID,
			"request_id": pending.RequestID,
			"status":     JoinPending,
			"duplicate":  true,
		}, errcode.OK
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	jr := &JoinRequest{
		SDKAppID:  sdkAppID,
		RequestID: "gjr_" + uuid.NewString(),
		GroupID:   g.GroupID,
		FromID:    userID,
		Message:   message,
		Status:    JoinPending,
		ExpireAt:  now.Add(s.cfg.Group.JoinRequestTTL),
		CreatedAt: now,
	}
	if err := s.store.CreateJoinRequest(ctx, jr); err != nil {
		s.log.Error("group.apply create failed", "sdk_app_id", sdkAppID, "group_id", g.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	admins, _ := s.store.ListAdminIDs(ctx, sdkAppID, g.GroupID)
	s.pushTipsToMembers(sdkAppID, admins, g.GroupID, "join_request", map[string]any{
		"group_id":   g.GroupID,
		"request_id": jr.RequestID,
		"from_id":    userID,
		"message":    message,
	})
	s.metrics.GroupMutateOK.Add(1)
	return map[string]any{
		"group_id":   g.GroupID,
		"request_id": jr.RequestID,
		"status":     JoinPending,
	}, errcode.OK
}

func (s *Service) joinDirect(ctx context.Context, sdkAppID, userID string, g *Group) (any, int) {
	count, err := s.store.CountMembers(ctx, sdkAppID, g.GroupID)
	if err != nil {
		s.log.Error("group.apply count failed", "sdk_app_id", sdkAppID, "group_id", g.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if count >= g.MaxMember {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupMemberFull
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := s.store.AddMembers(ctx, []*Member{{
		SDKAppID: sdkAppID,
		GroupID:  g.GroupID,
		UserID:   userID,
		Role:     RoleMember,
		JoinTime: now,
	}}); err != nil {
		if errors.Is(err, ErrDuplicateKey) {
			s.metrics.GroupMutateFail.Add(1)
			return nil, errcode.GroupAlreadyMember
		}
		s.log.Error("group.apply join failed", "sdk_app_id", sdkAppID, "group_id", g.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	memberIDs, _ := s.store.ListMemberIDs(ctx, sdkAppID, g.GroupID)
	s.emitTips(ctx, sdkAppID, g.GroupID, userID, map[string]any{
		"tip_type": "join",
		"user_id":  userID,
	})
	s.pushTipsToMembers(sdkAppID, memberIDs, g.GroupID, "join", map[string]any{
		"group_id": g.GroupID,
		"user_id":  userID,
	})
	s.metrics.GroupMutateOK.Add(1)
	return map[string]any{
		"group_id":     g.GroupID,
		"status":       "joined",
		"member_count": count + 1,
	}, errcode.OK
}

// Approve 处理 group.approve：Owner/Admin 同意或拒绝 Public 入群申请。
func (s *Service) Approve(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		RequestID string `json:"request_id"`
		Action    string `json:"action"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	requestID := strings.TrimSpace(req.RequestID)
	action := strings.TrimSpace(req.Action)
	if requestID == "" || strings.Contains(requestID, ":") || (action != "accept" && action != "reject") {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	jr, err := s.store.GetJoinRequest(ctx, sdkAppID, requestID)
	if err != nil {
		s.log.Error("group.approve get request failed", "sdk_app_id", sdkAppID, "request_id", requestID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if jr == nil || jr.Status != JoinPending {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupJoinRequestNotFound
	}
	if time.Now().UTC().After(jr.ExpireAt) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupJoinRequestNotFound
	}
	g, code := s.requireActiveGroup(ctx, sdkAppID, jr.GroupID)
	if code != errcode.OK {
		s.metrics.GroupMutateFail.Add(1)
		return nil, code
	}
	if g.Type != TypePublic {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupTypeNotSupported
	}
	op, err := s.store.GetMember(ctx, sdkAppID, jr.GroupID, userID)
	if err != nil {
		s.log.Error("group.approve get operator failed", "sdk_app_id", sdkAppID, "group_id", jr.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if op == nil || !isOwnerOrAdmin(op.Role) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupJoinRequestDenied
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	if action == "reject" {
		ok, err := s.store.RejectJoinRequest(ctx, sdkAppID, requestID, userID, now)
		if err != nil {
			s.log.Error("group.approve reject failed", "sdk_app_id", sdkAppID, "request_id", requestID, "err", err)
			s.metrics.GroupMutateFail.Add(1)
			return nil, errcode.Internal
		}
		if !ok {
			s.metrics.GroupMutateFail.Add(1)
			return nil, errcode.GroupJoinRequestNotFound
		}
		s.pushTipsToMembers(sdkAppID, []string{jr.FromID}, jr.GroupID, "join_reject", map[string]any{
			"group_id":    jr.GroupID,
			"request_id":  requestID,
			"operator_id": userID,
		})
		s.metrics.GroupMutateOK.Add(1)
		return map[string]any{
			"request_id": requestID,
			"group_id":   jr.GroupID,
			"status":     JoinRejected,
		}, errcode.OK
	}

	count, err := s.store.CountMembers(ctx, sdkAppID, jr.GroupID)
	if err != nil {
		s.log.Error("group.approve count failed", "sdk_app_id", sdkAppID, "group_id", jr.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if count >= g.MaxMember {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupMemberFull
	}
	member := &Member{
		SDKAppID: sdkAppID,
		GroupID:  jr.GroupID,
		UserID:   jr.FromID,
		Role:     RoleMember,
		JoinTime: now,
	}
	accepted, ok, err := s.store.AcceptJoinRequest(ctx, sdkAppID, requestID, userID, member, now)
	if err != nil {
		if errors.Is(err, ErrDuplicateKey) {
			s.metrics.GroupMutateFail.Add(1)
			return nil, errcode.GroupAlreadyMember
		}
		s.log.Error("group.approve accept failed", "sdk_app_id", sdkAppID, "request_id", requestID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if !ok || accepted == nil {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupJoinRequestNotFound
	}
	memberIDs, _ := s.store.ListMemberIDs(ctx, sdkAppID, jr.GroupID)
	s.emitTips(ctx, sdkAppID, jr.GroupID, userID, map[string]any{
		"tip_type":    "join",
		"operator_id": userID,
		"user_id":     jr.FromID,
	})
	s.pushTipsToMembers(sdkAppID, memberIDs, jr.GroupID, "join", map[string]any{
		"group_id":    jr.GroupID,
		"operator_id": userID,
		"user_id":     jr.FromID,
	})
	s.metrics.GroupMutateOK.Add(1)
	return map[string]any{
		"request_id":   requestID,
		"group_id":     jr.GroupID,
		"status":       JoinAccepted,
		"member_count": count + 1,
	}, errcode.OK
}
