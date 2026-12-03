package desk

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"im/internal/c2c"
	"im/internal/config"
	"im/internal/mq"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

type memDeskStore struct {
	mu         sync.Mutex
	groups     map[string]*SkillGroup
	agents     map[string]*Agent
	sessions   map[string]*Session
	bots       map[string]*Bot
	knowledge  map[string]*KnowledgeDoc
	queue      map[string][]string // app:sg -> session ids
	concurrent map[string]int64
	botMiss    map[string]int64
}

func newMemDeskStore() *memDeskStore {
	return &memDeskStore{
		groups:     make(map[string]*SkillGroup),
		agents:     make(map[string]*Agent),
		sessions:   make(map[string]*Session),
		bots:       make(map[string]*Bot),
		knowledge:  make(map[string]*KnowledgeDoc),
		queue:      make(map[string][]string),
		concurrent: make(map[string]int64),
		botMiss:    make(map[string]int64),
	}
}

func (m *memDeskStore) gk(app, id string) string { return app + ":" + id }

func (m *memDeskStore) UpsertSkillGroup(_ context.Context, g *SkillGroup) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *g
	m.groups[m.gk(g.SDKAppID, g.SkillGroupID)] = &cp
	return nil
}

func (m *memDeskStore) GetSkillGroup(_ context.Context, sdkAppID, skillGroupID string) (*SkillGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.groups[m.gk(sdkAppID, skillGroupID)]
	if g == nil {
		return nil, nil
	}
	cp := *g
	return &cp, nil
}

func (m *memDeskStore) UpsertAgent(_ context.Context, a *Agent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *a
	cp.SkillGroupIDs = append([]string(nil), a.SkillGroupIDs...)
	m.agents[m.gk(a.SDKAppID, a.AgentID)] = &cp
	return nil
}

func (m *memDeskStore) GetAgent(_ context.Context, sdkAppID, agentID string) (*Agent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agents[m.gk(sdkAppID, agentID)]
	if a == nil {
		return nil, nil
	}
	cp := *a
	cp.SkillGroupIDs = append([]string(nil), a.SkillGroupIDs...)
	return &cp, nil
}

func (m *memDeskStore) GetAgentByUserID(_ context.Context, sdkAppID, userID string) (*Agent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.agents {
		if a.SDKAppID == sdkAppID && a.UserID == userID {
			cp := *a
			cp.SkillGroupIDs = append([]string(nil), a.SkillGroupIDs...)
			return &cp, nil
		}
	}
	return nil, nil
}

func (m *memDeskStore) ListAgentsBySkillGroup(_ context.Context, sdkAppID, skillGroupID string) ([]*Agent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Agent, 0)
	for _, a := range m.agents {
		if a.SDKAppID != sdkAppID {
			continue
		}
		for _, id := range a.SkillGroupIDs {
			if id == skillGroupID {
				cp := *a
				cp.SkillGroupIDs = append([]string(nil), a.SkillGroupIDs...)
				out = append(out, &cp)
				break
			}
		}
	}
	return out, nil
}

func (m *memDeskStore) UpdateAgentStatus(_ context.Context, sdkAppID, agentID, status string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agents[m.gk(sdkAppID, agentID)]
	if a == nil {
		return fmt.Errorf("agent not found")
	}
	a.Status = status
	a.UpdatedAt = now
	return nil
}

func (m *memDeskStore) InsertSession(_ context.Context, s *Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := cloneSession(s)
	m.sessions[m.gk(s.SDKAppID, s.SessionID)] = cp
	return nil
}

func (m *memDeskStore) UpdateSession(_ context.Context, s *Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[m.gk(s.SDKAppID, s.SessionID)] = cloneSession(s)
	return nil
}

func (m *memDeskStore) GetSession(_ context.Context, sdkAppID, sessionID string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.sessions[m.gk(sdkAppID, sessionID)]
	if s == nil {
		return nil, nil
	}
	return cloneSession(s), nil
}

func (m *memDeskStore) FindOpenSessionByUser(_ context.Context, sdkAppID, userID string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var best *Session
	for _, s := range m.sessions {
		if s.SDKAppID != sdkAppID || s.UserID != userID || !isOpenState(s.State) {
			continue
		}
		if best == nil || s.CreatedAt.After(best.CreatedAt) {
			best = s
		}
	}
	if best == nil {
		return nil, nil
	}
	return cloneSession(best), nil
}

