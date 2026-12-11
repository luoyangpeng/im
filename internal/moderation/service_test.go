package moderation

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sort"
	"sync"
	"testing"
	"time"

	"im/internal/config"
	"im/internal/mq"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

type memStore struct {
	mu       sync.Mutex
	strategy *Strategy
	words    map[string]Word
	hits     []Hit
	ver      int64
}

func newMemStore() *memStore {
	return &memStore{words: make(map[string]Word)}
}

func (m *memStore) GetStrategy(_ context.Context, _ string) (*Strategy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.strategy == nil {
		return nil, nil
	}
	cp := *m.strategy
	return &cp, nil
}

func (m *memStore) UpsertStrategy(_ context.Context, st *Strategy) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *st
	cp.UpdatedAt = time.Now().UTC()
	m.strategy = &cp
	st.UpdatedAt = cp.UpdatedAt
	return nil
}

func (m *memStore) ListEnabledWords(_ context.Context, _ string) ([]Word, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Word, 0, len(m.words))
	for _, w := range m.words {
		if w.Enabled {
			out = append(out, w)
		}
	}
	return out, nil
}

func (m *memStore) ListWords(_ context.Context, _ string, afterWord string, limit int) ([]Word, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Word, 0, len(m.words))
	for _, w := range m.words {
		if w.Word > afterWord {
			out = append(out, w)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Word < out[j].Word })
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

func (m *memStore) UpsertWord(_ context.Context, w *Word) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *w
	cp.Version++
	m.words[w.Word] = cp
	m.ver++
	return nil
}

func (m *memStore) DeleteWord(_ context.Context, _, word string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.words[word]; !ok {
		return false, nil
	}
	delete(m.words, word)
	m.ver++
	return true, nil
}

func (m *memStore) InsertHit(_ context.Context, h *Hit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *h
	cp.ID = int64(len(m.hits) + 1)
	cp.CreatedAt = time.Now().UTC()
	m.hits = append(m.hits, cp)
	*h = cp
	return nil
}

func (m *memStore) HasHitForMsgAction(_ context.Context, _, msgID, action string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, h := range m.hits {
		if h.MsgID == msgID && h.Action == action {
			return true, nil
		}
	}
	return false, nil
}

func (m *memStore) ListHits(_ context.Context, _, fromID string, limit int) ([]Hit, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Hit, 0)
	for i := len(m.hits) - 1; i >= 0; i-- {
		h := m.hits[i]
		if fromID != "" && h.FromID != fromID {
			continue
		}
		out = append(out, h)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *memStore) WordsVersion(context.Context, string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ver, nil
}

type stubRevoker struct {
	c2c   int
	group int
}

func (s *stubRevoker) ForceRevokeC2C(context.Context, string, string) error {
	s.c2c++
	return nil
}

func (s *stubRevoker) ForceRevokeGroup(context.Context, string, string) error {
	s.group++
	return nil
}

func testCfg() *config.Config {
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "x"}
	cfg.Moderation.Enabled = true
	cfg.Moderation.FailOpen = true
	return cfg
}

func TestCheckSendBlockAndReplace(t *testing.T) {
	t.Parallel()
	store := newMemStore()
	_ = store.UpsertWord(context.Background(), &Word{
		SDKAppID: "10001", Word: "违禁", MatchMode: matchFuzzy, Label: "abuse", Action: actionBlock, Enabled: true,
	})
	_ = store.UpsertWord(context.Background(), &Word{
		SDKAppID: "10001", Word: "敏感", MatchMode: matchFuzzy, Label: "default", Action: actionReplace, Enabled: true,
	})
	svc := New(testCfg(), store, LocalAdapter{}, slog.New(slog.NewTextHandler(io.Discard, nil)), &metrics.Counters{})

	_, code := svc.CheckSend(context.Background(), CheckInput{
		SDKAppID: "10001", ChatType: chatTypeC2C, FromID: "u_a", TargetID: "u_b",
		MsgType: 1, Content: map[string]any{"text": "这是违禁内容"},
	})
	if code != errcode.ModerationBlocked {
		t.Fatalf("want blocked %d, got %d", errcode.ModerationBlocked, code)
	}

	dec, code := svc.CheckSend(context.Background(), CheckInput{
		SDKAppID: "10001", ChatType: chatTypeC2C, FromID: "u_a", TargetID: "u_b",
		MsgType: 1, Content: map[string]any{"text": "含敏感词"},
	})
	if code != errcode.OK || dec == nil || dec.Action != actionReplace {
		t.Fatalf("want replace ok, got code=%d dec=%+v", code, dec)
	}
	if text, _ := dec.Content["text"].(string); text == "含敏感词" {
		t.Fatalf("content should be masked, got %q", text)
	}
}

