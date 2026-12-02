package conversation

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"im/internal/c2c"
	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

type memStore struct {
	mu     sync.Mutex
	convs  map[string]*Conversation // key: sdk|user|conv
	unread map[string]int64         // key: sdk|user|conv
	totals map[string]int64         // key: sdk|user
}

func newMemStore() *memStore {
	return &memStore{
		convs:  make(map[string]*Conversation),
		unread: make(map[string]int64),
		totals: make(map[string]int64),
	}
}

func (m *memStore) key(sdk, user, conv string) string {
	return sdk + "|" + user + "|" + conv
}

func (m *memStore) totalKey(sdk, user string) string {
	return sdk + "|" + user
}

func (m *memStore) UpsertLastMessage(_ context.Context, c *Conversation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := m.key(c.SDKAppID, c.UserID, c.ConvID)
	exist, ok := m.convs[k]
	if !ok {
		cp := *c
		if c.LastMsgSummary != nil {
			sum := *c.LastMsgSummary
			cp.LastMsgSummary = &sum
		}
		if c.LastTime != nil {
			t := *c.LastTime
			cp.LastTime = &t
		}
		m.convs[k] = &cp
		return nil
	}
	exist.ConvType = c.ConvType
	exist.PeerID = c.PeerID
	exist.LastMsgID = c.LastMsgID
	exist.LastMsgSeq = c.LastMsgSeq
	if c.LastMsgSummary != nil {
		sum := *c.LastMsgSummary
		exist.LastMsgSummary = &sum
	}
	if c.LastTime != nil {
		t := *c.LastTime
		exist.LastTime = &t
	}
	if c.PeerReadSeq > exist.PeerReadSeq {
		exist.PeerReadSeq = c.PeerReadSeq
	}
	exist.DeletedAt = nil
	exist.UpdatedAt = c.UpdatedAt
	return nil
}

func (m *memStore) UpdateSummaryIfLast(_ context.Context, sdkAppID, userID, convID, msgID string, summary MsgSummary, updatedAt time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[m.key(sdkAppID, userID, convID)]
	if !ok || c.LastMsgID != msgID {
		return false, nil
	}
	sum := summary
	c.LastMsgSummary = &sum
	c.UpdatedAt = updatedAt
	return true, nil
}

func (m *memStore) SetSelfReadSeq(_ context.Context, sdkAppID, userID, convID string, readSeq int64, updatedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[m.key(sdkAppID, userID, convID)]
	if !ok {
		return nil
	}
	if readSeq > c.SelfReadSeq {
		c.SelfReadSeq = readSeq
	}
	c.UpdatedAt = updatedAt
	return nil
}

func (m *memStore) SetPeerReadSeq(_ context.Context, sdkAppID, userID, convID string, readSeq int64, updatedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[m.key(sdkAppID, userID, convID)]
	if !ok {
		return nil
	}
	if readSeq > c.PeerReadSeq {
		c.PeerReadSeq = readSeq
	}
	c.UpdatedAt = updatedAt
	return nil
}

func (m *memStore) MirrorUnread(_ context.Context, sdkAppID, userID, convID string, unread int64, updatedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[m.key(sdkAppID, userID, convID)]
	if !ok {
		return nil
	}
	c.Unread = unread
	c.UpdatedAt = updatedAt
	return nil
}

func (m *memStore) SetPinned(_ context.Context, sdkAppID, userID, convID string, pinned bool, updatedAt time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[m.key(sdkAppID, userID, convID)]
	if !ok || c.DeletedAt != nil {
		return 0, nil
	}
	c.Pinned = pinned
	c.UpdatedAt = updatedAt
	return 1, nil
}

func (m *memStore) SetMuted(_ context.Context, sdkAppID, userID, convID string, muted bool, updatedAt time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[m.key(sdkAppID, userID, convID)]
	if !ok || c.DeletedAt != nil {
		return 0, nil
	}
	c.Muted = muted
	c.UpdatedAt = updatedAt
	return 1, nil
}

func (m *memStore) SoftDelete(_ context.Context, sdkAppID, userID, convID string, deletedAt time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[m.key(sdkAppID, userID, convID)]
	if !ok || c.DeletedAt != nil {
		return 0, nil
	}
	t := deletedAt
	c.DeletedAt = &t
	c.Unread = 0
	c.UpdatedAt = deletedAt
	return 1, nil
}

