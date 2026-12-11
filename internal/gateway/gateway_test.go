package gateway

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"im/internal/auth"
	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

type mockRouter struct {
	mu      sync.Mutex
	online  map[string]map[string]OnlineRoute // app:user -> connID -> route
	session map[string]string                 // app:user:device -> connID
}

func newMockRouter() *mockRouter {
	return &mockRouter{
		online:  make(map[string]map[string]OnlineRoute),
		session: make(map[string]string),
	}
}

func (r *mockRouter) SetOnline(_ context.Context, sdkAppID, userID string, route OnlineRoute, _ time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := sdkAppID + ":" + userID
	if r.online[k] == nil {
		r.online[k] = make(map[string]OnlineRoute)
	}
	r.online[k][route.ConnID] = route
	return nil
}

func (r *mockRouter) RefreshOnline(_ context.Context, _, _, _, _ string, _ time.Duration) error {
	return nil
}

func (r *mockRouter) GetOnline(_ context.Context, sdkAppID, userID string) ([]OnlineRoute, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.online[sdkAppID+":"+userID]
	out := make([]OnlineRoute, 0, len(m))
	for _, route := range m {
		out = append(out, route)
	}
	return out, nil
}

func (r *mockRouter) ClearOnlineIfConn(_ context.Context, sdkAppID, userID, connID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := sdkAppID + ":" + userID
	if m := r.online[k]; m != nil {
		delete(m, connID)
		if len(m) == 0 {
			delete(r.online, k)
		}
	}
	return nil
}

func (r *mockRouter) SetSession(_ context.Context, sdkAppID, userID, deviceID, connID string, _ time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.session[sdkAppID+":"+userID+":"+deviceID] = connID
	return nil
}

func (r *mockRouter) TrackOnlinePlatform(_ context.Context, _, _ string, _ int64) error {
	return nil
}

func (r *mockRouter) DelSessionIfConn(_ context.Context, sdkAppID, userID, deviceID, connID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := sdkAppID + ":" + userID + ":" + deviceID
	if r.session[k] == connID {
		delete(r.session, k)
	}
	return nil
}

func (r *mockRouter) hasSession(sdkAppID, userID, deviceID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.session[sdkAppID+":"+userID+":"+deviceID]
	return ok
}

func (r *mockRouter) onlineCount(sdkAppID, userID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.online[sdkAppID+":"+userID])
}

func TestFrameCodeZeroSerialized(t *testing.T) {
	req := &Frame{Ver: 1, Cmd: "auth.login", ReqID: "r1", SDKAppID: "10001"}
	resp, err := Response(req, "10001", "u_a", errcode.OK, "ok", map[string]any{"ok": true})
	if err != nil {
		t.Fatalf("Response() err=%v", err)
	}
	raw, err := EncodeFrame(resp)
	if err != nil {
		t.Fatalf("EncodeFrame() err=%v", err)
	}
	if !strings.Contains(string(raw), `"code":0`) {
		t.Fatalf("expected \"code\":0 in response JSON, got %s", string(raw))
	}

	push, err := Push("push.c2c.msg", "10001", "u_b", "p1", map[string]any{"x": 1})
	if err != nil {
		t.Fatalf("Push() err=%v", err)
	}
	pushRaw, err := EncodeFrame(push)
	if err != nil {
		t.Fatalf("EncodeFrame(push) err=%v", err)
	}
	if strings.Contains(string(pushRaw), `"code"`) {
		t.Fatalf("push frame should not contain code field, got %s", string(pushRaw))
	}
}

func TestConnConcurrentSendAndClose(t *testing.T) {
	c := newConn("c1", nil, 16)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 200 {
				c.Send([]byte(`{"ver":1}`))
				_ = c.Session()
			}
		}()
	}
	time.Sleep(time.Millisecond)
	c.Close()
	c.Close() // 验证幂等
	wg.Wait()
	if c.Send([]byte("after-close")) {
		t.Fatal("Send after Close must return false")
	}
}

