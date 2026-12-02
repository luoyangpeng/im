package c2c

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

type memStore struct {
	mu           sync.Mutex
	idem         map[string]IdemResult
	msgs         map[string]*Message // key: sdk|from|to|client_msg_id
	byMsgID      map[string]*Message // key: sdk|msg_id
	seqs         map[string]int64
	reads        map[string]int64 // key: sdk|user|peer
	insertDupErr bool
}

func newMemStore() *memStore {
	return &memStore{
		idem:    make(map[string]IdemResult),
		msgs:    make(map[string]*Message),
		byMsgID: make(map[string]*Message),
		seqs:    make(map[string]int64),
		reads:   make(map[string]int64),
	}
}

func (m *memStore) msgKey(sdkAppID, fromID, toID, clientMsgID string) string {
	return sdkAppID + "|" + fromID + "|" + toID + "|" + clientMsgID
}

func (m *memStore) GetIdem(_ context.Context, sdkAppID, fromID, toID, clientMsgID string) (*IdemResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	res, ok := m.idem[m.msgKey(sdkAppID, fromID, toID, clientMsgID)]
	if !ok {
		return nil, nil
	}
	cp := res
	return &cp, nil
}

func (m *memStore) SetIdem(_ context.Context, sdkAppID, fromID, toID, clientMsgID string, res IdemResult, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.idem[m.msgKey(sdkAppID, fromID, toID, clientMsgID)] = res
	return nil
}

func (m *memStore) FindByClientMsgID(_ context.Context, sdkAppID, fromID, toID, clientMsgID string) (*Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	msg, ok := m.msgs[m.msgKey(sdkAppID, fromID, toID, clientMsgID)]
	if !ok {
		return nil, nil
	}
	cp := *msg
	return &cp, nil
}

func (m *memStore) NextSeq(_ context.Context, sdkAppID, convKey string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := sdkAppID + ":" + convKey
	m.seqs[k]++
	return m.seqs[k], nil
}

func (m *memStore) Insert(_ context.Context, msg *Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := m.msgKey(msg.SDKAppID, msg.FromID, msg.ToID, msg.ClientMsgID)
	if _, exists := m.msgs[k]; exists || m.insertDupErr {
		return ErrDuplicateKey
	}
	cp := *msg
	m.msgs[k] = &cp
	m.byMsgID[msg.SDKAppID+"|"+msg.MsgID] = &cp
	return nil
}

func (m *memStore) FindByMsgID(_ context.Context, sdkAppID, msgID string) (*Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	msg, ok := m.byMsgID[sdkAppID+"|"+msgID]
	if !ok {
		return nil, nil
	}
	cp := *msg
	if msg.RevokedAt != nil {
		t := *msg.RevokedAt
		cp.RevokedAt = &t
	}
	return &cp, nil
}

func (m *memStore) ListByConvSeq(_ context.Context, sdkAppID, convKey string, lastSeq int64, limit int, direction string) ([]*Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var matched []*Message
	for _, msg := range m.msgs {
		if msg.SDKAppID != sdkAppID || msg.ConvKey != convKey {
			continue
		}
		switch direction {
		case RoamNewer:
			if msg.MsgSeq > lastSeq {
				cp := *msg
				matched = append(matched, &cp)
			}
		default:
			upper := lastSeq
			if upper <= 0 {
				upper = 1<<63 - 1
			}
			if msg.MsgSeq < upper {
				cp := *msg
				matched = append(matched, &cp)
			}
		}
	}
	// 简单排序
	for i := 0; i < len(matched); i++ {
		for j := i + 1; j < len(matched); j++ {
			less := matched[i].MsgSeq < matched[j].MsgSeq
			if direction != RoamNewer {
				less = matched[i].MsgSeq > matched[j].MsgSeq
			}
			if !less {
				matched[i], matched[j] = matched[j], matched[i]
			}
		}
	}
	if len(matched) > limit+1 {
		matched = matched[:limit+1]
	}
	return matched, nil
}

func (m *memStore) MarkRevoked(_ context.Context, sdkAppID, msgID string, revokedAt time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	msg, ok := m.byMsgID[sdkAppID+"|"+msgID]
	if !ok || msg.Status != statusNormal {
		return 0, nil
	}
	t := revokedAt.UTC()
	msg.Status = statusRevoked
	msg.RevokedAt = &t
	return 1, nil
}

func (m *memStore) GetReadSeq(_ context.Context, sdkAppID, userID, peerID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reads[sdkAppID+"|"+userID+"|"+peerID], nil
}