func (m *memDeskStore) ListSessions(_ context.Context, sdkAppID, userID, agentID, state string, limit int) ([]*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Session, 0)
	for _, s := range m.sessions {
		if s.SDKAppID != sdkAppID {
			continue
		}
		if userID != "" && s.UserID != userID {
			continue
		}
		if agentID != "" && s.AgentID != agentID {
			continue
		}
		if state != "" && s.State != state {
			continue
		}
		out = append(out, cloneSession(s))
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *memDeskStore) ListSessionsByAgentState(_ context.Context, sdkAppID, agentID, state string, limit int) ([]*Session, error) {
	return m.ListSessions(context.Background(), sdkAppID, "", agentID, state, limit)
}

func (m *memDeskStore) Enqueue(_ context.Context, sdkAppID, skillGroupID, sessionID string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := m.gk(sdkAppID, skillGroupID)
	for _, id := range m.queue[key] {
		if id == sessionID {
			return nil
		}
	}
	m.queue[key] = append(m.queue[key], sessionID)
	return nil
}

func (m *memDeskStore) Dequeue(_ context.Context, sdkAppID, skillGroupID, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := m.gk(sdkAppID, skillGroupID)
	arr := m.queue[key]
	out := arr[:0]
	for _, id := range arr {
		if id != sessionID {
			out = append(out, id)
		}
	}
	m.queue[key] = out
	return nil
}

func (m *memDeskStore) QueuePosition(_ context.Context, sdkAppID, skillGroupID, sessionID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, id := range m.queue[m.gk(sdkAppID, skillGroupID)] {
		if id == sessionID {
			return i + 1, nil
		}
	}
	return 0, nil
}

func (m *memDeskStore) QueueLen(_ context.Context, sdkAppID, skillGroupID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return int64(len(m.queue[m.gk(sdkAppID, skillGroupID)])), nil
}

func (m *memDeskStore) PeekQueue(_ context.Context, sdkAppID, skillGroupID string, limit int64) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	arr := m.queue[m.gk(sdkAppID, skillGroupID)]
	if int64(len(arr)) > limit {
		arr = arr[:limit]
	}
	return append([]string(nil), arr...), nil
}

func (m *memDeskStore) PopQueueHead(_ context.Context, sdkAppID, skillGroupID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := m.gk(sdkAppID, skillGroupID)
	arr := m.queue[key]
	if len(arr) == 0 {
		return "", nil
	}
	id := arr[0]
	m.queue[key] = arr[1:]
	return id, nil
}

func (m *memDeskStore) UpsertBot(_ context.Context, b *Bot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *b
	cp.FAQ = append([]FAQItem(nil), b.FAQ...)
	cp.TransferRules.Keywords = append([]string(nil), b.TransferRules.Keywords...)
	m.bots[m.gk(b.SDKAppID, b.BotID)] = &cp
	return nil
}

func (m *memDeskStore) GetBot(_ context.Context, sdkAppID, botID string) (*Bot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.bots[m.gk(sdkAppID, botID)]
	if b == nil {
		return nil, nil
	}
	cp := *b
	cp.FAQ = append([]FAQItem(nil), b.FAQ...)
	cp.TransferRules.Keywords = append([]string(nil), b.TransferRules.Keywords...)
	return &cp, nil
}

func (m *memDeskStore) ListBots(_ context.Context, sdkAppID string, limit int) ([]*Bot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Bot, 0)
	for _, b := range m.bots {
		if b.SDKAppID != sdkAppID {
			continue
		}
		cp := *b
		cp.FAQ = append([]FAQItem(nil), b.FAQ...)
		cp.TransferRules.Keywords = append([]string(nil), b.TransferRules.Keywords...)
		out = append(out, &cp)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *memDeskStore) UpsertKnowledgeDoc(_ context.Context, d *KnowledgeDoc) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *d
	cp.Keywords = append([]string(nil), d.Keywords...)
	m.knowledge[m.gk(d.SDKAppID, d.DocID)] = &cp
	return nil
}

