// e2e 为 S0–S2 切片的端到端验收脚本。
// 前置依赖：本机已启动 MySQL、Redis 及监听在 127.0.0.1:8080 的 IM 服务。
// 用法：go run ./scripts/e2e
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"im/internal/auth"
	"im/internal/pkg/errcode"
)

const (
	baseHTTP = "http://127.0.0.1:8080"
	baseWS   = "ws://127.0.0.1:8080/ws"
	appID    = "10001"
	secret   = "dev_secret_change_me"
)

type frame struct {
	Ver      int             `json:"ver"`
	Cmd      string          `json:"cmd"`
	ReqID    string          `json:"req_id,omitempty"`
	PushID   string          `json:"push_id,omitempty"`
	SDKAppID string          `json:"sdk_app_id,omitempty"`
	UserID   string          `json:"user_id,omitempty"`
	Code     *int            `json:"code,omitempty"`
	Msg      string          `json:"msg,omitempty"`
	Body     json.RawMessage `json:"body,omitempty"`
}

func (f frame) codeVal() int {
	if f.Code == nil {
		panic(fmt.Sprintf("response frame missing code field: cmd=%s req_id=%s", f.Cmd, f.ReqID))
	}
	return *f.Code
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func sig(user string) string {
	return auth.Sign(secret, appID, user, time.Now().Add(2*time.Hour).Unix())
}

func dial() *websocket.Conn {
	u, err := url.Parse(baseWS)
	must(err)
	c, _, err := websocket.DefaultDialer.Dial(u.String(), nil)
	must(err)
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	return c
}

func send(c *websocket.Conn, f frame) {
	f.Ver = 1
	if f.SDKAppID == "" {
		f.SDKAppID = appID
	}
	must(c.WriteJSON(f))
}

func readUntil(c *websocket.Conn, pred func(frame) bool) frame {
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		var f frame
		if err := c.ReadJSON(&f); err != nil {
			continue
		}
		if pred(f) {
			return f
		}
	}
	panic("timeout waiting frame")
}

func assertNoFrame(c *websocket.Conn, wait time.Duration) {
	_ = c.SetReadDeadline(time.Now().Add(wait))
	var f frame
	if err := c.ReadJSON(&f); err == nil {
		panic(fmt.Sprintf("unexpected frame received: cmd=%s push_id=%s", f.Cmd, f.PushID))
	}
}

func login(c *websocket.Conn, user, platform, device string) frame {
	body, _ := json.Marshal(map[string]any{
		"user_id":   user,
		"user_sig":  sig(user),
		"platform":  platform,
		"device_id": device,
	})
	reqID := uuid.NewString()
	send(c, frame{Cmd: "auth.login", ReqID: reqID, Body: body})
	f := readUntil(c, func(f frame) bool { return f.Cmd == "auth.login" && f.ReqID == reqID })
	if f.codeVal() != errcode.OK {
		panic(fmt.Sprintf("login failed user=%s code=%d msg=%s", user, f.codeVal(), f.Msg))
	}
	return f
}

func checkHealthz() {
	resp, err := http.Get(baseHTTP + "/healthz")
	must(err)
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		panic(fmt.Sprintf("healthz status=%d body=%s", resp.StatusCode, string(b)))
	}
	fmt.Println("[ok] S0: healthz")
}