func (m *memStore) AdvanceReadSeq(_ context.Context, sdkAppID, userID, peerID string, readSeq int64, _ time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := sdkAppID + "|" + userID + "|" + peerID
	if cur := m.reads[k]; cur >= readSeq {
		return cur, nil
	}
	m.reads[k] = readSeq
	return readSeq, nil
}

type pushRecord struct {
	sdkAppID string
	userID   string
	cmd      string
	pushID   string
	body     any
}

type memPusher struct {
	mu      sync.Mutex
	records []pushRecord
}

func (p *memPusher) PushToUser(sdkAppID, userID, cmd, pushID string, body any) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.records = append(p.records, pushRecord{
		sdkAppID: sdkAppID,
		userID:   userID,
		cmd:      cmd,
		pushID:   pushID,
		body:     body,
	})
	return 1
}

func (p *memPusher) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.records)
}

func newTestService(store MessageStore, pusher Pusher) *Service {
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "s1"}
	cfg.C2C.MaxTextBytes = 32
	cfg.C2C.RevokeWindow = 2 * time.Minute
	cfg.C2C.MaxRoamCount = 50
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	return New(cfg, store, pusher, logger, &metrics.Counters{})
}

func TestSendValidation(t *testing.T) {
	svc := newTestService(newMemStore(), &memPusher{})

	tests := []struct {
		name     string
		body     string
		wantCode int
	}{
		{"bad json", `{bad`, errcode.C2CInvalidParam},
		{"missing to", `{"type":1,"content":{"text":"hi"},"client_msg_id":"c1"}`, errcode.C2CInvalidParam},
		{"self send", `{"to":"u_a","type":1,"content":{"text":"hi"},"client_msg_id":"c1"}`, errcode.C2CInvalidParam},
		{"colon in to", `{"to":"u:b","type":1,"content":{"text":"hi"},"client_msg_id":"c1"}`, errcode.C2CInvalidParam},
		{"colon in client_msg_id", `{"to":"u_b","type":1,"content":{"text":"hi"},"client_msg_id":"c:1"}`, errcode.C2CInvalidParam},
		{"unsupported msg type", `{"to":"u_b","type":99,"content":{"text":"hi"},"client_msg_id":"c1"}`, errcode.C2CNotSupported},
		{"non-string text", `{"to":"u_b","type":1,"content":{"text":123},"client_msg_id":"c1"}`, errcode.C2CInvalidParam},
		{"empty text", `{"to":"u_b","type":1,"content":{"text":""},"client_msg_id":"c1"}`, errcode.C2CInvalidParam},
		{"text exceeds max bytes", `{"to":"u_b","type":1,"content":{"text":"` + strings.Repeat("a", 33) + `"},"client_msg_id":"c1"}`, errcode.C2CInvalidParam},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, code := svc.Send(context.Background(), "10001", "u_a", json.RawMessage(tc.body))
			if code != tc.wantCode {
				t.Fatalf("Send() code=%d, want %d", code, tc.wantCode)
			}
		})
	}
}

func TestSendIdempotencyAndUserIsolation(t *testing.T) {
	store := newMemStore()
	pusher := &memPusher{}
	svc := newTestService(store, pusher)

	bodyA := json.RawMessage(`{"to":"u_b","type":1,"content":{"text":"hello"},"client_msg_id":"same_id"}`)
	raw1, code1 := svc.Send(context.Background(), "10001", "u_a", bodyA)
	if code1 != errcode.OK {
		t.Fatalf("first send failed: code=%d", code1)
	}
	resp1 := raw1.(*SendResp)
	if resp1.Duplicate || resp1.MsgSeq != 1 || pusher.count() != 1 {
		t.Fatalf("unexpected first send result: %+v pushes=%d", resp1, pusher.count())
	}

	// 同一发送方重复发送同一 client_msg_id，应命中 Redis 幂等且 CreatedAt 保持原值、不重复推送。
	time.Sleep(5 * time.Millisecond)
	raw2, code2 := svc.Send(context.Background(), "10001", "u_a", bodyA)
	if code2 != errcode.OK {
		t.Fatalf("duplicate send failed: code=%d", code2)
	}
	resp2 := raw2.(*SendResp)
	if !resp2.Duplicate || resp2.MsgID != resp1.MsgID || resp2.MsgSeq != resp1.MsgSeq || !resp2.CreatedAt.Equal(resp1.CreatedAt) {
		t.Fatalf("duplicate send mismatch: first=%+v second=%+v", resp1, resp2)
	}
	if pusher.count() != 1 {
		t.Fatalf("duplicate send should not push again, got %d pushes", pusher.count())
	}

	// 不同用户使用相同 client_msg_id，必须完全隔离，不能命中 u_a 的幂等缓存。
	bodyC := json.RawMessage(`{"to":"u_d","type":1,"content":{"text":"from c"},"client_msg_id":"same_id"}`)
	raw3, code3 := svc.Send(context.Background(), "10001", "u_c", bodyC)
	if code3 != errcode.OK {
		t.Fatalf("other user send failed: code=%d", code3)
	}
	resp3 := raw3.(*SendResp)
	if resp3.Duplicate || resp3.MsgID == resp1.MsgID || pusher.count() != 2 {
		t.Fatalf("cross-user idem collision detected: resp1=%+v resp3=%+v pushes=%d", resp1, resp3, pusher.count())
	}
}

