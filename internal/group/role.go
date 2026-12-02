package group

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"im/internal/pkg/errcode"
)

// RoleSet 处理 group.role.set：仅群主可将成员设为 Admin 或降为 Member。
func (s *Service) RoleSet(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		GroupID string `json:"group_id"`
		UserID  string `json:"user_id"`
		Role    string `json:"role"`
	}
	if err := json.Unmarshal(body, &req); err != nil || !validGroupID(req.GroupID) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	target := strings.TrimSpace(req.UserID)
	role := strings.TrimSpace(req.Role)
	if target == "" || strings.Contains(target, ":") || target == userID || (role != RoleAdmin && role != RoleMember) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	g, code := s.requireActiveGroup(ctx, sdkAppID, req.GroupID)
	if code != errcode.OK {
		s.metrics.GroupMutateFail.Add(1)
		return nil, code
	}
	if g.Type == TypeAVChatRoom {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupTypeNotSupported
	}
	if g.OwnerID != userID {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupPermissionDenied
	}
	targetMember, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, target)
	if err != nil {
		s.log.Error("group.role.set get target failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if targetMember == nil {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupNotMember
	}
	if targetMember.Role == RoleOwner {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupPermissionDenied
	}
	if _, err := s.store.SetMemberRole(ctx, sdkAppID, req.GroupID, target, role); err != nil {
		s.log.Error("group.role.set failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	memberIDs, _ := s.store.ListMemberIDs(ctx, sdkAppID, req.GroupID)
	s.pushTipsToMembers(sdkAppID, memberIDs, req.GroupID, "role_set", map[string]any{
		"group_id":    req.GroupID,
		"operator_id": userID,
		"user_id":     target,
		"role":        role,
	})
	s.metrics.GroupMutateOK.Add(1)
	return map[string]any{
		"group_id": req.GroupID,
		"user_id":  target,
		"role":     role,
	}, errcode.OK
}

// Transfer 处理 group.transfer：群主转让给现有成员。
func (s *Service) Transfer(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		GroupID    string `json:"group_id"`
		NewOwnerID string `json:"new_owner_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil || !validGroupID(req.GroupID) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	newOwner := strings.TrimSpace(req.NewOwnerID)
	if newOwner == "" || strings.Contains(newOwner, ":") || newOwner == userID {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	g, code := s.requireActiveGroup(ctx, sdkAppID, req.GroupID)
	if code != errcode.OK {
		s.metrics.GroupMutateFail.Add(1)
		return nil, code
	}
	if g.OwnerID != userID {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupPermissionDenied
	}
	target, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, newOwner)
	if err != nil {
		s.log.Error("group.transfer get target failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if target == nil {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupNotMember
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := s.store.TransferOwner(ctx, sdkAppID, req.GroupID, userID, newOwner, now); err != nil {
		s.log.Error("group.transfer failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	memberIDs, _ := s.store.ListMemberIDs(ctx, sdkAppID, req.GroupID)
	s.pushTipsToMembers(sdkAppID, memberIDs, req.GroupID, "transfer", map[string]any{
		"group_id":     req.GroupID,
		"operator_id":  userID,
		"new_owner_id": newOwner,
	})
	s.metrics.GroupMutateOK.Add(1)
	return map[string]any{
		"group_id":     req.GroupID,
		"new_owner_id": newOwner,
	}, errcode.OK
}
