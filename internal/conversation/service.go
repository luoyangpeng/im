package conversation

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"im/internal/c2c"
	"im/internal/config"
	"im/internal/group"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

// Pusher 定义会话域向下行推送的最小抽象，由接入层实现。
type Pusher interface {
	PushToUser(sdkAppID, userID, cmd, pushID string, body any) int
}

// ConvStore 定义会话服务依赖的最小存储接口，便于单测替换。
type ConvStore interface {
	UpsertLastMessage(ctx context.Context, c *Conversation) error
	UpdateSummaryIfLast(ctx context.Context, sdkAppID, userID, convID, msgID string, summary MsgSummary, updatedAt time.Time) (bool, error)
	SetSelfReadSeq(ctx context.Context, sdkAppID, userID, convID string, readSeq int64, updatedAt time.Time) error
	SetPeerReadSeq(ctx context.Context, sdkAppID, userID, convID string, readSeq int64, updatedAt time.Time) error
	MirrorUnread(ctx context.Context, sdkAppID, userID, convID string, unread int64, updatedAt time.Time) error
	SetPinned(ctx context.Context, sdkAppID, userID, convID string, pinned bool, updatedAt time.Time) (int64, error)
	SetMuted(ctx context.Context, sdkAppID, userID, convID string, muted bool, updatedAt time.Time) (int64, error)
	SoftDelete(ctx context.Context, sdkAppID, userID, convID string, deletedAt time.Time) (int64, error)
	Get(ctx context.Context, sdkAppID, userID, convID string, includeDeleted bool) (*Conversation, error)
	GetSelfReadSeq(ctx context.Context, sdkAppID, userID, convID string) (int64, error)
	List(ctx context.Context, sdkAppID, userID string, limit int, cursor *listCursor) ([]*Conversation, error)
	ListUpdatedAfter(ctx context.Context, sdkAppID, userID string, updatedAfter time.Time, limit int) ([]*Conversation, error)
	IncrUnread(ctx context.Context, sdkAppID, userID, convID string, ttl time.Duration) (sessionUnread, totalUnread int64, err error)
	DecrUnread(ctx context.Context, sdkAppID, userID, convID string, delta int64, ttl time.Duration) (sessionUnread, totalUnread int64, err error)
	ClearUnread(ctx context.Context, sdkAppID, userID, convID string, ttl time.Duration) (totalUnread int64, err error)
	GetUnread(ctx context.Context, sdkAppID, userID, convID string) (int64, error)
	GetUnreadTotal(ctx context.Context, sdkAppID, userID string) (int64, error)
	MGetUnread(ctx context.Context, sdkAppID, userID string, convIDs []string) (map[string]int64, error)
}

// Service 编排会话列表、未读与 c2c 联动钩子。
type Service struct {
	cfg     *config.Config
	store   ConvStore
	pusher  Pusher
	log     *slog.Logger
	metrics *metrics.Counters
}

// New 创建会话业务服务。
func New(cfg *config.Config, store ConvStore, pusher Pusher, log *slog.Logger, m *metrics.Counters) *Service {
	return &Service{cfg: cfg, store: store, pusher: pusher, log: log, metrics: m}
}

// ListReq 表示 conv.list 请求体。
type ListReq struct {
	Limit  int    `json:"limit"`
	Cursor string `json:"cursor"`
}

