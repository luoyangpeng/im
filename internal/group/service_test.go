package group

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

type memStore struct {
	mu       sync.Mutex
	groups   map[string]*Group
	members  map[string]*Member
	messages map[string]*Message
	seq      map[string]int64
	idem     map[string]*IdemResult
}

func newMemStore() *memStore {
	return &memStore{
		groups:   make(map[string]*Group),
		members:  make(map[string]*Member),
		messages: make(map[string]*Message),
		seq:      make(map[string]int64),
		idem:     make(map[string]*IdemResult),
	}
}

func gKey(sdk, gid string) string      { return sdk + ":" + gid }
func mKey(sdk, gid, uid string) string { return sdk + ":" + gid + ":" + uid }
func msgClientKey(sdk, gid, from, cid string) string {
	return sdk + ":" + gid + ":" + from + ":" + cid
}

func (m *memStore) CreateGroup(_ context.Context, g *Group, members []*Member) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *g
	m.groups[gKey(g.SDKAppID, g.GroupID)] = &cp
	for _, mem := range members {
		mc := *mem
		m.members[mKey(mem.SDKAppID, mem.GroupID, mem.UserID)] = &mc
	}
	return nil
}

func (m *memStore) GetGroup(_ context.Context, sdkAppID, groupID string) (*Group, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[gKey(sdkAppID, groupID)]
	if !ok {
		return nil, nil
	}
	cp := *g
	return &cp, nil
}

func (m *memStore) DismissGroup(_ context.Context, sdkAppID, groupID string, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[gKey(sdkAppID, groupID)]
	if !ok || g.Status != statusNormal {
		return 0, nil
	}
	g.Status = statusDismissed
	t := now
	g.DismissedAt = &t
	g.UpdatedAt = now
	for k, mem := range m.members {
		if mem.SDKAppID == sdkAppID && mem.GroupID == groupID {
			delete(m.members, k)
		}
	}
	return 1, nil
}

func (m *memStore) AddMembers(_ context.Context, members []*Member) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, mem := range members {
		key := mKey(mem.SDKAppID, mem.GroupID, mem.UserID)
		if _, ok := m.members[key]; ok {
			return ErrDuplicateKey
		}
		cp := *mem
		m.members[key] = &cp
	}
	return nil
}

func (m *memStore) RemoveMember(_ context.Context, sdkAppID, groupID, userID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := mKey(sdkAppID, groupID, userID)
	if _, ok := m.members[key]; !ok {
		return 0, nil
	}
	delete(m.members, key)
	return 1, nil
}

func (m *memStore) GetMember(_ context.Context, sdkAppID, groupID, userID string) (*Member, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mem, ok := m.members[mKey(sdkAppID, groupID, userID)]
	if !ok {
		return nil, nil
	}
	cp := *mem
	return &cp, nil
}

func (m *memStore) CountMembers(_ context.Context, sdkAppID, groupID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, mem := range m.members {
		if mem.SDKAppID == sdkAppID && mem.GroupID == groupID {
			n++
		}
	}
	return n, nil
}

func (m *memStore) ListMemberIDs(_ context.Context, sdkAppID, groupID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, mem := range m.members {
		if mem.SDKAppID == sdkAppID && mem.GroupID == groupID {
			out = append(out, mem.UserID)
		}
	}
	return out, nil
}

func (m *memStore) ListMembers(_ context.Context, sdkAppID, groupID, cursor string, limit int) ([]*Member, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Member
	for _, mem := range m.members {
		if mem.SDKAppID == sdkAppID && mem.GroupID == groupID {
			if cursor != "" && mem.UserID <= cursor {
				continue
			}
			cp := *mem
			out = append(out, &cp)
		}
	}
	if len(out) > limit+1 {
		out = out[:limit+1]
	}
	return out, nil
}