func TestSendDuplicateKeyFallback(t *testing.T) {
	store := newMemStore()
	pusher := &memPusher{}
	svc := newTestService(store, pusher)

	// 预置一条已存在记录，但通过自定义 wrapper 模拟前置 FindByClientMsgID 并发穿透、Insert 撞唯一索引。
	createdAt := time.Now().UTC().Add(-time.Second)
	existing := &Message{
		SDKAppID:    "10001",
		MsgID:       "m_existing",
		ClientMsgID: "c_race",
		FromID:      "u_a",
		ToID:        "u_b",
		ConvKey:     ConvKey("u_a", "u_b"),
		MsgSeq:      7,
		MsgType:     MsgText,
		Content:     map[string]any{"text": "hi"},
		Status:      "normal",
		CreatedAt:   createdAt,
	}
	store.msgs[store.msgKey("10001", "u_a", "u_b", "c_race")] = existing

	raceStore := &raceFallbackStore{memStore: store}
	svc.store = raceStore

	body := json.RawMessage(`{"to":"u_b","type":1,"content":{"text":"hi"},"client_msg_id":"c_race"}`)
	raw, code := svc.Send(context.Background(), "10001", "u_a", body)
	if code != errcode.OK {
		t.Fatalf("expected OK on dup-key fallback, got %d", code)
	}
	resp := raw.(*SendResp)
	if !resp.Duplicate || resp.MsgID != "m_existing" || resp.MsgSeq != 7 || !resp.CreatedAt.Equal(createdAt) {
		t.Fatalf("unexpected fallback resp: %+v", resp)
	}
}

type raceFallbackStore struct {
	*memStore
	findCalls int
}

func (r *raceFallbackStore) FindByClientMsgID(ctx context.Context, sdkAppID, fromID, toID, clientMsgID string) (*Message, error) {
	r.findCalls++
	if r.findCalls == 1 {
		// 模拟第一次并发检查穿透
		return nil, nil
	}
	return r.memStore.FindByClientMsgID(ctx, sdkAppID, fromID, toID, clientMsgID)
}

func TestRoamValidationAndPaging(t *testing.T) {
	store := newMemStore()
	svc := newTestService(store, &memPusher{})

	// 预置 3 条消息
	for i := int64(1); i <= 3; i++ {
		msg := &Message{
			SDKAppID:    "10001",
			MsgID:       "m_" + string(rune('a'+i-1)),
			ClientMsgID: "c_" + string(rune('a'+i-1)),
			FromID:      "u_a",
			ToID:        "u_b",
			ConvKey:     ConvKey("u_a", "u_b"),
			MsgSeq:      i,
			MsgType:     MsgText,
			Content:     map[string]any{"text": "t"},
			Status:      statusNormal,
			CreatedAt:   time.Now().UTC(),
		}
		if err := store.Insert(context.Background(), msg); err != nil {
			t.Fatalf("seed insert: %v", err)
		}
	}

	_, code := svc.Roam(context.Background(), "10001", "u_a", json.RawMessage(`{"peer":"u_a","count":10}`))
	if code != errcode.C2CInvalidParam {
		t.Fatalf("self peer should fail, got %d", code)
	}

	raw, code := svc.Roam(context.Background(), "10001", "u_a", json.RawMessage(`{"peer":"u_b","last_seq":0,"count":2,"direction":"older"}`))
	if code != errcode.OK {
		t.Fatalf("roam failed: %d", code)
	}
	resp := raw.(*RoamResp)
	if !resp.HasMore || len(resp.Messages) != 2 || resp.Messages[0].MsgSeq != 3 || resp.Messages[1].MsgSeq != 2 {
		t.Fatalf("unexpected older roam: %+v", resp)
	}

	raw2, code2 := svc.Roam(context.Background(), "10001", "u_a", json.RawMessage(`{"peer":"u_b","last_seq":1,"count":10,"direction":"newer"}`))
	if code2 != errcode.OK {
		t.Fatalf("newer roam failed: %d", code2)
	}
	resp2 := raw2.(*RoamResp)
	if resp2.HasMore || len(resp2.Messages) != 2 || resp2.Messages[0].MsgSeq != 2 || resp2.Messages[1].MsgSeq != 3 {
		t.Fatalf("unexpected newer roam: %+v", resp2)
	}
}

