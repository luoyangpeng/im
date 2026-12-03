package avsignal

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

type memAVStore struct {
	mu       sync.Mutex
	calls    map[string]*Call
	userCall map[string]string
	timeouts map[string]map[string]int64 // app -> member -> deadline ms
	records  map[string]*CallRecord
}

func newMemAVStore() *memAVStore {
	return &memAVStore{
		calls:    make(map[string]*Call),
		userCall: make(map[string]string),
		timeouts: make(map[string]map[string]int64),
		records:  make(map[string]*CallRecord),
	}
}

func (m *memAVStore) callKey(sdkAppID, callID string) string {
	return sdkAppID + ":" + callID
}

func (m *memAVStore) SaveCall(_ context.Context, call *Call, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *call
	cp.Participants = append([]Participant(nil), call.Participants...)
	cp.Callees = append([]string(nil), call.Callees...)
	m.calls[m.callKey(call.SDKAppID, call.CallID)] = &cp
	return nil
}

func (m *memAVStore) GetCall(_ context.Context, sdkAppID, callID string) (*Call, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.calls[m.callKey(sdkAppID, callID)]
	if !ok {
		return nil, nil
	}
	cp := *c
	cp.Participants = append([]Participant(nil), c.Participants...)
	cp.Callees = append([]string(nil), c.Callees...)
	return &cp, nil
}

func (m *memAVStore) DeleteCall(_ context.Context, sdkAppID, callID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.calls, m.callKey(sdkAppID, callID))
	return nil
}

func (m *memAVStore) SetUserCall(_ context.Context, sdkAppID, userID, callID string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.userCall[sdkAppID+":"+userID] = callID
	return nil
}

func (m *memAVStore) GetUserCall(_ context.Context, sdkAppID, userID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.userCall[sdkAppID+":"+userID], nil
}

func (m *memAVStore) ClearUserCall(_ context.Context, sdkAppID, userID, expectCallID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := sdkAppID + ":" + userID
	if m.userCall[key] == expectCallID {
		delete(m.userCall, key)
	}
	return nil
}

func (m *memAVStore) ScheduleTimeout(_ context.Context, sdkAppID, callID, userID string, deadline time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.timeouts[sdkAppID] == nil {
		m.timeouts[sdkAppID] = make(map[string]int64)
	}
	m.timeouts[sdkAppID][timeoutMember(callID, userID)] = deadline.UnixMilli()
	return nil
}

func (m *memAVStore) RemoveTimeout(_ context.Context, sdkAppID, callID, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.timeouts[sdkAppID] != nil {
		delete(m.timeouts[sdkAppID], timeoutMember(callID, userID))
	}
	return nil
}

func (m *memAVStore) PopDueTimeouts(_ context.Context, sdkAppID string, now time.Time, limit int64) ([]TimeoutItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	bucket := m.timeouts[sdkAppID]
	if bucket == nil {
		return nil, nil
	}
	nowMS := now.UnixMilli()
	out := make([]TimeoutItem, 0)
	for member, deadline := range bucket {
		if deadline > nowMS {
			continue
		}
		callID, userID, ok := parseTimeoutMember(member)
		if !ok {
			continue
		}
		out = append(out, TimeoutItem{CallID: callID, UserID: userID})
		delete(bucket, member)
		if int64(len(out)) >= limit {
			break
		}
	}
	return out, nil
}

func (m *memAVStore) InsertCallRecord(_ context.Context, rec *CallRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *rec
	m.records[rec.SDKAppID+":"+rec.CallID] = &cp
	return nil
}

func (m *memAVStore) UpdateCallRecord(_ context.Context, rec *CallRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := rec.SDKAppID + ":" + rec.CallID
	if _, ok := m.records[key]; !ok {
		return sql.ErrNoRows
	}
	cp := *rec
	m.records[key] = &cp
	return nil
}

type memPusher struct {
	mu     sync.Mutex
	frames []pushFrame
}