func (m *memStore) ListUserGroups(_ context.Context, sdkAppID, userID, cursor string, limit int) ([]*GroupListItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*GroupListItem
	for _, mem := range m.members {
		if mem.SDKAppID != sdkAppID || mem.UserID != userID {
			continue
		}
		g := m.groups[gKey(sdkAppID, mem.GroupID)]
		if g == nil || g.Status != statusNormal {
			continue
		}
		if cursor != "" && mem.GroupID >= cursor {
			continue
		}
		count := 0
		for _, x := range m.members {
			if x.SDKAppID == sdkAppID && x.GroupID == mem.GroupID {
				count++
			}
		}
		item := &GroupListItem{Group: *g, Role: mem.Role, MemberCount: count}
		out = append(out, item)
	}
	if len(out) > limit+1 {
		out = out[:limit+1]
	}
	return out, nil
}

func (m *memStore) SetMuteUntil(_ context.Context, sdkAppID, groupID, userID string, muteUntil int64) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mem, ok := m.members[mKey(sdkAppID, groupID, userID)]
	if !ok {
		return 0, nil
	}
	mem.MuteUntil = muteUntil
	return 1, nil
}

func (m *memStore) NextSeq(_ context.Context, sdkAppID, groupID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := gKey(sdkAppID, groupID)
	m.seq[key]++
	return m.seq[key], nil
}

func (m *memStore) InsertMessage(_ context.Context, msg *Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ck := msgClientKey(msg.SDKAppID, msg.GroupID, msg.FromID, msg.ClientMsgID)
	for _, exist := range m.messages {
		if msgClientKey(exist.SDKAppID, exist.GroupID, exist.FromID, exist.ClientMsgID) == ck {
			return ErrDuplicateKey
		}
	}
	cp := *msg
	if cp.Content != nil {
		cp.Content = cloneMap(msg.Content)
	}
	m.messages[msg.MsgID] = &cp
	return nil
}

func (m *memStore) FindByClientMsgID(_ context.Context, sdkAppID, groupID, fromID, clientMsgID string) (*Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ck := msgClientKey(sdkAppID, groupID, fromID, clientMsgID)
	for _, msg := range m.messages {
		if msgClientKey(msg.SDKAppID, msg.GroupID, msg.FromID, msg.ClientMsgID) == ck {
			cp := *msg
			return &cp, nil
		}
	}
	return nil, nil
}

func (m *memStore) FindByMsgID(_ context.Context, sdkAppID, msgID string) (*Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	msg, ok := m.messages[msgID]
	if !ok || msg.SDKAppID != sdkAppID {
		return nil, nil
	}
	cp := *msg
	return &cp, nil
}

func (m *memStore) ListByGroupSeq(_ context.Context, sdkAppID, groupID string, lastSeq int64, limit int, direction string) ([]*Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Message
	for _, msg := range m.messages {
		if msg.SDKAppID != sdkAppID || msg.GroupID != groupID {
			continue
		}
		if direction == RoamNewer {
			if msg.MsgSeq <= lastSeq {
				continue
			}
		} else {
			upper := lastSeq
			if upper <= 0 {
				upper = 1<<63 - 1
			}
			if msg.MsgSeq >= upper {
				continue
			}
		}
		cp := *msg
		out = append(out, &cp)
	}
	if len(out) > limit+1 {
		out = out[:limit+1]
	}
	return out, nil
}

func (m *memStore) MarkRevoked(_ context.Context, sdkAppID, msgID string, revokedAt time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	msg, ok := m.messages[msgID]
	if !ok || msg.SDKAppID != sdkAppID || msg.Status != statusNormal {
		return 0, nil
	}
	msg.Status = statusRevoked
	t := revokedAt
	msg.RevokedAt = &t
	return 1, nil
}

func (m *memStore) GetIdem(_ context.Context, sdkAppID, groupID, fromID, clientMsgID string) (*IdemResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	res, ok := m.idem[msgClientKey(sdkAppID, groupID, fromID, clientMsgID)]
	if !ok {
		return nil, nil
	}
	cp := *res
	return &cp, nil
}

func (m *memStore) SetIdem(_ context.Context, sdkAppID, groupID, fromID, clientMsgID string, res IdemResult, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := res
	m.idem[msgClientKey(sdkAppID, groupID, fromID, clientMsgID)] = &cp
	return nil
}

