package push

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"im/internal/mq"
	"im/internal/pkg/errcode"
)

type memCampaignStore struct {
	mu        sync.Mutex
	tags      map[string]map[string]struct{} // app:user -> tag set
	campaigns map[string]*Campaign           // app:id
	accounts  []string
}

func newMemCampaignStore(accounts []string) *memCampaignStore {
	return &memCampaignStore{
		tags:      make(map[string]map[string]struct{}),
		campaigns: make(map[string]*Campaign),
		accounts:  append([]string(nil), accounts...),
	}
}

func (m *memCampaignStore) tk(app, user string) string { return app + ":" + user }

func (m *memCampaignStore) ReplaceUserTags(_ context.Context, sdkAppID, userID string, tags []string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := make(map[string]struct{}, len(tags))
	for _, t := range tags {
		set[t] = struct{}{}
	}
	m.tags[m.tk(sdkAppID, userID)] = set
	return nil
}

func (m *memCampaignStore) AddUserTags(_ context.Context, sdkAppID, userID string, tags []string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := m.tk(sdkAppID, userID)
	set := m.tags[key]
	if set == nil {
		set = make(map[string]struct{})
		m.tags[key] = set
	}
	for _, t := range tags {
		set[t] = struct{}{}
	}
	return nil
}

func (m *memCampaignStore) RemoveUserTags(_ context.Context, sdkAppID, userID string, tags []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := m.tags[m.tk(sdkAppID, userID)]
	if set == nil {
		return nil
	}
	for _, t := range tags {
		delete(set, t)
	}
	return nil
}

func (m *memCampaignStore) ListUserTags(_ context.Context, sdkAppID, userID string, limit int) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	set := m.tags[m.tk(sdkAppID, userID)]
	out := make([]string, 0, len(set))
	for t := range set {
		out = append(out, t)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *memCampaignStore) CreateCampaign(_ context.Context, c *Campaign) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *c
	cp.BodyJSON = append(json.RawMessage(nil), c.BodyJSON...)
	m.campaigns[c.SDKAppID+":"+c.CampaignID] = &cp
	return nil
}