func TestRevokeRules(t *testing.T) {
	store := newMemStore()
	pusher := &memPusher{}
	svc := newTestService(store, pusher)

	now := time.Now().UTC().Truncate(time.Microsecond)
	fresh := &Message{
		SDKAppID: "10001", MsgID: "m_fresh", ClientMsgID: "c_fresh",
		FromID: "u_a", ToID: "u_b", ConvKey: ConvKey("u_a", "u_b"),
		MsgSeq: 1, MsgType: MsgText, Content: map[string]any{"text": "hi"},
		Status: statusNormal, CreatedAt: now,
	}
	old := &Message{
		SDKAppID: "10001", MsgID: "m_old", ClientMsgID: "c_old",
		FromID: "u_a", ToID: "u_b", ConvKey: ConvKey("u_a", "u_b"),
		MsgSeq: 2, MsgType: MsgText, Content: map[string]any{"text": "old"},
		Status: statusNormal, CreatedAt: now.Add(-3 * time.Minute),
	}
	_ = store.Insert(context.Background(), fresh)
	_ = store.Insert(context.Background(), old)

	_, code := svc.Revoke(context.Background(), "10001", "u_b", json.RawMessage(`{"msg_id":"m_fresh"}`))
	if code != errcode.C2CRevokeDenied {
		t.Fatalf("peer revoke want denied, got %d", code)
	}

	_, code = svc.Revoke(context.Background(), "10001", "u_a", json.RawMessage(`{"msg_id":"m_old"}`))
	if code != errcode.C2CRevokeExpired {
		t.Fatalf("expired revoke want %d, got %d", errcode.C2CRevokeExpired, code)
	}

	raw, code := svc.Revoke(context.Background(), "10001", "u_a", json.RawMessage(`{"msg_id":"m_fresh"}`))
	if code != errcode.OK {
		t.Fatalf("revoke failed: %d", code)
	}
	resp := raw.(*RevokeResp)
	if resp.Duplicate || resp.MsgID != "m_fresh" || pusher.count() != 1 {
		t.Fatalf("unexpected revoke resp: %+v pushes=%d", resp, pusher.count())
	}
	if pusher.records[0].cmd != "push.c2c.revoke" || pusher.records[0].userID != "u_b" {
		t.Fatalf("unexpected revoke push: %+v", pusher.records[0])
	}

	raw2, code2 := svc.Revoke(context.Background(), "10001", "u_a", json.RawMessage(`{"msg_id":"m_fresh"}`))
	if code2 != errcode.OK {
		t.Fatalf("idempotent revoke failed: %d", code2)
	}
	if !raw2.(*RevokeResp).Duplicate || pusher.count() != 1 {
		t.Fatalf("idempotent revoke should not re-push")
	}
}

func TestReadAdvanceAndPush(t *testing.T) {
	store := newMemStore()
	pusher := &memPusher{}
	svc := newTestService(store, pusher)

	raw, code := svc.Read(context.Background(), "10001", "u_a", json.RawMessage(`{"peer":"u_b","read_seq":5}`))
	if code != errcode.OK {
		t.Fatalf("read failed: %d", code)
	}
	if raw.(*ReadResp).ReadSeq != 5 || pusher.count() != 1 {
		t.Fatalf("unexpected first read: %+v pushes=%d", raw, pusher.count())
	}
	if pusher.records[0].cmd != "push.c2c.read" || pusher.records[0].userID != "u_b" {
		t.Fatalf("unexpected read push: %+v", pusher.records[0])
	}

	raw2, code2 := svc.Read(context.Background(), "10001", "u_a", json.RawMessage(`{"peer":"u_b","read_seq":3}`))
	if code2 != errcode.OK || raw2.(*ReadResp).ReadSeq != 5 || pusher.count() != 1 {
		t.Fatalf("read should be monotonic: resp=%+v pushes=%d", raw2, pusher.count())
	}

	_, code3 := svc.Read(context.Background(), "10001", "u_a", json.RawMessage(`{"peer":"u_b","read_seq":8}`))
	if code3 != errcode.OK || pusher.count() != 2 {
		t.Fatalf("advance read should push again, pushes=%d", pusher.count())
	}
}