type memPusher struct {
	mu    sync.Mutex
	calls []pushCall
}

type pushCall struct {
	UserID string
	Cmd    string
}

func (p *memPusher) PushToUser(_, userID, cmd, _ string, _ any) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, pushCall{UserID: userID, Cmd: cmd})
	return 1
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func testSvc(store DataStore, pusher Pusher) *Service {
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "secret"}
	_ = cfg.Validate()
	return New(cfg, store, pusher, slog.New(slog.NewTextHandler(io.Discard, nil)), &metrics.Counters{})
}

func TestCreateInviteSendNonMember(t *testing.T) {
	store := newMemStore()
	pusher := &memPusher{}
	svc := testSvc(store, pusher)
	ctx := context.Background()

	createBody, _ := json.Marshal(map[string]any{
		"name":       "产品组",
		"member_ids": []string{"u_b", "u_c"},
	})
	resp, code := svc.Create(ctx, "10001", "u_a", createBody)
	if code != errcode.OK {
		t.Fatalf("create code=%d", code)
	}
	groupID, _ := resp.(map[string]any)["group_id"].(string)
	if groupID == "" {
		t.Fatal("missing group_id")
	}

	sendBody, _ := json.Marshal(map[string]any{
		"group_id":      groupID,
		"type":          1,
		"content":       map[string]any{"text": "hello-group"},
		"client_msg_id": "c_1",
	})
	_, code = svc.Send(ctx, "10001", "u_b", sendBody)
	if code != errcode.OK {
		t.Fatalf("member send code=%d", code)
	}

	_, code = svc.Send(ctx, "10001", "u_outsider", sendBody)
	if code != errcode.GroupNotMember {
		t.Fatalf("non-member send want %d got %d", errcode.GroupNotMember, code)
	}

	// 幂等
	resp2, code := svc.Send(ctx, "10001", "u_b", sendBody)
	if code != errcode.OK {
		t.Fatalf("idem send code=%d", code)
	}
	if !resp2.(*SendResp).Duplicate {
		t.Fatal("expected duplicate")
	}

	inviteBody, _ := json.Marshal(map[string]any{
		"group_id":   groupID,
		"member_ids": []string{"u_d"},
	})
	_, code = svc.Invite(ctx, "10001", "u_a", inviteBody)
	if code != errcode.OK {
		t.Fatalf("invite code=%d", code)
	}
	mem, err := store.GetMember(ctx, "10001", groupID, "u_d")
	if err != nil || mem == nil {
		t.Fatal("u_d should be member")
	}
}

func TestOwnerCannotQuitAndMuteBlocksSend(t *testing.T) {
	store := newMemStore()
	svc := testSvc(store, &memPusher{})
	ctx := context.Background()

	createBody, _ := json.Marshal(map[string]any{"name": "g1", "member_ids": []string{"u_b"}})
	resp, code := svc.Create(ctx, "10001", "u_a", createBody)
	if code != errcode.OK {
		t.Fatalf("create code=%d", code)
	}
	groupID := resp.(map[string]any)["group_id"].(string)

	quitBody, _ := json.Marshal(map[string]any{"group_id": groupID})
	_, code = svc.Quit(ctx, "10001", "u_a", quitBody)
	if code != errcode.GroupOwnerCannotQuit {
		t.Fatalf("owner quit want %d got %d", errcode.GroupOwnerCannotQuit, code)
	}

	muteBody, _ := json.Marshal(map[string]any{
		"group_id": groupID, "user_id": "u_b", "mute_seconds": 600,
	})
	_, code = svc.Mute(ctx, "10001", "u_a", muteBody)
	if code != errcode.OK {
		t.Fatalf("mute code=%d", code)
	}
	sendBody, _ := json.Marshal(map[string]any{
		"group_id": groupID, "type": 1, "content": map[string]any{"text": "x"}, "client_msg_id": "c_mute",
	})
	_, code = svc.Send(ctx, "10001", "u_b", sendBody)
	if code != errcode.GroupMuted {
		t.Fatalf("muted send want %d got %d", errcode.GroupMuted, code)
	}
}