func (m *memCampaignStore) ListCampaigns(_ context.Context, sdkAppID string, afterID int64, limit int) ([]*Campaign, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Campaign, 0)
	for key, c := range m.campaigns {
		if strings.HasPrefix(key, sdkAppID+":") && (afterID <= 0 || c.ID < afterID) {
			cp := *c
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

func (m *memCampaignStore) TagStats(_ context.Context, sdkAppID string, _ int) ([]TagStat, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	counts := map[string]int64{}
	for key, set := range m.tags {
		if !strings.HasPrefix(key, sdkAppID+":") {
			continue
		}
		for tag := range set {
			counts[tag]++
		}
	}
	out := make([]TagStat, 0, len(counts))
	for tag, n := range counts {
		out = append(out, TagStat{Tag: tag, Count: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out, nil
}

func (m *memCampaignStore) GetCampaign(_ context.Context, sdkAppID, campaignID string) (*Campaign, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.campaigns[sdkAppID+":"+campaignID]
	if c == nil {
		return nil, nil
	}
	cp := *c
	cp.BodyJSON = append(json.RawMessage(nil), c.BodyJSON...)
	return &cp, nil
}

func (m *memCampaignStore) MarkCampaignRunning(_ context.Context, sdkAppID, campaignID string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.campaigns[sdkAppID+":"+campaignID]
	if c == nil {
		return nil
	}
	c.Status = CampaignRunning
	c.UpdatedAt = now
	return nil
}

func (m *memCampaignStore) UpdateCampaignProgress(_ context.Context, sdkAppID, campaignID, cursor string, sentDelta, failDelta int, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.campaigns[sdkAppID+":"+campaignID]
	if c == nil {
		return nil
	}
	c.CursorUserID = cursor
	c.SentCount += sentDelta
	c.FailCount += failDelta
	c.UpdatedAt = now
	return nil
}

func (m *memCampaignStore) FinishCampaign(_ context.Context, sdkAppID, campaignID, status, errMsg string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.campaigns[sdkAppID+":"+campaignID]
	if c == nil {
		return nil
	}
	c.Status = status
	c.ErrorMessage = errMsg
	c.UpdatedAt = now
	c.FinishedAt = &now
	return nil
}

func (m *memCampaignStore) ListAudience(_ context.Context, sdkAppID string, cond TagCondition, afterUserID string, limit int) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0)
	for _, uid := range m.accounts {
		if uid <= afterUserID {
			continue
		}
		if !cond.Empty() {
			set := m.tags[m.tk(sdkAppID, uid)]
			match := true
			for _, t := range cond.TagsAnd {
				if _, ok := set[t]; !ok {
					match = false
					break
				}
			}
			if match && len(cond.TagsOr) > 0 {
				hit := false
				for _, t := range cond.TagsOr {
					if _, ok := set[t]; ok {
						hit = true
						break
					}
				}
				if !hit {
					match = false
				}
			}
			if match {
				for _, t := range cond.TagsNot {
					if _, ok := set[t]; ok {
						match = false
						break
					}
				}
			}
			if !match {
				continue
			}
		}
		out = append(out, uid)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *memCampaignStore) CountAudience(ctx context.Context, sdkAppID string, cond TagCondition) (int, error) {
	users, err := m.ListAudience(ctx, sdkAppID, cond, "", 10000)
	if err != nil {
		return 0, err
	}
	return len(users), nil
}

type memBroker struct {
	mu   sync.Mutex
	envs []mq.Envelope
}

func (b *memBroker) Publish(_ context.Context, env mq.Envelope) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.envs = append(b.envs, env)
	return nil
}

type memPusher struct {
	mu    sync.Mutex
	calls []string
}

func (p *memPusher) PushToUser(_, userID, _, _ string, _ any) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, userID)
	return 1
}

func TestSetTagsAndCreateCampaign(t *testing.T) {
	t.Parallel()
	store := newMemCampaignStore([]string{"u_a", "u_b", "u_c"})
	svc := testService(newMemStore())
	svc.SetCampaignStore(store)
	broker := &memBroker{}
	svc.SetBroker(broker)
	pusher := &memPusher{}
	svc.SetOnlinePusher(pusher)

	_, code := svc.SetUserTagsByAdmin(context.Background(), "10001", "u_a", json.RawMessage(`{"tags":["vip","active"]}`))
	if code != errcode.OK {
		t.Fatalf("set tags a code=%d", code)
	}
	_, code = svc.SetUserTagsByAdmin(context.Background(), "10001", "u_b", json.RawMessage(`{"op":"add","tags":["vip"]}`))
	if code != errcode.OK {
		t.Fatalf("set tags b code=%d", code)
	}
	_, code = svc.SetUserTagsByAdmin(context.Background(), "10001", "u_c", json.RawMessage(`{"tags":["active"]}`))
	if code != errcode.OK {
		t.Fatalf("set tags c code=%d", code)
	}

	resp, code := svc.CreateCampaignByAdmin(context.Background(), "10001", "administrator", json.RawMessage(`{
		"title":"promo",
		"condition":{"tags_and":["vip"]},
		"content":{"title":"你好","desc":"活动"}
	}`))
	if code != errcode.OK {
		t.Fatalf("create campaign code=%d", code)
	}
	data := resp.(map[string]any)
	campaignID, _ := data["campaign_id"].(string)
	if campaignID == "" || data["total_targets"].(int) != 2 {
		t.Fatalf("resp=%#v", data)
	}
	if len(broker.envs) != 1 || broker.envs[0].Topic != "im.push.campaign" {
		t.Fatalf("broker envs=%#v", broker.envs)
	}

	err := svc.HandleCampaign(context.Background(), broker.envs[0])
	if err != nil {
		t.Fatalf("handle campaign: %v", err)
	}
	pusher.mu.Lock()
	got := append([]string(nil), pusher.calls...)
	pusher.mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("pushed=%v", got)
	}

	status, code := svc.GetCampaignByAdmin(context.Background(), "10001", campaignID)
	if code != errcode.OK {
		t.Fatalf("get campaign code=%d", code)
	}
	st := status.(map[string]any)
	if st["status"] != CampaignDone || st["sent_count"].(int) != 2 {
		t.Fatalf("status=%#v", st)
	}
}

func TestCampaignDisabled(t *testing.T) {
	t.Parallel()
	svc := testService(newMemStore())
	svc.cfg.Campaign.Enabled = false
	svc.SetCampaignStore(newMemCampaignStore(nil))
	svc.SetBroker(&memBroker{})
	_, code := svc.CreateCampaignByAdmin(context.Background(), "10001", "administrator", json.RawMessage(`{
		"content":{"title":"x","desc":"y"}
	}`))
	if code != errcode.PushCampaignDisabled {
		t.Fatalf("code=%d", code)
	}
}
