package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"im/internal/c2c"
	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

type memAccountStore struct {
	nonces   map[string]bool
	accounts map[string]*Account
}

func newMemAccountStore() *memAccountStore {
	return &memAccountStore{
		nonces:   make(map[string]bool),
		accounts: make(map[string]*Account),
	}
}

func (m *memAccountStore) ClaimNonce(_ context.Context, sdkAppID, nonce string, _ time.Duration) (bool, error) {
	k := sdkAppID + ":" + nonce
	if m.nonces[k] {
		return false, nil
	}
	m.nonces[k] = true
	return true, nil
}

func (m *memAccountStore) UpsertAccounts(_ context.Context, sdkAppID string, userIDs []string, now time.Time) (int, error) {
	for _, u := range userIDs {
		m.accounts[sdkAppID+":"+u] = &Account{SDKAppID: sdkAppID, UserID: u, Status: "active", CreatedAt: now, UpdatedAt: now}
	}
	return len(userIDs), nil
}

func (m *memAccountStore) SetAccountStatus(_ context.Context, sdkAppID, userID, status string, now time.Time) error {
	m.accounts[sdkAppID+":"+userID] = &Account{SDKAppID: sdkAppID, UserID: userID, Status: status, UpdatedAt: now}
	return nil
}

func (m *memAccountStore) GetAccount(_ context.Context, sdkAppID, userID string) (*Account, error) {
	return m.accounts[sdkAppID+":"+userID], nil
}

type stubInvalidator struct {
	invalidated map[string]int64
}

func (s *stubInvalidator) InvalidateAccount(_ context.Context, sdkAppID, userID string, ts int64, _ time.Duration) error {
	if s.invalidated == nil {
		s.invalidated = make(map[string]int64)
	}
	s.invalidated[sdkAppID+":"+userID] = ts
	return nil
}

type stubKicker struct {
	kicked int
}

func (s *stubKicker) KickUser(_, _, _ string) int {
	s.kicked++
	return 1
}

type stubC2CAdmin struct{}

func (stubC2CAdmin) SendSystem(_ context.Context, _, _ string, _ c2c.SendReq, _ c2c.SystemSendOptions) (*c2c.SendResp, int) {
	return &c2c.SendResp{MsgID: "m_adm_1", MsgSeq: 1, CreatedAt: time.Now().UTC()}, errcode.OK
}

func (stubC2CAdmin) ForceRevoke(_ context.Context, _, msgID, _ string) (*c2c.RevokeResp, int) {
	return &c2c.RevokeResp{MsgID: msgID, MsgSeq: 1, Peer: "u_b", RevokedAt: time.Now().UTC()}, errcode.OK
}

func (stubC2CAdmin) QueryHistory(_ context.Context, _, _ string, _ int64, _ int) ([]c2c.RoamMsg, bool, int) {
	return []c2c.RoamMsg{{MsgID: "m1", MsgSeq: 1}}, false, errcode.OK
}

func signedAdminReq(method, path, body, secret, appID, nonce string) *http.Request {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	sig := SignRequest(secret, method, req.URL.Path, req.URL.RawQuery, appID, "administrator", ts, nonce, []byte(body))
	req.Header.Set("X-SDK-App-Id", appID)
	req.Header.Set("X-Admin-User", "administrator")
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Key-Id", "k1")
	req.Header.Set("X-Admin-Sig", sig)
	return req
}

func TestAdminAuthNonceAndEndpoints(t *testing.T) {
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "s1"}
	cfg.Admin.Secrets = map[string]map[string]string{
		"10001": {"k1": "adm_secret"},
	}
	store := newMemAccountStore()
	inv := &stubInvalidator{}
	kicker := &stubKicker{}
	h := NewHandler(cfg, store, inv, kicker, stubC2CAdmin{}, nil, slog.New(slog.NewJSONHandler(io.Discard, nil)), &metrics.Counters{})

	// 1. 导入账号成功
	body := `{"user_ids":["u_a","u_b"]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, signedAdminReq(http.MethodPost, "/v1/admin/accounts/import", body, "adm_secret", "10001", "n1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("import status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. 重放相同 Nonce 被拒绝
	recReplay := httptest.NewRecorder()
	h.ServeHTTP(recReplay, signedAdminReq(http.MethodPost, "/v1/admin/accounts/import", body, "adm_secret", "10001", "n1"))
	if recReplay.Code != http.StatusUnauthorized {
		t.Fatalf("replay status=%d, want 401", recReplay.Code)
	}

	// 3. 失效账号并踢下线
	recInv := httptest.NewRecorder()
	h.ServeHTTP(recInv, signedAdminReq(http.MethodPost, "/v1/admin/accounts/invalidate", `{"user_id":"u_a","disable":true}`, "adm_secret", "10001", "n2"))
	if recInv.Code != http.StatusOK || kicker.kicked != 1 {
		t.Fatalf("invalidate status=%d kicked=%d", recInv.Code, kicker.kicked)
	}

	// 4. 跨租户修改回调被拒绝
	recCross := httptest.NewRecorder()
	h.ServeHTTP(recCross, signedAdminReq(http.MethodPut, "/v1/admin/apps/20002/callback", `{"url":"http://evil"}`, "adm_secret", "10001", "n3"))
	if recCross.Code != http.StatusForbidden {
		t.Fatalf("cross tenant callback status=%d, want 403", recCross.Code)
	}

	// 5. 管理员代发单聊
	recSend := httptest.NewRecorder()
	h.ServeHTTP(recSend, signedAdminReq(http.MethodPost, "/v1/admin/messages/c2c", `{"from":"u_a","to":"u_b","type":1,"content":{"text":"hello"}}`, "adm_secret", "10001", "n4"))
	if recSend.Code != http.StatusOK {
		t.Fatalf("admin send status=%d body=%s", recSend.Code, recSend.Body.String())
	}
	var parsed map[string]any
	_ = json.Unmarshal(recSend.Body.Bytes(), &parsed)
	if parsed["code"].(float64) != 0 {
		t.Fatalf("unexpected code: %v", parsed)
	}
}
