package moderation

import (
	"context"
	"fmt"

	"im/internal/pkg/errcode"
)

// CheckC2CSend 实现 c2c.ModerationChecker：同步审核单聊发送。
func (s *Service) CheckC2CSend(ctx context.Context, sdkAppID, fromID, toID string, msgType int, content map[string]any) (map[string]any, int) {
	dec, code := s.CheckSend(ctx, CheckInput{
		SDKAppID: sdkAppID,
		ChatType: chatTypeC2C,
		FromID:   fromID,
		TargetID: toID,
		MsgType:  msgType,
		Content:  content,
	})
	if code != errcode.OK {
		return nil, code
	}
	if dec != nil && dec.Action == actionReplace && dec.Content != nil {
		return dec.Content, errcode.OK
	}
	return nil, errcode.OK
}

// PublishC2CAudit 实现 c2c.ModerationChecker：投递单聊异步审核。
func (s *Service) PublishC2CAudit(ctx context.Context, sdkAppID, msgID, fromID, toID string, msgType int, content map[string]any) error {
	return s.PublishAudit(ctx, CheckInput{
		SDKAppID: sdkAppID,
		ChatType: chatTypeC2C,
		MsgID:    msgID,
		FromID:   fromID,
		TargetID: toID,
		MsgType:  msgType,
		Content:  content,
	})
}

// CheckGroupSend 实现 group.ModerationChecker：同步审核群发送。
func (s *Service) CheckGroupSend(ctx context.Context, sdkAppID, fromID, groupID string, msgType int, content map[string]any) (map[string]any, int) {
	dec, code := s.CheckSend(ctx, CheckInput{
		SDKAppID: sdkAppID,
		ChatType: chatTypeGroup,
		FromID:   fromID,
		TargetID: groupID,
		MsgType:  msgType,
		Content:  content,
	})
	if code != errcode.OK {
		return nil, code
	}
	if dec != nil && dec.Action == actionReplace && dec.Content != nil {
		return dec.Content, errcode.OK
	}
	return nil, errcode.OK
}

// PublishGroupAudit 实现 group.ModerationChecker：投递群异步审核。
func (s *Service) PublishGroupAudit(ctx context.Context, sdkAppID, msgID, fromID, groupID string, msgType int, content map[string]any) error {
	return s.PublishAudit(ctx, CheckInput{
		SDKAppID: sdkAppID,
		ChatType: chatTypeGroup,
		MsgID:    msgID,
		FromID:   fromID,
		TargetID: groupID,
		MsgType:  msgType,
		Content:  content,
	})
}

// FuncRevoker 用闭包适配各领域 ForceRevoke，避免跨包具体返回类型耦合。
type FuncRevoker struct {
	C2C   func(ctx context.Context, sdkAppID, msgID string) error
	Group func(ctx context.Context, sdkAppID, msgID string) error
}

// ForceRevokeC2C 实现 MessageRevoker。
func (r FuncRevoker) ForceRevokeC2C(ctx context.Context, sdkAppID, msgID string) error {
	if r.C2C == nil {
		return fmt.Errorf("c2c revoker not configured")
	}
	return r.C2C(ctx, sdkAppID, msgID)
}

// ForceRevokeGroup 实现 MessageRevoker。
func (r FuncRevoker) ForceRevokeGroup(ctx context.Context, sdkAppID, msgID string) error {
	if r.Group == nil {
		return fmt.Errorf("group revoker not configured")
	}
	return r.Group(ctx, sdkAppID, msgID)
}