type pushFrame struct {
	SDKAppID string
	UserID   string
	Cmd      string
	Body     any
}

func (p *memPusher) PushToUser(sdkAppID, userID, cmd, _ string, body any) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.frames = append(p.frames, pushFrame{SDKAppID: sdkAppID, UserID: userID, Cmd: cmd, Body: body})
	return 1
}

func (p *memPusher) PushToUserExcept(sdkAppID, userID, _, cmd, _ string, body any) int {
	return p.PushToUser(sdkAppID, userID, cmd, "", body)
}

func (p *memPusher) find(cmd, userID string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, f := range p.frames {
		if f.Cmd == cmd && f.UserID == userID {
			n++
		}
	}
	return n
}

func testAVService(store DataStore, pusher Pusher) *Service {
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "test"}
	cfg.AV.Enabled = true
	cfg.AV.DefaultTimeoutSec = 60
	cfg.AV.MaxCallees = 9
	cfg.AV.CallTTL = time.Hour
	cfg.AV.TokenTTL = time.Hour
	return New(cfg, store, MockAdapter{}, pusher, slog.New(slog.NewTextHandler(io.Discard, nil)), &metrics.Counters{})
}

func TestInviteAcceptHangup(t *testing.T) {
	t.Parallel()
	store := newMemAVStore()
	pusher := &memPusher{}
	svc := testAVService(store, pusher)
	ctx := context.Background()

	inviteBody, _ := json.Marshal(map[string]any{
		"callees": []string{"u_b"}, "media_type": "video", "timeout_sec": 30,
	})
	resp, code := svc.Invite(ctx, "10001", "u_a", inviteBody)
	if code != errcode.OK {
		t.Fatalf("invite code=%d", code)
	}
	m := resp.(map[string]any)
	callID, _ := m["call_id"].(string)
	token, _ := m["token"].(string)
	roomID, _ := m["room_id"].(string)
	if callID == "" || token == "" || roomID == "" {
		t.Fatalf("invite resp incomplete: %#v", m)
	}
	if pusher.find("push.av.invite", "u_b") != 1 {
		t.Fatalf("expected invite push to u_b")
	}

	acceptBody, _ := json.Marshal(map[string]any{"call_id": callID})
	accResp, code := svc.Accept(ctx, "10001", "u_b", "conn_b", acceptBody)
	if code != errcode.OK {
		t.Fatalf("accept code=%d", code)
	}
	am := accResp.(map[string]any)
	if am["token"] == "" || am["room_id"] != roomID {
		t.Fatalf("accept resp incomplete: %#v", am)
	}
	if pusher.find("push.av.accepted", "u_a") != 1 {
		t.Fatalf("expected accepted push to caller")
	}

	hangBody, _ := json.Marshal(map[string]any{"call_id": callID})
	hangResp, code := svc.Hangup(ctx, "10001", "u_a", hangBody)
	if code != errcode.OK {
		t.Fatalf("hangup code=%d", code)
	}
	if hangResp.(map[string]any)["state"] != CallStateEnded {
		t.Fatalf("hangup state=%v", hangResp)
	}
	if pusher.find("push.av.hangup", "u_b") != 1 {
		t.Fatalf("expected hangup push to callee")
	}
	busy, _ := store.GetUserCall(ctx, "10001", "u_a")
	if busy != "" {
		t.Fatalf("caller still busy: %s", busy)
	}
}

func TestInviteRejectFailsCall(t *testing.T) {
	t.Parallel()
	store := newMemAVStore()
	pusher := &memPusher{}
	svc := testAVService(store, pusher)
	ctx := context.Background()

	inviteBody, _ := json.Marshal(map[string]any{"callees": []string{"u_b"}, "media_type": "audio"})
	resp, code := svc.Invite(ctx, "10001", "u_a", inviteBody)
	if code != errcode.OK {
		t.Fatalf("invite code=%d", code)
	}
	callID := resp.(map[string]any)["call_id"].(string)

	rejBody, _ := json.Marshal(map[string]any{"call_id": callID})
	out, code := svc.Reject(ctx, "10001", "u_b", rejBody)
	if code != errcode.OK {
		t.Fatalf("reject code=%d", code)
	}
	if out.(map[string]any)["state"] != CallStateFailed {
		t.Fatalf("want failed, got %v", out)
	}
	if pusher.find("push.av.rejected", "u_a") != 1 {
		t.Fatalf("expected rejected push")
	}
	call, _ := store.GetCall(ctx, "10001", callID)
	if call != nil {
		t.Fatalf("call should be deleted from hot store")
	}
}