func TestHandleAuditRevoke(t *testing.T) {
	t.Parallel()
	store := newMemStore()
	rev := &stubRevoker{}
	svc := New(testCfg(), store, LocalAdapter{}, slog.New(slog.NewTextHandler(io.Discard, nil)), &metrics.Counters{})
	svc.SetRevoker(rev)

	payload, _ := json.Marshal(mq.MsgAuditPayload{
		ChatType: chatTypeC2C,
		MsgID:    "m_1",
		FromID:   "u_a",
		TargetID: "u_b",
		MsgType:  2,
		Content:  map[string]any{"url": "https://cdn.example/__audit_block__/x.png"},
	})
	if err := svc.HandleAudit(context.Background(), mq.Envelope{
		Topic: mq.TopicMsgAudit, SDKAppID: "10001", Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	if rev.c2c != 1 {
		t.Fatalf("want 1 c2c revoke, got %d", rev.c2c)
	}
	// 幂等：再次消费不重复撤回
	if err := svc.HandleAudit(context.Background(), mq.Envelope{
		Topic: mq.TopicMsgAudit, SDKAppID: "10001", Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	if rev.c2c != 1 {
		t.Fatalf("idempotent revoke want still 1, got %d", rev.c2c)
	}
}

func TestAdminWordsAndHits(t *testing.T) {
	t.Parallel()
	store := newMemStore()
	svc := New(testCfg(), store, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), &metrics.Counters{})
	body, _ := json.Marshal(map[string]any{
		"op": "upsert",
		"words": []map[string]any{
			{"word": "badword", "match_mode": "exact", "label": "abuse", "action": "block"},
		},
	})
	resp, code := svc.UpsertWordsByAdmin(context.Background(), "10001", body)
	if code != errcode.OK {
		t.Fatalf("upsert words code=%d", code)
	}
	if resp.(map[string]any)["affected"].(int) != 1 {
		t.Fatalf("unexpected resp %+v", resp)
	}
	_, code = svc.CheckC2CSend(context.Background(), "10001", "u_a", "u_b", 1, map[string]any{"text": "badword"})
	if code != errcode.ModerationBlocked {
		t.Fatalf("want block, got %d", code)
	}
	hits, code := svc.ListHitsByAdmin(context.Background(), "10001", "u_a", 10)
	if code != errcode.OK {
		t.Fatalf("list hits %d", code)
	}
	list := hits.(map[string]any)["hits"].([]map[string]any)
	if len(list) == 0 {
		t.Fatal("expected hits")
	}
}

func TestMatchWordsNormalize(t *testing.T) {
	t.Parallel()
	words := []Word{{Word: "abc", MatchMode: matchFuzzy, Enabled: true, Label: "x", Action: actionBlock}}
	if hit := matchWords("XX A B C YY", words); hit == nil {
		t.Fatal("expected fuzzy hit after normalize")
	}
	words = []Word{{Word: "Hello", MatchMode: matchExact, Enabled: true, Label: "x", Action: actionBlock}}
	if hit := matchWords("hello", words); hit == nil {
		t.Fatal("expected exact hit case-insensitive")
	}
}