func (m *memDeskStore) ListKnowledgeDocs(_ context.Context, sdkAppID, botID, status string, limit int) ([]*KnowledgeDoc, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*KnowledgeDoc, 0)
	for _, d := range m.knowledge {
		if d.SDKAppID != sdkAppID || d.BotID != botID {
			continue
		}
		if status != "" && d.Status != status {
			continue
		}
		cp := *d
		cp.Keywords = append([]string(nil), d.Keywords...)
		out = append(out, &cp)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *memDeskStore) SaveSessionCache(context.Context, *Session, time.Duration) error { return nil }
func (m *memDeskStore) DeleteSessionCache(context.Context, string, string) error        { return nil }

func (m *memDeskStore) IncrBotMiss(_ context.Context, sdkAppID, sessionID string, _ time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := m.gk(sdkAppID, sessionID)
	m.botMiss[key]++
	return m.botMiss[key], nil
}

func (m *memDeskStore) ResetBotMiss(_ context.Context, sdkAppID, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.botMiss, m.gk(sdkAppID, sessionID))
	return nil
}

func (m *memDeskStore) IncrAgentConcurrent(_ context.Context, sdkAppID, agentID string, delta int64, _ time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := m.gk(sdkAppID, agentID)
	m.concurrent[key] += delta
	if m.concurrent[key] < 0 {
		m.concurrent[key] = 0
	}
	return m.concurrent[key], nil
}

func (m *memDeskStore) GetAgentConcurrent(_ context.Context, sdkAppID, agentID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.concurrent[m.gk(sdkAppID, agentID)], nil
}

func cloneSession(s *Session) *Session {
	cp := *s
	if s.QueueJoinedAt != nil {
		t := *s.QueueJoinedAt
		cp.QueueJoinedAt = &t
	}
	if s.AssignedAt != nil {
		t := *s.AssignedAt
		cp.AssignedAt = &t
	}
	if s.ClosedAt != nil {
		t := *s.ClosedAt
		cp.ClosedAt = &t
	}
	if s.RateScore != nil {
		v := *s.RateScore
		cp.RateScore = &v
	}
	if s.Extra != nil {
		cp.Extra = cloneMap(s.Extra)
	}
	return &cp
}

type stubPusher struct {
	mu     sync.Mutex
	events []map[string]any
}

func (p *stubPusher) PushToUser(_, userID, cmd, _ string, body any) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	m, _ := body.(map[string]any)
	if m == nil {
		return 0
	}
	cp := cloneMap(m)
	cp["_user_id"] = userID
	cp["_cmd"] = cmd
	p.events = append(p.events, cp)
	return 1
}

type stubC2C struct {
	mu   sync.Mutex
	msgs []c2c.SendReq
}

func (c *stubC2C) SendSystem(_ context.Context, _, _ string, req c2c.SendReq, _ c2c.SystemSendOptions) (*c2c.SendResp, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.msgs = append(c.msgs, req)
	return &c2c.SendResp{MsgID: "m1", MsgSeq: int64(len(c.msgs)), CreatedAt: time.Now().UTC()}, errcode.OK
}

func testCfg() *config.Config {
	cfg := config.Default()
	cfg.Desk.Enabled = true
	cfg.Desk.SkipBotOnStart = true
	cfg.Desk.DefaultSkillGroup = "sg_support"
	cfg.Desk.DefaultImPeerID = "desk_svc_support"
	cfg.Desk.MaxQueueSize = 100
	return cfg
}