func (m *memStore) clone(c *Conversation) *Conversation {
	cp := *c
	if c.LastMsgSummary != nil {
		sum := *c.LastMsgSummary
		cp.LastMsgSummary = &sum
	}
	if c.LastTime != nil {
		t := *c.LastTime
		cp.LastTime = &t
	}
	if c.DeletedAt != nil {
		t := *c.DeletedAt
		cp.DeletedAt = &t
	}
	return &cp
}

func (m *memStore) Get(_ context.Context, sdkAppID, userID, convID string, includeDeleted bool) (*Conversation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[m.key(sdkAppID, userID, convID)]
	if !ok {
		return nil, nil
	}
	if !includeDeleted && c.DeletedAt != nil {
		return nil, nil
	}
	return m.clone(c), nil
}

func (m *memStore) GetSelfReadSeq(_ context.Context, sdkAppID, userID, convID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[m.key(sdkAppID, userID, convID)]
	if !ok {
		return 0, nil
	}
	return c.SelfReadSeq, nil
}

func (m *memStore) List(_ context.Context, sdkAppID, userID string, limit int, cursor *listCursor) ([]*Conversation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var matched []*Conversation
	for _, c := range m.convs {
		if c.SDKAppID != sdkAppID || c.UserID != userID || c.DeletedAt != nil {
			continue
		}
		if cursor != nil {
			pinned := 0
			if c.Pinned {
				pinned = 1
			}
			lastTime := time.Time{}
			if c.LastTime != nil {
				lastTime = *c.LastTime
			}
			before := pinned < cursor.Pinned ||
				(pinned == cursor.Pinned && lastTime.Before(cursor.LastTime)) ||
				(pinned == cursor.Pinned && lastTime.Equal(cursor.LastTime) && c.ConvID < cursor.ConvID)
			if !before {
				continue
			}
		}
		matched = append(matched, m.clone(c))
	}
	// pinned DESC, last_time DESC, conv_id DESC
	for i := 0; i < len(matched); i++ {
		for j := i + 1; j < len(matched); j++ {
			if !listLess(matched[j], matched[i]) {
				continue
			}
			matched[i], matched[j] = matched[j], matched[i]
		}
	}
	if len(matched) > limit+1 {
		matched = matched[:limit+1]
	}
	return matched, nil
}

func (m *memStore) ListUpdatedAfter(_ context.Context, sdkAppID, userID string, updatedAfter time.Time, limit int) ([]*Conversation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var matched []*Conversation
	for _, c := range m.convs {
		if c.SDKAppID != sdkAppID || c.UserID != userID {
			continue
		}
		if !c.UpdatedAt.After(updatedAfter) {
			continue
		}
		matched = append(matched, m.clone(c))
	}
	for i := 0; i < len(matched); i++ {
		for j := i + 1; j < len(matched); j++ {
			if matched[j].UpdatedAt.Before(matched[i].UpdatedAt) {
				matched[i], matched[j] = matched[j], matched[i]
			}
		}
	}
	if len(matched) > limit+1 {
		matched = matched[:limit+1]
	}
	return matched, nil
}

func listLess(a, b *Conversation) bool {
	ap, bp := 0, 0
	if a.Pinned {
		ap = 1
	}
	if b.Pinned {
		bp = 1
	}
	if ap != bp {
		return ap > bp
	}
	at, bt := time.Time{}, time.Time{}
	if a.LastTime != nil {
		at = *a.LastTime
	}
	if b.LastTime != nil {
		bt = *b.LastTime
	}
	if !at.Equal(bt) {
		return at.After(bt)
	}
	return a.ConvID > b.ConvID
}

func (m *memStore) IncrUnread(_ context.Context, sdkAppID, userID, convID string, _ time.Duration) (int64, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := m.key(sdkAppID, userID, convID)
	m.unread[k]++
	tk := m.totalKey(sdkAppID, userID)
	m.totals[tk]++
	return m.unread[k], m.totals[tk], nil
}

func (m *memStore) DecrUnread(_ context.Context, sdkAppID, userID, convID string, delta int64, _ time.Duration) (int64, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := m.key(sdkAppID, userID, convID)
	tk := m.totalKey(sdkAppID, userID)
	if delta > m.unread[k] {
		delta = m.unread[k]
	}
	if delta > m.totals[tk] {
		delta = m.totals[tk]
	}
	m.unread[k] -= delta
	m.totals[tk] -= delta
	return m.unread[k], m.totals[tk], nil
}

