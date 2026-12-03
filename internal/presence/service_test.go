package presence

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

type memStore struct {
	data map[string]*Record
}

func newMemStore() *memStore {
	return &memStore{data: make(map[string]*Record)}
}

func (m *memStore) key(sdkAppID, userID string) string {
	return sdkAppID + ":" + userID
}

func (m *memStore) Get(_ context.Context, sdkAppID, userID string) (*Record, error) {
	rec, ok := m.data[m.key(sdkAppID, userID)]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

func (m *memStore) MGet(_ context.Context, sdkAppID string, userIDs []string) (map[string]*Record, error) {
	out := make(map[string]*Record)
	for _, uid := range userIDs {
		if rec, ok := m.data[m.key(sdkAppID, uid)]; ok {
			cp := *rec
			out[uid] = &cp
		}
	}
	return out, nil
}

func (m *memStore) Set(_ context.Context, sdkAppID, userID string, rec *Record, _ time.Duration) error {
	cp := *rec
	m.data[m.key(sdkAppID, userID)] = &cp
	return nil
}

func (m *memStore) Delete(_ context.Context, sdkAppID, userID string) error {
	delete(m.data, m.key(sdkAppID, userID))
	return nil
}

type memOnline struct {
	online map[string]bool
}

func (m *memOnline) IsOnline(_ context.Context, sdkAppID, userID string) (bool, error) {
	return m.online[sdkAppID+":"+userID], nil
}

func testService(store DataStore, online OnlineReader) *Service {
	cfg := config.Default()
	cfg.Presence.TTL = 30 * 24 * time.Hour
	cfg.Auth.Secrets = map[string]string{"10001": "test"}
	return New(cfg, store, online, slog.New(slog.NewTextHandler(io.Discard, nil)), &metrics.Counters{})
}

func TestSetPresence(t *testing.T) {
	t.Parallel()
	store := newMemStore()
	svc := testService(store, &memOnline{online: map[string]bool{}})

	t.Run("set busy", func(t *testing.T) {
		body, code := svc.SetPresence(context.Background(), "10001", "u_a", json.RawMessage(`{"custom_status":"busy","custom_text":"开会"}`))
		if code != errcode.OK {
			t.Fatalf("code=%d", code)
		}
		m := body.(map[string]any)
		if m["custom_status"] != StatusBusy || m["custom_text"] != "开会" {
			t.Fatalf("unexpected body: %#v", m)
		}
		if m["updated_at"] == "" {
			t.Fatal("updated_at empty")
		}
	})

	t.Run("invisible clears text", func(t *testing.T) {
		body, code := svc.SetPresence(context.Background(), "10001", "u_a", json.RawMessage(`{"custom_status":"invisible","custom_text":"秘密"}`))
		if code != errcode.OK {
			t.Fatalf("code=%d", code)
		}
		m := body.(map[string]any)
		if m["custom_status"] != StatusInvisible || m["custom_text"] != "" {
			t.Fatalf("unexpected body: %#v", m)
		}
	})

	t.Run("invalid status", func(t *testing.T) {
		_, code := svc.SetPresence(context.Background(), "10001", "u_a", json.RawMessage(`{"custom_status":"away"}`))
		if code != errcode.PresenceInvalidParam {
			t.Fatalf("code=%d", code)
		}
	})

	t.Run("text too long", func(t *testing.T) {
		long := make([]byte, 0, 200)
		for i := 0; i < 65; i++ {
			long = append(long, 'a')
		}
		raw, _ := json.Marshal(map[string]any{"custom_status": "custom", "custom_text": string(long)})
		_, code := svc.SetPresence(context.Background(), "10001", "u_a", raw)
		if code != errcode.PresenceInvalidParam {
			t.Fatalf("code=%d", code)
		}
	})

	t.Run("clear status", func(t *testing.T) {
		_, code := svc.SetPresence(context.Background(), "10001", "u_a", json.RawMessage(`{"custom_status":""}`))
		if code != errcode.OK {
			t.Fatalf("code=%d", code)
		}
		rec, err := store.Get(context.Background(), "10001", "u_a")
		if err != nil {
			t.Fatal(err)
		}
		if rec != nil {
			t.Fatalf("expected cleared, got %#v", rec)
		}
	})
}

func TestQueryPresence(t *testing.T) {
	t.Parallel()
	store := newMemStore()
	online := &memOnline{online: map[string]bool{
		"10001:u_a": true,
		"10001:u_b": true,
		"10001:u_c": false,
	}}
	svc := testService(store, online)

	_, code := svc.SetPresence(context.Background(), "10001", "u_a", json.RawMessage(`{"custom_status":"busy","custom_text":"会中"}`))
	if code != errcode.OK {
		t.Fatalf("set a: %d", code)
	}
	_, code = svc.SetPresence(context.Background(), "10001", "u_b", json.RawMessage(`{"custom_status":"invisible"}`))
	if code != errcode.OK {
		t.Fatalf("set b: %d", code)
	}

	t.Run("viewer sees busy and invisible as offline", func(t *testing.T) {
		body, code := svc.QueryPresence(context.Background(), "10001", "u_c", json.RawMessage(`{"user_ids":["u_a","u_b","u_c"]}`))
		if code != errcode.OK {
			t.Fatalf("code=%d", code)
		}
		list := body.(map[string]any)["presences"].([]map[string]any)
		if len(list) != 3 {
			t.Fatalf("len=%d", len(list))
		}
		if list[0]["user_id"] != "u_a" || list[0]["online"] != true || list[0]["custom_status"] != StatusBusy {
			t.Fatalf("u_a=%#v", list[0])
		}
		if list[1]["user_id"] != "u_b" || list[1]["online"] != false || list[1]["custom_status"] != "" {
			t.Fatalf("u_b masked=%#v", list[1])
		}
		if list[2]["user_id"] != "u_c" || list[2]["online"] != false {
			t.Fatalf("u_c=%#v", list[2])
		}
	})

	t.Run("self sees real invisible state", func(t *testing.T) {
		body, code := svc.QueryPresence(context.Background(), "10001", "u_b", json.RawMessage(`{"user_ids":["u_b"]}`))
		if code != errcode.OK {
			t.Fatalf("code=%d", code)
		}
		list := body.(map[string]any)["presences"].([]map[string]any)
		if list[0]["online"] != true || list[0]["custom_status"] != StatusInvisible {
			t.Fatalf("self invisible=%#v", list[0])
		}
	})

	t.Run("empty user_ids", func(t *testing.T) {
		_, code := svc.QueryPresence(context.Background(), "10001", "u_a", json.RawMessage(`{"user_ids":[]}`))
		if code != errcode.PresenceInvalidParam {
			t.Fatalf("code=%d", code)
		}
	})

	t.Run("invalid user id with colon", func(t *testing.T) {
		_, code := svc.QueryPresence(context.Background(), "10001", "u_a", json.RawMessage(`{"user_ids":["bad:id"]}`))
		if code != errcode.PresenceInvalidParam {
			t.Fatalf("code=%d", code)
		}
	})

	t.Run("batch too large", func(t *testing.T) {
		ids := make([]string, maxQueryBatchSize+1)
		for i := range ids {
			ids[i] = "u"
		}
		raw, _ := json.Marshal(map[string]any{"user_ids": ids})
		_, code := svc.QueryPresence(context.Background(), "10001", "u_a", raw)
		if code != errcode.PresenceInvalidParam {
			t.Fatalf("code=%d", code)
		}
	})
}
