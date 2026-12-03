package callback

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"im/internal/c2c"
	"im/internal/config"
	"im/internal/pkg/metrics"
)

func TestBeforeSendCallbackAndSignature(t *testing.T) {
	secret := "cb_secret_test"
	var verified atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		expected := SignPayload(secret, r.Header.Get("X-IM-Timestamp"), r.Header.Get("X-IM-Request-Id"), raw)
		if r.Header.Get("X-IM-Signature") == expected && r.Header.Get("X-IM-Event") == EventBeforeSendMsg {
			verified.Store(true)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"action":           "replace",
			"modified_content": map[string]any{"text": "filtered"},
		})
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Callback.URL = srv.URL
	cfg.Callback.Secret = secret
	cfg.Callback.Events = []string{EventBeforeSendMsg, EventAfterSendMsg}
	d := New(cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)), &metrics.Counters{})

	dec, err := d.BeforeSendC2C(context.Background(), "10001", "u_a", "u_b", c2c.MsgText, map[string]any{"text": "raw"})
	if err != nil {
		t.Fatalf("BeforeSendC2C err: %v", err)
	}
	if !verified.Load() {
		t.Fatal("callback signature verification failed")
	}
	if dec.Action != "replace" || dec.ModifiedContent["text"] != "filtered" {
		t.Fatalf("unexpected decision: %+v", dec)
	}
}

func TestAfterSendAsyncDelivery(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.MQ.Enabled = false // 本用例验证进程内异步队列重试
	cfg.Callback.URL = srv.URL
	cfg.Callback.Secret = "s"
	cfg.Callback.Events = []string{EventAfterSendMsg}
	cfg.Callback.RetryMax = 2
	d := New(cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)), &metrics.Counters{})

	ctx, cancel := context.WithCancel(context.Background())
	d.Start(ctx)
	d.OnC2CAfterSend(ctx, c2c.AfterSendEvent{
		SDKAppID: "10001", MsgID: "m1", FromID: "u_a", ToID: "u_b", MsgSeq: 1, MsgType: 1,
		Content: map[string]any{"text": "hi"}, CreatedAt: time.Now().UTC(),
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && hits.Load() < 2 {
		time.Sleep(30 * time.Millisecond)
	}
	cancel()
	d.Wait()
	if hits.Load() < 2 {
		t.Fatalf("expected retry delivery, got hits=%d", hits.Load())
	}
}
