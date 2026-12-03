package group

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sort"
	"strings"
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
	joins    map[string]*JoinRequest
}

func newMemStore() *memStore {
	return &memStore{
		groups:   make(map[string]*Group),
		members:  make(map[string]*Member),
		messages: make(map[string]*Message),
		seq:      make(map[string]int64),
		idem:     make(map[string]*IdemResult),
		joins:    make(map[string]*JoinRequest),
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

func (m *memStore) ListGroupsByApp(_ context.Context, sdkAppID string, f AdminListFilter) ([]*GroupListItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*GroupListItem
	for _, g := range m.groups {
		if g.SDKAppID != sdkAppID {
			continue
		}
		if f.Status != "" && f.Status != "all" && g.Status != f.Status {
			continue
		}
		if f.Type != "" && g.Type != f.Type {
			continue
		}
		if f.OwnerID != "" && g.OwnerID != f.OwnerID {
			continue
		}
		if f.Query != "" && !strings.HasPrefix(g.GroupID, f.Query) && !strings.HasPrefix(g.Name, f.Query) {
			continue
		}
		if f.Cursor != "" && g.GroupID <= f.Cursor {
			continue
		}
		count := 0
		for _, x := range m.members {
			if x.SDKAppID == sdkAppID && x.GroupID == g.GroupID {
				count++
			}
		}
		cp := *g
		out = append(out, &GroupListItem{Group: cp, MemberCount: count})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GroupID < out[j].GroupID })
	if len(out) > f.Limit+1 {
		out = out[:f.Limit+1]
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

func (m *memStore) SetMemberRole(_ context.Context, sdkAppID, groupID, userID, role string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mem, ok := m.members[mKey(sdkAppID, groupID, userID)]
	if !ok {
		return 0, nil
	}
	mem.Role = role
	return 1, nil
}

func (m *memStore) TransferOwner(_ context.Context, sdkAppID, groupID, oldOwnerID, newOwnerID string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[gKey(sdkAppID, groupID)]
	if !ok || g.OwnerID != oldOwnerID || g.Status != statusNormal {
		return ErrDuplicateKey
	}
	oldMem := m.members[mKey(sdkAppID, groupID, oldOwnerID)]
	newMem := m.members[mKey(sdkAppID, groupID, newOwnerID)]
	if oldMem == nil || newMem == nil {
		return ErrDuplicateKey
	}
	g.OwnerID = newOwnerID
	g.UpdatedAt = now
	oldMem.Role = RoleMember
	newMem.Role = RoleOwner
	return nil
}

func (m *memStore) ListAdminIDs(_ context.Context, sdkAppID, groupID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, mem := range m.members {
		if mem.SDKAppID == sdkAppID && mem.GroupID == groupID && isOwnerOrAdmin(mem.Role) {
			out = append(out, mem.UserID)
		}
	}
	return out, nil
}

func (m *memStore) CreateJoinRequest(_ context.Context, req *JoinRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *req
	m.joins[req.SDKAppID+":"+req.RequestID] = &cp
	return nil
}

func (m *memStore) GetJoinRequest(_ context.Context, sdkAppID, requestID string) (*JoinRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	jr, ok := m.joins[sdkAppID+":"+requestID]
	if !ok {
		return nil, nil
	}
	cp := *jr
	return &cp, nil
}

func (m *memStore) FindPendingJoinRequest(_ context.Context, sdkAppID, groupID, fromID string) (*JoinRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, jr := range m.joins {
		if jr.SDKAppID == sdkAppID && jr.GroupID == groupID && jr.FromID == fromID && jr.Status == JoinPending {
			cp := *jr
			return &cp, nil
		}
	}
	return nil, nil
}

func (m *memStore) AcceptJoinRequest(_ context.Context, sdkAppID, requestID, handlerID string, member *Member, now time.Time) (*JoinRequest, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	jr, ok := m.joins[sdkAppID+":"+requestID]
	if !ok || jr.Status != JoinPending {
		if jr != nil {
			cp := *jr
			return &cp, false, nil
		}
		return nil, false, nil
	}
	key := mKey(member.SDKAppID, member.GroupID, member.UserID)
	if _, exists := m.members[key]; exists {
		return nil, false, ErrDuplicateKey
	}
	jr.Status = JoinAccepted
	jr.HandledBy = handlerID
	t := now
	jr.HandledAt = &t
	mc := *member
	m.members[key] = &mc
	cp := *jr
	return &cp, true, nil
}

func (m *memStore) RejectJoinRequest(_ context.Context, sdkAppID, requestID, handlerID string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	jr, ok := m.joins[sdkAppID+":"+requestID]
	if !ok || jr.Status != JoinPending {
		return false, nil
	}
	jr.Status = JoinRejected
	jr.HandledBy = handlerID
	t := now
	jr.HandledAt = &t
	return true, nil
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

func TestS10PublicApplyApprove(t *testing.T) {
	store := newMemStore()
	svc := testSvc(store, &memPusher{})
	ctx := context.Background()

	createBody, _ := json.Marshal(map[string]any{"type": TypePublic, "name": "公开群"})
	resp, code := svc.Create(ctx, "10001", "u_a", createBody)
	if code != errcode.OK {
		t.Fatalf("create code=%d", code)
	}
	g := resp.(map[string]any)
	groupID := g["group_id"].(string)
	if g["type"] != TypePublic {
		t.Fatalf("type want Public got %v", g["type"])
	}

	applyBody, _ := json.Marshal(map[string]any{"group_id": groupID, "message": "你好"})
	applyResp, code := svc.Apply(ctx, "10001", "u_b", applyBody)
	if code != errcode.OK {
		t.Fatalf("apply code=%d", code)
	}
	requestID := applyResp.(map[string]any)["request_id"].(string)
	if requestID == "" {
		t.Fatal("missing request_id")
	}
	if mem, _ := store.GetMember(ctx, "10001", groupID, "u_b"); mem != nil {
		t.Fatal("u_b should not be member before approve")
	}

	approveBody, _ := json.Marshal(map[string]any{"request_id": requestID, "action": "accept"})
	_, code = svc.Approve(ctx, "10001", "u_a", approveBody)
	if code != errcode.OK {
		t.Fatalf("approve code=%d", code)
	}
	if mem, _ := store.GetMember(ctx, "10001", groupID, "u_b"); mem == nil {
		t.Fatal("u_b should be member after approve")
	}

	_, code = svc.Apply(ctx, "10001", "u_c", applyBody)
	if code != errcode.OK {
		t.Fatalf("second apply code=%d", code)
	}
	rejectID := ""
	for _, jr := range store.joins {
		if jr.FromID == "u_c" && jr.Status == JoinPending {
			rejectID = jr.RequestID
		}
	}
	rejectBody, _ := json.Marshal(map[string]any{"request_id": rejectID, "action": "reject"})
	_, code = svc.Approve(ctx, "10001", "u_a", rejectBody)
	if code != errcode.OK {
		t.Fatalf("reject code=%d", code)
	}
	if mem, _ := store.GetMember(ctx, "10001", groupID, "u_c"); mem != nil {
		t.Fatal("u_c should not join after reject")
	}
}

func TestS10MeetingHistoryAndAVChatRoom(t *testing.T) {
	store := newMemStore()
	svc := testSvc(store, &memPusher{})
	ctx := context.Background()

	// Meeting：先发消息再建成员，入群后可漫游更早历史。
	meetBody, _ := json.Marshal(map[string]any{"type": TypeMeeting, "name": "会议"})
	resp, code := svc.Create(ctx, "10001", "u_a", meetBody)
	if code != errcode.OK {
		t.Fatalf("meeting create code=%d", code)
	}
	meetID := resp.(map[string]any)["group_id"].(string)
	sendBody, _ := json.Marshal(map[string]any{
		"group_id": meetID, "type": 1, "content": map[string]any{"text": "before"}, "client_msg_id": "c_before",
	})
	_, code = svc.Send(ctx, "10001", "u_a", sendBody)
	if code != errcode.OK {
		t.Fatalf("meeting send code=%d", code)
	}
	applyBody, _ := json.Marshal(map[string]any{"group_id": meetID})
	_, code = svc.Apply(ctx, "10001", "u_b", applyBody)
	if code != errcode.OK {
		t.Fatalf("meeting apply code=%d", code)
	}
	roamBody, _ := json.Marshal(map[string]any{"group_id": meetID, "last_seq": 0, "count": 20, "direction": "newer"})
	roamResp, code := svc.Roam(ctx, "10001", "u_b", roamBody)
	if code != errcode.OK {
		t.Fatalf("meeting roam code=%d", code)
	}
	msgsAny, _ := roamResp.(map[string]any)["messages"].([]map[string]any)
	if len(msgsAny) == 0 {
		t.Fatal("meeting member should see history before join")
	}

	// AVChatRoom：发送不落库，漫游禁止。
	avBody, _ := json.Marshal(map[string]any{"type": TypeAVChatRoom, "name": "直播间"})
	avResp, code := svc.Create(ctx, "10001", "u_a", avBody)
	if code != errcode.OK {
		t.Fatalf("av create code=%d", code)
	}
	avID := avResp.(map[string]any)["group_id"].(string)
	_, code = svc.Apply(ctx, "10001", "u_b", json.RawMessage(`{"group_id":"`+avID+`"}`))
	if code != errcode.OK {
		t.Fatalf("av apply code=%d", code)
	}
	avSend, _ := json.Marshal(map[string]any{
		"group_id": avID, "type": 1, "content": map[string]any{"text": "live"}, "client_msg_id": "c_live",
	})
	_, code = svc.Send(ctx, "10001", "u_a", avSend)
	if code != errcode.OK {
		t.Fatalf("av send code=%d", code)
	}
	if len(store.messages) != 0 {
		// Meeting tips/messages may exist; filter AV group.
		for _, msg := range store.messages {
			if msg.GroupID == avID {
				t.Fatalf("av message should not persist: %s", msg.MsgID)
			}
		}
	}
	_, code = svc.Roam(ctx, "10001", "u_b", json.RawMessage(`{"group_id":"`+avID+`","last_seq":0,"count":10}`))
	if code != errcode.GroupRoamNotAllowed {
		t.Fatalf("av roam want %d got %d", errcode.GroupRoamNotAllowed, code)
	}
	_, code = svc.Invite(ctx, "10001", "u_a", json.RawMessage(`{"group_id":"`+avID+`","member_ids":["u_c"]}`))
	if code != errcode.GroupTypeNotSupported {
		t.Fatalf("av invite want %d got %d", errcode.GroupTypeNotSupported, code)
	}
}

func TestS10RoleSetAndTransfer(t *testing.T) {
	store := newMemStore()
	svc := testSvc(store, &memPusher{})
	ctx := context.Background()

	createBody, _ := json.Marshal(map[string]any{"name": "角色群", "member_ids": []string{"u_b", "u_c"}})
	resp, code := svc.Create(ctx, "10001", "u_a", createBody)
	if code != errcode.OK {
		t.Fatalf("create code=%d", code)
	}
	groupID := resp.(map[string]any)["group_id"].(string)

	roleBody, _ := json.Marshal(map[string]any{"group_id": groupID, "user_id": "u_b", "role": RoleAdmin})
	_, code = svc.RoleSet(ctx, "10001", "u_a", roleBody)
	if code != errcode.OK {
		t.Fatalf("role.set code=%d", code)
	}
	mem, _ := store.GetMember(ctx, "10001", groupID, "u_b")
	if mem == nil || mem.Role != RoleAdmin {
		t.Fatalf("u_b role want Admin got %+v", mem)
	}

	transferBody, _ := json.Marshal(map[string]any{"group_id": groupID, "new_owner_id": "u_c"})
	_, code = svc.Transfer(ctx, "10001", "u_a", transferBody)
	if code != errcode.OK {
		t.Fatalf("transfer code=%d", code)
	}
	g, _ := store.GetGroup(ctx, "10001", groupID)
	if g.OwnerID != "u_c" {
		t.Fatalf("owner want u_c got %s", g.OwnerID)
	}
	oldOwner, _ := store.GetMember(ctx, "10001", groupID, "u_a")
	if oldOwner == nil || oldOwner.Role != RoleMember {
		t.Fatalf("old owner role want Member got %+v", oldOwner)
	}
}
