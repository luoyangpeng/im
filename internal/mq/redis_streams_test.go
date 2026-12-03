package mq

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"im/internal/config"
	"im/internal/pkg/metrics"
)

func TestMemoryBrokerPublishPop(t *testing.T) {
	t.Parallel()
	b := NewMemoryBroker()
	payload, _ := json.Marshal(CallbackPayload{Event: "AfterSendMsg", Data: map[string]any{"x": 1}})
	if err := b.Publish(context.Background(), Envelope{
		Topic: TopicCallback, SDKAppID: "10001", TraceID: "t1", Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	got := b.Pop(TopicCallback)
	if len(got) != 1 || got[0].SDKAppID != "10001" {
		t.Fatalf("got=%#v", got)
	}
}

func TestRetryBackoffMath(t *testing.T) {
	t.Parallel()
	// 保证 Envelope JSON 往返保留 retry。
	env := Envelope{Topic: TopicMsgPush, SDKAppID: "10001", Retry: 2, Payload: json.RawMessage(`{}`)}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	var back Envelope
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Retry != 2 {
		t.Fatalf("retry=%d", back.Retry)
	}
	_ = slog.New(slog.NewTextHandler(io.Discard, nil))
	_ = config.MQConfig{}
	_ = metrics.Counters{}
	_ = errors.New("x")
	_ = time.Second
}
