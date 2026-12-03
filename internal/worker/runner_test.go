package worker

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"im/internal/config"
	"im/internal/mq"
	"im/internal/pkg/metrics"
	"im/internal/push"
)

type stubPusher struct {
	n int
}

func (s *stubPusher) PushToUserExcept(_, _, _, _, _ string, _ any) int {
	return s.n
}

type stubDevices struct {
	items []push.OfflineDevice
}

func (s *stubDevices) ListOfflineDevices(context.Context, string, string) ([]push.OfflineDevice, error) {
	return s.items, nil
}

type stubCallback struct {
	calls int
	err   error
}

func (s *stubCallback) DeliverAsyncEvent(context.Context, string, string, map[string]any) error {
	s.calls++
	return s.err
}

func TestHandleMsgPushOfflineStub(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "x"}
	m := &metrics.Counters{}
	r := New(cfg, mq.NewMemoryBroker(), &stubPusher{n: 0}, &stubDevices{items: []push.OfflineDevice{
		{DeviceID: "d1", Platform: "android", Vendor: "mock", TokenTail: "1234"},
	}}, &stubCallback{}, slog.New(slog.NewTextHandler(io.Discard, nil)), m)

	body, _ := json.Marshal(map[string]any{"msg_id": "m1"})
	payload, _ := json.Marshal(mq.MsgPushPayload{
		Cmd:     "push.c2c.msg",
		PushID:  "p1",
		Targets: []mq.PushTarget{{UserID: "u_b"}},
		Body:    body,
	})
	if err := r.handleMsgPush(context.Background(), mq.Envelope{
		Topic: mq.TopicMsgPush, SDKAppID: "10001", Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	if m.OfflinePushStub.Load() != 1 {
		t.Fatalf("offline stub=%d", m.OfflinePushStub.Load())
	}
}

func TestHandleCallback(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "x"}
	cb := &stubCallback{}
	r := New(cfg, mq.NewMemoryBroker(), nil, nil, cb, slog.New(slog.NewTextHandler(io.Discard, nil)), &metrics.Counters{})
	payload, _ := json.Marshal(mq.CallbackPayload{Event: "AfterSendMsg", Data: map[string]any{"msg_id": "m1"}})
	if err := r.handleCallback(context.Background(), mq.Envelope{
		Topic: mq.TopicCallback, SDKAppID: "10001", Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	if cb.calls != 1 {
		t.Fatalf("calls=%d", cb.calls)
	}
}
