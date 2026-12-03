package profile

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

const (
	maxProfileBatchSize    = 100
	maxRelationListLimit   = 100
	defaultListLimit       = 50
	friendRequestExpireTTL = 7 * 24 * time.Hour
)

// Pusher 定义资料与关系链领域向在线用户下行通知的最小接口。
type Pusher interface {
	PushToUser(sdkAppID, userID, cmd, pushID string, body any) int
}

// EventNotifier 定义资料与好友变更的异步回调通知接口（可选，由 callback.Dispatcher 实现）。
type EventNotifier interface {
	Enqueue(sdkAppID, event string, data map[string]any)
}

// Service 编排用户资料、好友申请/审批/删除/列表与黑名单核心业务。
type Service struct {
	store    DataStore
	pusher   Pusher
	notifier EventNotifier
	log      *slog.Logger
	metrics  *metrics.Counters
}

// New 创建资料与关系链业务服务。
func New(store DataStore, pusher Pusher, log *slog.Logger, m *metrics.Counters) *Service {
	return &Service{
		store:   store,
		pusher:  pusher,
		log:     log,
		metrics: m,
	}
}

// SetEventNotifier 注入异步事件回调通知器（可为空）。
func (s *Service) SetEventNotifier(n EventNotifier) {
	s.notifier = n
}

// IsBlocked 实现 c2c.RelationChecker：双向检查发送方与接收方是否存在拉黑关系。
func (s *Service) IsBlocked(ctx context.Context, sdkAppID, fromID, toID string) (bool, error) {
	return s.store.IsBlocked(ctx, sdkAppID, fromID, toID)
}

// IsFriend 实现 avsignal.RelationGuard：判断双方是否为好友。
func (s *Service) IsFriend(ctx context.Context, sdkAppID, userA, userB string) (bool, error) {
	return s.store.IsFriend(ctx, sdkAppID, userA, userB)
}