func TestStartAssignReplyCloseRate(t *testing.T) {
	store := newMemDeskStore()
	pusher := &stubPusher{}
	sender := &stubC2C{}
	svc := New(testCfg(), store, sender, pusher, slog.New(slog.NewTextHandler(io.Discard, nil)), &metrics.Counters{})
	ctx := context.Background()

	_, code := svc.UpsertAgent(ctx, "10001", json.RawMessage(`{
		"agent_id":"agent_1","user_id":"staff_1","display_name":"小王",
		"skill_group_ids":["sg_support"],"max_concurrent":2,"status":"ready"
	}`))
	if code != errcode.OK {
		t.Fatalf("upsert agent: %d", code)
	}

	raw, code := svc.StartSession(ctx, "10001", "u_a", json.RawMessage(`{"channel":"app"}`))
	if code != errcode.OK {
		t.Fatalf("start: %d", code)
	}
	view := raw.(SessionView)
	if view.State != StateAgentServing || view.AgentID != "agent_1" || view.ImPeerID != "desk_svc_support" {
		t.Fatalf("unexpected start view: %+v", view)
	}

	reply, code := svc.ReplySession(ctx, "10001", view.SessionID, json.RawMessage(`{
		"agent_id":"agent_1","type":1,"content":{"text":"您好，请问有什么可以帮您"}
	}`))
	if code != errcode.OK {
		t.Fatalf("reply: %d", code)
	}
	if reply.(map[string]any)["im_peer_id"] != "desk_svc_support" {
		t.Fatalf("reply peer: %v", reply)
	}
	if len(sender.msgs) == 0 {
		t.Fatal("expected c2c send")
	}

	closeRaw, code := svc.CloseSession(ctx, "10001", "u_a", mustJSON(map[string]any{"session_id": view.SessionID}))
	if code != errcode.OK {
		t.Fatalf("close: %d", code)
	}
	if closeRaw.(SessionView).State != StateClosed {
		t.Fatalf("close state: %+v", closeRaw)
	}

	rateRaw, code := svc.RateSession(ctx, "10001", "u_a", mustJSON(map[string]any{
		"session_id": view.SessionID, "score": 5, "comment": "很好",
	}))
	if code != errcode.OK {
		t.Fatalf("rate: %d", code)
	}
	if got := rateRaw.(SessionView).RateScore; got == nil || *got != 5 {
		t.Fatalf("rate score: %+v", rateRaw)
	}
}

func TestQueueWhenNoReadyAgent(t *testing.T) {
	store := newMemDeskStore()
	svc := New(testCfg(), store, &stubC2C{}, &stubPusher{}, slog.New(slog.NewTextHandler(io.Discard, nil)), &metrics.Counters{})
	ctx := context.Background()

	_, code := svc.UpsertAgent(ctx, "10001", json.RawMessage(`{
		"agent_id":"agent_1","user_id":"staff_1","skill_group_ids":["sg_support"],"status":"offline"
	}`))
	if code != errcode.OK {
		t.Fatalf("upsert agent: %d", code)
	}
	raw, code := svc.StartSession(ctx, "10001", "u_a", json.RawMessage(`{}`))
	if code != errcode.OK {
		t.Fatalf("start: %d", code)
	}
	view := raw.(SessionView)
	if view.State != StateQueuing || view.QueuePos != 1 {
		t.Fatalf("expected queuing: %+v", view)
	}

	_, code = svc.SetAgentPresence(ctx, "10001", json.RawMessage(`{"agent_id":"agent_1","status":"ready"}`))
	if code != errcode.OK {
		t.Fatalf("presence: %d", code)
	}
	sess, err := store.GetSession(ctx, "10001", view.SessionID)
	if err != nil || sess == nil || sess.State != StateAgentServing || sess.AgentID != "agent_1" {
		t.Fatalf("auto assign failed: %#v err=%v", sess, err)
	}
}

