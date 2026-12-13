// e2e 为 S0–S4 切片的端到端验收脚本。
// 前置依赖：本机已启动 MySQL、Redis 及监听在 127.0.0.1:8080 的 IM 服务。
// 用法：go run ./scripts/e2e
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"im/internal/admin"
	"im/internal/auth"
	"im/internal/pkg/errcode"
)

const (
	baseHTTP    = "http://127.0.0.1:8080"
	baseWS      = "ws://127.0.0.1:8080/ws"
	appID       = "10001"
	secret      = "dev_secret_change_me"
	adminSecret = "dev_admin_secret_change_me"
	adminKeyID  = "k_2026_01"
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
	now := time.Now().UTC()
	return auth.SignWithIssuedAt(secret, appID, user, now.Unix(), now.Add(2*time.Hour).Unix())
}

func adminRequest(method, path string, body any) (int, map[string]any) {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		must(err)
	}
	u, err := url.Parse(baseHTTP + path)
	must(err)
	req, err := http.NewRequest(method, u.String(), bytes.NewReader(raw))
	must(err)
	ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	nonce := uuid.NewString()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-SDK-App-Id", appID)
	req.Header.Set("X-Admin-User", "administrator")
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Key-Id", adminKeyID)
	req.Header.Set("X-Admin-Sig", admin.SignRequest(adminSecret, method, u.Path, u.RawQuery, appID, "administrator", ts, nonce, raw))
	resp, err := http.DefaultClient.Do(req)
	must(err)
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(resp.Body)
	must(err)
	var out map[string]any
	must(json.Unmarshal(respBytes, &out))
	return resp.StatusCode, out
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
	// gorilla/websocket 在任意 Read 错误（含超时）后禁止再次 Read，因此整段等待只设一次 deadline。
	_ = c.SetReadDeadline(time.Now().Add(8 * time.Second))
	defer c.SetReadDeadline(time.Time{})
	for {
		var f frame
		if err := c.ReadJSON(&f); err != nil {
			panic(fmt.Sprintf("read frame failed: %v", err))
		}
		if pred(f) {
			return f
		}
	}
}