func setupTestServer(t *testing.T, policy string, allowedOrigins []string) (*Server, *mockRouter, *httptest.Server, *metrics.Counters) {
	t.Helper()
	cfg := config.Default()
	cfg.Auth.MultiLoginPolicy = policy
	cfg.Auth.Secrets = map[string]string{"10001": "test_secret"}
	cfg.Server.AllowedOrigins = allowedOrigins
	cfg.Heartbeat.ServerTimeout = 5 * time.Second

	authSvc := auth.New(cfg)
	routes := newMockRouter()
	counters := &metrics.Counters{}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	gw := NewServer(cfg, authSvc, routes, logger, counters)

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", gw.HandleWS)
	ts := httptest.NewServer(mux)
	t.Cleanup(func() {
		gw.CloseAll()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = gw.Wait(ctx)
		ts.Close()
	})
	return gw, routes, ts, counters
}

func dialTestWS(t *testing.T, ts *httptest.Server, header http.Header) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	c, _, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func sendAndRead(t *testing.T, c *websocket.Conn, f Frame) Frame {
	t.Helper()
	if err := c.WriteJSON(f); err != nil {
		t.Fatalf("write json: %v", err)
	}
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var resp Frame
	if err := c.ReadJSON(&resp); err != nil {
		t.Fatalf("read json: %v", err)
	}
	return resp
}

func makeLoginFrame(reqID, sdkAppID, userID, platform, deviceID string) Frame {
	sig := auth.Sign("test_secret", "10001", userID, time.Now().UTC().Add(time.Hour).Unix())
	body, _ := json.Marshal(map[string]any{
		"user_id":   userID,
		"user_sig":  sig,
		"platform":  platform,
		"device_id": deviceID,
	})
	return Frame{Ver: 1, Cmd: "auth.login", ReqID: reqID, SDKAppID: sdkAppID, Body: body}
}

