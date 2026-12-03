package group

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"im/internal/pkg/errcode"
)

// AdminListFilter 表示 Admin 租户级群列表筛选条件。
type AdminListFilter struct {
	Cursor  string
	Limit   int
	Type    string
	Status  string
	OwnerID string
	Query   string // 按 group_id / name 模糊前缀
}

// ListByAdmin 供 Admin REST 按租户分页列出群。
func (s *Service) ListByAdmin(ctx context.Context, sdkAppID string, f AdminListFilter) (any, int) {
	limit := f.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > s.cfg.Group.MaxListCount {
		limit = s.cfg.Group.MaxListCount
	}
	status := strings.TrimSpace(f.Status)
	if status == "" {
		status = statusNormal
	}
	if status != statusNormal && status != statusDismissed && status != "all" {
		return nil, errcode.GroupInvalidParam
	}
	gType := strings.TrimSpace(f.Type)
	if gType != "" {
		if _, ok := groupTypeDefaults(gType, s.cfg); !ok {
			return nil, errcode.GroupInvalidParam
		}
	}
	items, err := s.store.ListGroupsByApp(ctx, sdkAppID, AdminListFilter{
		Cursor:  strings.TrimSpace(f.Cursor),
		Limit:   limit,
		Type:    gType,
		Status:  status,
		OwnerID: strings.TrimSpace(f.OwnerID),
		Query:   strings.TrimSpace(f.Query),
	})
	if err != nil {
		s.log.Error("admin group list failed", "sdk_app_id", sdkAppID, "err", err)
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
			"status":       it.Status,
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

// GetByAdmin 供 Admin REST 查询群详情。
func (s *Service) GetByAdmin(ctx context.Context, sdkAppID, groupID string) (any, int) {
	if !validGroupID(groupID) {
		return nil, errcode.GroupInvalidParam
	}
	g, err := s.store.GetGroup(ctx, sdkAppID, groupID)
	if err != nil {
		s.log.Error("admin group get failed", "sdk_app_id", sdkAppID, "group_id", groupID, "err", err)
		return nil, errcode.Internal
	}
	if g == nil {
		return nil, errcode.GroupNotFound
	}
	count, err := s.store.CountMembers(ctx, sdkAppID, groupID)
	if err != nil {
		s.log.Error("admin group count members failed", "sdk_app_id", sdkAppID, "group_id", groupID, "err", err)
		return nil, errcode.Internal
	}
	return map[string]any{
		"group_id":     g.GroupID,
		"type":         g.Type,
		"name":         g.Name,
		"owner_id":     g.OwnerID,
		"notification": g.Notification,
		"face_url":     g.FaceURL,
		"max_member":   g.MaxMember,
		"apply_mode":   g.ApplyMode,
		"invite_mode":  g.InviteMode,
		"msg_seq":      g.MsgSeq,
		"status":       g.Status,
		"member_count": count,
		"created_at":   g.CreatedAt,
		"updated_at":   g.UpdatedAt,
		"dismissed_at": g.DismissedAt,
	}, errcode.OK
}

// CreateByAdmin 供 Admin REST 指定群主建群。
func (s *Service) CreateByAdmin(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int) {
	var req struct {
		OwnerID      string   `json:"owner_id"`
		Type         string   `json:"type"`
		Name         string   `json:"name"`
		MemberIDs    []string `json:"member_ids"`
		Notification string   `json:"notification"`
		FaceURL      string   `json:"face_url"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.GroupInvalidParam
	}
	ownerID := strings.TrimSpace(req.OwnerID)
	if ownerID == "" || strings.Contains(ownerID, ":") {
		return nil, errcode.GroupInvalidParam
	}
	createBody, err := json.Marshal(map[string]any{
		"type":         req.Type,
		"name":         req.Name,
		"member_ids":   req.MemberIDs,
		"notification": req.Notification,
		"face_url":     req.FaceURL,
	})
	if err != nil {
		return nil, errcode.Internal
	}
	return s.Create(ctx, sdkAppID, ownerID, createBody)
}

// DismissByAdmin 供 Admin REST 强制解散群（不受调用方是否为群主限制）。
func (s *Service) DismissByAdmin(ctx context.Context, sdkAppID, groupID string) (any, int) {
	if !validGroupID(groupID) {
		return nil, errcode.GroupInvalidParam
	}
	g, code := s.requireActiveGroup(ctx, sdkAppID, groupID)
	if code != errcode.OK {
		return nil, code
	}
	body, _ := json.Marshal(map[string]any{"group_id": groupID})
	return s.Dismiss(ctx, sdkAppID, g.OwnerID, body)
}

// MemberListByAdmin 供 Admin REST 分页拉取群成员（无需调用方是成员）。
func (s *Service) MemberListByAdmin(ctx context.Context, sdkAppID, groupID, cursor string, limit int) (any, int) {
	if !validGroupID(groupID) {
		return nil, errcode.GroupInvalidParam
	}
	if _, code := s.requireActiveGroup(ctx, sdkAppID, groupID); code != errcode.OK {
		return nil, code
	}
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > s.cfg.Group.MaxListCount {
		limit = s.cfg.Group.MaxListCount
	}
	rows, err := s.store.ListMembers(ctx, sdkAppID, groupID, cursor, limit)
	if err != nil {
		s.log.Error("admin member list failed", "sdk_app_id", sdkAppID, "group_id", groupID, "err", err)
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
	resp := map[string]any{"members": members, "has_more": hasMore}
	if hasMore {
		resp["next_cursor"] = nextCursor
	}
	return resp, errcode.OK
}

// MembersByAdmin 供 Admin REST 加减员（op=add|remove）。
func (s *Service) MembersByAdmin(ctx context.Context, sdkAppID, groupID string, body json.RawMessage) (any, int) {
	if !validGroupID(groupID) {
		return nil, errcode.GroupInvalidParam
	}
	var req struct {
		Op      string   `json:"op"`
		UserIDs []string `json:"user_ids"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.GroupInvalidParam
	}
	op := strings.ToLower(strings.TrimSpace(req.Op))
	g, code := s.requireActiveGroup(ctx, sdkAppID, groupID)
	if code != errcode.OK {
		return nil, code
	}
	switch op {
	case "add":
		inviteBody, err := json.Marshal(map[string]any{
			"group_id":   groupID,
			"member_ids": req.UserIDs,
		})
		if err != nil {
			return nil, errcode.Internal
		}
		return s.Invite(ctx, sdkAppID, g.OwnerID, inviteBody)
	case "remove":
		ids, ok := NormalizeUserIDs(req.UserIDs)
		if !ok || len(ids) == 0 {
			return nil, errcode.GroupInvalidParam
		}
		results := make([]map[string]any, 0, len(ids))
		for _, uid := range ids {
			kickBody, _ := json.Marshal(map[string]any{"group_id": groupID, "user_id": uid})
			resp, code := s.Kick(ctx, sdkAppID, g.OwnerID, kickBody)
			if code != errcode.OK {
				results = append(results, map[string]any{"user_id": uid, "code": code, "msg": errcode.Message(code)})
				continue
			}
			results = append(results, map[string]any{"user_id": uid, "code": errcode.OK, "data": resp})
		}
		return map[string]any{"group_id": groupID, "results": results}, errcode.OK
	default:
		return nil, errcode.GroupInvalidParam
	}
}

// MuteByAdmin 供 Admin REST 禁言/解禁。
func (s *Service) MuteByAdmin(ctx context.Context, sdkAppID, groupID string, body json.RawMessage) (any, int) {
	if !validGroupID(groupID) {
		return nil, errcode.GroupInvalidParam
	}
	g, code := s.requireActiveGroup(ctx, sdkAppID, groupID)
	if code != errcode.OK {
		return nil, code
	}
	var req struct {
		UserID      string `json:"user_id"`
		MuteSeconds int64  `json:"mute_seconds"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.GroupInvalidParam
	}
	muteBody, err := json.Marshal(map[string]any{
		"group_id":     groupID,
		"user_id":      req.UserID,
		"mute_seconds": req.MuteSeconds,
	})
	if err != nil {
		return nil, errcode.Internal
	}
	return s.Mute(ctx, sdkAppID, g.OwnerID, muteBody)
}

// TransferByAdmin 供 Admin REST 转让群主。
func (s *Service) TransferByAdmin(ctx context.Context, sdkAppID, groupID string, body json.RawMessage) (any, int) {
	if !validGroupID(groupID) {
		return nil, errcode.GroupInvalidParam
	}
	g, code := s.requireActiveGroup(ctx, sdkAppID, groupID)
	if code != errcode.OK {
		return nil, code
	}
	var req struct {
		NewOwnerID string `json:"new_owner_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.GroupInvalidParam
	}
	transferBody, err := json.Marshal(map[string]any{
		"group_id":     groupID,
		"new_owner_id": req.NewOwnerID,
	})
	if err != nil {
		return nil, errcode.Internal
	}
	return s.Transfer(ctx, sdkAppID, g.OwnerID, transferBody)
}

// RoleSetByAdmin 供 Admin REST 设置成员角色。
func (s *Service) RoleSetByAdmin(ctx context.Context, sdkAppID, groupID string, body json.RawMessage) (any, int) {
	if !validGroupID(groupID) {
		return nil, errcode.GroupInvalidParam
	}
	g, code := s.requireActiveGroup(ctx, sdkAppID, groupID)
	if code != errcode.OK {
		return nil, code
	}
	var req struct {
		UserID string `json:"user_id"`
		Role   string `json:"role"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.GroupInvalidParam
	}
	roleBody, err := json.Marshal(map[string]any{
		"group_id": groupID,
		"user_id":  req.UserID,
		"role":     req.Role,
	})
	if err != nil {
		return nil, errcode.Internal
	}
	return s.RoleSet(ctx, sdkAppID, g.OwnerID, roleBody)
}

// SendByAdmin 供 Admin REST 代发群消息（跳过成员身份与禁言校验）。
func (s *Service) SendByAdmin(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int) {
	var req struct {
		From        string         `json:"from"`
		GroupID     string         `json:"group_id"`
		Type        int            `json:"type"`
		Content     map[string]any `json:"content"`
		ClientMsgID string         `json:"client_msg_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, errcode.GroupInvalidParam
	}
	fromID := strings.TrimSpace(req.From)
	if fromID == "" || strings.Contains(fromID, ":") {
		return nil, errcode.GroupInvalidParam
	}
	clientMsgID := strings.TrimSpace(req.ClientMsgID)
	if clientMsgID == "" {
		clientMsgID = "adm_" + uuid.NewString()
	}
	sendReq := &SendReq{
		GroupID:     req.GroupID,
		Type:        req.Type,
		Content:     req.Content,
		ClientMsgID: clientMsgID,
	}
	return s.sendInternalAdmin(ctx, sdkAppID, fromID, sendReq)
}

func (s *Service) sendInternalAdmin(ctx context.Context, sdkAppID, fromID string, req *SendReq) (any, int) {
	if code := s.validateSendReq(req); code != errcode.OK {
		s.metrics.GroupSendFail.Add(1)
		return nil, code
	}
	g, code := s.requireActiveGroup(ctx, sdkAppID, req.GroupID)
	if code != errcode.OK {
		s.metrics.GroupSendFail.Add(1)
		return nil, code
	}
	// Admin 代发：不校验发送方是否成员、不校验禁言。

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
		s.log.Error("admin group.send idem get failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupSendFail.Add(1)
		return nil, errcode.Internal
	} else if idem != nil {
		s.metrics.GroupSendOK.Add(1)
		return &SendResp{MsgID: idem.MsgID, MsgSeq: idem.MsgSeq, CreatedAt: idem.CreatedAt, Duplicate: true}, errcode.OK
	}

	if g.Type == TypeAVChatRoom {
		return s.sendAVChatRoom(ctx, sdkAppID, fromID, req)
	}

	if exist, err := s.store.FindByClientMsgID(ctx, sdkAppID, req.GroupID, fromID, req.ClientMsgID); err != nil {
		s.log.Error("admin group.send find client_msg_id failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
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
		s.log.Error("admin group.send next seq failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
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
		s.log.Error("admin group.send insert failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		s.metrics.GroupSendFail.Add(1)
		return nil, errcode.GroupSendFailed
	}
	_ = s.store.SetIdem(ctx, sdkAppID, req.GroupID, fromID, req.ClientMsgID, IdemResult{
		MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, CreatedAt: msg.CreatedAt,
	}, s.cfg.Group.IdemTTL)

	memberIDs, err := s.store.ListMemberIDs(ctx, sdkAppID, req.GroupID)
	if err != nil {
		s.log.Warn("admin group.send list members failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		memberIDs = []string{fromID}
	}
	s.fanoutMsg(ctx, sdkAppID, fromID, memberIDs, msg)
	if s.moderation != nil {
		if err := s.moderation.PublishGroupAudit(ctx, sdkAppID, msg.MsgID, fromID, req.GroupID, msg.MsgType, msg.Content); err != nil {
			s.log.Warn("admin group audit mq publish failed",
				"sdk_app_id", sdkAppID, "group_id", req.GroupID, "msg_id", msg.MsgID, "err", err)
		}
	}
	if s.conv != nil {
		if err := s.conv.OnGroupSent(ctx, GroupSentEvent{
			SDKAppID: sdkAppID, GroupID: req.GroupID, FromID: fromID,
			MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, MsgType: msg.MsgType,
			Content: msg.Content, Status: msg.Status, CreatedAt: msg.CreatedAt, MemberIDs: memberIDs,
		}); err != nil {
			s.log.Warn("admin group conversation hook on sent failed", "sdk_app_id", sdkAppID, "group_id", req.GroupID, "err", err)
		}
	}
	s.metrics.GroupSendOK.Add(1)
	return &SendResp{MsgID: msg.MsgID, MsgSeq: msg.MsgSeq, CreatedAt: msg.CreatedAt}, errcode.OK
}

// QueryHistoryByAdmin 供 Admin REST 按 seq 查询群历史。
func (s *Service) QueryHistoryByAdmin(ctx context.Context, sdkAppID, groupID string, startSeq int64, limit int) (any, int) {
	if !validGroupID(groupID) {
		return nil, errcode.GroupInvalidParam
	}
	g, err := s.store.GetGroup(ctx, sdkAppID, groupID)
	if err != nil {
		s.log.Error("admin group history get failed", "sdk_app_id", sdkAppID, "group_id", groupID, "err", err)
		return nil, errcode.Internal
	}
	if g == nil {
		return nil, errcode.GroupNotFound
	}
	if g.Type == TypeAVChatRoom {
		return nil, errcode.GroupRoamNotAllowed
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > s.cfg.Group.MaxRoamCount {
		limit = s.cfg.Group.MaxRoamCount
	}
	if startSeq < 0 {
		return nil, errcode.GroupInvalidParam
	}
	rows, err := s.store.ListByGroupSeq(ctx, sdkAppID, groupID, startSeq, limit, RoamNewer)
	if err != nil {
		s.log.Error("admin group history list failed", "sdk_app_id", sdkAppID, "group_id", groupID, "err", err)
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
			"group_id":      m.GroupID,
			"from_id":       m.FromID,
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
	return map[string]any{"messages": msgs, "has_more": hasMore}, errcode.OK
}