func main() {
	fmt.Println("e2e against", baseHTTP)

	// S0: 健康检查
	checkHealthz()

	// S1: 未登录发送业务请求应被拒绝
	unauth := dial()
	defer unauth.Close()
	unauthReqID := uuid.NewString()
	unauthBody, _ := json.Marshal(map[string]any{
		"to":            "u_b",
		"type":          1,
		"content":       map[string]any{"text": "should-fail"},
		"client_msg_id": "c_" + uuid.NewString(),
	})
	send(unauth, frame{Cmd: "c2c.send", ReqID: unauthReqID, Body: unauthBody})
	unauthAck := readUntil(unauth, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == unauthReqID })
	if unauthAck.codeVal() != errcode.AuthUnauthorized {
		panic(fmt.Sprintf("expected unauthorized(%d), got %d", errcode.AuthUnauthorized, unauthAck.codeVal()))
	}
	fmt.Println("[ok] S1: unauthenticated c2c.send rejected")

	// S1: 双端登录
	a := dial()
	defer a.Close()
	b := dial()
	defer b.Close()
	login(a, "u_a", "web", "dev_a1")
	login(b, "u_b", "web", "dev_b1")
	fmt.Println("[ok] S1: dual login")

	// S1: 同连接重复登录应返回 AuthAlreadyLogin
	dupLoginReqID := uuid.NewString()
	dupLoginBody, _ := json.Marshal(map[string]any{
		"user_id":   "u_b",
		"user_sig":  sig("u_b"),
		"platform":  "web",
		"device_id": "dev_dup",
	})
	send(b, frame{Cmd: "auth.login", ReqID: dupLoginReqID, Body: dupLoginBody})
	dupLoginAck := readUntil(b, func(f frame) bool { return f.Cmd == "auth.login" && f.ReqID == dupLoginReqID })
	if dupLoginAck.codeVal() != errcode.AuthAlreadyLogin {
		panic(fmt.Sprintf("expected already_login(%d), got %d", errcode.AuthAlreadyLogin, dupLoginAck.codeVal()))
	}
	fmt.Println("[ok] S1: duplicate login on same conn rejected")

	// S1: 同平台二次登录踢旧（含大小写平台名规范化验证与强断言）
	a2 := dial()
	defer a2.Close()
	kickedCh := make(chan error, 1)
	go func() {
		_ = a.SetReadDeadline(time.Now().Add(5 * time.Second))
		var f frame
		if err := a.ReadJSON(&f); err != nil {
			kickedCh <- fmt.Errorf("read kick frame: %w", err)
			return
		}
		if f.Cmd != "push.auth.kick" {
			kickedCh <- fmt.Errorf("expected push.auth.kick, got %q", f.Cmd)
			return
		}
		ackBody, _ := json.Marshal(map[string]any{"ok": true})
		send(a, frame{Cmd: "auth.kick_ack", ReqID: "kickack", Body: ackBody})
		kickedCh <- nil
	}()
	login(a2, "u_a", "WEB", "dev_a2")
	select {
	case err := <-kickedCh:
		must(err)
	case <-time.After(5 * time.Second):
		panic("timeout waiting old conn to receive push.auth.kick")
	}
	fmt.Println("[ok] S1: same platform kick login + push.auth.kick verified")

	// S2: A2 -> B 文本消息发送与在线推送
	clientMsgID := "c_" + uuid.NewString()
	sendBody, _ := json.Marshal(map[string]any{
		"to":            "u_b",
		"type":          1,
		"content":       map[string]any{"text": "hello-b"},
		"client_msg_id": clientMsgID,
	})
	reqID := uuid.NewString()
	send(a2, frame{Cmd: "c2c.send", ReqID: reqID, Body: sendBody})

	push := readUntil(b, func(f frame) bool { return f.Cmd == "push.c2c.msg" })
	ack := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == reqID })
	if ack.codeVal() != errcode.OK {
		panic(fmt.Sprintf("send failed: %d %s", ack.codeVal(), ack.Msg))
	}
	var resp1 struct {
		MsgID     string    `json:"msg_id"`
		MsgSeq    int64     `json:"msg_seq"`
		CreatedAt time.Time `json:"created_at"`
		Duplicate bool      `json:"duplicate"`
	}
	must(json.Unmarshal(ack.Body, &resp1))
	fmt.Println("[ok] S2: A->B text + push", "push_id="+push.PushID)

	// S2: 重复 client_msg_id 幂等校验（校验返回 msg_id/msg_seq/created_at 一致且接收方无重复推送）
	reqID2 := uuid.NewString()
	send(a2, frame{Cmd: "c2c.send", ReqID: reqID2, Body: sendBody})
	ack2 := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == reqID2 })
	if ack2.codeVal() != errcode.OK {
		panic(fmt.Sprintf("dup send failed: %d", ack2.codeVal()))
	}
	var resp2 struct {
		MsgID     string    `json:"msg_id"`
		MsgSeq    int64     `json:"msg_seq"`
		CreatedAt time.Time `json:"created_at"`
		Duplicate bool      `json:"duplicate"`
	}
	must(json.Unmarshal(ack2.Body, &resp2))
	if !resp2.Duplicate || resp2.MsgID != resp1.MsgID || resp2.MsgSeq != resp1.MsgSeq || !resp2.CreatedAt.Equal(resp1.CreatedAt) {
		panic(fmt.Sprintf("idempotency mismatch: first=%+v second=%+v", resp1, resp2))
	}
	assertNoFrame(b, 300*time.Millisecond)
	fmt.Println("[ok] S2: duplicate client_msg_id idempotent + no duplicate push")

	// S2: 自发自收应被拒绝
	selfBody, _ := json.Marshal(map[string]any{
		"to":            "u_a",
		"type":          1,
		"content":       map[string]any{"text": "self"},
		"client_msg_id": "c_" + uuid.NewString(),
	})
	selfReqID := uuid.NewString()
	send(a2, frame{Cmd: "c2c.send", ReqID: selfReqID, Body: selfBody})
	selfAck := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == selfReqID })
	if selfAck.codeVal() != errcode.C2CInvalidParam {
		panic(fmt.Sprintf("expected invalid param(%d) for self send, got %d", errcode.C2CInvalidParam, selfAck.codeVal()))
	}
	fmt.Println("[ok] S2: self send rejected")

	// S2: B -> A2 文本消息
	clientMsgID2 := "c_" + uuid.NewString()
	sendBody2, _ := json.Marshal(map[string]any{
		"to":            "u_a",
		"type":          1,
		"content":       map[string]any{"text": "hello-a"},
		"client_msg_id": clientMsgID2,
	})
	reqID3 := uuid.NewString()
	send(b, frame{Cmd: "c2c.send", ReqID: reqID3, Body: sendBody2})
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.c2c.msg" })
	ack3 := readUntil(b, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == reqID3 })
	if ack3.codeVal() != errcode.OK {
		panic("B->A failed")
	}
	fmt.Println("[ok] S2: B->A text")

	// S1: 主动登出
	logoutReqID := uuid.NewString()
	send(a2, frame{Cmd: "auth.logout", ReqID: logoutReqID})
	logoutAck := readUntil(a2, func(f frame) bool { return f.Cmd == "auth.logout" && f.ReqID == logoutReqID })
	if logoutAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("logout failed: %d", logoutAck.codeVal()))
	}
	fmt.Println("[ok] S1: auth.logout")

	fmt.Println("ALL PASSED")
	os.Exit(0)
}