func (m *memStore) ClearUnread(_ context.Context, sdkAppID, userID, convID string, _ time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := m.key(sdkAppID, userID, convID)
	tk := m.totalKey(sdkAppID, userID)
	cur := m.unread[k]
	if cur > m.totals[tk] {
		cur = m.totals[tk]
	}
	m.totals[tk] -= cur
	m.unread[k] = 0
	return m.totals[tk], nil
}

func (m *memStore) GetUnread(_ context.Context, sdkAppID, userID, convID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.unread[m.key(sdkAppID, userID, convID)], nil
}

func (m *memStore) GetUnreadTotal(_ context.Context, sdkAppID, userID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.totals[m.totalKey(sdkAppID, userID)], nil
}

func (m *memStore) MGetUnread(_ context.Context, sdkAppID, userID string, convIDs []string) (map[string]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]int64, len(convIDs))
	for _, id := range convIDs {
		out[id] = m.unread[m.key(sdkAppID, userID, id)]
	}
	return out, nil
}

type memPusher struct {
	mu      sync.Mutex
	records []pushRecord
}

type pushRecord struct {
	userID string
	cmd    string
	body   any
}

func (p *memPusher) PushToUser(_, userID, cmd, _ string, body any) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.records = append(p.records, pushRecord{userID: userID, cmd: cmd, body: body})
	return 1
}

func (p *memPusher) countCmd(cmd string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, r := range p.records {
		if r.cmd == cmd {
			n++
		}
	}
	return n
}

func newTestService(store ConvStore, pusher Pusher) *Service {
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "s"}
	cfg.Conversation.MaxListCount = 50
	cfg.Conversation.RevokeUnreadRollback = true
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	return New(cfg, store, pusher, logger, &metrics.Counters{})
}