func TestServerLoginKickDuplicateAndLogout(t *testing.T) {
	gw, routes, ts, counters := setupTestServer(t, config.MultiLoginKickSamePlatform, nil)

	// 1. 缺 sdk_app_id 必须报错，不再隐式兜底 10001
	cBad := dialTestWS(t, ts, nil)
	respBad := sendAndRead(t, cBad, makeLoginFrame("r0", "", "u_a", "web", "d0"))
	if respBad.Code == nil || *respBad.Code != errcode.AuthInvalidParam {
		t.Fatalf("expected AuthInvalidParam for empty sdk_app_id, got %+v", respBad)
	}

	// 2. 未登录发送 c2c.send 返回 AuthUnauthorized
	respUnauth := sendAndRead(t, cBad, Frame{Ver: 1, Cmd: "c2c.send", ReqID: "r_unauth", SDKAppID: "10001"})
	if respUnauth.Code == nil || *respUnauth.Code != errcode.AuthUnauthorized {
		t.Fatalf("expected AuthUnauthorized, got %+v", respUnauth)
	}

	// 3. 正常登录
	c1 := dialTestWS(t, ts, nil)
	resp1 := sendAndRead(t, c1, makeLoginFrame("r1", "10001", "u_a", "web", "d1"))
	if resp1.Code == nil || *resp1.Code != errcode.OK {
		t.Fatalf("login c1 failed: %+v", resp1)
	}

	// 4. 同连接重复登录应返回 AuthAlreadyLogin
	respDup := sendAndRead(t, c1, makeLoginFrame("r_dup", "10001", "u_b", "web", "d1_dup"))
	if respDup.Code == nil || *respDup.Code != errcode.AuthAlreadyLogin {
		t.Fatalf("expected AuthAlreadyLogin, got %+v", respDup)
	}

	// 5. 同平台（大小写不同）二次登录踢掉 c1，且旧连接 session 被清理
	c2 := dialTestWS(t, ts, nil)
	kicked := make(chan Frame, 1)
	go func() {
		_ = c1.SetReadDeadline(time.Now().Add(3 * time.Second))
		var f Frame
		if err := c1.ReadJSON(&f); err == nil {
			kicked <- f
		}
	}()

	resp2 := sendAndRead(t, c2, makeLoginFrame("r2", "10001", "u_a", "WEB", "d2"))
	if resp2.Code == nil || *resp2.Code != errcode.OK {
		t.Fatalf("login c2 failed: %+v", resp2)
	}

	select {
	case kf := <-kicked:
		if kf.Cmd != "push.auth.kick" {
			t.Fatalf("expected push.auth.kick, got %q", kf.Cmd)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for push.auth.kick")
	}

	if routes.hasSession("10001", "u_a", "d1") {
		t.Fatal("kicked connection session d1 should be deleted")
	}
	if !routes.hasSession("10001", "u_a", "d2") || routes.onlineCount("10001", "u_a") != 1 {
		t.Fatalf("expected active session d2 and onlineCount=1, got count=%d", routes.onlineCount("10001", "u_a"))
	}
	if counters.Kick.Load() != 1 {
		t.Fatalf("expected Kick counter=1, got %d", counters.Kick.Load())
	}

	// 6. 异平台可共存并均可收到 PushToUser
	c3 := dialTestWS(t, ts, nil)
	resp3 := sendAndRead(t, c3, makeLoginFrame("r3", "10001", "u_a", "ios", "d3"))
	if resp3.Code == nil || *resp3.Code != errcode.OK {
		t.Fatalf("login c3 failed: %+v", resp3)
	}
	if pushed := gw.PushToUser("10001", "u_a", "push.c2c.msg", "p1", map[string]any{"k": "v"}); pushed != 2 {
		t.Fatalf("expected PushToUser to 2 conns (web+ios), got %d", pushed)
	}

	// 7. 主动登出清理路由与会话
	respOut := sendAndRead(t, c2, Frame{Ver: 1, Cmd: "auth.logout", ReqID: "r_out", SDKAppID: "10001"})
	// 先消费掉之前 PushToUser 投递的推送帧（若先到达）
	if respOut.Cmd == "push.c2c.msg" {
		_ = c2.SetReadDeadline(time.Now().Add(3 * time.Second))
		if err := c2.ReadJSON(&respOut); err != nil {
			t.Fatalf("read logout resp: %v", err)
		}
	}
	if respOut.Cmd != "auth.logout" || respOut.Code == nil || *respOut.Code != errcode.OK {
		t.Fatalf("unexpected logout resp: %+v", respOut)
	}
	if routes.hasSession("10001", "u_a", "d2") {
		t.Fatal("logout should delete session d2")
	}
	if routes.onlineCount("10001", "u_a") != 1 {
		t.Fatalf("expected remaining onlineCount=1 (ios), got %d", routes.onlineCount("10001", "u_a"))
	}
}

func TestServerKickAllPolicy(t *testing.T) {
	_, _, ts, counters := setupTestServer(t, config.MultiLoginKickAll, nil)

	c1 := dialTestWS(t, ts, nil)
	resp1 := sendAndRead(t, c1, makeLoginFrame("r1", "10001", "u_a", "ios", "d1"))
	if resp1.Code == nil || *resp1.Code != errcode.OK {
		t.Fatalf("login c1 failed: %+v", resp1)
	}

	c2 := dialTestWS(t, ts, nil)
	resp2 := sendAndRead(t, c2, makeLoginFrame("r2", "10001", "u_a", "web", "d2"))
	if resp2.Code == nil || *resp2.Code != errcode.OK {
		t.Fatalf("login c2 failed: %+v", resp2)
	}
	if counters.Kick.Load() != 1 {
		t.Fatalf("expected kick_all to kick cross-platform conn, got Kick=%d", counters.Kick.Load())
	}
}

func TestServerOriginWhitelist(t *testing.T) {
	_, _, ts, _ := setupTestServer(t, config.MultiLoginKickSamePlatform, []string{"https://im.example.com"})
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"

	// 非白名单 Origin 被拒绝
	_, resp, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": []string{"https://evil.example.com"}})
	if err == nil {
		t.Fatal("expected dial to fail for disallowed origin")
	}
	if resp != nil && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed origin, got %d", resp.StatusCode)
	}

	// 白名单 Origin 放行
	c, _, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": []string{"https://im.example.com"}})
	if err != nil {
		t.Fatalf("expected allowed origin to succeed: %v", err)
	}
	_ = c.Close()
}