// ListItem 表示会话列表单项视图。
type ListItem struct {
	ConvID         string      `json:"conv_id"`
	ConvType       string      `json:"conv_type"`
	PeerID         string      `json:"peer_id,omitempty"`
	LastMsgID      string      `json:"last_msg_id,omitempty"`
	LastMsgSeq     int64       `json:"last_msg_seq"`
	LastMsgSummary *MsgSummary `json:"last_msg_summary,omitempty"`
	LastTime       *time.Time  `json:"last_time,omitempty"`
	SelfReadSeq    int64       `json:"self_read_seq"`
	PeerReadSeq    int64       `json:"peer_read_seq"`
	Unread         int64       `json:"unread"`
	Pinned         bool        `json:"pinned"`
	Muted          bool        `json:"muted"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

// ListResp 表示 conv.list 响应体。
type ListResp struct {
	Conversations []ListItem `json:"conversations"`
	NextCursor    string     `json:"next_cursor,omitempty"`
	HasMore       bool       `json:"has_more"`
	UnreadTotal   int64      `json:"unread_total"`
}

// List 拉取当前用户会话列表（游标分页）。
func (s *Service) List(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req ListReq
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			s.metrics.ConvListFail.Add(1)
			return nil, errcode.ConvInvalidParam
		}
	}
	limit := req.Limit
	if limit <= 0 {
		limit = listDefaultLimit
	}
	if limit > s.cfg.Conversation.MaxListCount {
		limit = s.cfg.Conversation.MaxListCount
	}
	cur, err := decodeCursor(req.Cursor)
	if err != nil {
		s.metrics.ConvListFail.Add(1)
		return nil, errcode.ConvInvalidParam
	}

	rows, err := s.store.List(ctx, sdkAppID, userID, limit, cur)
	if err != nil {
		s.log.Error("conv list failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.ConvListFail.Add(1)
		return nil, errcode.Internal
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}

	convIDs := make([]string, 0, len(rows))
	for _, r := range rows {
		convIDs = append(convIDs, r.ConvID)
	}
	unreads, err := s.store.MGetUnread(ctx, sdkAppID, userID, convIDs)
	if err != nil {
		s.log.Error("conv list unread failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.ConvListFail.Add(1)
		return nil, errcode.Internal
	}
	total, err := s.store.GetUnreadTotal(ctx, sdkAppID, userID)
	if err != nil {
		s.log.Error("conv list unread_total failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.ConvListFail.Add(1)
		return nil, errcode.Internal
	}

	items := make([]ListItem, 0, len(rows))
	for _, r := range rows {
		item := toListItem(r)
		item.Unread = unreads[r.ConvID]
		items = append(items, item)
	}
	resp := &ListResp{Conversations: items, HasMore: hasMore, UnreadTotal: total}
	if hasMore && len(rows) > 0 {
		next, err := encodeCursor(cursorFromConv(rows[len(rows)-1]))
		if err != nil {
			s.log.Error("conv encode cursor failed", "err", err)
			s.metrics.ConvListFail.Add(1)
			return nil, errcode.Internal
		}
		resp.NextCursor = next
	}
	s.metrics.ConvListOK.Add(1)
	return resp, errcode.OK
}

// SyncPullReq 表示 sync.pull 断网增量同步请求体。
type SyncPullReq struct {
	UpdatedAfter string `json:"updated_after"` // RFC3339Nano UTC 时间戳；为空表示全量首拉
	Limit        int    `json:"limit"`
}

// SyncPullItem 表示增量同步单条会话变更视图（包含软删标记）。
type SyncPullItem struct {
	ListItem
	Deleted bool `json:"deleted,omitempty"`
}

// SyncPullResp 表示 sync.pull 断网增量同步响应体。
type SyncPullResp struct {
	Conversations    []SyncPullItem `json:"conversations"`
	ServerTime       time.Time      `json:"server_time"`
	NextUpdatedAfter *time.Time     `json:"next_updated_after,omitempty"`
	HasMore          bool           `json:"has_more"`
	UnreadTotal      int64          `json:"unread_total"`
}

// SyncPull 按 updated_after 游标返回变更会话，客户端结合本地 last_msg_seq 调用 c2c.roam 补齐空洞。
func (s *Service) SyncPull(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req SyncPullReq
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			s.metrics.SyncPullFail.Add(1)
			return nil, errcode.ConvInvalidParam
		}
	}
	var after time.Time
	if strings.TrimSpace(req.UpdatedAfter) != "" {
		t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(req.UpdatedAfter))
		if err != nil {
			s.metrics.SyncPullFail.Add(1)
			return nil, errcode.ConvInvalidParam
		}
		after = t.UTC()
	}
	limit := req.Limit
	if limit <= 0 {
		limit = s.cfg.Conversation.MaxListCount
	}
	if limit > s.cfg.Conversation.MaxListCount {
		limit = s.cfg.Conversation.MaxListCount
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	rows, err := s.store.ListUpdatedAfter(ctx, sdkAppID, userID, after, limit)
	if err != nil {
		s.log.Error("sync.pull list failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.SyncPullFail.Add(1)
		return nil, errcode.Internal
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}

	convIDs := make([]string, 0, len(rows))
	for _, r := range rows {
		convIDs = append(convIDs, r.ConvID)
	}
	unreads, err := s.store.MGetUnread(ctx, sdkAppID, userID, convIDs)
	if err != nil {
		s.log.Error("sync.pull unread failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.SyncPullFail.Add(1)
		return nil, errcode.Internal
	}
	total, err := s.store.GetUnreadTotal(ctx, sdkAppID, userID)
	if err != nil {
		s.log.Error("sync.pull unread_total failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.SyncPullFail.Add(1)
		return nil, errcode.Internal
	}

	items := make([]SyncPullItem, 0, len(rows))
	var lastUpdated time.Time
	for _, r := range rows {
		li := toListItem(r)
		li.Unread = unreads[r.ConvID]
		items = append(items, SyncPullItem{
			ListItem: li,
			Deleted:  r.DeletedAt != nil,
		})
		lastUpdated = r.UpdatedAt
	}
	resp := &SyncPullResp{
		Conversations: items,
		ServerTime:    now,
		HasMore:       hasMore,
		UnreadTotal:   total,
	}
	if !lastUpdated.IsZero() {
		resp.NextUpdatedAfter = &lastUpdated
	}
	s.metrics.SyncPullOK.Add(1)
	return resp, errcode.OK
}

type convIDReq struct {
	ConvID string `json:"conv_id"`
}

type toggleReq struct {
	ConvID  string `json:"conv_id"`
	Enabled bool   `json:"enabled"`
}

// Pin 设置会话置顶。
func (s *Service) Pin(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req toggleReq
	if err := json.Unmarshal(body, &req); err != nil || !validConvID(req.ConvID) {
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.ConvInvalidParam
	}
	exist, err := s.store.Get(ctx, sdkAppID, userID, req.ConvID, false)
	if err != nil {
		s.log.Error("conv pin get failed", "sdk_app_id", sdkAppID, "user", userID, "conv_id", req.ConvID, "err", err)
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if exist == nil {
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.ConvNotFound
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	if _, err := s.store.SetPinned(ctx, sdkAppID, userID, req.ConvID, req.Enabled, now); err != nil {
		s.log.Error("conv pin failed", "sdk_app_id", sdkAppID, "user", userID, "conv_id", req.ConvID, "err", err)
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.Internal
	}
	return s.respondAndPush(ctx, sdkAppID, userID, req.ConvID, "pin")
}

// Mute 设置会话免打扰。
func (s *Service) Mute(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req toggleReq
	if err := json.Unmarshal(body, &req); err != nil || !validConvID(req.ConvID) {
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.ConvInvalidParam
	}
	exist, err := s.store.Get(ctx, sdkAppID, userID, req.ConvID, false)
	if err != nil {
		s.log.Error("conv mute get failed", "sdk_app_id", sdkAppID, "user", userID, "conv_id", req.ConvID, "err", err)
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if exist == nil {
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.ConvNotFound
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	if _, err := s.store.SetMuted(ctx, sdkAppID, userID, req.ConvID, req.Enabled, now); err != nil {
		s.log.Error("conv mute failed", "sdk_app_id", sdkAppID, "user", userID, "conv_id", req.ConvID, "err", err)
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.Internal
	}
	return s.respondAndPush(ctx, sdkAppID, userID, req.ConvID, "mute")
}

// Delete 软删会话并清零未读。
func (s *Service) Delete(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req convIDReq
	if err := json.Unmarshal(body, &req); err != nil || !validConvID(req.ConvID) {
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.ConvInvalidParam
	}
	exist, err := s.store.Get(ctx, sdkAppID, userID, req.ConvID, false)
	if err != nil {
		s.log.Error("conv delete get failed", "sdk_app_id", sdkAppID, "user", userID, "conv_id", req.ConvID, "err", err)
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if exist == nil {
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.ConvNotFound
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	total, err := s.store.ClearUnread(ctx, sdkAppID, userID, req.ConvID, s.cfg.Conversation.UnreadTTL)
	if err != nil {
		s.log.Error("conv delete clear unread failed", "sdk_app_id", sdkAppID, "user", userID, "conv_id", req.ConvID, "err", err)
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if _, err := s.store.SoftDelete(ctx, sdkAppID, userID, req.ConvID, now); err != nil {
		s.log.Error("conv delete failed", "sdk_app_id", sdkAppID, "user", userID, "conv_id", req.ConvID, "err", err)
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.Internal
	}
	item := map[string]any{
		"conv_id":      req.ConvID,
		"unread":       int64(0),
		"unread_total": total,
		"deleted":      true,
	}
	s.pushUpdate(sdkAppID, userID, map[string]any{
		"conv_id":      req.ConvID,
		"unread":       int64(0),
		"unread_total": total,
		"reason":       "delete",
	})
	s.metrics.ConvMutateOK.Add(1)
	return item, errcode.OK
}

// Read 清零指定会话未读（不推进 self_read_seq）。
func (s *Service) Read(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
	var req convIDReq
	if err := json.Unmarshal(body, &req); err != nil || !validConvID(req.ConvID) {
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.ConvInvalidParam
	}
	c, err := s.store.Get(ctx, sdkAppID, userID, req.ConvID, false)
	if err != nil {
		s.log.Error("conv read get failed", "sdk_app_id", sdkAppID, "user", userID, "conv_id", req.ConvID, "err", err)
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if c == nil {
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.ConvNotFound
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	total, err := s.store.ClearUnread(ctx, sdkAppID, userID, req.ConvID, s.cfg.Conversation.UnreadTTL)
	if err != nil {
		s.log.Error("conv read clear failed", "sdk_app_id", sdkAppID, "user", userID, "conv_id", req.ConvID, "err", err)
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if err := s.store.MirrorUnread(ctx, sdkAppID, userID, req.ConvID, 0, now); err != nil {
		s.log.Warn("conv read mirror unread failed", "sdk_app_id", sdkAppID, "user", userID, "conv_id", req.ConvID, "err", err)
	}
	return s.respondAndPushWithTotal(ctx, sdkAppID, userID, req.ConvID, "conv_read", total)
}

// OnC2CSent 实现 c2c.ConversationHook：发送成功后更新双方会话并增加接收方未读。
func (s *Service) OnC2CSent(ctx context.Context, ev c2c.C2CSentEvent) error {
	convID := C2CConvID(ev.FromID, ev.ToID)
	summary := BuildSummary(ev.MsgType, ev.FromID, ev.Status, ev.Content)
	now := ev.CreatedAt.UTC().Truncate(time.Microsecond)
	if now.IsZero() {
		now = time.Now().UTC().Truncate(time.Microsecond)
	}

	fromConv := &Conversation{
		SDKAppID:       ev.SDKAppID,
		UserID:         ev.FromID,
		ConvID:         convID,
		ConvType:       ConvTypeC2C,
		PeerID:         ev.ToID,
		LastMsgID:      ev.MsgID,
		LastMsgSeq:     ev.MsgSeq,
		LastMsgSummary: &summary,
		LastTime:       &now,
		UpdatedAt:      now,
		CreatedAt:      now,
	}
	toConv := &Conversation{
		SDKAppID:       ev.SDKAppID,
		UserID:         ev.ToID,
		ConvID:         convID,
		ConvType:       ConvTypeC2C,
		PeerID:         ev.FromID,
		LastMsgID:      ev.MsgID,
		LastMsgSeq:     ev.MsgSeq,
		LastMsgSummary: &summary,
		LastTime:       &now,
		UpdatedAt:      now,
		CreatedAt:      now,
	}
	if err := s.store.UpsertLastMessage(ctx, fromConv); err != nil {
		return fmt.Errorf("upsert sender conv: %w", err)
	}
	if err := s.store.UpsertLastMessage(ctx, toConv); err != nil {
		return fmt.Errorf("upsert receiver conv: %w", err)
	}

	sessionUnread, totalUnread, err := s.store.IncrUnread(ctx, ev.SDKAppID, ev.ToID, convID, s.cfg.Conversation.UnreadTTL)
	if err != nil {
		return fmt.Errorf("incr receiver unread: %w", err)
	}
	if err := s.store.MirrorUnread(ctx, ev.SDKAppID, ev.ToID, convID, sessionUnread, now); err != nil {
		s.log.Warn("mirror receiver unread failed", "sdk_app_id", ev.SDKAppID, "user", ev.ToID, "conv_id", convID, "err", err)
	}

	fromTotal, err := s.store.GetUnreadTotal(ctx, ev.SDKAppID, ev.FromID)
	if err != nil {
		s.log.Warn("get sender unread_total failed", "sdk_app_id", ev.SDKAppID, "user", ev.FromID, "err", err)
		fromTotal = 0
	}
	s.pushUserConv(ctx, ev.SDKAppID, ev.FromID, convID, "msg", fromTotal)
	s.pushUserConv(ctx, ev.SDKAppID, ev.ToID, convID, "msg", totalUnread)
	return nil
}

// OnC2CRead 实现 c2c.ConversationHook：已读上报后清零未读并镜像游标。
func (s *Service) OnC2CRead(ctx context.Context, ev c2c.C2CReadEvent) error {
	convID := C2CConvID(ev.UserID, ev.PeerID)
	now := time.Now().UTC().Truncate(time.Microsecond)

	if err := s.store.SetSelfReadSeq(ctx, ev.SDKAppID, ev.UserID, convID, ev.ReadSeq, now); err != nil {
		return fmt.Errorf("set self_read_seq: %w", err)
	}
	if err := s.store.SetPeerReadSeq(ctx, ev.SDKAppID, ev.PeerID, convID, ev.ReadSeq, now); err != nil {
		return fmt.Errorf("set peer_read_seq: %w", err)
	}

	total, err := s.store.ClearUnread(ctx, ev.SDKAppID, ev.UserID, convID, s.cfg.Conversation.UnreadTTL)
	if err != nil {
		return fmt.Errorf("clear unread on c2c.read: %w", err)
	}
	if err := s.store.MirrorUnread(ctx, ev.SDKAppID, ev.UserID, convID, 0, now); err != nil {
		s.log.Warn("mirror unread after c2c.read failed", "sdk_app_id", ev.SDKAppID, "user", ev.UserID, "conv_id", convID, "err", err)
	}

	s.pushUserConv(ctx, ev.SDKAppID, ev.UserID, convID, "read", total)
	peerTotal, err := s.store.GetUnreadTotal(ctx, ev.SDKAppID, ev.PeerID)
	if err != nil {
		s.log.Warn("get peer unread_total failed", "sdk_app_id", ev.SDKAppID, "user", ev.PeerID, "err", err)
		peerTotal = 0
	}
	s.pushUserConv(ctx, ev.SDKAppID, ev.PeerID, convID, "read", peerTotal)
	return nil
}

// OnGroupSent 实现 group.ConversationHook：群消息落库后更新各成员会话并增加非发送方未读。
func (s *Service) OnGroupSent(ctx context.Context, ev group.GroupSentEvent) error {
	convID := GroupConvID(ev.GroupID)
	summary := BuildSummary(ev.MsgType, ev.FromID, ev.Status, ev.Content)
	now := ev.CreatedAt.UTC().Truncate(time.Microsecond)
	if now.IsZero() {
		now = time.Now().UTC().Truncate(time.Microsecond)
	}
	for _, userID := range ev.MemberIDs {
		c := &Conversation{
			SDKAppID:       ev.SDKAppID,
			UserID:         userID,
			ConvID:         convID,
			ConvType:       ConvTypeGroup,
			PeerID:         ev.GroupID,
			LastMsgID:      ev.MsgID,
			LastMsgSeq:     ev.MsgSeq,
			LastMsgSummary: &summary,
			LastTime:       &now,
			UpdatedAt:      now,
			CreatedAt:      now,
		}
		if err := s.store.UpsertLastMessage(ctx, c); err != nil {
			return fmt.Errorf("upsert group conv for %s: %w", userID, err)
		}
		if userID == ev.FromID {
			total, err := s.store.GetUnreadTotal(ctx, ev.SDKAppID, userID)
			if err != nil {
				total = 0
			}
			s.pushUserConv(ctx, ev.SDKAppID, userID, convID, "msg", total)
			continue
		}
		sessionUnread, totalUnread, err := s.store.IncrUnread(ctx, ev.SDKAppID, userID, convID, s.cfg.Conversation.UnreadTTL)
		if err != nil {
			return fmt.Errorf("incr group unread for %s: %w", userID, err)
		}
		if err := s.store.MirrorUnread(ctx, ev.SDKAppID, userID, convID, sessionUnread, now); err != nil {
			s.log.Warn("mirror group unread failed", "sdk_app_id", ev.SDKAppID, "user", userID, "conv_id", convID, "err", err)
		}
		s.pushUserConv(ctx, ev.SDKAppID, userID, convID, "msg", totalUnread)
	}
	return nil
}

// OnGroupRead 实现 group.ConversationHook：群已读上报后清零未读并镜像游标。
func (s *Service) OnGroupRead(ctx context.Context, ev group.GroupReadEvent) error {
	convID := GroupConvID(ev.GroupID)
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := s.store.SetSelfReadSeq(ctx, ev.SDKAppID, ev.UserID, convID, ev.ReadSeq, now); err != nil {
		return fmt.Errorf("set group self_read_seq: %w", err)
	}
	total, err := s.store.ClearUnread(ctx, ev.SDKAppID, ev.UserID, convID, s.cfg.Conversation.UnreadTTL)
	if err != nil {
		return fmt.Errorf("clear group unread: %w", err)
	}
	if err := s.store.MirrorUnread(ctx, ev.SDKAppID, ev.UserID, convID, 0, now); err != nil {
		s.log.Warn("mirror unread after group.read failed", "sdk_app_id", ev.SDKAppID, "user", ev.UserID, "err", err)
	}
	s.pushUserConv(ctx, ev.SDKAppID, ev.UserID, convID, "read", total)
	return nil
}

// OnGroupRevoked 实现 group.ConversationHook：刷新群会话摘要并按配置回退未读。
func (s *Service) OnGroupRevoked(ctx context.Context, ev group.GroupRevokedEvent) error {
	convID := GroupConvID(ev.GroupID)
	now := ev.RevokedAt.UTC().Truncate(time.Microsecond)
	if now.IsZero() {
		now = time.Now().UTC().Truncate(time.Microsecond)
	}
	summary := BuildSummary(ev.MsgType, ev.FromID, "revoked", ev.Content)
	for _, userID := range ev.MemberIDs {
		if _, err := s.store.UpdateSummaryIfLast(ctx, ev.SDKAppID, userID, convID, ev.MsgID, summary, now); err != nil {
			return fmt.Errorf("update group summary for %s: %w", userID, err)
		}
		if !s.cfg.Conversation.RevokeUnreadRollback || userID == ev.FromID {
			total, err := s.store.GetUnreadTotal(ctx, ev.SDKAppID, userID)
			if err != nil {
				total = 0
			}
			s.pushUserConv(ctx, ev.SDKAppID, userID, convID, "revoke", total)
			continue
		}
		selfRead, err := s.store.GetSelfReadSeq(ctx, ev.SDKAppID, userID, convID)
		if err != nil {
			return fmt.Errorf("get group self_read_seq: %w", err)
		}
		if ev.MsgSeq > selfRead {
			sessionUnread, totalUnread, err := s.store.DecrUnread(ctx, ev.SDKAppID, userID, convID, 1, s.cfg.Conversation.UnreadTTL)
			if err != nil {
				return fmt.Errorf("decr group unread on revoke: %w", err)
			}
			if err := s.store.MirrorUnread(ctx, ev.SDKAppID, userID, convID, sessionUnread, now); err != nil {
				s.log.Warn("mirror group unread after revoke failed", "sdk_app_id", ev.SDKAppID, "user", userID, "err", err)
			}
			s.pushUserConv(ctx, ev.SDKAppID, userID, convID, "revoke", totalUnread)
			continue
		}
		total, err := s.store.GetUnreadTotal(ctx, ev.SDKAppID, userID)
		if err != nil {
			total = 0
		}
		s.pushUserConv(ctx, ev.SDKAppID, userID, convID, "revoke", total)
	}
	return nil
}

// OnC2CRevoked 实现 c2c.ConversationHook：刷新摘要并按配置回退未读。
func (s *Service) OnC2CRevoked(ctx context.Context, ev c2c.C2CRevokedEvent) error {
	convID := C2CConvID(ev.FromID, ev.ToID)
	now := ev.RevokedAt.UTC().Truncate(time.Microsecond)
	if now.IsZero() {
		now = time.Now().UTC().Truncate(time.Microsecond)
	}
	summary := BuildSummary(ev.MsgType, ev.FromID, "revoked", ev.Content)

	for _, userID := range []string{ev.FromID, ev.ToID} {
		if _, err := s.store.UpdateSummaryIfLast(ctx, ev.SDKAppID, userID, convID, ev.MsgID, summary, now); err != nil {
			return fmt.Errorf("update summary for %s: %w", userID, err)
		}
	}

	if s.cfg.Conversation.RevokeUnreadRollback {
		selfRead, err := s.store.GetSelfReadSeq(ctx, ev.SDKAppID, ev.ToID, convID)
		if err != nil {
			return fmt.Errorf("get receiver self_read_seq: %w", err)
		}
		if ev.MsgSeq > selfRead {
			sessionUnread, totalUnread, err := s.store.DecrUnread(ctx, ev.SDKAppID, ev.ToID, convID, 1, s.cfg.Conversation.UnreadTTL)
			if err != nil {
				return fmt.Errorf("decr unread on revoke: %w", err)
			}
			if err := s.store.MirrorUnread(ctx, ev.SDKAppID, ev.ToID, convID, sessionUnread, now); err != nil {
				s.log.Warn("mirror unread after revoke failed", "sdk_app_id", ev.SDKAppID, "user", ev.ToID, "err", err)
			}
			s.pushUserConv(ctx, ev.SDKAppID, ev.ToID, convID, "revoke", totalUnread)
		}
	}

	fromTotal, err := s.store.GetUnreadTotal(ctx, ev.SDKAppID, ev.FromID)
	if err != nil {
		fromTotal = 0
	}
	s.pushUserConv(ctx, ev.SDKAppID, ev.FromID, convID, "revoke", fromTotal)
	return nil
}

func (s *Service) respondAndPush(ctx context.Context, sdkAppID, userID, convID, reason string) (any, int) {
	total, err := s.store.GetUnreadTotal(ctx, sdkAppID, userID)
	if err != nil {
		s.log.Error("get unread_total failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.Internal
	}
	return s.respondAndPushWithTotal(ctx, sdkAppID, userID, convID, reason, total)
}

func (s *Service) respondAndPushWithTotal(ctx context.Context, sdkAppID, userID, convID, reason string, total int64) (any, int) {
	item, err := s.buildPushBody(ctx, sdkAppID, userID, convID, reason, total)
	if err != nil {
		s.log.Error("build conv body failed", "sdk_app_id", sdkAppID, "user", userID, "conv_id", convID, "err", err)
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.Internal
	}
	if item == nil {
		s.metrics.ConvMutateFail.Add(1)
		return nil, errcode.ConvNotFound
	}
	s.pushUpdate(sdkAppID, userID, item)
	s.metrics.ConvMutateOK.Add(1)
	return item, errcode.OK
}

func (s *Service) pushUserConv(ctx context.Context, sdkAppID, userID, convID, reason string, total int64) {
	body, err := s.buildPushBody(ctx, sdkAppID, userID, convID, reason, total)
	if err != nil {
		s.log.Warn("build push.conv.update failed", "sdk_app_id", sdkAppID, "user", userID, "conv_id", convID, "err", err)
		return
	}
	if body == nil {
		return
	}
	s.pushUpdate(sdkAppID, userID, body)
}

func (s *Service) buildPushBody(ctx context.Context, sdkAppID, userID, convID, reason string, total int64) (map[string]any, error) {
	c, err := s.store.Get(ctx, sdkAppID, userID, convID, true)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, nil
	}
	unread, err := s.store.GetUnread(ctx, sdkAppID, userID, convID)
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"conv_id":       c.ConvID,
		"conv_type":     c.ConvType,
		"peer_id":       c.PeerID,
		"last_msg_id":   c.LastMsgID,
		"last_msg_seq":  c.LastMsgSeq,
		"self_read_seq": c.SelfReadSeq,
		"peer_read_seq": c.PeerReadSeq,
		"unread":        unread,
		"pinned":        c.Pinned,
		"muted":         c.Muted,
		"unread_total":  total,
		"reason":        reason,
	}
	if c.LastMsgSummary != nil {
		body["last_msg_summary"] = c.LastMsgSummary
	}
	if c.LastTime != nil {
		body["last_time"] = c.LastTime
	}
	if c.DeletedAt != nil {
		body["deleted"] = true
	}
	return body, nil
}

func (s *Service) pushUpdate(sdkAppID, userID string, body map[string]any) {
	convID, _ := body["conv_id"].(string)
	reason, _ := body["reason"].(string)
	pushID := fmt.Sprintf("p_conv_%s_%s_%d", userID, convID, time.Now().UnixNano())
	n := s.pusher.PushToUser(sdkAppID, userID, "push.conv.update", pushID, body)
	s.log.Info("push.conv.update",
		"sdk_app_id", sdkAppID,
		"user", userID,
		"conv_id", convID,
		"reason", reason,
		"pushed", n,
	)
}

func toListItem(c *Conversation) ListItem {
	return ListItem{
		ConvID:         c.ConvID,
		ConvType:       c.ConvType,
		PeerID:         c.PeerID,
		LastMsgID:      c.LastMsgID,
		LastMsgSeq:     c.LastMsgSeq,
		LastMsgSummary: c.LastMsgSummary,
		LastTime:       c.LastTime,
		SelfReadSeq:    c.SelfReadSeq,
		PeerReadSeq:    c.PeerReadSeq,
		Unread:         c.Unread,
		Pinned:         c.Pinned,
		Muted:          c.Muted,
		UpdatedAt:      c.UpdatedAt,
	}
}

func validConvID(convID string) bool {
	if convID == "" || strings.Count(convID, ":") < 1 {
		return false
	}
	if strings.HasPrefix(convID, "c2c:") {
		parts := strings.Split(convID, ":")
		return len(parts) == 3 && parts[1] != "" && parts[2] != "" && parts[1] < parts[2]
	}
	if strings.HasPrefix(convID, "group:") {
		return len(convID) > len("group:") && !strings.Contains(strings.TrimPrefix(convID, "group:"), ":")
	}
	return false
}
