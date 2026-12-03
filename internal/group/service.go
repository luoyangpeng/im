// Package group 实现群聊：Work/Public/Meeting/AVChatRoom 多类型入退群、审批、角色、消息发送与漫游/撤回/已读、小群写扩散推送。
package group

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
	// MsgText 文本消息。
	MsgText = 1
	// MsgImage 图片消息。
	MsgImage = 2
	// MsgSound 语音消息。
	MsgSound = 3
	// MsgVideo 视频消息。
	MsgVideo = 4
	// MsgFile 文件消息。
	MsgFile = 5
	// MsgLocation 位置消息。
	MsgLocation = 6
	// MsgFace 表情消息。
	MsgFace = 7
	// MsgCustom 自定义消息。
	MsgCustom = 8
	// MsgGroupTips 群系统提示消息。
	MsgGroupTips = 9

	maxClientMsgIDBytes = 128
	maxGroupNameBytes   = 128
	defaultListLimit    = 50
)

type senderConnCtxKey struct{}

// WithSenderConnID 将发起请求的连接 ID 写入上下文，用于发送方多端回显排除本端。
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

// Pusher 定义业务层向在线用户下行推送的最小抽象。
type Pusher interface {
	PushToUser(sdkAppID, userID, cmd, pushID string, body any) int
}

// OtherConnPusher 定义可选的多端回显接口。
type OtherConnPusher interface {
	PushToUserExcept(sdkAppID, userID, excludeConnID, cmd, pushID string, body any) int
}

// GroupSentEvent 表示群消息首次落库成功后的会话联动事件。
type GroupSentEvent struct {
	SDKAppID  string
	GroupID   string
	FromID    string
	MsgID     string
	MsgSeq    int64
	MsgType   int
	Content   map[string]any
	Status    string
	CreatedAt time.Time
	MemberIDs []string
}

// GroupReadEvent 表示群已读游标推进后的会话联动事件。
type GroupReadEvent struct {
	SDKAppID string
	UserID   string
	GroupID  string
	ReadSeq  int64
}

// GroupRevokedEvent 表示群撤回成功后的会话联动事件。
type GroupRevokedEvent struct {
	SDKAppID  string
	GroupID   string
	FromID    string
	MsgID     string
	MsgSeq    int64
	MsgType   int
	Content   map[string]any
	RevokedAt time.Time
	MemberIDs []string
}

// ConversationHook 定义群成功路径对会话域的最小联动接口。
type ConversationHook interface {
	OnGroupSent(ctx context.Context, ev GroupSentEvent) error
	OnGroupRead(ctx context.Context, ev GroupReadEvent) error
	OnGroupRevoked(ctx context.Context, ev GroupRevokedEvent) error
}

// ModerationChecker 定义群发送前同步审核与落库后异步送审的最小接口（S11）。
// CheckGroupSend 返回替换后的 content（无替换则为 nil）与业务错误码。
type ModerationChecker interface {
	CheckGroupSend(ctx context.Context, sdkAppID, fromID, groupID string, msgType int, content map[string]any) (map[string]any, int)
	PublishGroupAudit(ctx context.Context, sdkAppID, msgID, fromID, groupID string, msgType int, content map[string]any) error
}

// DataStore 定义群服务依赖的最小存储接口，便于单测替换。
type DataStore interface {
	CreateGroup(ctx context.Context, g *Group, members []*Member) error
	GetGroup(ctx context.Context, sdkAppID, groupID string) (*Group, error)
	DismissGroup(ctx context.Context, sdkAppID, groupID string, now time.Time) (int64, error)
	AddMembers(ctx context.Context, members []*Member) error
	RemoveMember(ctx context.Context, sdkAppID, groupID, userID string) (int64, error)
	GetMember(ctx context.Context, sdkAppID, groupID, userID string) (*Member, error)
	CountMembers(ctx context.Context, sdkAppID, groupID string) (int, error)
	ListMemberIDs(ctx context.Context, sdkAppID, groupID string) ([]string, error)
	ListMembers(ctx context.Context, sdkAppID, groupID, cursor string, limit int) ([]*Member, error)
	ListUserGroups(ctx context.Context, sdkAppID, userID, cursor string, limit int) ([]*GroupListItem, error)
	ListGroupsByApp(ctx context.Context, sdkAppID string, f AdminListFilter) ([]*GroupListItem, error)
	SetMuteUntil(ctx context.Context, sdkAppID, groupID, userID string, muteUntil int64) (int64, error)
	SetMemberRole(ctx context.Context, sdkAppID, groupID, userID, role string) (int64, error)
	TransferOwner(ctx context.Context, sdkAppID, groupID, oldOwnerID, newOwnerID string, now time.Time) error
	ListAdminIDs(ctx context.Context, sdkAppID, groupID string) ([]string, error)
	CreateJoinRequest(ctx context.Context, req *JoinRequest) error
	GetJoinRequest(ctx context.Context, sdkAppID, requestID string) (*JoinRequest, error)
	FindPendingJoinRequest(ctx context.Context, sdkAppID, groupID, fromID string) (*JoinRequest, error)
	AcceptJoinRequest(ctx context.Context, sdkAppID, requestID, handlerID string, member *Member, now time.Time) (*JoinRequest, bool, error)
	RejectJoinRequest(ctx context.Context, sdkAppID, requestID, handlerID string, now time.Time) (bool, error)
	NextSeq(ctx context.Context, sdkAppID, groupID string) (int64, error)
	InsertMessage(ctx context.Context, msg *Message) error
	FindByClientMsgID(ctx context.Context, sdkAppID, groupID, fromID, clientMsgID string) (*Message, error)
	FindByMsgID(ctx context.Context, sdkAppID, msgID string) (*Message, error)
	ListByGroupSeq(ctx context.Context, sdkAppID, groupID string, lastSeq int64, limit int, direction string) ([]*Message, error)
	MarkRevoked(ctx context.Context, sdkAppID, msgID string, revokedAt time.Time) (int64, error)
	GetIdem(ctx context.Context, sdkAppID, groupID, fromID, clientMsgID string) (*IdemResult, error)
	SetIdem(ctx context.Context, sdkAppID, groupID, fromID, clientMsgID string, res IdemResult, ttl time.Duration) error
}