func drainNoFrame(c **websocket.Conn, user, platform, device string, wait time.Duration) {
	// 负向探测会不可避免地触发读超时并毒化连接，因此探测后重建该端连接。
	old := *c
	_ = old.SetReadDeadline(time.Now().Add(wait))
	var f frame
	err := old.ReadJSON(&f)
	_ = old.Close()
	if err == nil {
		panic(fmt.Sprintf("unexpected frame received: cmd=%s push_id=%s", f.Cmd, f.PushID))
	}
	next := dial()
	login(next, user, platform, device)
	*c = next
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

	// 发信前先导入账号：c2c.send 要求接收方已存在于 im_accounts 且 active
	st, out := adminRequest(http.MethodPost, "/v1/admin/accounts/import", map[string]any{"user_ids": []string{"u_a", "u_b"}})
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("pre-send admin import failed: status=%d body=%v", st, out))
	}
	fmt.Println("[ok] accounts: import u_a/u_b before c2c.send")

	// 未导入接收方应返回 C2CUserNotFound
	missingReqID := uuid.NewString()
	missingBody, _ := json.Marshal(map[string]any{
		"to":            "u_not_imported",
		"type":          1,
		"content":       map[string]any{"text": "should-fail"},
		"client_msg_id": "c_" + uuid.NewString(),
	})
	send(a2, frame{Cmd: "c2c.send", ReqID: missingReqID, Body: missingBody})
	missingAck := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == missingReqID })
	if missingAck.codeVal() != errcode.C2CUserNotFound {
		panic(fmt.Sprintf("expected user_not_found(%d), got %d", errcode.C2CUserNotFound, missingAck.codeVal()))
	}
	fmt.Println("[ok] c2c.send: missing peer account rejected")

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
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.conv.update" })
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.conv.update" })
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
	drainNoFrame(&b, "u_b", "web", "dev_b2", 300*time.Millisecond)
	defer b.Close()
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

	// S2: B -> A2 文本消息（先读发送方 ack，再读接收方 push，避免两端互相阻塞）
	clientMsgID2 := "c_" + uuid.NewString()
	sendBody2, _ := json.Marshal(map[string]any{
		"to":            "u_a",
		"type":          1,
		"content":       map[string]any{"text": "hello-a"},
		"client_msg_id": clientMsgID2,
	})
	reqID3 := uuid.NewString()
	send(b, frame{Cmd: "c2c.send", ReqID: reqID3, Body: sendBody2})
	// 发送方先收到 push.conv.update，再收到 c2c.send ack；readUntil 会丢弃中间帧，须按到达顺序读取。
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.conv.update" })
	ack3 := readUntil(b, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == reqID3 })
	if ack3.codeVal() != errcode.OK {
		panic(fmt.Sprintf("B->A failed: %d %s", ack3.codeVal(), ack3.Msg))
	}
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.c2c.msg" })
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.conv.update" })
	fmt.Println("[ok] S2: B->A text")

	// S3: 漫游拉取应包含双方互发消息，且顺序按 older 降序
	roamReqID := uuid.NewString()
	roamBody, _ := json.Marshal(map[string]any{
		"peer":      "u_b",
		"last_seq":  0,
		"count":     10,
		"direction": "older",
	})
	send(a2, frame{Cmd: "c2c.roam", ReqID: roamReqID, Body: roamBody})
	roamAck := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.roam" && f.ReqID == roamReqID })
	if roamAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("roam failed: %d %s", roamAck.codeVal(), roamAck.Msg))
	}
	var roamResp struct {
		Peer     string `json:"peer"`
		Messages []struct {
			MsgID  string `json:"msg_id"`
			MsgSeq int64  `json:"msg_seq"`
			Status string `json:"status"`
		} `json:"messages"`
		HasMore bool `json:"has_more"`
	}
	must(json.Unmarshal(roamAck.Body, &roamResp))
	if len(roamResp.Messages) < 2 {
		panic(fmt.Sprintf("roam expected >=2 messages, got %d", len(roamResp.Messages)))
	}
	if roamResp.Messages[0].MsgSeq < roamResp.Messages[1].MsgSeq {
		panic("roam older direction should be descending by msg_seq")
	}
	fmt.Println("[ok] S3: c2c.roam older")

	// S3: A 撤回刚发送的消息，B 收到 push.c2c.revoke
	revokeReqID := uuid.NewString()
	revokeBody, _ := json.Marshal(map[string]any{"msg_id": resp1.MsgID})
	send(a2, frame{Cmd: "c2c.revoke", ReqID: revokeReqID, Body: revokeBody})
	revokePush := readUntil(b, func(f frame) bool { return f.Cmd == "push.c2c.revoke" })
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.conv.update" })
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.conv.update" })
	revokeAck := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.revoke" && f.ReqID == revokeReqID })
	if revokeAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("revoke failed: %d %s", revokeAck.codeVal(), revokeAck.Msg))
	}
	var revokePushBody struct {
		MsgID  string `json:"msg_id"`
		MsgSeq int64  `json:"msg_seq"`
	}
	must(json.Unmarshal(revokePush.Body, &revokePushBody))
	if revokePushBody.MsgID != resp1.MsgID || revokePushBody.MsgSeq != resp1.MsgSeq {
		panic(fmt.Sprintf("revoke push mismatch: %+v want msg_id=%s seq=%d", revokePushBody, resp1.MsgID, resp1.MsgSeq))
	}
	fmt.Println("[ok] S3: c2c.revoke + push.c2c.revoke")

	// S3: 漫游可见撤回状态
	roamReqID2 := uuid.NewString()
	send(a2, frame{Cmd: "c2c.roam", ReqID: roamReqID2, Body: roamBody})
	roamAck2 := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.roam" && f.ReqID == roamReqID2 })
	if roamAck2.codeVal() != errcode.OK {
		panic(fmt.Sprintf("roam after revoke failed: %d", roamAck2.codeVal()))
	}
	must(json.Unmarshal(roamAck2.Body, &roamResp))
	foundRevoked := false
	for _, m := range roamResp.Messages {
		if m.MsgID == resp1.MsgID {
			if m.Status != "revoked" {
				panic(fmt.Sprintf("revoked msg status=%q, want revoked", m.Status))
			}
			foundRevoked = true
			break
		}
	}
	if !foundRevoked {
		panic("revoked message missing from roam")
	}
	fmt.Println("[ok] S3: roam shows revoked status")

	// S3: B 上报已读，A 收到 push.c2c.read
	readReqID := uuid.NewString()
	readBody, _ := json.Marshal(map[string]any{
		"peer":     "u_a",
		"read_seq": resp1.MsgSeq,
	})
	send(b, frame{Cmd: "c2c.read", ReqID: readReqID, Body: readBody})
	readPush := readUntil(a2, func(f frame) bool { return f.Cmd == "push.c2c.read" })
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.conv.update" })
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.conv.update" })
	readAck := readUntil(b, func(f frame) bool { return f.Cmd == "c2c.read" && f.ReqID == readReqID })
	if readAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("read failed: %d %s", readAck.codeVal(), readAck.Msg))
	}
	var readPushBody struct {
		FromID  string `json:"from_id"`
		ReadSeq int64  `json:"read_seq"`
	}
	must(json.Unmarshal(readPush.Body, &readPushBody))
	if readPushBody.FromID != "u_b" || readPushBody.ReadSeq != resp1.MsgSeq {
		panic(fmt.Sprintf("read push mismatch: %+v", readPushBody))
	}
	fmt.Println("[ok] S3: c2c.read + push.c2c.read")

	// S4: 发送新消息后 B 会话列表未读应为 1
	s4ClientMsgID := "c_" + uuid.NewString()
	s4SendBody, _ := json.Marshal(map[string]any{
		"to":            "u_b",
		"type":          1,
		"content":       map[string]any{"text": "s4-unread"},
		"client_msg_id": s4ClientMsgID,
	})
	s4SendReqID := uuid.NewString()
	send(a2, frame{Cmd: "c2c.send", ReqID: s4SendReqID, Body: s4SendBody})
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.c2c.msg" })
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.conv.update" })
	s4SendAck := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == s4SendReqID })
	if s4SendAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("s4 send failed: %d", s4SendAck.codeVal()))
	}
	var s4SendResp struct {
		MsgID  string `json:"msg_id"`
		MsgSeq int64  `json:"msg_seq"`
	}
	must(json.Unmarshal(s4SendAck.Body, &s4SendResp))

	listReqID := uuid.NewString()
	listBody, _ := json.Marshal(map[string]any{"limit": 20})
	send(b, frame{Cmd: "conv.list", ReqID: listReqID, Body: listBody})
	listAck := readUntil(b, func(f frame) bool { return f.Cmd == "conv.list" && f.ReqID == listReqID })
	if listAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("conv.list failed: %d %s", listAck.codeVal(), listAck.Msg))
	}
	var listResp struct {
		Conversations []struct {
			ConvID string `json:"conv_id"`
			Unread int64  `json:"unread"`
			Pinned bool   `json:"pinned"`
			Muted  bool   `json:"muted"`
		} `json:"conversations"`
		UnreadTotal int64 `json:"unread_total"`
	}
	must(json.Unmarshal(listAck.Body, &listResp))
	found := false
	for _, c := range listResp.Conversations {
		if c.ConvID == "c2c:u_a:u_b" {
			found = true
			if c.Unread < 1 {
				panic(fmt.Sprintf("expected unread>=1, got %d", c.Unread))
			}
		}
	}
	if !found || listResp.UnreadTotal < 1 {
		panic(fmt.Sprintf("conv.list missing c2c:u_a:u_b or unread_total: %+v", listResp))
	}
	fmt.Println("[ok] S4: conv.list unread after send")

	// S4: pin / mute
	pinReqID := uuid.NewString()
	pinBody, _ := json.Marshal(map[string]any{"conv_id": "c2c:u_a:u_b", "enabled": true})
	send(b, frame{Cmd: "conv.pin", ReqID: pinReqID, Body: pinBody})
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.conv.update" })
	pinAck := readUntil(b, func(f frame) bool { return f.Cmd == "conv.pin" && f.ReqID == pinReqID })
	if pinAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("conv.pin failed: %d", pinAck.codeVal()))
	}
	muteReqID := uuid.NewString()
	muteBody, _ := json.Marshal(map[string]any{"conv_id": "c2c:u_a:u_b", "enabled": true})
	send(b, frame{Cmd: "conv.mute", ReqID: muteReqID, Body: muteBody})
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.conv.update" })
	muteAck := readUntil(b, func(f frame) bool { return f.Cmd == "conv.mute" && f.ReqID == muteReqID })
	if muteAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("conv.mute failed: %d", muteAck.codeVal()))
	}
	fmt.Println("[ok] S4: conv.pin + conv.mute")

	// S4: c2c.read 清零未读并下行 push.conv.update
	s4ReadReqID := uuid.NewString()
	s4ReadBody, _ := json.Marshal(map[string]any{
		"peer":     "u_a",
		"read_seq": s4SendResp.MsgSeq,
	})
	send(b, frame{Cmd: "c2c.read", ReqID: s4ReadReqID, Body: s4ReadBody})
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.c2c.read" })
	convUpdate := readUntil(b, func(f frame) bool { return f.Cmd == "push.conv.update" })
	s4ReadAck := readUntil(b, func(f frame) bool { return f.Cmd == "c2c.read" && f.ReqID == s4ReadReqID })
	if s4ReadAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("s4 c2c.read failed: %d", s4ReadAck.codeVal()))
	}
	var convUpdateBody struct {
		ConvID string `json:"conv_id"`
		Unread int64  `json:"unread"`
		Reason string `json:"reason"`
	}
	must(json.Unmarshal(convUpdate.Body, &convUpdateBody))
	if convUpdateBody.ConvID != "c2c:u_a:u_b" || convUpdateBody.Unread != 0 || convUpdateBody.Reason != "read" {
		panic(fmt.Sprintf("unexpected push.conv.update after read: %+v", convUpdateBody))
	}

	listReqID2 := uuid.NewString()
	send(b, frame{Cmd: "conv.list", ReqID: listReqID2, Body: listBody})
	listAck2 := readUntil(b, func(f frame) bool { return f.Cmd == "conv.list" && f.ReqID == listReqID2 })
	if listAck2.codeVal() != errcode.OK {
		panic(fmt.Sprintf("conv.list after read failed: %d", listAck2.codeVal()))
	}
	must(json.Unmarshal(listAck2.Body, &listResp))
	for _, c := range listResp.Conversations {
		if c.ConvID == "c2c:u_a:u_b" && (c.Unread != 0 || !c.Pinned || !c.Muted) {
			panic(fmt.Sprintf("after read expect unread=0 pinned muted: %+v", c))
		}
	}
	fmt.Println("[ok] S4: c2c.read clears unread + push.conv.update")

	// S4: delete 后列表不可见
	delReqID := uuid.NewString()
	delBody, _ := json.Marshal(map[string]any{"conv_id": "c2c:u_a:u_b"})
	send(b, frame{Cmd: "conv.delete", ReqID: delReqID, Body: delBody})
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.conv.update" })
	delAck := readUntil(b, func(f frame) bool { return f.Cmd == "conv.delete" && f.ReqID == delReqID })
	if delAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("conv.delete failed: %d", delAck.codeVal()))
	}
	listReqID3 := uuid.NewString()
	send(b, frame{Cmd: "conv.list", ReqID: listReqID3, Body: listBody})
	listAck3 := readUntil(b, func(f frame) bool { return f.Cmd == "conv.list" && f.ReqID == listReqID3 })
	if listAck3.codeVal() != errcode.OK {
		panic(fmt.Sprintf("conv.list after delete failed: %d", listAck3.codeVal()))
	}
	must(json.Unmarshal(listAck3.Body, &listResp))
	for _, c := range listResp.Conversations {
		if c.ConvID == "c2c:u_a:u_b" {
			panic("deleted conversation still visible in list")
		}
	}
	fmt.Println("[ok] S4: conv.delete hides from list")

	// S5: media.prepare -> media.finish -> 发送图片与自定义消息
	prepReqID := uuid.NewString()
	prepBody, _ := json.Marshal(map[string]any{
		"media_type": "image",
		"filename":   "demo.png",
		"mime":       "image/png",
		"size":       1024,
	})
	send(a2, frame{Cmd: "media.prepare", ReqID: prepReqID, Body: prepBody})
	prepAck := readUntil(a2, func(f frame) bool { return f.Cmd == "media.prepare" && f.ReqID == prepReqID })
	if prepAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("media.prepare failed: %d %s", prepAck.codeVal(), prepAck.Msg))
	}
	var prepResp struct {
		ObjectKey string `json:"object_key"`
		UploadURL string `json:"upload_url"`
	}
	must(json.Unmarshal(prepAck.Body, &prepResp))
	if prepResp.ObjectKey == "" || prepResp.UploadURL == "" {
		panic("media.prepare missing object_key or upload_url")
	}

	finReqID := uuid.NewString()
	finBody, _ := json.Marshal(map[string]any{"object_key": prepResp.ObjectKey, "width": 640, "height": 480})
	send(a2, frame{Cmd: "media.finish", ReqID: finReqID, Body: finBody})
	finAck := readUntil(a2, func(f frame) bool { return f.Cmd == "media.finish" && f.ReqID == finReqID })
	if finAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("media.finish failed: %d %s", finAck.codeVal(), finAck.Msg))
	}
	var finResp struct {
		URL string `json:"url"`
	}
	must(json.Unmarshal(finAck.Body, &finResp))

	imgReqID := uuid.NewString()
	imgBody, _ := json.Marshal(map[string]any{
		"to":            "u_b",
		"type":          2,
		"content":       map[string]any{"url": finResp.URL, "object_key": prepResp.ObjectKey, "width": 640, "height": 480},
		"client_msg_id": "c_img_" + uuid.NewString(),
	})
	send(a2, frame{Cmd: "c2c.send", ReqID: imgReqID, Body: imgBody})
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.conv.update" })
	imgAck := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == imgReqID })
	if imgAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("image send failed: %d %s", imgAck.codeVal(), imgAck.Msg))
	}
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.c2c.msg" })
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.conv.update" })

	cusReqID := uuid.NewString()
	cusBody, _ := json.Marshal(map[string]any{
		"to":            "u_b",
		"type":          8,
		"content":       map[string]any{"biz_type": "order_card", "desc": "订单卡片", "order_id": "ord_1"},
		"client_msg_id": "c_cus_" + uuid.NewString(),
	})
	send(a2, frame{Cmd: "c2c.send", ReqID: cusReqID, Body: cusBody})
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.conv.update" })
	cusAck := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == cusReqID })
	if cusAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("custom send failed: %d %s", cusAck.codeVal(), cusAck.Msg))
	}
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.c2c.msg" })
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.conv.update" })
	fmt.Println("[ok] S5: media.prepare/finish + image/custom c2c.send")

	// sync.pull 增量会话同步
	syncReqID := uuid.NewString()
	send(b, frame{Cmd: "sync.pull", ReqID: syncReqID, Body: json.RawMessage(`{"limit":20}`)})
	syncAck := readUntil(b, func(f frame) bool { return f.Cmd == "sync.pull" && f.ReqID == syncReqID })
	if syncAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("sync.pull failed: %d %s", syncAck.codeVal(), syncAck.Msg))
	}
	fmt.Println("[ok] sync.pull: incremental conversation sync")

	// S7: Admin REST 幂等再导入、代发单聊、查询历史
	st, out = adminRequest(http.MethodPost, "/v1/admin/accounts/import", map[string]any{"user_ids": []string{"u_a", "u_b"}})
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("admin import failed: status=%d body=%v", st, out))
	}
	st, out = adminRequest(http.MethodPost, "/v1/admin/messages/c2c", map[string]any{
		"from":    "u_a",
		"to":      "u_b",
		"type":    1,
		"content": map[string]any{"text": "from-admin"},
	})
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("admin send c2c failed: status=%d body=%v", st, out))
	}
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.c2c.msg" })
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.conv.update" })
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.conv.update" })
	st, out = adminRequest(http.MethodGet, "/v1/admin/messages/c2c?from_id=u_a&to_id=u_b&start_seq=0&limit=10", nil)
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("admin query c2c failed: status=%d body=%v", st, out))
	}
	fmt.Println("[ok] S7: Admin REST import / send / history")

	// S8: 资料、双向好友与黑名单拦截
	profSetReqID := uuid.NewString()
	send(a2, frame{Cmd: "profile.set", ReqID: profSetReqID, Body: json.RawMessage(`{"nick":"Alice","gender":2}`)})
	profSetAck := readUntil(a2, func(f frame) bool { return f.Cmd == "profile.set" && f.ReqID == profSetReqID })
	if profSetAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("profile.set failed: %d", profSetAck.codeVal()))
	}
	profGetReqID := uuid.NewString()
	send(b, frame{Cmd: "profile.get", ReqID: profGetReqID, Body: json.RawMessage(`{"user_ids":["u_a"]}`)})
	profGetAck := readUntil(b, func(f frame) bool { return f.Cmd == "profile.get" && f.ReqID == profGetReqID })
	if profGetAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("profile.get failed: %d", profGetAck.codeVal()))
	}

	// 好友申请 + 同意 + 列表 + 删除
	frReqID := uuid.NewString()
	send(a2, frame{Cmd: "friend.add", ReqID: frReqID, Body: json.RawMessage(`{"to_user_id":"u_b","message":"hello"}`)})
	frAck := readUntil(a2, func(f frame) bool { return f.Cmd == "friend.add" && f.ReqID == frReqID })
	if frAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("friend.add failed: %d", frAck.codeVal()))
	}
	var frResp struct {
		RequestID string `json:"request_id"`
	}
	must(json.Unmarshal(frAck.Body, &frResp))
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.friend.request" })

	accReqID := uuid.NewString()
	accBody, _ := json.Marshal(map[string]any{"request_id": frResp.RequestID, "action": "accept"})
	send(b, frame{Cmd: "friend.response", ReqID: accReqID, Body: accBody})
	accAck := readUntil(b, func(f frame) bool { return f.Cmd == "friend.response" && f.ReqID == accReqID })
	if accAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("friend.response accept failed: %d", accAck.codeVal()))
	}
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.friend.added" })

	// 拉黑后发消息应返回 2007，移出后恢复
	blkAddID := uuid.NewString()
	send(b, frame{Cmd: "blacklist.add", ReqID: blkAddID, Body: json.RawMessage(`{"peer_id":"u_a"}`)})
	blkAddAck := readUntil(b, func(f frame) bool { return f.Cmd == "blacklist.add" && f.ReqID == blkAddID })
	if blkAddAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("blacklist.add failed: %d", blkAddAck.codeVal()))
	}
	blockedSendID := uuid.NewString()
	blockedSendBody, _ := json.Marshal(map[string]any{
		"to":            "u_b",
		"type":          1,
		"content":       map[string]any{"text": "should be blocked"},
		"client_msg_id": "c_blk_" + uuid.NewString(),
	})
	send(a2, frame{Cmd: "c2c.send", ReqID: blockedSendID, Body: blockedSendBody})
	blockedAck := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == blockedSendID })
	if blockedAck.codeVal() != errcode.C2CBlocked {
		panic(fmt.Sprintf("expected blocked(%d), got %d", errcode.C2CBlocked, blockedAck.codeVal()))
	}
	blkRemID := uuid.NewString()
	send(b, frame{Cmd: "blacklist.remove", ReqID: blkRemID, Body: json.RawMessage(`{"peer_id":"u_a"}`)})
	blkRemAck := readUntil(b, func(f frame) bool { return f.Cmd == "blacklist.remove" && f.ReqID == blkRemID })
	if blkRemAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("blacklist.remove failed: %d", blkRemAck.codeVal()))
	}
	fmt.Println("[ok] S8: profile / friend / blacklist intercept")

	// S9a: Presence 自定义状态与隐身脱敏
	busyReqID := uuid.NewString()
	send(a2, frame{Cmd: "presence.set", ReqID: busyReqID, Body: json.RawMessage(`{"custom_status":"busy","custom_text":"开会"}`)})
	busyAck := readUntil(a2, func(f frame) bool { return f.Cmd == "presence.set" && f.ReqID == busyReqID })
	if busyAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("presence.set busy failed: %d", busyAck.codeVal()))
	}
	queryBusyID := uuid.NewString()
	send(b, frame{Cmd: "presence.query", ReqID: queryBusyID, Body: json.RawMessage(`{"user_ids":["u_a"]}`)})
	queryBusyAck := readUntil(b, func(f frame) bool { return f.Cmd == "presence.query" && f.ReqID == queryBusyID })
	if queryBusyAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("presence.query busy failed: %d", queryBusyAck.codeVal()))
	}
	var busyQuery struct {
		Presences []struct {
			UserID       string `json:"user_id"`
			Online       bool   `json:"online"`
			CustomStatus string `json:"custom_status"`
			CustomText   string `json:"custom_text"`
		} `json:"presences"`
	}
	must(json.Unmarshal(queryBusyAck.Body, &busyQuery))
	if len(busyQuery.Presences) != 1 || !busyQuery.Presences[0].Online || busyQuery.Presences[0].CustomStatus != "busy" || busyQuery.Presences[0].CustomText != "开会" {
		panic(fmt.Sprintf("unexpected busy presence: %+v", busyQuery.Presences))
	}

	invReqID := uuid.NewString()
	send(a2, frame{Cmd: "presence.set", ReqID: invReqID, Body: json.RawMessage(`{"custom_status":"invisible"}`)})
	invAck := readUntil(a2, func(f frame) bool { return f.Cmd == "presence.set" && f.ReqID == invReqID })
	if invAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("presence.set invisible failed: %d", invAck.codeVal()))
	}
	queryInvID := uuid.NewString()
	send(b, frame{Cmd: "presence.query", ReqID: queryInvID, Body: json.RawMessage(`{"user_ids":["u_a"]}`)})
	queryInvAck := readUntil(b, func(f frame) bool { return f.Cmd == "presence.query" && f.ReqID == queryInvID })
	if queryInvAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("presence.query invisible peer failed: %d", queryInvAck.codeVal()))
	}
	var invPeerQuery struct {
		Presences []struct {
			Online       bool   `json:"online"`
			CustomStatus string `json:"custom_status"`
		} `json:"presences"`
	}
	must(json.Unmarshal(queryInvAck.Body, &invPeerQuery))
	if len(invPeerQuery.Presences) != 1 || invPeerQuery.Presences[0].Online || invPeerQuery.Presences[0].CustomStatus != "" {
		panic(fmt.Sprintf("invisible should appear offline to peer: %+v", invPeerQuery.Presences))
	}

	querySelfID := uuid.NewString()
	send(a2, frame{Cmd: "presence.query", ReqID: querySelfID, Body: json.RawMessage(`{"user_ids":["u_a"]}`)})
	querySelfAck := readUntil(a2, func(f frame) bool { return f.Cmd == "presence.query" && f.ReqID == querySelfID })
	if querySelfAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("presence.query self failed: %d", querySelfAck.codeVal()))
	}
	var invSelfQuery struct {
		Presences []struct {
			Online       bool   `json:"online"`
			CustomStatus string `json:"custom_status"`
		} `json:"presences"`
	}
	must(json.Unmarshal(querySelfAck.Body, &invSelfQuery))
	if len(invSelfQuery.Presences) != 1 || !invSelfQuery.Presences[0].Online || invSelfQuery.Presences[0].CustomStatus != "invisible" {
		panic(fmt.Sprintf("self should see real invisible state: %+v", invSelfQuery.Presences))
	}

	clearReqID := uuid.NewString()
	send(a2, frame{Cmd: "presence.set", ReqID: clearReqID, Body: json.RawMessage(`{"custom_status":""}`)})
	clearAck := readUntil(a2, func(f frame) bool { return f.Cmd == "presence.set" && f.ReqID == clearReqID })
	if clearAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("presence.set clear failed: %d", clearAck.codeVal()))
	}
	fmt.Println("[ok] S9a: presence.set / query / invisible privacy")

	// S9b: 推送设备 Token 注册 / 防串推 / Admin 查询解绑
	regTokenID := uuid.NewString()
	send(a2, frame{Cmd: "push.token.register", ReqID: regTokenID, Body: json.RawMessage(`{
		"device_id":"d_e2e_a","platform":"android","vendor":"mock","token":"tok_e2e_shared"
	}`)})
	regTokenAck := readUntil(a2, func(f frame) bool { return f.Cmd == "push.token.register" && f.ReqID == regTokenID })
	if regTokenAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("push.token.register failed: %d", regTokenAck.codeVal()))
	}
	st, out = adminRequest(http.MethodGet, "/v1/admin/push/devices?user_id=u_a", nil)
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("admin list push devices failed: status=%d body=%v", st, out))
	}
	dataMap, _ := out["data"].(map[string]any)
	devs, _ := dataMap["devices"].([]any)
	if len(devs) != 1 {
		panic(fmt.Sprintf("expected 1 device for u_a, got %v", out["data"]))
	}

	// 同 token 换绑到 u_b，u_a 应被解绑（防串推）
	rebindID := uuid.NewString()
	send(b, frame{Cmd: "push.token.register", ReqID: rebindID, Body: json.RawMessage(`{
		"device_id":"d_e2e_b","platform":"android","vendor":"mock","token":"tok_e2e_shared"
	}`)})
	rebindAck := readUntil(b, func(f frame) bool { return f.Cmd == "push.token.register" && f.ReqID == rebindID })
	if rebindAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("push.token.register rebind failed: %d", rebindAck.codeVal()))
	}
	st, out = adminRequest(http.MethodGet, "/v1/admin/push/devices?user_id=u_a", nil)
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("admin list after rebind failed: status=%d body=%v", st, out))
	}
	dataMap, _ = out["data"].(map[string]any)
	devs, _ = dataMap["devices"].([]any)
	if len(devs) != 0 {
		panic(fmt.Sprintf("u_a should have 0 devices after token rebind, got %v", out["data"]))
	}

	st, out = adminRequest(http.MethodDelete, "/v1/admin/push/devices/d_e2e_b?user_id=u_b", nil)
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("admin delete push device failed: status=%d body=%v", st, out))
	}
	unregID := uuid.NewString()
	send(b, frame{Cmd: "push.token.unregister", ReqID: unregID, Body: json.RawMessage(`{"device_id":"d_e2e_b"}`)})
	unregAck := readUntil(b, func(f frame) bool { return f.Cmd == "push.token.unregister" && f.ReqID == unregID })
	if unregAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("push.token.unregister idempotent failed: %d", unregAck.codeVal()))
	}
	fmt.Println("[ok] S9b: push.token register / rebind / admin unbind")

	// S6: Work 群三人互通 + 非成员发送失败
	cUser := dial()
	defer cUser.Close()
	login(cUser, "u_c", "web", "dev_c1")

	gCreateID := uuid.NewString()
	gCreateBody, _ := json.Marshal(map[string]any{
		"name":       "e2e-work",
		"member_ids": []string{"u_b", "u_c"},
	})
	send(a2, frame{Cmd: "group.create", ReqID: gCreateID, Body: gCreateBody})
	gCreateAck := readUntil(a2, func(f frame) bool { return f.Cmd == "group.create" && f.ReqID == gCreateID })
	if gCreateAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("group.create failed: %d %s", gCreateAck.codeVal(), gCreateAck.Msg))
	}
	var gCreateResp struct {
		GroupID string `json:"group_id"`
	}
	must(json.Unmarshal(gCreateAck.Body, &gCreateResp))
	if gCreateResp.GroupID == "" {
		panic("group.create missing group_id")
	}
	// B/C 至少收到建群 tips 推送之一
	_ = readUntil(b, func(f frame) bool {
		return f.Cmd == "push.group.tips" || f.Cmd == "push.group.msg" || f.Cmd == "push.conv.update"
	})
	_ = readUntil(cUser, func(f frame) bool {
		return f.Cmd == "push.group.tips" || f.Cmd == "push.group.msg" || f.Cmd == "push.conv.update"
	})

	gSendID := uuid.NewString()
	gClientMsgID := "c_g_" + uuid.NewString()
	gSendBody, _ := json.Marshal(map[string]any{
		"group_id":      gCreateResp.GroupID,
		"type":          1,
		"content":       map[string]any{"text": "hello-group"},
		"client_msg_id": gClientMsgID,
	})
	send(a2, frame{Cmd: "group.send", ReqID: gSendID, Body: gSendBody})
	gSendAck := readUntil(a2, func(f frame) bool { return f.Cmd == "group.send" && f.ReqID == gSendID })
	if gSendAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("group.send failed: %d", gSendAck.codeVal()))
	}
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.group.msg" })
	_ = readUntil(cUser, func(f frame) bool { return f.Cmd == "push.group.msg" })

	// 非成员发送应失败
	outsider := dial()
	defer outsider.Close()
	login(outsider, "u_outsider", "web", "dev_out1")
	outSendID := uuid.NewString()
	outSendBody, _ := json.Marshal(map[string]any{
		"group_id":      gCreateResp.GroupID,
		"type":          1,
		"content":       map[string]any{"text": "nope"},
		"client_msg_id": "c_out_" + uuid.NewString(),
	})
	send(outsider, frame{Cmd: "group.send", ReqID: outSendID, Body: outSendBody})
	outAck := readUntil(outsider, func(f frame) bool { return f.Cmd == "group.send" && f.ReqID == outSendID })
	if outAck.codeVal() != errcode.GroupNotMember {
		panic(fmt.Sprintf("expected group not member(%d), got %d", errcode.GroupNotMember, outAck.codeVal()))
	}

	// 成员列表与漫游
	memListID := uuid.NewString()
	memListBody, _ := json.Marshal(map[string]any{"group_id": gCreateResp.GroupID, "limit": 50})
	send(a2, frame{Cmd: "group.member.list", ReqID: memListID, Body: memListBody})
	memListAck := readUntil(a2, func(f frame) bool { return f.Cmd == "group.member.list" && f.ReqID == memListID })
	if memListAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("group.member.list failed: %d", memListAck.codeVal()))
	}
	gRoamID := uuid.NewString()
	gRoamBody, _ := json.Marshal(map[string]any{
		"group_id": gCreateResp.GroupID, "last_seq": 0, "count": 20, "direction": "older",
	})
	send(b, frame{Cmd: "group.roam", ReqID: gRoamID, Body: gRoamBody})
	gRoamAck := readUntil(b, func(f frame) bool { return f.Cmd == "group.roam" && f.ReqID == gRoamID })
	if gRoamAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("group.roam failed: %d", gRoamAck.codeVal()))
	}
	fmt.Println("[ok] S6: work group create / send / non-member rejected / roam")

	// S10: Public 审批入群
	pubCreateID := uuid.NewString()
	pubCreateBody, _ := json.Marshal(map[string]any{"type": "Public", "name": "e2e-public"})
	send(a2, frame{Cmd: "group.create", ReqID: pubCreateID, Body: pubCreateBody})
	pubCreateAck := readUntil(a2, func(f frame) bool { return f.Cmd == "group.create" && f.ReqID == pubCreateID })
	if pubCreateAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("public create failed: %d", pubCreateAck.codeVal()))
	}
	var pubCreateResp struct {
		GroupID string `json:"group_id"`
		Type    string `json:"type"`
	}
	must(json.Unmarshal(pubCreateAck.Body, &pubCreateResp))
	if pubCreateResp.Type != "Public" {
		panic(fmt.Sprintf("expected Public type, got %s", pubCreateResp.Type))
	}
	pubApplyID := uuid.NewString()
	pubApplyBody, _ := json.Marshal(map[string]any{"group_id": pubCreateResp.GroupID, "message": "join please"})
	send(outsider, frame{Cmd: "group.apply", ReqID: pubApplyID, Body: pubApplyBody})
	pubApplyAck := readUntil(outsider, func(f frame) bool { return f.Cmd == "group.apply" && f.ReqID == pubApplyID })
	if pubApplyAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("public apply failed: %d", pubApplyAck.codeVal()))
	}
	var pubApplyResp struct {
		RequestID string `json:"request_id"`
		Status    string `json:"status"`
	}
	must(json.Unmarshal(pubApplyAck.Body, &pubApplyResp))
	if pubApplyResp.RequestID == "" || pubApplyResp.Status != "pending" {
		panic("public apply missing request_id/pending")
	}
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.group.tips" })
	pubApproveID := uuid.NewString()
	pubApproveBody, _ := json.Marshal(map[string]any{"request_id": pubApplyResp.RequestID, "action": "accept"})
	send(a2, frame{Cmd: "group.approve", ReqID: pubApproveID, Body: pubApproveBody})
	pubApproveAck := readUntil(a2, func(f frame) bool { return f.Cmd == "group.approve" && f.ReqID == pubApproveID })
	if pubApproveAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("public approve failed: %d", pubApproveAck.codeVal()))
	}
	pubSendID := uuid.NewString()
	pubSendBody, _ := json.Marshal(map[string]any{
		"group_id": pubCreateResp.GroupID, "type": 1,
		"content": map[string]any{"text": "public-hi"}, "client_msg_id": "c_pub_" + uuid.NewString(),
	})
	send(outsider, frame{Cmd: "group.send", ReqID: pubSendID, Body: pubSendBody})
	pubSendAck := readUntil(outsider, func(f frame) bool { return f.Cmd == "group.send" && f.ReqID == pubSendID })
	if pubSendAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("public member send failed: %d", pubSendAck.codeVal()))
	}
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.group.msg" })

	// S10: AVChatRoom 实时广播 + 禁止漫游
	avCreateID := uuid.NewString()
	avCreateBody, _ := json.Marshal(map[string]any{"type": "AVChatRoom", "name": "e2e-live"})
	send(a2, frame{Cmd: "group.create", ReqID: avCreateID, Body: avCreateBody})
	avCreateAck := readUntil(a2, func(f frame) bool { return f.Cmd == "group.create" && f.ReqID == avCreateID })
	if avCreateAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("av create failed: %d", avCreateAck.codeVal()))
	}
	var avCreateResp struct {
		GroupID string `json:"group_id"`
	}
	must(json.Unmarshal(avCreateAck.Body, &avCreateResp))
	avJoinID := uuid.NewString()
	avJoinBody, _ := json.Marshal(map[string]any{"group_id": avCreateResp.GroupID})
	send(b, frame{Cmd: "group.apply", ReqID: avJoinID, Body: avJoinBody})
	avJoinAck := readUntil(b, func(f frame) bool { return f.Cmd == "group.apply" && f.ReqID == avJoinID })
	if avJoinAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("av apply failed: %d", avJoinAck.codeVal()))
	}
	avSendID := uuid.NewString()
	avSendBody, _ := json.Marshal(map[string]any{
		"group_id": avCreateResp.GroupID, "type": 1,
		"content": map[string]any{"text": "live-hi"}, "client_msg_id": "c_av_" + uuid.NewString(),
	})
	send(a2, frame{Cmd: "group.send", ReqID: avSendID, Body: avSendBody})
	avSendAck := readUntil(a2, func(f frame) bool { return f.Cmd == "group.send" && f.ReqID == avSendID })
	if avSendAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("av send failed: %d", avSendAck.codeVal()))
	}
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.group.msg" })
	avRoamID := uuid.NewString()
	avRoamBody, _ := json.Marshal(map[string]any{
		"group_id": avCreateResp.GroupID, "last_seq": 0, "count": 20, "direction": "older",
	})
	send(b, frame{Cmd: "group.roam", ReqID: avRoamID, Body: avRoamBody})
	avRoamAck := readUntil(b, func(f frame) bool { return f.Cmd == "group.roam" && f.ReqID == avRoamID })
	if avRoamAck.codeVal() != errcode.GroupRoamNotAllowed {
		panic(fmt.Sprintf("expected av roam forbidden(%d), got %d", errcode.GroupRoamNotAllowed, avRoamAck.codeVal()))
	}
	fmt.Println("[ok] S10: public approve / avchatroom live push / roam forbidden")

	// S11: 同步敏感词拦截 + 异步富媒体违规撤回
	modWordStatus, modWordOut := adminRequest(http.MethodPost, "/v1/admin/moderation/words", map[string]any{
		"op": "upsert",
		"words": []map[string]any{
			{"word": "e2e_block_word", "match_mode": "fuzzy", "label": "abuse", "action": "block"},
		},
	})
	if modWordStatus != http.StatusOK || int(modWordOut["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("moderation upsert words failed: status=%d out=%v", modWordStatus, modWordOut))
	}
	badSendID := uuid.NewString()
	badBody, _ := json.Marshal(map[string]any{
		"to": "u_b", "type": 1, "client_msg_id": "c_e2e_mod_block",
		"content": map[string]any{"text": "msg with e2e_block_word inside"},
	})
	send(a2, frame{Cmd: "c2c.send", ReqID: badSendID, Body: badBody})
	badAck := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == badSendID })
	if badAck.codeVal() != errcode.ModerationBlocked {
		panic(fmt.Sprintf("expected moderation blocked(%d), got %d", errcode.ModerationBlocked, badAck.codeVal()))
	}
	modImgSendID := uuid.NewString()
	modImgBody, _ := json.Marshal(map[string]any{
		"to": "u_b", "type": 2, "client_msg_id": "c_e2e_mod_img",
		"content": map[string]any{"url": "http://127.0.0.1:9000/im-media/__audit_block__/e2e.png", "object_key": "__audit_block__/e2e.png"},
	})
	send(a2, frame{Cmd: "c2c.send", ReqID: modImgSendID, Body: modImgBody})
	modImgAck := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == modImgSendID })
	if modImgAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("image send for async audit failed: %d", modImgAck.codeVal()))
	}
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.c2c.msg" })
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.c2c.revoke" })
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.c2c.revoke" })
	modHitsStatus, modHitsOut := adminRequest(http.MethodGet, "/v1/admin/moderation/hits?from_id=u_a&limit=20", nil)
	if modHitsStatus != http.StatusOK || int(modHitsOut["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("moderation hits failed: status=%d out=%v", modHitsStatus, modHitsOut))
	}
	fmt.Println("[ok] S11: sync keyword block / async media revoke")

	// S12: 音视频信令 invite → accept → hangup（mock Token）
	avInviteID := uuid.NewString()
	avInviteBody, _ := json.Marshal(map[string]any{
		"callees": []string{"u_b"}, "media_type": "video", "timeout_sec": 60,
	})
	send(a2, frame{Cmd: "av.invite", ReqID: avInviteID, Body: avInviteBody})
	avInviteAck := readUntil(a2, func(f frame) bool { return f.Cmd == "av.invite" && f.ReqID == avInviteID })
	if avInviteAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("av.invite failed: %d", avInviteAck.codeVal()))
	}
	var avInviteResp struct {
		CallID string `json:"call_id"`
		RoomID string `json:"room_id"`
		Token  string `json:"token"`
	}
	must(json.Unmarshal(avInviteAck.Body, &avInviteResp))
	if avInviteResp.CallID == "" || avInviteResp.RoomID == "" || avInviteResp.Token == "" {
		panic(fmt.Sprintf("av.invite resp incomplete: %s", string(avInviteAck.Body)))
	}
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.av.invite" })

	avAcceptID := uuid.NewString()
	avAcceptBody, _ := json.Marshal(map[string]any{"call_id": avInviteResp.CallID})
	send(b, frame{Cmd: "av.accept", ReqID: avAcceptID, Body: avAcceptBody})
	avAcceptAck := readUntil(b, func(f frame) bool { return f.Cmd == "av.accept" && f.ReqID == avAcceptID })
	if avAcceptAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("av.accept failed: %d", avAcceptAck.codeVal()))
	}
	var avAcceptResp struct {
		Token  string `json:"token"`
		RoomID string `json:"room_id"`
	}
	must(json.Unmarshal(avAcceptAck.Body, &avAcceptResp))
	if avAcceptResp.Token == "" || avAcceptResp.RoomID != avInviteResp.RoomID {
		panic(fmt.Sprintf("av.accept resp incomplete: %s", string(avAcceptAck.Body)))
	}
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.av.accepted" })

	avHangID := uuid.NewString()
	avHangBody, _ := json.Marshal(map[string]any{"call_id": avInviteResp.CallID})
	send(a2, frame{Cmd: "av.hangup", ReqID: avHangID, Body: avHangBody})
	avHangAck := readUntil(a2, func(f frame) bool { return f.Cmd == "av.hangup" && f.ReqID == avHangID })
	if avHangAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("av.hangup failed: %d", avHangAck.codeVal()))
	}
	_ = readUntil(b, func(f frame) bool { return f.Cmd == "push.av.hangup" })
	fmt.Println("[ok] S12: av.invite / accept / hangup with mock token")

	// S14: Desk 人工客服 进线 → 分配 → 坐席回复 → 结束评价
	st, out = adminRequest(http.MethodPost, "/v1/desk/agents", map[string]any{
		"agent_id": "agent_e2e", "user_id": "staff_e2e", "display_name": "E2E客服",
		"skill_group_ids": []string{"sg_support"}, "max_concurrent": 3, "status": "ready",
	})
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("desk upsert agent failed: status=%d body=%v", st, out))
	}
	deskStartID := uuid.NewString()
	send(a2, frame{Cmd: "desk.session.start", ReqID: deskStartID, Body: json.RawMessage(`{"channel":"app"}`)})
	deskStartAck := readUntil(a2, func(f frame) bool { return f.Cmd == "desk.session.start" && f.ReqID == deskStartID })
	if deskStartAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("desk.session.start failed: %d %s", deskStartAck.codeVal(), deskStartAck.Msg))
	}
	var deskStartResp struct {
		SessionID string `json:"session_id"`
		ImPeerID  string `json:"im_peer_id"`
		State     string `json:"state"`
		AgentID   string `json:"agent_id"`
	}
	must(json.Unmarshal(deskStartAck.Body, &deskStartResp))
	if deskStartResp.SessionID == "" || deskStartResp.ImPeerID == "" || deskStartResp.State != "agent_serving" || deskStartResp.AgentID != "agent_e2e" {
		panic(fmt.Sprintf("desk.session.start resp incomplete: %s", string(deskStartAck.Body)))
	}
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.desk.session" })
	// 系统提示 MSG_DESK_TIPS 可能伴随 push.c2c.msg / push.conv.update
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.c2c.msg" })

	st, out = adminRequest(http.MethodGet, "/v1/desk/agent/queue?agent_id=agent_e2e", nil)
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("desk agent queue failed: status=%d body=%v", st, out))
	}
	st, out = adminRequest(http.MethodPost, "/v1/desk/sessions/"+deskStartResp.SessionID+"/reply", map[string]any{
		"agent_id": "agent_e2e",
		"type":     1,
		"content":  map[string]any{"text": "您好，我是人工客服"},
	})
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("desk reply failed: status=%d body=%v", st, out))
	}
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.c2c.msg" })

	deskCloseID := uuid.NewString()
	deskCloseBody, _ := json.Marshal(map[string]any{"session_id": deskStartResp.SessionID})
	send(a2, frame{Cmd: "desk.session.close", ReqID: deskCloseID, Body: deskCloseBody})
	deskCloseAck := readUntil(a2, func(f frame) bool { return f.Cmd == "desk.session.close" && f.ReqID == deskCloseID })
	if deskCloseAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("desk.session.close failed: %d", deskCloseAck.codeVal()))
	}
	deskRateID := uuid.NewString()
	deskRateBody, _ := json.Marshal(map[string]any{"session_id": deskStartResp.SessionID, "score": 5, "comment": "ok"})
	send(a2, frame{Cmd: "desk.rate", ReqID: deskRateID, Body: deskRateBody})
	deskRateAck := readUntil(a2, func(f frame) bool { return f.Cmd == "desk.rate" && f.ReqID == deskRateID })
	if deskRateAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("desk.rate failed: %d", deskRateAck.codeVal()))
	}
	fmt.Println("[ok] S14: desk start / assign / reply / close / rate")

	// S15: Desk Bot 欢迎语 → FAQ 答复 → 转人工
	st, out = adminRequest(http.MethodPost, "/v1/desk/bots", map[string]any{
		"bot_id":  "bot_default",
		"name":    "E2E机器人",
		"welcome": "您好，我是机器人",
		"faq": []map[string]any{
			{"keywords": []string{"退货"}, "answer": "支持七天无理由退货"},
		},
		"transfer_rules": map[string]any{
			"keywords":           []string{"人工", "转人工"},
			"faq_miss_threshold": 3,
			"fallback_reply":     "请换个问法",
		},
		"enabled": true,
	})
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("desk upsert bot failed: status=%d body=%v", st, out))
	}
	st, out = adminRequest(http.MethodPost, "/v1/desk/knowledge", map[string]any{
		"bot_id":   "bot_default",
		"title":    "运费说明",
		"keywords": []string{"运费"},
		"content":  "满99包邮",
		"source":   "api",
	})
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("desk upsert knowledge failed: status=%d body=%v", st, out))
	}
	st, out = adminRequest(http.MethodGet, "/v1/desk/bots?bot_id=bot_default", nil)
	if st != http.StatusOK || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("desk get bot failed: status=%d body=%v", st, out))
	}

	botStartID := uuid.NewString()
	send(a2, frame{Cmd: "desk.session.start", ReqID: botStartID, Body: json.RawMessage(`{"channel":"app","with_bot":true}`)})
	botStartAck := readUntil(a2, func(f frame) bool { return f.Cmd == "desk.session.start" && f.ReqID == botStartID })
	if botStartAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("desk.session.start with_bot failed: %d %s", botStartAck.codeVal(), botStartAck.Msg))
	}
	var botStartResp struct {
		SessionID string `json:"session_id"`
		ImPeerID  string `json:"im_peer_id"`
		State     string `json:"state"`
		BotID     string `json:"bot_id"`
	}
	must(json.Unmarshal(botStartAck.Body, &botStartResp))
	if botStartResp.SessionID == "" || botStartResp.State != "bot_serving" || botStartResp.BotID != "bot_default" {
		panic(fmt.Sprintf("desk bot start resp incomplete: %s", string(botStartAck.Body)))
	}
	_ = readUntil(a2, func(f frame) bool { return f.Cmd == "push.desk.session" })
	welcomePush := readUntil(a2, func(f frame) bool { return f.Cmd == "push.c2c.msg" })
	var welcomeBody map[string]any
	must(json.Unmarshal(welcomePush.Body, &welcomeBody))
	if content, _ := welcomeBody["content"].(map[string]any); content == nil || content["text"] != "您好，我是机器人" {
		panic(fmt.Sprintf("desk bot welcome missing: %s", string(welcomePush.Body)))
	}

	faqSendID := uuid.NewString()
	faqBody, _ := json.Marshal(map[string]any{
		"to": botStartResp.ImPeerID, "type": 1,
		"content": map[string]any{"text": "我想退货"}, "client_msg_id": "desk_bot_faq_" + uuid.NewString(),
	})
	send(a2, frame{Cmd: "c2c.send", ReqID: faqSendID, Body: faqBody})
	faqAck := readUntil(a2, func(f frame) bool { return f.Cmd == "c2c.send" && f.ReqID == faqSendID })
	if faqAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("desk bot c2c.send failed: %d", faqAck.codeVal()))
	}
	faqReply := readUntil(a2, func(f frame) bool {
		if f.Cmd != "push.c2c.msg" {
			return false
		}
		var body map[string]any
		if json.Unmarshal(f.Body, &body) != nil {
			return false
		}
		content, _ := body["content"].(map[string]any)
		return content != nil && content["text"] == "支持七天无理由退货" && content["bot_id"] == "bot_default"
	})
	_ = faqReply

	botTransferID := uuid.NewString()
	botTransferBody, _ := json.Marshal(map[string]any{"session_id": botStartResp.SessionID})
	send(a2, frame{Cmd: "desk.transfer.human", ReqID: botTransferID, Body: botTransferBody})
	botTransferAck := readUntil(a2, func(f frame) bool { return f.Cmd == "desk.transfer.human" && f.ReqID == botTransferID })
	if botTransferAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("desk.transfer.human failed: %d", botTransferAck.codeVal()))
	}
	var botTransferResp struct {
		State string `json:"state"`
	}
	must(json.Unmarshal(botTransferAck.Body, &botTransferResp))
	if botTransferResp.State != "queuing" && botTransferResp.State != "agent_serving" {
		panic(fmt.Sprintf("desk transfer state unexpected: %s", string(botTransferAck.Body)))
	}
	botCloseID := uuid.NewString()
	botCloseBody, _ := json.Marshal(map[string]any{"session_id": botStartResp.SessionID})
	send(a2, frame{Cmd: "desk.session.close", ReqID: botCloseID, Body: botCloseBody})
	botCloseAck := readUntil(a2, func(f frame) bool { return f.Cmd == "desk.session.close" && f.ReqID == botCloseID })
	if botCloseAck.codeVal() != errcode.OK {
		panic(fmt.Sprintf("desk bot close failed: %d", botCloseAck.codeVal()))
	}
	fmt.Println("[ok] S15: desk bot welcome / FAQ / transfer human")

	// S16: 多接入地址发现
	accessResp, err := http.Get(baseHTTP + "/v1/access/endpoints")
	must(err)
	accessRaw, err := io.ReadAll(accessResp.Body)
	_ = accessResp.Body.Close()
	must(err)
	var accessOut map[string]any
	must(json.Unmarshal(accessRaw, &accessOut))
	if accessOut["code"].(float64) != 0 {
		panic(fmt.Sprintf("access endpoints failed: %s", string(accessRaw)))
	}
	accessData, _ := accessOut["data"].(map[string]any)
	accessEps, _ := accessData["endpoints"].([]any)
	if len(accessEps) == 0 {
		panic("access endpoints empty")
	}
	fmt.Println("[ok] S16: access endpoints discovery")

	// S16: 用户标签 + 标签运营推送
	st, out = adminRequest(http.MethodPut, "/v1/admin/users/u_a/tags", map[string]any{
		"op": "replace", "tags": []string{"vip", "e2e"},
	})
	if st != 200 || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("set tags failed: status=%d body=%v", st, out))
	}
	st, out = adminRequest(http.MethodPost, "/v1/admin/push/campaigns", map[string]any{
		"title": "e2e_campaign",
		"condition": map[string]any{
			"tags_and": []string{"vip"},
		},
		"content": map[string]any{
			"title": "S16活动",
			"desc":  "标签推送验收",
			"data":  map[string]any{"scene": "e2e"},
		},
	})
	if st != 200 || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("create campaign failed: status=%d body=%v", st, out))
	}
	campData, _ := out["data"].(map[string]any)
	campaignID, _ := campData["campaign_id"].(string)
	if campaignID == "" {
		panic(fmt.Sprintf("campaign_id missing: %v", out))
	}
	campPush := readUntil(a2, func(f frame) bool { return f.Cmd == "push.campaign" })
	var campBody map[string]any
	must(json.Unmarshal(campPush.Body, &campBody))
	if campBody["campaign_id"] != campaignID || campBody["title"] != "S16活动" {
		panic(fmt.Sprintf("campaign push mismatch: %s", string(campPush.Body)))
	}
	deadlineCamp := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadlineCamp) {
		st, out = adminRequest(http.MethodGet, "/v1/admin/push/campaigns/"+campaignID, nil)
		if st == 200 && int(out["code"].(float64)) == errcode.OK {
			d, _ := out["data"].(map[string]any)
			if d["status"] == "done" {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	st, out = adminRequest(http.MethodGet, "/v1/admin/push/campaigns/"+campaignID, nil)
	if st != 200 || int(out["code"].(float64)) != errcode.OK {
		panic(fmt.Sprintf("get campaign failed: %v", out))
	}
	if out["data"].(map[string]any)["status"] != "done" {
		panic(fmt.Sprintf("campaign not done: %v", out["data"]))
	}
	fmt.Println("[ok] S16: tag campaign push.campaign")

	// S17: 管理后台运维扩展接口冒烟
	s17Checks := []struct {
		name string
		path string
	}{
		{"accounts 列表", "/v1/admin/accounts?limit=10"},
		{"批量在线状态", "/v1/admin/presence?user_ids=u_a,u_b"},
		{"仪表盘汇总", "/v1/admin/dashboard/summary"},
		{"仪表盘趋势", "/v1/admin/dashboard/trend?days=7"},
		{"平台分布", "/v1/admin/dashboard/platforms"},
		{"实时动态", "/v1/admin/dashboard/events?limit=5"},
		{"通话详单", "/v1/admin/calls?limit=5"},
		{"通话统计", "/v1/admin/calls/stats"},
		{"审核策略回读", "/v1/admin/moderation/strategies"},
		{"词库列表", "/v1/admin/moderation/words?limit=5"},
		{"Campaign 列表", "/v1/admin/push/campaigns?limit=5"},
		{"标签统计", "/v1/admin/push/tags/stats"},
		{"Bridge 路由列表", "/v1/admin/bridge/routes"},
		{"节点列表", "/v1/admin/nodes"},
		{"密钥列表", "/v1/admin/keys"},
		{"审计日志", "/v1/admin/audit-logs?limit=10"},
	}
	for _, c := range s17Checks {
		st, out = adminRequest(http.MethodGet, c.path, nil)
		if st != 200 || int(out["code"].(float64)) != errcode.OK {
			panic(fmt.Sprintf("S17 %s failed: status=%d body=%v", c.name, st, out))
		}
	}
	// 审计为异步入库：此前的写操作应已产生记录，轮询等待非空
	deadlineAudit := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadlineAudit) {
		st, out = adminRequest(http.MethodGet, "/v1/admin/audit-logs?limit=10", nil)
		if st == 200 && int(out["code"].(float64)) == errcode.OK {
			d, _ := out["data"].(map[string]any)
			if logs, _ := d["logs"].([]any); len(logs) > 0 {
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	st, out = adminRequest(http.MethodGet, "/v1/admin/audit-logs?limit=10", nil)
	if st != 200 || int(out["code"].(float64)) != errcode.OK ||
		len(out["data"].(map[string]any)["logs"].([]any)) == 0 {
		panic(fmt.Sprintf("audit logs empty: %v", out["data"]))
	}
	fmt.Println("[ok] S17: admin ops endpoints (accounts/dashboard/calls/audit/nodes)")

	// S9c: C2C 发送后应有 MQ 发布（同进程 Worker 消费）；轮询 /metrics
	deadline := time.Now().Add(5 * time.Second)
	var mqPublishOK float64
	for time.Now().Before(deadline) {
		resp, err := http.Get(baseHTTP + "/metrics")
		must(err)
		raw, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		must(err)
		var snap map[string]any
		must(json.Unmarshal(raw, &snap))
		if v, ok := snap["mq_publish_ok"].(float64); ok {
			mqPublishOK = v
			if mqPublishOK > 0 {
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	if mqPublishOK <= 0 {
		panic(fmt.Sprintf("expected mq_publish_ok > 0 after c2c traffic, got %v", mqPublishOK))
	}
	fmt.Println("[ok] S9c: mq publish metrics")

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
