package push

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

type memStore struct {
	byDevice map[string]*Device // sdk:user:device
	byToken  map[string]string  // sdk:vendor:token -> device key
}

func newMemStore() *memStore {
	return &memStore{
		byDevice: make(map[string]*Device),
		byToken:  make(map[string]string),
	}
}

func deviceKey(sdk, user, device string) string {
	return sdk + ":" + user + ":" + device
}

func tokenKey(sdk, vendor, token string) string {
	return sdk + ":" + vendor + ":" + token
}

func (m *memStore) UpsertDevice(_ context.Context, d *Device) error {
	tk := tokenKey(d.SDKAppID, d.Vendor, d.Token)
	if oldDK, ok := m.byToken[tk]; ok {
		if old, exists := m.byDevice[oldDK]; exists {
			delete(m.byDevice, oldDK)
			delete(m.byToken, tokenKey(old.SDKAppID, old.Vendor, old.Token))
		}
	}
	dk := deviceKey(d.SDKAppID, d.UserID, d.DeviceID)
	if old, ok := m.byDevice[dk]; ok {
		delete(m.byToken, tokenKey(old.SDKAppID, old.Vendor, old.Token))
		d.CreatedAt = old.CreatedAt
	}
	cp := *d
	m.byDevice[dk] = &cp
	m.byToken[tk] = dk
	return nil
}

func (m *memStore) DeleteDevice(_ context.Context, sdkAppID, userID, deviceID string) (bool, error) {
	dk := deviceKey(sdkAppID, userID, deviceID)
	old, ok := m.byDevice[dk]
	if !ok {
		return false, nil
	}
	delete(m.byDevice, dk)
	delete(m.byToken, tokenKey(old.SDKAppID, old.Vendor, old.Token))
	return true, nil
}

func (m *memStore) ListDevices(_ context.Context, sdkAppID, userID string, limit int) ([]*Device, error) {
	out := make([]*Device, 0)
	for _, d := range m.byDevice {
		if d.SDKAppID == sdkAppID && d.UserID == userID {
			cp := *d
			out = append(out, &cp)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func testService(store DataStore) *Service {
	cfg := config.Default()
	return New(cfg, store, slog.New(slog.NewTextHandler(io.Discard, nil)), &metrics.Counters{})
}

func TestRegisterAndUnregister(t *testing.T) {
	t.Parallel()
	store := newMemStore()
	svc := testService(store)

	body, code := svc.RegisterToken(context.Background(), "10001", "u_a", json.RawMessage(`{
		"device_id":"d1","platform":"ios","vendor":"apns","token":"tok_a"
	}`))
	if code != errcode.OK {
		t.Fatalf("register code=%d", code)
	}
	m := body.(map[string]any)
	if m["device_id"] != "d1" || m["vendor"] != "apns" {
		t.Fatalf("body=%#v", m)
	}

	t.Run("invalid vendor", func(t *testing.T) {
		_, code := svc.RegisterToken(context.Background(), "10001", "u_a", json.RawMessage(`{
			"device_id":"d2","platform":"ios","vendor":"unknown","token":"tok_x"
		}`))
		if code != errcode.PushInvalidParam {
			t.Fatalf("code=%d", code)
		}
	})

	t.Run("rebind token to another user", func(t *testing.T) {
		_, code := svc.RegisterToken(context.Background(), "10001", "u_b", json.RawMessage(`{
			"device_id":"d_b","platform":"ios","vendor":"apns","token":"tok_a"
		}`))
		if code != errcode.OK {
			t.Fatalf("code=%d", code)
		}
		listA, code := svc.ListDevicesByAdmin(context.Background(), "10001", "u_a")
		if code != errcode.OK {
			t.Fatalf("list a code=%d", code)
		}
		if len(listA.(map[string]any)["devices"].([]map[string]any)) != 0 {
			t.Fatalf("u_a should be unbound after token rebind")
		}
		listB, code := svc.ListDevicesByAdmin(context.Background(), "10001", "u_b")
		if code != errcode.OK {
			t.Fatalf("list b code=%d", code)
		}
		devs := listB.(map[string]any)["devices"].([]map[string]any)
		if len(devs) != 1 || devs[0]["device_id"] != "d_b" || devs[0]["token_tail"] != "ok_a" {
			t.Fatalf("u_b devices=%#v", devs)
		}
	})

	t.Run("unregister idempotent", func(t *testing.T) {
		body, code := svc.UnregisterToken(context.Background(), "10001", "u_b", json.RawMessage(`{"device_id":"d_b"}`))
		if code != errcode.OK {
			t.Fatalf("code=%d", code)
		}
		if body.(map[string]any)["removed"] != true {
			t.Fatalf("expected removed=true")
		}
		body, code = svc.UnregisterToken(context.Background(), "10001", "u_b", json.RawMessage(`{"device_id":"d_b"}`))
		if code != errcode.OK {
			t.Fatalf("second unregister code=%d", code)
		}
		if body.(map[string]any)["removed"] != false {
			t.Fatalf("expected removed=false")
		}
	})
}

func TestAdminDeleteNotFound(t *testing.T) {
	t.Parallel()
	svc := testService(newMemStore())
	_, code := svc.DeleteDeviceByAdmin(context.Background(), "10001", "u_a", "missing")
	if code != errcode.PushDeviceNotFound {
		t.Fatalf("code=%d", code)
	}
}

func TestTokenTail(t *testing.T) {
	t.Parallel()
	if got := tokenTail("abcdef"); got != "cdef" {
		t.Fatalf("got=%s", got)
	}
	if got := tokenTail("ab"); got != "ab" {
		t.Fatalf("got=%s", got)
	}
}
