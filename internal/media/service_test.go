package media

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

type memTicketStore struct {
	tickets map[string]UploadTicket
}

func newMemTicketStore() *memTicketStore {
	return &memTicketStore{tickets: make(map[string]UploadTicket)}
}

func (m *memTicketStore) SaveTicket(_ context.Context, ticket UploadTicket, _ time.Duration) error {
	m.tickets[ticket.SDKAppID+":"+ticket.ObjectKey] = ticket
	return nil
}

func (m *memTicketStore) ConsumeTicket(_ context.Context, sdkAppID, objectKey string) (*UploadTicket, error) {
	k := sdkAppID + ":" + objectKey
	t, ok := m.tickets[k]
	if !ok {
		return nil, nil
	}
	delete(m.tickets, k)
	return &t, nil
}

func newTestMediaService() *Service {
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "secret"}
	cfg.Media.AccessKey = "AKIA_TEST"
	cfg.Media.SecretKey = "SECRET_TEST"
	cfg.Media.PublicBaseURL = "https://cdn.example.com"
	return New(cfg, newMemTicketStore(), slog.New(slog.NewJSONHandler(io.Discard, nil)), &metrics.Counters{})
}

func TestPrepareAndFinish(t *testing.T) {
	svc := newTestMediaService()
	ctx := context.Background()

	prepBody, _ := json.Marshal(PrepareReq{
		MediaType: MediaTypeImage,
		Filename:  "../../avatar.PNG",
		MIME:      "image/png",
		Size:      2048,
	})
	respAny, code := svc.Prepare(ctx, "10001", "u_a", prepBody)
	if code != errcode.OK {
		t.Fatalf("Prepare code=%d, want 0", code)
	}
	prep := respAny.(*PrepareResp)
	if !strings.HasPrefix(prep.ObjectKey, "media/10001/") || !strings.HasSuffix(prep.ObjectKey, ".png") {
		t.Fatalf("unexpected object_key: %s", prep.ObjectKey)
	}
	if !strings.Contains(prep.UploadURL, "X-Amz-Signature=") {
		t.Fatalf("expected SigV4 upload_url, got %s", prep.UploadURL)
	}

	// 非上传发起人尝试 finish 应被拒绝
	finBody, _ := json.Marshal(FinishReq{ObjectKey: prep.ObjectKey, Width: 800, Height: 600})
	if _, code := svc.Finish(ctx, "10001", "u_other", finBody); code != errcode.MediaUploadNotFound {
		t.Fatalf("other user finish code=%d, want %d", code, errcode.MediaUploadNotFound)
	}

	// 重新 prepare 并由本人 finish
	respAny, _ = svc.Prepare(ctx, "10001", "u_a", prepBody)
	prep = respAny.(*PrepareResp)
	finBody, _ = json.Marshal(FinishReq{ObjectKey: prep.ObjectKey, Width: 800, Height: 600})
	finAny, code := svc.Finish(ctx, "10001", "u_a", finBody)
	if code != errcode.OK {
		t.Fatalf("Finish code=%d, want 0", code)
	}
	fin := finAny.(*FinishResp)
	if fin.URL != "https://cdn.example.com/"+prep.ObjectKey {
		t.Fatalf("unexpected download url: %s", fin.URL)
	}
	if fin.Width != 800 || fin.Height != 600 {
		t.Fatalf("unexpected dimensions: %+v", fin)
	}

	// 票据一次性消费，重复 finish 返回未找到
	if _, code := svc.Finish(ctx, "10001", "u_a", finBody); code != errcode.MediaUploadNotFound {
		t.Fatalf("second finish code=%d, want %d", code, errcode.MediaUploadNotFound)
	}
}

func TestPrepareValidation(t *testing.T) {
	svc := newTestMediaService()
	ctx := context.Background()

	cases := []struct {
		name string
		req  PrepareReq
	}{
		{"invalid_media_type", PrepareReq{MediaType: "exe", Filename: "a.bin", MIME: "application/octet-stream", Size: 100}},
		{"unsupported_mime", PrepareReq{MediaType: "file", Filename: "a.sh", MIME: "application/x-sh", Size: 100}},
		{"zero_size", PrepareReq{MediaType: "image", Filename: "a.jpg", MIME: "image/jpeg", Size: 0}},
		{"too_large", PrepareReq{MediaType: "video", Filename: "a.mp4", MIME: "video/mp4", Size: 100 * 1024 * 1024}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(tc.req)
			if _, code := svc.Prepare(ctx, "10001", "u_a", raw); code != errcode.MediaInvalidParam {
				t.Fatalf("got code=%d, want %d", code, errcode.MediaInvalidParam)
			}
		})
	}
}