// Service 编排多类型群核心业务流程。
type Service struct {
	cfg        *config.Config
	store      DataStore
	pusher     Pusher
	conv       ConversationHook
	moderation ModerationChecker
	log        *slog.Logger
	metrics    *metrics.Counters
}

// New 创建群业务服务。
func New(cfg *config.Config, store DataStore, pusher Pusher, log *slog.Logger, m *metrics.Counters) *Service {
	return &Service{cfg: cfg, store: store, pusher: pusher, log: log, metrics: m}
}

// SetConversationHook 注入会话联动钩子。
func (s *Service) SetConversationHook(hook ConversationHook) {
	s.conv = hook
}

// SetModerationChecker 注入内容审核钩子（S11；可为空）。
func (s *Service) SetModerationChecker(m ModerationChecker) {
	s.moderation = m
}

// Create 处理 group.create：按 type 创建群并可选附带初始成员。
func (s *Service) Create(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		Type         string   `json:"type"`
		Name         string   `json:"name"`
		MemberIDs    []string `json:"member_ids"`
		Notification string   `json:"notification"`
		FaceURL      string   `json:"face_url"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.GroupCreateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > maxGroupNameBytes {
		s.metrics.GroupCreateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	gType := strings.TrimSpace(req.Type)
	if gType == "" {
		gType = TypeWork
	}
	defaults, ok := groupTypeDefaults(gType, s.cfg)
	if !ok {
		s.metrics.GroupCreateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	memberIDs, ok := NormalizeUserIDs(req.MemberIDs)
	if !ok {
		s.metrics.GroupCreateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	// 过滤自己与重复；建群附带成员不含群主。
	filtered := make([]string, 0, len(memberIDs))
	for _, id := range memberIDs {
		if id == userID {
			continue
		}
		filtered = append(filtered, id)
	}
	if gType == TypeAVChatRoom && len(filtered) > 0 {
		s.metrics.GroupCreateFail.Add(1)
		return nil, errcode.GroupTypeNotSupported
	}
	if len(filtered) > s.cfg.Group.MaxCreateMembers {
		s.metrics.GroupCreateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	if 1+len(filtered) > defaults.maxMember {
		s.metrics.GroupCreateFail.Add(1)
		return nil, errcode.GroupMemberFull
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	g := &Group{
		SDKAppID:     sdkAppID,
		GroupID:      "g_" + uuid.NewString(),
		Type:         gType,
		Name:         name,
		OwnerID:      userID,
		Notification: strings.TrimSpace(req.Notification),
		FaceURL:      strings.TrimSpace(req.FaceURL),
		MaxMember:    defaults.maxMember,
		ApplyMode:    defaults.applyMode,
		InviteMode:   defaults.inviteMode,
		MsgSeq:       0,
		Status:       statusNormal,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	members := make([]*Member, 0, 1+len(filtered))
	members = append(members, &Member{
		SDKAppID: sdkAppID,
		GroupID:  g.GroupID,
		UserID:   userID,
		Role:     RoleOwner,
		JoinTime: now,
	})
	for _, id := range filtered {
		members = append(members, &Member{
			SDKAppID: sdkAppID,
			GroupID:  g.GroupID,
			UserID:   id,
			Role:     RoleMember,
			JoinTime: now,
		})
	}
	if err := s.store.CreateGroup(ctx, g, members); err != nil {
		s.log.Error("group.create failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.GroupCreateFail.Add(1)
		return nil, errcode.Internal
	}

	tipsContent := map[string]any{
		"tip_type":    "create",
		"operator_id": userID,
		"group_name":  g.Name,
		"group_type":  g.Type,
		"member_ids":  filtered,
	}
	s.emitTips(ctx, sdkAppID, g.GroupID, userID, tipsContent)

	allIDs := make([]string, 0, len(members))
	for _, m := range members {
		allIDs = append(allIDs, m.UserID)
	}
	s.pushTipsToMembers(sdkAppID, allIDs, g.GroupID, "create", map[string]any{
		"group_id":    g.GroupID,
		"name":        g.Name,
		"type":        g.Type,
		"owner_id":    g.OwnerID,
		"operator_id": userID,
		"member_ids":  filtered,
	})

	s.metrics.GroupCreateOK.Add(1)
	return map[string]any{
		"group_id":     g.GroupID,
		"type":         g.Type,
		"name":         g.Name,
		"owner_id":     g.OwnerID,
		"member_count": len(members),
		"created_at":   g.CreatedAt,
	}, errcode.OK
}

// Invite 处理 group.invite：成员邀请直入（AVChatRoom 不支持）。
func (s *Service) Invite(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		GroupID   string   `json:"group_id"`
		MemberIDs []string `json:"member_ids"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	if !validGroupID(req.GroupID) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	memberIDs, ok := NormalizeUserIDs(req.MemberIDs)
	if !ok || len(memberIDs) == 0 {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	if len(memberIDs) > s.cfg.Group.MaxCreateMembers {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}

	g, code := s.requireActiveGroup(ctx, sdkAppID, req.GroupID)
	if code != errcode.OK {
		s.metrics.GroupMutateFail.Add(1)
		return nil, code
	}
	op, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, userID)
	if err != nil {
		s.log.Error("group.invite get operator failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if op == nil {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupNotMember
	}
	if g.Type == TypeAVChatRoom {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupTypeNotSupported
	}
	if g.InviteMode == InviteModeAdminOnly && !isOwnerOrAdmin(op.Role) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupPermissionDenied
	}

	count, err := s.store.CountMembers(ctx, sdkAppID, req.GroupID)
	if err != nil {
		s.log.Error("group.invite count failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	toAdd := make([]*Member, 0, len(memberIDs))
	addedIDs := make([]string, 0, len(memberIDs))
	for _, id := range memberIDs {
		if id == userID {
			continue
		}
		exist, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, id)
		if err != nil {
			s.log.Error("group.invite check member failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
			s.metrics.GroupMutateFail.Add(1)
			return nil, errcode.Internal
		}
		if exist != nil {
			continue
		}
		toAdd = append(toAdd, &Member{
			SDKAppID: sdkAppID,
			GroupID:  req.GroupID,
			UserID:   id,
			Role:     RoleMember,
			JoinTime: now,
		})
		addedIDs = append(addedIDs, id)
	}
	if len(toAdd) == 0 {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupAlreadyMember
	}
	if count+len(toAdd) > g.MaxMember {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupMemberFull
	}
	if err := s.store.AddMembers(ctx, toAdd); err != nil {
		if errors.Is(err, ErrDuplicateKey) {
			s.metrics.GroupMutateFail.Add(1)
			return nil, errcode.GroupAlreadyMember
		}
		s.log.Error("group.invite add failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}

	memberIDsAll, _ := s.store.ListMemberIDs(ctx, sdkAppID, req.GroupID)
	s.emitTips(ctx, sdkAppID, req.GroupID, userID, map[string]any{
		"tip_type":    "invite",
		"operator_id": userID,
		"member_ids":  addedIDs,
	})
	s.pushTipsToMembers(sdkAppID, memberIDsAll, req.GroupID, "invite", map[string]any{
		"group_id":    req.GroupID,
		"operator_id": userID,
		"member_ids":  addedIDs,
	})

	s.metrics.GroupMutateOK.Add(1)
	return map[string]any{
		"group_id":     req.GroupID,
		"added":        addedIDs,
		"member_count": count + len(toAdd),
	}, errcode.OK
}

// Quit 处理 group.quit：普通成员退群；群主不可直接退群。
func (s *Service) Quit(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		GroupID string `json:"group_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil || !validGroupID(req.GroupID) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	if _, code := s.requireActiveGroup(ctx, sdkAppID, req.GroupID); code != errcode.OK {
		s.metrics.GroupMutateFail.Add(1)
		return nil, code
	}
	m, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, userID)
	if err != nil {
		s.log.Error("group.quit get member failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if m == nil {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupNotMember
	}
	if m.Role == RoleOwner {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupOwnerCannotQuit
	}
	if _, err := s.store.RemoveMember(ctx, sdkAppID, req.GroupID, userID); err != nil {
		s.log.Error("group.quit remove failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	remain, _ := s.store.ListMemberIDs(ctx, sdkAppID, req.GroupID)
	s.emitTips(ctx, sdkAppID, req.GroupID, userID, map[string]any{
		"tip_type": "quit",
		"user_id":  userID,
	})
	s.pushTipsToMembers(sdkAppID, append(remain, userID), req.GroupID, "quit", map[string]any{
		"group_id": req.GroupID,
		"user_id":  userID,
	})
	s.metrics.GroupMutateOK.Add(1)
	return map[string]any{"group_id": req.GroupID}, errcode.OK
}

// Dismiss 处理 group.dismiss：仅群主可解散。
func (s *Service) Dismiss(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		GroupID string `json:"group_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil || !validGroupID(req.GroupID) {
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
	memberIDs, err := s.store.ListMemberIDs(ctx, sdkAppID, req.GroupID)
	if err != nil {
		s.log.Error("group.dismiss list members failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	n, err := s.store.DismissGroup(ctx, sdkAppID, req.GroupID, now)
	if err != nil {
		s.log.Error("group.dismiss failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if n == 0 {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupNotFound
	}
	s.pushTipsToMembers(sdkAppID, memberIDs, req.GroupID, "dismiss", map[string]any{
		"group_id":     req.GroupID,
		"operator_id":  userID,
		"dismissed_at": now,
	})
	s.metrics.GroupMutateOK.Add(1)
	return map[string]any{"group_id": req.GroupID, "dismissed_at": now}, errcode.OK
}

// Kick 处理 group.kick：群主踢人。
func (s *Service) Kick(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		GroupID string `json:"group_id"`
		UserID  string `json:"user_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil || !validGroupID(req.GroupID) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	target := strings.TrimSpace(req.UserID)
	if target == "" || strings.Contains(target, ":") || target == userID {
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
	op, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, userID)
	if err != nil {
		s.log.Error("group.kick get operator failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if op == nil || !isOwnerOrAdmin(op.Role) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupPermissionDenied
	}
	targetMember, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, target)
	if err != nil {
		s.log.Error("group.kick get target failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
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
	if op.Role == RoleAdmin && targetMember.Role == RoleAdmin {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupPermissionDenied
	}
	if _, err := s.store.RemoveMember(ctx, sdkAppID, req.GroupID, target); err != nil {
		s.log.Error("group.kick remove failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	remain, _ := s.store.ListMemberIDs(ctx, sdkAppID, req.GroupID)
	s.emitTips(ctx, sdkAppID, req.GroupID, userID, map[string]any{
		"tip_type":    "kick",
		"operator_id": userID,
		"user_id":     target,
	})
	notify := append(remain, target)
	s.pushTipsToMembers(sdkAppID, notify, req.GroupID, "kick", map[string]any{
		"group_id":    req.GroupID,
		"operator_id": userID,
		"user_id":     target,
	})
	s.metrics.GroupMutateOK.Add(1)
	return map[string]any{"group_id": req.GroupID, "user_id": target}, errcode.OK
}

// Mute 处理 group.mute：群主设置/解除成员禁言。
func (s *Service) Mute(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		GroupID     string `json:"group_id"`
		UserID      string `json:"user_id"`
		MuteSeconds int64  `json:"mute_seconds"`
	}
	if err := json.Unmarshal(body, &req); err != nil || !validGroupID(req.GroupID) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	target := strings.TrimSpace(req.UserID)
	if target == "" || strings.Contains(target, ":") || req.MuteSeconds < 0 {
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
	op, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, userID)
	if err != nil {
		s.log.Error("group.mute get operator failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if op == nil || !isOwnerOrAdmin(op.Role) {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupPermissionDenied
	}
	targetMember, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, target)
	if err != nil {
		s.log.Error("group.mute get target failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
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
	if op.Role == RoleAdmin && targetMember.Role == RoleAdmin {
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.GroupPermissionDenied
	}
	var muteUntil int64
	if req.MuteSeconds > 0 {
		muteUntil = time.Now().UTC().Unix() + req.MuteSeconds
	}
	if _, err := s.store.SetMuteUntil(ctx, sdkAppID, req.GroupID, target, muteUntil); err != nil {
		s.log.Error("group.mute set failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupMutateFail.Add(1)
		return nil, errcode.Internal
	}
	memberIDs, _ := s.store.ListMemberIDs(ctx, sdkAppID, req.GroupID)
	s.pushTipsToMembers(sdkAppID, memberIDs, req.GroupID, "mute", map[string]any{
		"group_id":    req.GroupID,
		"operator_id": userID,
		"user_id":     target,
		"mute_until":  muteUntil,
	})
	s.metrics.GroupMutateOK.Add(1)
	return map[string]any{
		"group_id":   req.GroupID,
		"user_id":    target,
		"mute_until": muteUntil,
	}, errcode.OK
}

// List 处理 group.list：当前用户已加入群列表。
func (s *Service) List(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		Limit  int    `json:"limit"`
		Cursor string `json:"cursor"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, errcode.GroupInvalidParam
		}
	}
	limit := req.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > s.cfg.Group.MaxListCount {
		limit = s.cfg.Group.MaxListCount
	}
	items, err := s.store.ListUserGroups(ctx, sdkAppID, userID, req.Cursor, limit)
	if err != nil {
		s.log.Error("group.list failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		return nil, errcode.Internal
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	groups := make([]map[string]any, 0, len(items))
	nextCursor := ""
	for _, it := range items {
		groups = append(groups, map[string]any{
			"group_id":     it.GroupID,
			"type":         it.Type,
			"name":         it.Name,
			"owner_id":     it.OwnerID,
			"face_url":     it.FaceURL,
			"notification": it.Notification,
			"role":         it.Role,
			"member_count": it.MemberCount,
			"msg_seq":      it.MsgSeq,
			"created_at":   it.CreatedAt,
		})
		nextCursor = it.GroupID
	}
	resp := map[string]any{"groups": groups, "has_more": hasMore}
	if hasMore {
		resp["next_cursor"] = nextCursor
	}
	return resp, errcode.OK
}

// MemberList 处理 group.member.list。
func (s *Service) MemberList(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		GroupID string `json:"group_id"`
		Limit   int    `json:"limit"`
		Cursor  string `json:"cursor"`
	}
	if err := json.Unmarshal(body, &req); err != nil || !validGroupID(req.GroupID) {
		return nil, errcode.GroupInvalidParam
	}
	if _, code := s.requireActiveGroup(ctx, sdkAppID, req.GroupID); code != errcode.OK {
		return nil, code
	}
	me, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, userID)
	if err != nil {
		s.log.Error("group.member.list get self failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		return nil, errcode.Internal
	}
	if me == nil {
		return nil, errcode.GroupNotMember
	}
	limit := req.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > s.cfg.Group.MaxListCount {
		limit = s.cfg.Group.MaxListCount
	}
	rows, err := s.store.ListMembers(ctx, sdkAppID, req.GroupID, req.Cursor, limit)
	if err != nil {
		s.log.Error("group.member.list failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		return nil, errcode.Internal
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	members := make([]map[string]any, 0, len(rows))
	nextCursor := ""
	for _, m := range rows {
		members = append(members, map[string]any{
			"user_id":           m.UserID,
			"role":              m.Role,
			"mute_until":        m.MuteUntil,
			"nickname_in_group": m.NicknameInGroup,
			"join_time":         m.JoinTime,
		})
		nextCursor = m.UserID
	}
	resp := map[string]any{"group_id": req.GroupID, "members": members, "has_more": hasMore}
	if hasMore {
		resp["next_cursor"] = nextCursor
	}
	return resp, errcode.OK
}

// SendReq 表示 group.send 请求体。
type SendReq struct {
	GroupID     string         `json:"group_id"`
	Type        int            `json:"type"`
	Content     map[string]any `json:"content"`
	ClientMsgID string         `json:"client_msg_id"`
}

// SendResp 表示 group.send 响应体。
type SendResp struct {
	MsgID     string    `json:"msg_id"`
	MsgSeq    int64     `json:"msg_seq"`
	CreatedAt time.Time `json:"created_at"`
	Duplicate bool      `json:"duplicate,omitempty"`
}

// Send 处理群消息发送。
func (s *Service) Send(ctx context.Context, sdkAppID, fromID string, body json.RawMessage) (any, int) {
	var req SendReq
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.GroupSendFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	return s.sendInternal(ctx, sdkAppID, fromID, &req)
}

// SendFromConn 供接入层携带 connID 调用，发送成功后向发送方其他在线端回显。
func (s *Service) SendFromConn(ctx context.Context, sdkAppID, fromID, connID string, body json.RawMessage) (any, int) {
	return s.Send(WithSenderConnID(ctx, connID), sdkAppID, fromID, body)
}

func (s *Service) sendInternal(ctx context.Context, sdkAppID, fromID string, req *SendReq) (any, int) {
	if code := s.validateSendReq(req); code != errcode.OK {
		s.metrics.GroupSendFail.Add(1)
		return nil, code
	}
	g, code := s.requireActiveGroup(ctx, sdkAppID, req.GroupID)
	if code != errcode.OK {
		s.metrics.GroupSendFail.Add(1)
		return nil, code
	}
	member, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, fromID)
	if err != nil {
		s.log.Error("group.send get member failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupSendFail.Add(1)
		return nil, errcode.Internal
	}
	if member == nil {
		s.metrics.GroupSendFail.Add(1)
		return nil, errcode.GroupNotMember
	}
	if member.MuteUntil > 0 && member.MuteUntil > time.Now().UTC().Unix() {
		s.metrics.GroupSendFail.Add(1)
		return nil, errcode.GroupMuted
	}

	// 同步内容审核（S11）
	if s.moderation != nil {
		replaced, code := s.moderation.CheckGroupSend(ctx, sdkAppID, fromID, req.GroupID, req.Type, req.Content)
		if code != errcode.OK {
			s.metrics.GroupSendFail.Add(1)
			return nil, code
		}
		if replaced != nil {
			req.Content = replaced
		}
	}

	if idem, err := s.store.GetIdem(ctx, sdkAppID, req.GroupID, fromID, req.ClientMsgID); err != nil {
		s.log.Error("group.send idem get failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupSendFail.Add(1)
		return nil, errcode.Internal
	} else if idem != nil {
		s.metrics.GroupSendOK.Add(1)
		return &SendResp{MsgID: idem.MsgID, MsgSeq: idem.MsgSeq, CreatedAt: idem.CreatedAt, Duplicate: true}, errcode.OK
	}

	// AVChatRoom：弱持久化，仅 Redis 幂等 + 实时广播，不落 MySQL、不联动会话。
	if g.Type == TypeAVChatRoom {
		return s.sendAVChatRoom(ctx, sdkAppID, fromID, req)
	}

	if exist, err := s.store.FindByClientMsgID(ctx, sdkAppID, req.GroupID, fromID, req.ClientMsgID); err != nil {
		s.log.Error("group.send find client_msg_id failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupSendFail.Add(1)
		return nil, errcode.Internal
	} else if exist != nil {
		_ = s.store.SetIdem(ctx, sdkAppID, req.GroupID, fromID, req.ClientMsgID, IdemResult{
			MsgID: exist.MsgID, MsgSeq: exist.MsgSeq, CreatedAt: exist.CreatedAt,
		}, s.cfg.Group.IdemTTL)
		s.metrics.GroupSendOK.Add(1)
		return &SendResp{MsgID: exist.MsgID, MsgSeq: exist.MsgSeq, CreatedAt: exist.CreatedAt, Duplicate: true}, errcode.OK
	}

	seq, err := s.store.NextSeq(ctx, sdkAppID, req.GroupID)
	if err != nil {
		s.log.Error("group.send next seq failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupSendFail.Add(1)
		return nil, errcode.Internal
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	msg := &Message{
		SDKAppID:    sdkAppID,
		GroupID:     req.GroupID,
		MsgID:       "m_" + uuid.NewString(),
		ClientMsgID: req.ClientMsgID,
		FromID:      fromID,
		MsgSeq:      seq,
		MsgType:     req.Type,
		Content:     req.Content,
		Status:      statusNormal,
		CreatedAt:   now,
	}
	if err := s.store.InsertMessage(ctx, msg); err != nil {
		if errors.Is(err, ErrDuplicateKey) {
			if exist, e2 := s.store.FindByClientMsgID(ctx, sdkAppID, req.GroupID, fromID, req.ClientMsgID); e2 == nil && exist != nil {
				_ = s.store.SetIdem(ctx, sdkAppID, req.GroupID, fromID, req.ClientMsgID, IdemResult{
					MsgID: exist.MsgID, MsgSeq: exist.MsgSeq, CreatedAt: exist.CreatedAt,
				}, s.cfg.Group.IdemTTL)
				s.metrics.GroupSendOK.Add(1)
				return &SendResp{MsgID: exist.MsgID, MsgSeq: exist.MsgSeq, CreatedAt: exist.CreatedAt, Duplicate: true}, errcode.OK
			}
		}
		s.log.Error("group.send insert failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupSendFail.Add(1)
		return nil, errcode.GroupSendFailed
	}
	_ = s.store.SetIdem(ctx, sdkAppID, req.GroupID, fromID, req.ClientMsgID, IdemResult{
		MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, CreatedAt: msg.CreatedAt,
	}, s.cfg.Group.IdemTTL)

	memberIDs, err := s.store.ListMemberIDs(ctx, sdkAppID, req.GroupID)
	if err != nil {
		s.log.Warn("group.send list members failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		memberIDs = []string{fromID}
	}
	s.fanoutMsg(ctx, sdkAppID, fromID, memberIDs, msg)
	if s.moderation != nil {
		if err := s.moderation.PublishGroupAudit(ctx, sdkAppID, msg.MsgID, fromID, req.GroupID, msg.MsgType, msg.Content); err != nil {
			s.log.Warn("group audit mq publish failed",
				"sdk_app_id", sdkAppID, "group_id", req.GroupID, "msg_id", msg.MsgID, "err", err)
		}
	}

	if s.conv != nil {
		if err := s.conv.OnGroupSent(ctx, GroupSentEvent{
			SDKAppID: sdkAppID, GroupID: req.GroupID, FromID: fromID,
			MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, MsgType: msg.MsgType,
			Content: msg.Content, Status: msg.Status, CreatedAt: msg.CreatedAt, MemberIDs: memberIDs,
		}); err != nil {
			s.log.Warn("group conversation hook on sent failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		}
	}

	s.metrics.GroupSendOK.Add(1)
	return &SendResp{MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, CreatedAt: msg.CreatedAt}, errcode.OK
}

func (s *Service) validateSendReq(req *SendReq) int {
	if !validGroupID(req.GroupID) {
		return errcode.GroupInvalidParam
	}
	if req.ClientMsgID == "" || strings.Contains(req.ClientMsgID, ":") || len(req.ClientMsgID) > maxClientMsgIDBytes {
		return errcode.GroupInvalidParam
	}
	if req.Content == nil {
		return errcode.GroupInvalidParam
	}
	if req.Type == 0 {
		req.Type = MsgText
	}
	switch req.Type {
	case MsgText:
		text, ok := req.Content["text"].(string)
		if !ok || len(text) == 0 || len(text) > s.cfg.C2C.MaxTextBytes {
			return errcode.GroupInvalidParam
		}
	case MsgImage, MsgSound, MsgVideo, MsgFile:
		urlStr, _ := req.Content["url"].(string)
		objKey, _ := req.Content["object_key"].(string)
		if strings.TrimSpace(urlStr) == "" && strings.TrimSpace(objKey) == "" {
			return errcode.GroupInvalidParam
		}
	case MsgLocation:
		_, okLat := req.Content["lat"].(float64)
		_, okLng := req.Content["lng"].(float64)
		if !okLat || !okLng {
			return errcode.GroupInvalidParam
		}
	case MsgFace:
		if _, okData := req.Content["data"].(string); !okData {
			if _, okIdx := req.Content["index"].(float64); !okIdx {
				return errcode.GroupInvalidParam
			}
		}
	case MsgCustom:
		raw, err := json.Marshal(req.Content)
		if err != nil || len(raw) == 0 || len(raw) > s.cfg.C2C.MaxCustomBytes {
			return errcode.GroupInvalidParam
		}
	case MsgGroupTips:
		return errcode.GroupInvalidParam // 系统提示仅服务端可发
	default:
		return errcode.GroupInvalidParam
	}
	return errcode.OK
}

// Roam 处理 group.roam。
func (s *Service) Roam(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		GroupID   string `json:"group_id"`
		LastSeq   int64  `json:"last_seq"`
		Count     int    `json:"count"`
		Direction string `json:"direction"`
	}
	if err := json.Unmarshal(body, &req); err != nil || !validGroupID(req.GroupID) || req.LastSeq < 0 {
		s.metrics.GroupRoamFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	if req.Direction == "" {
		req.Direction = RoamOlder
	}
	if req.Direction != RoamOlder && req.Direction != RoamNewer {
		s.metrics.GroupRoamFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	g, code := s.requireActiveGroup(ctx, sdkAppID, req.GroupID)
	if code != errcode.OK {
		s.metrics.GroupRoamFail.Add(1)
		return nil, code
	}
	if g.Type == TypeAVChatRoom {
		s.metrics.GroupRoamFail.Add(1)
		return nil, errcode.GroupRoamNotAllowed
	}
	me, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, userID)
	if err != nil {
		s.log.Error("group.roam get member failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupRoamFail.Add(1)
		return nil, errcode.Internal
	}
	if me == nil {
		s.metrics.GroupRoamFail.Add(1)
		return nil, errcode.GroupNotMember
	}
	limit := req.Count
	if limit <= 0 {
		limit = 20
	}
	if limit > s.cfg.Group.MaxRoamCount {
		limit = s.cfg.Group.MaxRoamCount
	}
	rows, err := s.store.ListByGroupSeq(ctx, sdkAppID, req.GroupID, req.LastSeq, limit, req.Direction)
	if err != nil {
		s.log.Error("group.roam list failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupRoamFail.Add(1)
		return nil, errcode.Internal
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	msgs := make([]map[string]any, 0, len(rows))
	for _, m := range rows {
		item := map[string]any{
			"msg_id":        m.MsgID,
			"client_msg_id": m.ClientMsgID,
			"from_id":       m.FromID,
			"group_id":      m.GroupID,
			"msg_seq":       m.MsgSeq,
			"msg_type":      m.MsgType,
			"content":       m.Content,
			"status":        m.Status,
			"created_at":    m.CreatedAt,
		}
		if m.RevokedAt != nil {
			item["revoked_at"] = *m.RevokedAt
		}
		msgs = append(msgs, item)
	}
	s.metrics.GroupRoamOK.Add(1)
	return map[string]any{
		"group_id": req.GroupID,
		"messages": msgs,
		"has_more": hasMore,
	}, errcode.OK
}

// Revoke 处理 group.revoke：发送方时限撤回。
func (s *Service) Revoke(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		MsgID string `json:"msg_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil || req.MsgID == "" || strings.Contains(req.MsgID, ":") {
		s.metrics.GroupRevokeFail.Add(1)
		return nil, errcode.GroupInvalidParam
	}
	msg, err := s.store.FindByMsgID(ctx, sdkAppID, req.MsgID)
	if err != nil {
		s.log.Error("group.revoke find failed", "sdk_app_id", sdkAppID, "msg_id", req.MsgID, "err", err)
		s.metrics.GroupRevokeFail.Add(1)
		return nil, errcode.Internal
	}
	if msg == nil {
		s.metrics.GroupRevokeFail.Add(1)
		return nil, errcode.GroupMsgNotFound
	}
	me, err := s.store.GetMember(ctx, sdkAppID, msg.GroupID, userID)
	if err != nil {
		s.log.Error("group.revoke get member failed", "sdk_app_id", sdkAppID, "group_id", msg.GroupID, "err", err)
		s.metrics.GroupRevokeFail.Add(1)
		return nil, errcode.Internal
	}
	if me == nil {
		s.metrics.GroupRevokeFail.Add(1)
		return nil, errcode.GroupNotMember
	}
	if msg.FromID != userID {
		s.metrics.GroupRevokeFail.Add(1)
		return nil, errcode.GroupRevokeDenied
	}
	if msg.Status == statusRevoked && msg.RevokedAt != nil {
		s.metrics.GroupRevokeOK.Add(1)
		return map[string]any{
			"msg_id": msg.MsgID, "msg_seq": msg.MsgSeq, "group_id": msg.GroupID,
			"revoked_at": *msg.RevokedAt, "duplicate": true,
		}, errcode.OK
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	if now.Sub(msg.CreatedAt) > s.cfg.Group.RevokeWindow {
		s.metrics.GroupRevokeFail.Add(1)
		return nil, errcode.GroupRevokeExpired
	}
	affected, err := s.store.MarkRevoked(ctx, sdkAppID, msg.MsgID, now)
	if err != nil {
		s.log.Error("group.revoke update failed", "sdk_app_id", sdkAppID, "msg_id", msg.MsgID, "err", err)
		s.metrics.GroupRevokeFail.Add(1)
		return nil, errcode.Internal
	}
	if affected == 0 {
		latest, e2 := s.store.FindByMsgID(ctx, sdkAppID, msg.MsgID)
		if e2 == nil && latest != nil && latest.Status == statusRevoked && latest.RevokedAt != nil {
			s.metrics.GroupRevokeOK.Add(1)
			return map[string]any{
				"msg_id": latest.MsgID, "msg_seq": latest.MsgSeq, "group_id": latest.GroupID,
				"revoked_at": *latest.RevokedAt, "duplicate": true,
			}, errcode.OK
		}
		s.metrics.GroupRevokeFail.Add(1)
		return nil, errcode.GroupMsgNotFound
	}

	memberIDs, _ := s.store.ListMemberIDs(ctx, sdkAppID, msg.GroupID)
	pushBody := map[string]any{
		"msg_id": msg.MsgID, "msg_seq": msg.MsgSeq, "group_id": msg.GroupID,
		"from_id": msg.FromID, "revoked_at": now,
	}
	for _, uid := range memberIDs {
		s.pusher.PushToUser(sdkAppID, uid, "push.group.revoke", fmt.Sprintf("p_grev_%s", msg.MsgID), pushBody)
	}
	if s.conv != nil {
		if err := s.conv.OnGroupRevoked(ctx, GroupRevokedEvent{
			SDKAppID: sdkAppID, GroupID: msg.GroupID, FromID: msg.FromID,
			MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, MsgType: msg.MsgType,
			Content: msg.Content, RevokedAt: now, MemberIDs: memberIDs,
		}); err != nil {
			s.log.Warn("group conversation hook on revoked failed", "sdk_app_id", sdkAppID, "msg_id", msg.MsgID, "err", err)
		}
	}
	s.metrics.GroupRevokeOK.Add(1)
	return map[string]any{
		"msg_id": msg.MsgID, "msg_seq": msg.MsgSeq, "group_id": msg.GroupID, "revoked_at": now,
	}, errcode.OK
}

// ForceRevoke 供 Admin / 审核 Worker 强制撤回群消息（不受发送方身份与时间窗限制）。
func (s *Service) ForceRevoke(ctx context.Context, sdkAppID, msgID string) (any, int) {
	if msgID == "" || strings.Contains(msgID, ":") {
		return nil, errcode.GroupInvalidParam
	}
	msg, err := s.store.FindByMsgID(ctx, sdkAppID, msgID)
	if err != nil {
		s.log.Error("group force revoke find failed", "sdk_app_id", sdkAppID, "msg_id", msgID, "err", err)
		return nil, errcode.Internal
	}
	if msg == nil {
		return nil, errcode.GroupMsgNotFound
	}
	if msg.Status == statusRevoked && msg.RevokedAt != nil {
		return map[string]any{
			"msg_id": msg.MsgID, "msg_seq": msg.MsgSeq, "group_id": msg.GroupID,
			"revoked_at": *msg.RevokedAt, "duplicate": true,
		}, errcode.OK
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	affected, err := s.store.MarkRevoked(ctx, sdkAppID, msg.MsgID, now)
	if err != nil {
		s.log.Error("group force revoke update failed", "sdk_app_id", sdkAppID, "msg_id", msg.MsgID, "err", err)
		return nil, errcode.Internal
	}
	if affected == 0 {
		return map[string]any{
			"msg_id": msg.MsgID, "msg_seq": msg.MsgSeq, "group_id": msg.GroupID,
			"revoked_at": now, "duplicate": true,
		}, errcode.OK
	}
	memberIDs, _ := s.store.ListMemberIDs(ctx, sdkAppID, msg.GroupID)
	pushBody := map[string]any{
		"msg_id": msg.MsgID, "msg_seq": msg.MsgSeq, "group_id": msg.GroupID,
		"from_id": msg.FromID, "revoked_at": now,
	}
	for _, uid := range memberIDs {
		s.pusher.PushToUser(sdkAppID, uid, "push.group.revoke", fmt.Sprintf("p_g_frev_%s", msg.MsgID), pushBody)
	}
	if s.conv != nil {
		_ = s.conv.OnGroupRevoked(ctx, GroupRevokedEvent{
			SDKAppID: sdkAppID, GroupID: msg.GroupID, FromID: msg.FromID,
			MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, MsgType: msg.MsgType,
			Content: msg.Content, RevokedAt: now, MemberIDs: memberIDs,
		})
	}
	s.metrics.GroupRevokeOK.Add(1)
	return map[string]any{
		"msg_id": msg.MsgID, "msg_seq": msg.MsgSeq, "group_id": msg.GroupID, "revoked_at": now,
	}, errcode.OK
}

// Read 处理 group.read：上报已读游标并清会话未读。
func (s *Service) Read(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		GroupID string `json:"group_id"`
		ReadSeq int64  `json:"read_seq"`
	}
	if err := json.Unmarshal(body, &req); err != nil || !validGroupID(req.GroupID) || req.ReadSeq <= 0 {
		return nil, errcode.GroupInvalidParam
	}
	g, code := s.requireActiveGroup(ctx, sdkAppID, req.GroupID)
	if code != errcode.OK {
		return nil, code
	}
	me, err := s.store.GetMember(ctx, sdkAppID, req.GroupID, userID)
	if err != nil {
		s.log.Error("group.read get member failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		return nil, errcode.Internal
	}
	if me == nil {
		return nil, errcode.GroupNotMember
	}
	if g.Type != TypeAVChatRoom && s.conv != nil {
		if err := s.conv.OnGroupRead(ctx, GroupReadEvent{
			SDKAppID: sdkAppID, UserID: userID, GroupID: req.GroupID, ReadSeq: req.ReadSeq,
		}); err != nil {
			s.log.Warn("group conversation hook on read failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		}
	}
	return map[string]any{"group_id": req.GroupID, "read_seq": req.ReadSeq}, errcode.OK
}

func (s *Service) requireActiveGroup(ctx context.Context, sdkAppID, groupID string) (*Group, int) {
	g, err := s.store.GetGroup(ctx, sdkAppID, groupID)
	if err != nil {
		s.log.Error("get group failed", "sdk_app_id", sdkAppID, "group_id", groupID, "err", err)
		return nil, errcode.Internal
	}
	if g == nil || g.Status != statusNormal {
		return nil, errcode.GroupNotFound
	}
	return g, errcode.OK
}

func (s *Service) fanoutMsg(ctx context.Context, sdkAppID, fromID string, memberIDs []string, msg *Message) {
	pushBody := map[string]any{
		"msg_id":        msg.MsgID,
		"client_msg_id": msg.ClientMsgID,
		"group_id":      msg.GroupID,
		"from_id":       msg.FromID,
		"msg_seq":       msg.MsgSeq,
		"msg_type":      msg.MsgType,
		"content":       msg.Content,
		"status":        msg.Status,
		"created_at":    msg.CreatedAt,
	}
	pushID := fmt.Sprintf("p_gmsg_%s", msg.MsgID)
	exclude := senderConnIDFromCtx(ctx)
	for _, uid := range memberIDs {
		if uid == fromID {
			if exclude != "" {
				if other, ok := s.pusher.(OtherConnPusher); ok {
					other.PushToUserExcept(sdkAppID, uid, exclude, "push.group.msg", pushID, pushBody)
					continue
				}
			}
			// 无排除连接时仍推送给发送方全部在线端（含本端由客户端自行去重）。
			s.pusher.PushToUser(sdkAppID, uid, "push.group.msg", pushID, pushBody)
			continue
		}
		s.pusher.PushToUser(sdkAppID, uid, "push.group.msg", pushID, pushBody)
	}
	s.log.Info("group.send",
		"sdk_app_id", sdkAppID,
		"group_id", msg.GroupID,
		"from", fromID,
		"msg_id", msg.MsgID,
		"seq", msg.MsgSeq,
		"members", len(memberIDs),
	)
}

func (s *Service) emitTips(ctx context.Context, sdkAppID, groupID, fromID string, content map[string]any) {
	g, err := s.store.GetGroup(ctx, sdkAppID, groupID)
	if err != nil {
		s.log.Warn("group tips get group failed", "sdk_app_id", sdkAppID, "group_id", groupID, "err", err)
		return
	}
	persist := g == nil || g.Type != TypeAVChatRoom
	seq, err := s.store.NextSeq(ctx, sdkAppID, groupID)
	if err != nil {
		s.log.Warn("group tips next seq failed", "sdk_app_id", sdkAppID, "group_id", groupID, "err", err)
		return
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	msg := &Message{
		SDKAppID:    sdkAppID,
		GroupID:     groupID,
		MsgID:       "m_" + uuid.NewString(),
		ClientMsgID: "tips_" + uuid.NewString(),
		FromID:      fromID,
		MsgSeq:      seq,
		MsgType:     MsgGroupTips,
		Content:     content,
		Status:      statusNormal,
		CreatedAt:   now,
	}
	if persist {
		if err := s.store.InsertMessage(ctx, msg); err != nil {
			s.log.Warn("group tips insert failed", "sdk_app_id", sdkAppID, "group_id", groupID, "err", err)
			return
		}
	}
	memberIDs, err := s.store.ListMemberIDs(ctx, sdkAppID, groupID)
	if err != nil {
		return
	}
	s.fanoutMsg(ctx, sdkAppID, fromID, memberIDs, msg)
	if persist && s.conv != nil {
		_ = s.conv.OnGroupSent(ctx, GroupSentEvent{
			SDKAppID: sdkAppID, GroupID: groupID, FromID: fromID,
			MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, MsgType: msg.MsgType,
			Content: msg.Content, Status: msg.Status, CreatedAt: msg.CreatedAt, MemberIDs: memberIDs,
		})
	}
}

func (s *Service) pushTipsToMembers(sdkAppID string, memberIDs []string, groupID, tipType string, body map[string]any) {
	if body == nil {
		body = map[string]any{}
	}
	body["tip_type"] = tipType
	body["group_id"] = groupID
	pushID := fmt.Sprintf("p_gtips_%s_%s", tipType, uuid.NewString())
	for _, uid := range memberIDs {
		s.pusher.PushToUser(sdkAppID, uid, "push.group.tips", pushID, body)
	}
}

func validGroupID(id string) bool {
	id = strings.TrimSpace(id)
	return id != "" && !strings.Contains(id, ":")
}