func TestOnC2CSentUnreadAndListOrder(t *testing.T) {
	store := newMemStore()
	pusher := &memPusher{}
	svc := newTestService(store, pusher)

	now := time.Now().UTC().Truncate(time.Microsecond)
	err := svc.OnC2CSent(context.Background(), c2c.C2CSentEvent{
		SDKAppID: "10001", FromID: "u_a", ToID: "u_b",
		MsgID: "m1", MsgSeq: 1, MsgType: 1,
		Content: map[string]any{"text": "hello"}, Status: "normal", CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("OnC2CSent: %v", err)
	}
	unread, _ := store.GetUnread(context.Background(), "10001", "u_b", C2CConvID("u_a", "u_b"))
	if unread != 1 {
		t.Fatalf("receiver unread=%d, want 1", unread)
	}
	senderUnread, _ := store.GetUnread(context.Background(), "10001", "u_a", C2CConvID("u_a", "u_b"))
	if senderUnread != 0 {
		t.Fatalf("sender unread=%d, want 0", senderUnread)
	}
	if pusher.countCmd("push.conv.update") != 2 {
		t.Fatalf("want 2 conv pushes, got %d", pusher.countCmd("push.conv.update"))
	}

	later := now.Add(time.Minute)
	_ = svc.OnC2CSent(context.Background(), c2c.C2CSentEvent{
		SDKAppID: "10001", FromID: "u_c", ToID: "u_b",
		MsgID: "m2", MsgSeq: 1, MsgType: 1,
		Content: map[string]any{"text": "later"}, Status: "normal", CreatedAt: later,
	})
	_, _ = store.SetPinned(context.Background(), "10001", "u_b", C2CConvID("u_a", "u_b"), true, later)

	raw, code := svc.List(context.Background(), "10001", "u_b", json.RawMessage(`{"limit":10}`))
	if code != errcode.OK {
		t.Fatalf("list code=%d", code)
	}
	resp := raw.(*ListResp)
	if len(resp.Conversations) != 2 || resp.UnreadTotal != 2 {
		t.Fatalf("unexpected list: %+v", resp)
	}
	if resp.Conversations[0].ConvID != C2CConvID("u_a", "u_b") || !resp.Conversations[0].Pinned {
		t.Fatalf("pinned conv should be first: %+v", resp.Conversations[0])
	}
	if resp.Conversations[1].ConvID != C2CConvID("u_b", "u_c") {
		t.Fatalf("second should be newer unpinned: %+v", resp.Conversations[1])
	}
}

func TestOnC2CReadClearsUnread(t *testing.T) {
	store := newMemStore()
	svc := newTestService(store, &memPusher{})
	now := time.Now().UTC()
	_ = svc.OnC2CSent(context.Background(), c2c.C2CSentEvent{
		SDKAppID: "10001", FromID: "u_a", ToID: "u_b",
		MsgID: "m1", MsgSeq: 3, MsgType: 1,
		Content: map[string]any{"text": "hi"}, Status: "normal", CreatedAt: now,
	})
	err := svc.OnC2CRead(context.Background(), c2c.C2CReadEvent{
		SDKAppID: "10001", UserID: "u_b", PeerID: "u_a", ReadSeq: 3,
	})
	if err != nil {
		t.Fatalf("OnC2CRead: %v", err)
	}
	unread, _ := store.GetUnread(context.Background(), "10001", "u_b", C2CConvID("u_a", "u_b"))
	total, _ := store.GetUnreadTotal(context.Background(), "10001", "u_b")
	if unread != 0 || total != 0 {
		t.Fatalf("unread=%d total=%d, want 0/0", unread, total)
	}
	c, _ := store.Get(context.Background(), "10001", "u_b", C2CConvID("u_a", "u_b"), false)
	if c.SelfReadSeq != 3 {
		t.Fatalf("self_read_seq=%d, want 3", c.SelfReadSeq)
	}
	peer, _ := store.Get(context.Background(), "10001", "u_a", C2CConvID("u_a", "u_b"), false)
	if peer.PeerReadSeq != 3 {
		t.Fatalf("peer_read_seq=%d, want 3", peer.PeerReadSeq)
	}
}

func TestRevokeUnreadRollbackAndDeleteRevive(t *testing.T) {
	store := newMemStore()
	svc := newTestService(store, &memPusher{})
	now := time.Now().UTC()
	convID := C2CConvID("u_a", "u_b")
	_ = svc.OnC2CSent(context.Background(), c2c.C2CSentEvent{
		SDKAppID: "10001", FromID: "u_a", ToID: "u_b",
		MsgID: "m1", MsgSeq: 1, MsgType: 1,
		Content: map[string]any{"text": "hi"}, Status: "normal", CreatedAt: now,
	})
	err := svc.OnC2CRevoked(context.Background(), c2c.C2CRevokedEvent{
		SDKAppID: "10001", FromID: "u_a", ToID: "u_b",
		MsgID: "m1", MsgSeq: 1, MsgType: 1,
		Content: map[string]any{"text": "hi"}, RevokedAt: now.Add(time.Second),
	})
	if err != nil {
		t.Fatalf("OnC2CRevoked: %v", err)
	}
	unread, _ := store.GetUnread(context.Background(), "10001", "u_b", convID)
	if unread != 0 {
		t.Fatalf("after revoke unread=%d, want 0", unread)
	}
	c, _ := store.Get(context.Background(), "10001", "u_b", convID, false)
	if c.LastMsgSummary == nil || c.LastMsgSummary.Status != "revoked" {
		t.Fatalf("summary not revoked: %+v", c.LastMsgSummary)
	}

	_, code := svc.Delete(context.Background(), "10001", "u_b", json.RawMessage(`{"conv_id":"`+convID+`"}`))
	if code != errcode.OK {
		t.Fatalf("delete code=%d", code)
	}
	raw, code := svc.List(context.Background(), "10001", "u_b", json.RawMessage(`{}`))
	if code != errcode.OK || len(raw.(*ListResp).Conversations) != 0 {
		t.Fatalf("deleted conv should hide from list: %+v", raw)
	}

	_ = svc.OnC2CSent(context.Background(), c2c.C2CSentEvent{
		SDKAppID: "10001", FromID: "u_a", ToID: "u_b",
		MsgID: "m2", MsgSeq: 2, MsgType: 1,
		Content: map[string]any{"text": "again"}, Status: "normal", CreatedAt: now.Add(2 * time.Minute),
	})
	raw2, code2 := svc.List(context.Background(), "10001", "u_b", json.RawMessage(`{}`))
	if code2 != errcode.OK || len(raw2.(*ListResp).Conversations) != 1 {
		t.Fatalf("revived conv missing: %+v code=%d", raw2, code2)
	}
}

func TestConvReadAndValidation(t *testing.T) {
	store := newMemStore()
	svc := newTestService(store, &memPusher{})
	now := time.Now().UTC()
	_ = svc.OnC2CSent(context.Background(), c2c.C2CSentEvent{
		SDKAppID: "10001", FromID: "u_a", ToID: "u_b",
		MsgID: "m1", MsgSeq: 1, MsgType: 1,
		Content: map[string]any{"text": "hi"}, Status: "normal", CreatedAt: now,
	})
	convID := C2CConvID("u_a", "u_b")
	_, code := svc.Read(context.Background(), "10001", "u_b", json.RawMessage(`{"conv_id":"`+convID+`"}`))
	if code != errcode.OK {
		t.Fatalf("conv.read code=%d", code)
	}
	unread, _ := store.GetUnread(context.Background(), "10001", "u_b", convID)
	if unread != 0 {
		t.Fatalf("unread after conv.read=%d", unread)
	}
	c, _ := store.Get(context.Background(), "10001", "u_b", convID, false)
	if c.SelfReadSeq != 0 {
		t.Fatalf("conv.read must not advance self_read_seq, got %d", c.SelfReadSeq)
	}

	_, code = svc.Pin(context.Background(), "10001", "u_b", json.RawMessage(`{"conv_id":"bad","enabled":true}`))
	if code != errcode.ConvInvalidParam {
		t.Fatalf("bad conv_id want %d got %d", errcode.ConvInvalidParam, code)
	}
	_, code = svc.Mute(context.Background(), "10001", "u_b", json.RawMessage(`{"conv_id":"c2c:u_x:u_y","enabled":true}`))
	if code != errcode.ConvNotFound {
		t.Fatalf("missing conv want %d got %d", errcode.ConvNotFound, code)
	}
}

func TestBuildSummaryTruncate(t *testing.T) {
	long := ""
	for i := 0; i < 100; i++ {
		long += "字"
	}
	sum := BuildSummary(1, "u_a", "normal", map[string]any{"text": long})
	if len([]rune(sum.Text)) != summaryTextMaxRunes {
		t.Fatalf("text runes=%d, want %d", len([]rune(sum.Text)), summaryTextMaxRunes)
	}
	if got := BuildSummary(2, "u_a", "normal", map[string]any{"url": "https://img"}).Text; got != "[图片]" {
		t.Fatalf("image summary=%q, want [图片]", got)
	}
	if got := BuildSummary(8, "u_a", "normal", map[string]any{"desc": "订单卡片"}).Text; got != "订单卡片" {
		t.Fatalf("custom summary=%q, want 订单卡片", got)
	}
}

func TestSyncPull(t *testing.T) {
	store := newMemStore()
	svc := newTestService(store, &memPusher{})
	base := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

	_ = svc.OnC2CSent(context.Background(), c2c.C2CSentEvent{
		SDKAppID: "10001", FromID: "u_a", ToID: "u_b",
		MsgID: "m1", MsgSeq: 1, MsgType: 1,
		Content: map[string]any{"text": "first"}, Status: "normal", CreatedAt: base,
	})
	_ = svc.OnC2CSent(context.Background(), c2c.C2CSentEvent{
		SDKAppID: "10001", FromID: "u_c", ToID: "u_b",
		MsgID: "m2", MsgSeq: 1, MsgType: 2,
		Content: map[string]any{"url": "https://cdn/a.png"}, Status: "normal", CreatedAt: base.Add(time.Minute),
	})

	raw, code := svc.SyncPull(context.Background(), "10001", "u_b", json.RawMessage(`{"updated_after":"`+base.Format(time.RFC3339Nano)+`"}`))
	if code != errcode.OK {
		t.Fatalf("SyncPull code=%d", code)
	}
	resp := raw.(*SyncPullResp)
	if len(resp.Conversations) != 1 || resp.Conversations[0].PeerID != "u_c" {
		t.Fatalf("unexpected sync pull conversations: %+v", resp.Conversations)
	}
	if resp.UnreadTotal != 2 {
		t.Fatalf("unread_total=%d, want 2", resp.UnreadTotal)
	}
}