func TestBotWelcomeFAQAndTransfer(t *testing.T) {
	store := newMemDeskStore()
	sender := &stubC2C{}
	svc := New(testCfg(), store, sender, &stubPusher{}, slog.New(slog.NewTextHandler(io.Discard, nil)), &metrics.Counters{})
	ctx := context.Background()

	_, code := svc.UpsertBot(ctx, "10001", json.RawMessage(`{
		"bot_id":"bot_default",
		"welcome":"欢迎咨询",
		"faq":[{"keywords":["退货"],"answer":"支持7天退货"}],
		"transfer_rules":{"keywords":["人工"],"faq_miss_threshold":2,"fallback_reply":"请换个问法"}
	}`))
	if code != errcode.OK {
		t.Fatalf("upsert bot: %d", code)
	}
	_, code = svc.UpsertKnowledge(ctx, "10001", json.RawMessage(`{
		"bot_id":"bot_default","title":"运费","keywords":["运费"],"content":"满99包邮"
	}`))
	if code != errcode.OK {
		t.Fatalf("upsert knowledge: %d", code)
	}

	raw, code := svc.StartSession(ctx, "10001", "u_bot", json.RawMessage(`{"with_bot":true}`))
	if code != errcode.OK {
		t.Fatalf("start bot: %d", code)
	}
	view := raw.(SessionView)
	if view.State != StateBotServing || view.BotID != "bot_default" {
		t.Fatalf("expected bot_serving: %+v", view)
	}
	if len(sender.msgs) == 0 || sender.msgs[0].Content["text"] != "欢迎咨询" {
		t.Fatalf("welcome missing: %+v", sender.msgs)
	}

	payload, _ := json.Marshal(map[string]any{
		"session_id": view.SessionID,
		"bot_id":     "bot_default",
		"user_id":    "u_bot",
		"im_peer_id": view.ImPeerID,
		"msg_id":     "m_faq",
		"msg_type":   1,
		"content":    map[string]any{"text": "我想退货"},
	})
	if err := svc.HandleBot(ctx, mq.Envelope{SDKAppID: "10001", Payload: payload}); err != nil {
		t.Fatalf("handle faq: %v", err)
	}
	if !hasBotText(sender, "支持7天退货") {
		t.Fatalf("faq reply missing: %+v", sender.msgs)
	}

	payload2, _ := json.Marshal(map[string]any{
		"session_id": view.SessionID,
		"bot_id":     "bot_default",
		"user_id":    "u_bot",
		"im_peer_id": view.ImPeerID,
		"msg_id":     "m_kw",
		"msg_type":   1,
		"content":    map[string]any{"text": "运费多少"},
	})
	if err := svc.HandleBot(ctx, mq.Envelope{SDKAppID: "10001", Payload: payload2}); err != nil {
		t.Fatalf("handle knowledge: %v", err)
	}
	if !hasBotText(sender, "满99包邮") {
		t.Fatalf("knowledge reply missing: %+v", sender.msgs)
	}

	payload3, _ := json.Marshal(map[string]any{
		"session_id": view.SessionID,
		"bot_id":     "bot_default",
		"user_id":    "u_bot",
		"im_peer_id": view.ImPeerID,
		"msg_id":     "m_tr",
		"msg_type":   1,
		"content":    map[string]any{"text": "转人工"},
	})
	if err := svc.HandleBot(ctx, mq.Envelope{SDKAppID: "10001", Payload: payload3}); err != nil {
		t.Fatalf("handle transfer: %v", err)
	}
	sess, err := store.GetSession(ctx, "10001", view.SessionID)
	if err != nil || sess == nil || sess.State != StateQueuing {
		t.Fatalf("expected queuing after transfer: %#v err=%v", sess, err)
	}
}

func TestBotFAQMissTransfer(t *testing.T) {
	store := newMemDeskStore()
	svc := New(testCfg(), store, &stubC2C{}, &stubPusher{}, slog.New(slog.NewTextHandler(io.Discard, nil)), &metrics.Counters{})
	ctx := context.Background()
	_, code := svc.UpsertBot(ctx, "10001", json.RawMessage(`{
		"bot_id":"bot_default","welcome":"hi",
		"transfer_rules":{"keywords":["人工"],"faq_miss_threshold":2,"fallback_reply":"没听懂"}
	}`))
	if code != errcode.OK {
		t.Fatalf("upsert bot: %d", code)
	}
	raw, code := svc.StartSession(ctx, "10001", "u_miss", json.RawMessage(`{"with_bot":true}`))
	if code != errcode.OK {
		t.Fatalf("start: %d", code)
	}
	view := raw.(SessionView)
	for i, text := range []string{"哈哈哈", "嘿嘿嘿"} {
		payload, _ := json.Marshal(map[string]any{
			"session_id": view.SessionID,
			"bot_id":     "bot_default",
			"user_id":    "u_miss",
			"im_peer_id": view.ImPeerID,
			"msg_id":     fmt.Sprintf("m_%d", i),
			"msg_type":   1,
			"content":    map[string]any{"text": text},
		})
		if err := svc.HandleBot(ctx, mq.Envelope{SDKAppID: "10001", Payload: payload}); err != nil {
			t.Fatalf("handle miss %d: %v", i, err)
		}
	}
	sess, err := store.GetSession(ctx, "10001", view.SessionID)
	if err != nil || sess == nil || sess.State != StateQueuing {
		t.Fatalf("expected queuing on miss threshold: %#v err=%v", sess, err)
	}
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func hasBotText(sender *stubC2C, want string) bool {
	sender.mu.Lock()
	defer sender.mu.Unlock()
	for _, m := range sender.msgs {
		if t, ok := m.Content["text"].(string); ok && t == want {
			return true
		}
	}
	return false
}