// GetProfile 处理 profile.get：支持按 user_ids 批量查询用户资料（为空时查自己）。
func (s *Service) GetProfile(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		UserIDs []string `json:"user_ids"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			s.metrics.ProfileFail.Add(1)
			return nil, errcode.RelationInvalidParam
		}
	}
	if len(req.UserIDs) == 0 {
		req.UserIDs = []string{userID}
	}
	if len(req.UserIDs) > maxProfileBatchSize {
		s.metrics.ProfileFail.Add(1)
		return nil, errcode.RelationInvalidParam
	}
	ids := make([]string, 0, len(req.UserIDs))
	for _, id := range req.UserIDs {
		id = strings.TrimSpace(id)
		if id == "" || strings.Contains(id, ":") {
			s.metrics.ProfileFail.Add(1)
			return nil, errcode.RelationInvalidParam
		}
		ids = append(ids, id)
	}

	profiles, err := s.store.GetProfiles(ctx, sdkAppID, ids)
	if err != nil {
		s.log.Error("profile.get failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.ProfileFail.Add(1)
		return nil, errcode.Internal
	}
	s.metrics.ProfileOK.Add(1)
	return map[string]any{"profiles": profiles}, errcode.OK
}

// SetProfile 处理 profile.set：更新当前登录用户自身资料。
func (s *Service) SetProfile(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	return s.upsertProfile(ctx, sdkAppID, userID, body)
}

// SetProfileByAdmin 实现 admin.ProfileAdmin：允许管理员更新指定用户资料。
func (s *Service) SetProfileByAdmin(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	if strings.TrimSpace(userID) == "" || strings.Contains(userID, ":") {
		return nil, errcode.RelationInvalidParam
	}
	return s.upsertProfile(ctx, sdkAppID, userID, body)
}

func (s *Service) upsertProfile(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		Nick      string         `json:"nick"`
		Avatar    string         `json:"avatar"`
		Gender    int            `json:"gender"`
		Signature string         `json:"signature"`
		Custom    map[string]any `json:"custom"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.ProfileFail.Add(1)
		return nil, errcode.RelationInvalidParam
	}
	if len(req.Nick) > 128 || len(req.Avatar) > 512 || len(req.Signature) > 256 || req.Gender < 0 || req.Gender > 2 {
		s.metrics.ProfileFail.Add(1)
		return nil, errcode.RelationInvalidParam
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	p := &Profile{
		SDKAppID:  sdkAppID,
		UserID:    userID,
		Nick:      strings.TrimSpace(req.Nick),
		Avatar:    strings.TrimSpace(req.Avatar),
		Gender:    req.Gender,
		Signature: strings.TrimSpace(req.Signature),
		Custom:    req.Custom,
		UpdatedAt: now,
	}
	if err := s.store.UpsertProfile(ctx, p); err != nil {
		s.log.Error("profile.set failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.ProfileFail.Add(1)
		return nil, errcode.Internal
	}
	if s.notifier != nil {
		s.notifier.Enqueue(sdkAppID, "AfterProfileChanged", map[string]any{
			"user_id":   p.UserID,
			"nick":      p.Nick,
			"avatar":    p.Avatar,
			"gender":    p.Gender,
			"signature": p.Signature,
			"custom":    p.Custom,
		})
	}
	s.metrics.ProfileOK.Add(1)
	return p, errcode.OK
}

// AddFriend 处理 friend.add：创建好友申请并向目标用户下行通知。
func (s *Service) AddFriend(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		ToUserID string `json:"to_user_id"`
		Message  string `json:"message"`
		Remark   string `json:"remark"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.RelationFail.Add(1)
		return nil, errcode.RelationInvalidParam
	}
	toID := strings.TrimSpace(req.ToUserID)
	if toID == "" || strings.Contains(toID, ":") || len(req.Message) > 256 || len(req.Remark) > 128 {
		s.metrics.RelationFail.Add(1)
		return nil, errcode.RelationInvalidParam
	}
	if toID == userID {
		s.metrics.RelationFail.Add(1)
		return nil, errcode.RelationSelfNotAllowed
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	fr := &FriendRequest{
		SDKAppID:  sdkAppID,
		RequestID: "fr_" + uuid.NewString(),
		FromID:    userID,
		ToID:      toID,
		Message:   strings.TrimSpace(req.Message),
		Remark:    strings.TrimSpace(req.Remark),
		Status:    RequestPending,
		ExpireAt:  now.Add(friendRequestExpireTTL),
		CreatedAt: now,
	}
	if err := s.store.CreateFriendRequest(ctx, fr); err != nil {
		s.log.Error("friend.add failed", "sdk_app_id", sdkAppID, "from", userID, "to", toID, "err", err)
		s.metrics.RelationFail.Add(1)
		return nil, errcode.Internal
	}
	if s.pusher != nil {
		s.pusher.PushToUser(sdkAppID, toID, "push.friend.request", "p_"+fr.RequestID, fr)
	}
	s.metrics.RelationOK.Add(1)
	return fr, errcode.OK
}

// RespondFriend 处理 friend.response：被申请人同意（双向写库）或拒绝好友申请。
func (s *Service) RespondFriend(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		RequestID string `json:"request_id"`
		Action    string `json:"action"` // accept | reject
		Remark    string `json:"remark"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		s.metrics.RelationFail.Add(1)
		return nil, errcode.RelationInvalidParam
	}
	reqID := strings.TrimSpace(req.RequestID)
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if reqID == "" || (action != "accept" && action != "reject") || len(req.Remark) > 128 {
		s.metrics.RelationFail.Add(1)
		return nil, errcode.RelationInvalidParam
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	if action == "accept" {
		fr, ok, err := s.store.AcceptFriendRequest(ctx, sdkAppID, reqID, userID, strings.TrimSpace(req.Remark), now)
		if err != nil {
			s.log.Error("friend.response accept failed", "sdk_app_id", sdkAppID, "user", userID, "request_id", reqID, "err", err)
			s.metrics.RelationFail.Add(1)
			return nil, errcode.Internal
		}
		if fr == nil {
			s.metrics.RelationFail.Add(1)
			return nil, errcode.FriendRequestNotFound
		}
		if !ok {
			if fr.ToID != userID {
				s.metrics.RelationFail.Add(1)
				return nil, errcode.FriendRequestDenied
			}
			s.metrics.RelationFail.Add(1)
			return nil, errcode.FriendRequestNotFound
		}
		if s.pusher != nil {
			s.pusher.PushToUser(sdkAppID, fr.FromID, "push.friend.added", "p_fa_"+fr.RequestID, map[string]any{
				"request_id": fr.RequestID,
				"peer_id":    fr.ToID,
				"handled_at": now,
			})
		}
		if s.notifier != nil {
			s.notifier.Enqueue(sdkAppID, "AfterFriendAdd", map[string]any{
				"from_id":    fr.FromID,
				"to_id":      fr.ToID,
				"request_id": fr.RequestID,
			})
		}
		s.metrics.RelationOK.Add(1)
		return fr, errcode.OK
	}

	// reject
	existing, err := s.store.GetFriendRequest(ctx, sdkAppID, reqID)
	if err != nil {
		s.log.Error("friend.response get failed", "sdk_app_id", sdkAppID, "request_id", reqID, "err", err)
		s.metrics.RelationFail.Add(1)
		return nil, errcode.Internal
	}
	if existing == nil {
		s.metrics.RelationFail.Add(1)
		return nil, errcode.FriendRequestNotFound
	}
	if existing.ToID != userID {
		s.metrics.RelationFail.Add(1)
		return nil, errcode.FriendRequestDenied
	}
	ok, err := s.store.RejectFriendRequest(ctx, sdkAppID, reqID, userID, now)
	if err != nil {
		s.log.Error("friend.response reject failed", "sdk_app_id", sdkAppID, "request_id", reqID, "err", err)
		s.metrics.RelationFail.Add(1)
		return nil, errcode.Internal
	}
	if !ok {
		s.metrics.RelationFail.Add(1)
		return nil, errcode.FriendRequestNotFound
	}
	s.metrics.RelationOK.Add(1)
	return map[string]any{"request_id": reqID, "status": RequestRejected, "handled_at": now}, errcode.OK
}

// DeleteFriend 处理 friend.delete：双向解除好友关系。
func (s *Service) DeleteFriend(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	peerID, code := parsePeerID(userID, body)
	if code != errcode.OK {
		s.metrics.RelationFail.Add(1)
		return nil, code
	}
	if err := s.store.DeleteFriendBidirectional(ctx, sdkAppID, userID, peerID); err != nil {
		s.log.Error("friend.delete failed", "sdk_app_id", sdkAppID, "user", userID, "peer", peerID, "err", err)
		s.metrics.RelationFail.Add(1)
		return nil, errcode.Internal
	}
	s.metrics.RelationOK.Add(1)
	return map[string]any{"peer_id": peerID, "deleted": true}, errcode.OK
}

// ListFriends 处理 friend.list：游标分页返回好友列表。
func (s *Service) ListFriends(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	return s.listRelations(ctx, sdkAppID, userID, RelationFriend, "friends", body)
}

// ListFriendApplications 处理 friend.application.list：查询发给当前用户的好友申请。
func (s *Service) ListFriendApplications(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req struct {
		Status string `json:"status"`
		Limit  int    `json:"limit"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			s.metrics.RelationFail.Add(1)
			return nil, errcode.RelationInvalidParam
		}
	}
	limit := clampLimit(req.Limit)
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status != "" && status != "all" && status != RequestPending && status != RequestAccepted && status != RequestRejected {
		s.metrics.RelationFail.Add(1)
		return nil, errcode.RelationInvalidParam
	}
	list, err := s.store.ListFriendRequests(ctx, sdkAppID, userID, status, limit)
	if err != nil {
		s.log.Error("friend.application.list failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.RelationFail.Add(1)
		return nil, errcode.Internal
	}
	s.metrics.RelationOK.Add(1)
	return map[string]any{"applications": list}, errcode.OK
}

// AddBlacklist 处理 blacklist.add：将对端加入黑名单。
func (s *Service) AddBlacklist(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	peerID, code := parsePeerID(userID, body)
	if code != errcode.OK {
		s.metrics.RelationFail.Add(1)
		return nil, code
	}
	if err := s.store.AddBlacklist(ctx, sdkAppID, userID, peerID, time.Now().UTC()); err != nil {
		s.log.Error("blacklist.add failed", "sdk_app_id", sdkAppID, "user", userID, "peer", peerID, "err", err)
		s.metrics.RelationFail.Add(1)
		return nil, errcode.Internal
	}
	s.metrics.RelationOK.Add(1)
	return map[string]any{"peer_id": peerID, "blocked": true}, errcode.OK
}

// RemoveBlacklist 处理 blacklist.remove：将对端移出黑名单。
func (s *Service) RemoveBlacklist(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	peerID, code := parsePeerID(userID, body)
	if code != errcode.OK {
		s.metrics.RelationFail.Add(1)
		return nil, code
	}
	if err := s.store.RemoveBlacklist(ctx, sdkAppID, userID, peerID); err != nil {
		s.log.Error("blacklist.remove failed", "sdk_app_id", sdkAppID, "user", userID, "peer", peerID, "err", err)
		s.metrics.RelationFail.Add(1)
		return nil, errcode.Internal
	}
	s.metrics.RelationOK.Add(1)
	return map[string]any{"peer_id": peerID, "blocked": false}, errcode.OK
}

// ListBlacklist 处理 blacklist.list：分页返回黑名单列表。
func (s *Service) ListBlacklist(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	return s.listRelations(ctx, sdkAppID, userID, RelationBlacklist, "blacklist", body)
}

func (s *Service) listRelations(ctx context.Context, sdkAppID, userID, relType, fieldName string, body json.RawMessage) (any, int) {
	var req struct {
		Cursor string `json:"cursor"`
		Limit  int    `json:"limit"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			s.metrics.RelationFail.Add(1)
			return nil, errcode.RelationInvalidParam
		}
	}
	limit := clampLimit(req.Limit)
	rows, err := s.store.ListRelations(ctx, sdkAppID, userID, relType, strings.TrimSpace(req.Cursor), limit)
	if err != nil {
		s.log.Error(fmt.Sprintf("%s.list failed", relType), "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.RelationFail.Add(1)
		return nil, errcode.Internal
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	nextCursor := ""
	if hasMore && len(rows) > 0 {
		nextCursor = rows[len(rows)-1].PeerID
	}
	s.metrics.RelationOK.Add(1)
	return map[string]any{
		fieldName:     rows,
		"next_cursor": nextCursor,
		"has_more":    hasMore,
	}, errcode.OK
}

func parsePeerID(userID string, body json.RawMessage) (string, int) {
	var req struct {
		PeerID string `json:"peer_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return "", errcode.RelationInvalidParam
	}
	peerID := strings.TrimSpace(req.PeerID)
	if peerID == "" || strings.Contains(peerID, ":") {
		return "", errcode.RelationInvalidParam
	}
	if peerID == userID {
		return "", errcode.RelationSelfNotAllowed
	}
	return peerID, errcode.OK
}

func clampLimit(limit int) int {
	if limit <= 0 {
		return defaultListLimit
	}
	if limit > maxRelationListLimit {
		return maxRelationListLimit
	}
	return limit
}
