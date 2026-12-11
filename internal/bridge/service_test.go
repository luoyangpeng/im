package bridge

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"im/internal/c2c"
	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
	"im/internal/tencentim"
)

type memBridgeStore struct {
	mu     sync.Mutex
	routes map[string]bool
	txToS  map[string]string
	sToTx  map[string]string
}

func newMemBridgeStore() *memBridgeStore {
	return &memBridgeStore{
		routes: make(map[string]bool),
		txToS:  make(map[string]string),
		sToTx:  make(map[string]string),
	}
}

func (m *memBridgeStore) UpdateRoutes(_ context.Context, sdkAppID string, add, remove []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range add {
		m.routes[sdkAppID+":"+u] = true
	}
	for _, u := range remove {
		delete(m.routes, sdkAppID+":"+u)
	}
	return nil
}

func (m *memBridgeStore) IsSelfHosted(_ context.Context, sdkAppID, userID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.routes[sdkAppID+":"+userID], nil
}

func (m *memBridgeStore) ListSelfRoutes(_ context.Context, sdkAppID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0)
	for key, ok := range m.routes {
		if !ok {
			continue
		}
		parts := strings.SplitN(key, ":", 2)
		if len(parts) == 2 && parts[0] == sdkAppID {
			out = append(out, parts[1])
		}
	}
	return out, nil
}

func (m *memBridgeStore) SaveMsgMapping(_ context.Context, sdkAppID, txMsgKey, selfMsgID string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.txToS[sdkAppID+":"+txMsgKey] = selfMsgID
	m.sToTx[sdkAppID+":"+selfMsgID] = txMsgKey
	return nil
}

func (m *memBridgeStore) GetSelfMsgID(_ context.Context, sdkAppID, txMsgKey string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.txToS[sdkAppID+":"+txMsgKey], nil
}

func (m *memBridgeStore) GetTxMsgKey(_ context.Context, sdkAppID, selfMsgID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sToTx[sdkAppID+":"+selfMsgID], nil
}

type stubC2C struct {
	mu      sync.Mutex
	sent    []c2c.SendReq
	revoked []string
}

func (s *stubC2C) SendSystem(_ context.Context, _, _ string, req c2c.SendReq, _ c2c.SystemSendOptions) (*c2c.SendResp, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, req)
	return &c2c.SendResp{MsgID: "m_self_1", MsgSeq: 1, CreatedAt: time.Now().UTC()}, errcode.OK
}

func (s *stubC2C) ForceRevoke(_ context.Context, _, msgID, _ string) (*c2c.RevokeResp, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked = append(s.revoked, msgID)
	return &c2c.RevokeResp{MsgID: msgID, RevokedAt: time.Now().UTC()}, errcode.OK
}

type stubTxSender struct {
	mu        sync.Mutex
	sent      []tencentim.SendC2CReq
	withdrawn []string
}

func (t *stubTxSender) SendC2C(_ context.Context, req tencentim.SendC2CReq) (*tencentim.SendC2CResp, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sent = append(t.sent, req)
	return &tencentim.SendC2CResp{MsgKey: "tx_k_1"}, nil
}

func (t *stubTxSender) WithdrawC2C(_ context.Context, _, _, msgKey string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.withdrawn = append(t.withdrawn, msgKey)
	return nil
}

func TestDualBridgeAndLoopPrevention(t *testing.T) {
	cfg := config.Default()
	cfg.Bridge.Enabled = true
	cfg.Bridge.SDKAppID = "10001"
	store := newMemBridgeStore()
	_ = store.UpdateRoutes(context.Background(), "10001", []string{"u_self"}, nil)

	c2cStub := &stubC2C{}
	txStub := &stubTxSender{}
	svc := New(cfg, store, c2cStub, txStub, slog.New(slog.NewJSONHandler(io.Discard, nil)), &metrics.Counters{})

	ctx, cancel := context.WithCancel(context.Background())
	svc.Start(ctx)
	defer func() {
		cancel()
		svc.Wait()
	}()

	// 1. 腾讯 -> 自建（正常转发）
	cbBody := `{"CallbackCommand":"C2C.CallbackAfterSendMsg","From_Account":"u_old","To_Account":"u_self","MsgKey":"mk_1","MsgBody":[{"MsgType":"TIMTextElem","MsgContent":{"Text":"from tx"}}]}`
	rec := httptest.NewRecorder()
	svc.ServeTencentCallback(rec, httptest.NewRequest(http.MethodPost, "/v1/bridge/tencent/callback", bytes.NewBufferString(cbBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("cb status=%d", rec.Code)
	}
	if len(c2cStub.sent) != 1 || c2cStub.sent[0].Content["text"] != "from tx" {
		t.Fatalf("expected forwarded to self, got %+v", c2cStub.sent)
	}

	// 2. 腾讯 -> 自建（带自建防环标，必须丢弃）
	loopBody := `{"CallbackCommand":"C2C.CallbackAfterSendMsg","From_Account":"u_old","To_Account":"u_self","MsgKey":"mk_2","CloudCustomData":"{\"_im_bridge\":\"self\"}","MsgBody":[{"MsgType":"TIMTextElem","MsgContent":{"Text":"loop"}}]}`
	rec2 := httptest.NewRecorder()
	svc.ServeTencentCallback(rec2, httptest.NewRequest(http.MethodPost, "/v1/bridge/tencent/callback", bytes.NewBufferString(loopBody)))
	if len(c2cStub.sent) != 1 {
		t.Fatalf("loop message should be ignored, sent=%d", len(c2cStub.sent))
	}

	// 3. 腾讯撤回回调透传至自建
	wdBody := `{"CallbackCommand":"C2C.CallbackAfterMsgWithDraw","From_Account":"u_old","To_Account":"u_self","MsgKey":"mk_1"}`
	rec3 := httptest.NewRecorder()
	svc.ServeTencentCallback(rec3, httptest.NewRequest(http.MethodPost, "/v1/bridge/tencent/callback", bytes.NewBufferString(wdBody)))
	if len(c2cStub.revoked) != 1 || c2cStub.revoked[0] != "m_self_1" {
		t.Fatalf("expected revoke propagated, got %+v", c2cStub.revoked)
	}

	// 4. 自建 -> 腾讯（接收方在旧版腾讯，应转发；来自腾讯防环的忽略）
	svc.OnC2CAfterSend(ctx, c2c.AfterSendEvent{
		SDKAppID: "10001", MsgID: "m_new_1", FromID: "u_self", ToID: "u_old",
		MsgType: c2c.MsgText, Content: map[string]any{"text": "hi old"},
	})
	svc.OnC2CAfterSend(ctx, c2c.AfterSendEvent{
		SDKAppID: "10001", MsgID: "m_loop", FromID: "u_old", ToID: "u_old2",
		MsgType: c2c.MsgText, Content: map[string]any{"text": "no loop"}, BridgeOrigin: bridgeOriginTx,
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		txStub.mu.Lock()
		n := len(txStub.sent)
		txStub.mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	txStub.mu.Lock()
	defer txStub.mu.Unlock()
	if len(txStub.sent) != 1 || txStub.sent[0].SyncOther != 2 {
		t.Fatalf("unexpected tx sent: %+v", txStub.sent)
	}
}
