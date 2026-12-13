package c2c

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

type stubRelationChecker struct {
	blocked bool
}

func (s stubRelationChecker) IsBlocked(_ context.Context, _, _, _ string) (bool, error) {
	return s.blocked, nil
}

type stubAccountChecker struct {
	active map[string]bool
	err    error
}

func (s stubAccountChecker) IsActiveAccount(_ context.Context, _, userID string) (bool, error) {
	if s.err != nil {
		return false, s.err
	}
	if s.active == nil {
		return false, nil
	}
	return s.active[userID], nil
}

type stubBeforeHook struct {
	decision *BeforeSendDecision
}

func (s stubBeforeHook) BeforeSendC2C(_ context.Context, _, _, _ string, _ int, _ map[string]any) (*BeforeSendDecision, error) {
	return s.decision, nil
}

type stubAfterHook struct {
	events []AfterSendEvent
}

func (s *stubAfterHook) OnC2CAfterSend(_ context.Context, ev AfterSendEvent) {
	s.events = append(s.events, ev)
}

func TestSendRichMediaAndCustom(t *testing.T) {
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "secret"}
	store := newMemStore()
	pusher := &memPusher{}
	svc := New(cfg, store, pusher, slog.New(slog.NewJSONHandler(io.Discard, nil)), &metrics.Counters{})

	cases := []struct {
		name string
		req  SendReq
		want int
	}{
		{"image_ok", SendReq{To: "u_b", Type: MsgImage, Content: map[string]any{"url": "https://cdn/1.png", "width": 100, "height": 200}, ClientMsgID: "c_img"}, errcode.OK},
		{"image_missing_url", SendReq{To: "u_b", Type: MsgImage, Content: map[string]any{"width": 100}, ClientMsgID: "c_img_bad"}, errcode.C2CInvalidParam},
		{"sound_ok", SendReq{To: "u_b", Type: MsgSound, Content: map[string]any{"url": "https://cdn/1.mp3", "duration": 5}, ClientMsgID: "c_snd"}, errcode.OK},
		{"video_ok", SendReq{To: "u_b", Type: MsgVideo, Content: map[string]any{"object_key": "media/10001/v.mp4"}, ClientMsgID: "c_vid"}, errcode.OK},
		{"file_ok", SendReq{To: "u_b", Type: MsgFile, Content: map[string]any{"url": "https://cdn/a.pdf", "name": "a.pdf"}, ClientMsgID: "c_file"}, errcode.OK},
		{"location_ok", SendReq{To: "u_b", Type: MsgLocation, Content: map[string]any{"lat": 31.23, "lng": 121.47, "desc": "上海"}, ClientMsgID: "c_loc"}, errcode.OK},
		{"face_ok", SendReq{To: "u_b", Type: MsgFace, Content: map[string]any{"index": 1, "data": "smile"}, ClientMsgID: "c_face"}, errcode.OK},
		{"custom_ok", SendReq{To: "u_b", Type: MsgCustom, Content: map[string]any{"biz_type": "order", "desc": "新订单"}, ClientMsgID: "c_cus"}, errcode.OK},
		{"unsupported_type", SendReq{To: "u_b", Type: 99, Content: map[string]any{"x": 1}, ClientMsgID: "c_99"}, errcode.C2CNotSupported},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(tc.req)
			_, code := svc.Send(context.Background(), "10001", "u_a", raw)
			if code != tc.want {
				t.Fatalf("got code=%d, want %d", code, tc.want)
			}
		})
	}
}

func TestSendAccountNotFound(t *testing.T) {
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "secret"}
	store := newMemStore()
	svc := New(cfg, store, &memPusher{}, slog.New(slog.NewJSONHandler(io.Discard, nil)), &metrics.Counters{})
	svc.SetAccountChecker(stubAccountChecker{active: map[string]bool{"u_b": false}})

	raw, _ := json.Marshal(SendReq{To: "u_missing", Type: MsgText, Content: map[string]any{"text": "hi"}, ClientMsgID: "c_missing"})
	if _, code := svc.Send(context.Background(), "10001", "u_a", raw); code != errcode.C2CUserNotFound {
		t.Fatalf("missing account code=%d, want %d", code, errcode.C2CUserNotFound)
	}

	svc.SetAccountChecker(stubAccountChecker{active: map[string]bool{"u_b": true}})
	rawOK, _ := json.Marshal(SendReq{To: "u_b", Type: MsgText, Content: map[string]any{"text": "hi"}, ClientMsgID: "c_ok"})
	if _, code := svc.Send(context.Background(), "10001", "u_a", rawOK); code != errcode.OK {
		t.Fatalf("active account code=%d, want %d", code, errcode.OK)
	}

	// 系统代发可跳过账号校验（如特殊桥接场景）
	resp, code := svc.SendSystem(context.Background(), "10001", "u_a", SendReq{
		To: "u_ghost", Type: MsgText, Content: map[string]any{"text": "sys"}, ClientMsgID: "c_sys",
	}, SystemSendOptions{SkipAccountCheck: true})
	if code != errcode.OK || resp == nil {
		t.Fatalf("skip account check code=%d resp=%v", code, resp)
	}
}

func TestSendBlacklistAndCallbacks(t *testing.T) {
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "secret"}
	store := newMemStore()
	svc := New(cfg, store, &memPusher{}, slog.New(slog.NewJSONHandler(io.Discard, nil)), &metrics.Counters{})

	svc.SetRelationChecker(stubRelationChecker{blocked: true})
	raw, _ := json.Marshal(SendReq{To: "u_b", Type: MsgText, Content: map[string]any{"text": "hi"}, ClientMsgID: "c_blk"})
	if _, code := svc.Send(context.Background(), "10001", "u_a", raw); code != errcode.C2CBlocked {
		t.Fatalf("blacklist code=%d, want %d", code, errcode.C2CBlocked)
	}

	svc.SetRelationChecker(stubRelationChecker{blocked: false})
	svc.SetBeforeSendHook(stubBeforeHook{decision: &BeforeSendDecision{Action: "reject"}})
	raw2, _ := json.Marshal(SendReq{To: "u_b", Type: MsgText, Content: map[string]any{"text": "bad"}, ClientMsgID: "c_rej"})
	if _, code := svc.Send(context.Background(), "10001", "u_a", raw2); code != errcode.C2CCallbackRejected {
		t.Fatalf("before-send reject code=%d, want %d", code, errcode.C2CCallbackRejected)
	}

	after := &stubAfterHook{}
	svc.SetBeforeSendHook(stubBeforeHook{decision: &BeforeSendDecision{
		Action:          "replace",
		ModifiedContent: map[string]any{"text": "***"},
	}})
	svc.AddAfterSendHook(after)
	raw3, _ := json.Marshal(SendReq{To: "u_b", Type: MsgText, Content: map[string]any{"text": "secret"}, ClientMsgID: "c_rep"})
	if _, code := svc.Send(context.Background(), "10001", "u_a", raw3); code != errcode.OK {
		t.Fatalf("before-send replace code=%d, want 0", code)
	}
	if len(after.events) != 1 || after.events[0].Content["text"] != "***" {
		t.Fatalf("unexpected after-send events: %+v", after.events)
	}
}