func TestInviteCancel(t *testing.T) {
	t.Parallel()
	store := newMemAVStore()
	pusher := &memPusher{}
	svc := testAVService(store, pusher)
	ctx := context.Background()

	inviteBody, _ := json.Marshal(map[string]any{"callees": []string{"u_b"}, "media_type": "video"})
	resp, code := svc.Invite(ctx, "10001", "u_a", inviteBody)
	if code != errcode.OK {
		t.Fatalf("invite code=%d", code)
	}
	callID := resp.(map[string]any)["call_id"].(string)

	canBody, _ := json.Marshal(map[string]any{"call_id": callID})
	out, code := svc.Cancel(ctx, "10001", "u_a", canBody)
	if code != errcode.OK {
		t.Fatalf("cancel code=%d", code)
	}
	if out.(map[string]any)["state"] != CallStateCanceled {
		t.Fatalf("want canceled, got %v", out)
	}
	if pusher.find("push.av.canceled", "u_b") != 1 {
		t.Fatalf("expected canceled push")
	}
}

func TestInviteBusyCallee(t *testing.T) {
	t.Parallel()
	store := newMemAVStore()
	pusher := &memPusher{}
	svc := testAVService(store, pusher)
	ctx := context.Background()

	_ = store.SetUserCall(ctx, "10001", "u_b", "call_other", time.Hour)
	inviteBody, _ := json.Marshal(map[string]any{"callees": []string{"u_b"}, "media_type": "video"})
	_, code := svc.Invite(ctx, "10001", "u_a", inviteBody)
	if code != errcode.AVBusy {
		t.Fatalf("want busy %d, got %d", errcode.AVBusy, code)
	}
}

func TestTimeoutScan(t *testing.T) {
	t.Parallel()
	store := newMemAVStore()
	pusher := &memPusher{}
	svc := testAVService(store, pusher)
	ctx := context.Background()

	inviteBody, _ := json.Marshal(map[string]any{
		"callees": []string{"u_b"}, "media_type": "video", "timeout_sec": 1,
	})
	resp, code := svc.Invite(ctx, "10001", "u_a", inviteBody)
	if code != errcode.OK {
		t.Fatalf("invite code=%d", code)
	}
	callID := resp.(map[string]any)["call_id"].(string)

	// 将超时点拨到过去
	store.mu.Lock()
	store.timeouts["10001"][timeoutMember(callID, "u_b")] = time.Now().UTC().Add(-time.Second).UnixMilli()
	store.mu.Unlock()

	svc.applyTimeout(ctx, "10001", callID, "u_b", time.Now().UTC())
	if pusher.find("push.av.timeout", "u_a") != 1 {
		t.Fatalf("expected timeout push to caller")
	}
	call, _ := store.GetCall(ctx, "10001", callID)
	if call != nil {
		t.Fatalf("timed-out 1v1 call should be finalized")
	}
}

func TestMockAdapterMintToken(t *testing.T) {
	t.Parallel()
	ad := MockAdapter{}
	room, err := ad.CreateRoom(context.Background(), "10001", map[string]string{"call_id": "c1"})
	if err != nil || room == "" {
		t.Fatalf("create room: %v %s", err, room)
	}
	tok, err := ad.MintToken(context.Background(), room, "u_a", RoleCaller, time.Hour)
	if err != nil || tok == "" {
		t.Fatalf("mint: %v %s", err, tok)
	}
}
