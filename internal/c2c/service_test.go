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
	msgs         map[string]*Message
	seqs         map[string]int64
	insertDupErr bool
}

func newMemStore() *memStore {
	return &memStore{
		idem: make(map[string]IdemResult),
		msgs: make(map[string]*Message),
		seqs: make(map[string]int64),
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
	return nil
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
		{"unsupported msg type", `{"to":"u_b","type":2,"content":{"text":"hi"},"client_msg_id":"c1"}`, errcode.C2CNotSupported},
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
