package audit

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestClientIP(t *testing.T) {
	t.Run("X-Forwarded-For 首跳", func(t *testing.T) {
		r, _ := http.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("X-Forwarded-For", "1.2.3.4, 10.0.0.1")
		if got := ClientIP(r); got != "1.2.3.4" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("回退 RemoteAddr", func(t *testing.T) {
		r, _ := http.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = "192.168.1.10:5678"
		if got := ClientIP(r); got != "192.168.1.10" {
			t.Errorf("got %q", got)
		}
	})
}

func TestRecorderRecord(t *testing.T) {
	t.Run("缓冲满时丢弃不阻塞", func(t *testing.T) {
		r := NewRecorder(NewStore(nil), testLogger())
		// 未 Start：队列最多容纳 queueCap 条，其余应被丢弃且 Record 不阻塞。
		for i := 0; i < queueCap+100; i++ {
			r.Record(Entry{Action: "test"})
		}
		if len(r.ch) != queueCap {
			t.Errorf("队列长度应为容量 %d, got %d", queueCap, len(r.ch))
		}
	})
	t.Run("默认值填充与截断", func(t *testing.T) {
		r := NewRecorder(NewStore(nil), testLogger())
		longDetail := strings.Repeat("x", maxStrLen+100)
		r.Record(Entry{Action: "test", Detail: longDetail})
		e := <-r.ch
		if e.CreatedAt.IsZero() {
			t.Error("CreatedAt 应被填充")
		}
		if len(e.Detail) != maxStrLen {
			t.Errorf("Detail 应截断到 %d, got %d", maxStrLen, len(e.Detail))
		}
		if e.CreatedAt.Location() != time.UTC {
			t.Error("CreatedAt 应为 UTC")
		}
	})
}
