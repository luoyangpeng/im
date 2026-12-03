package profile

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sort"
	"testing"
	"time"

	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

type memProfileStore struct {
	profiles map[string]*Profile
	rels     map[string]*Relation
	reqs     map[string]*FriendRequest
}

func newMemProfileStore() *memProfileStore {
	return &memProfileStore{
		profiles: make(map[string]*Profile),
		rels:     make(map[string]*Relation),
		reqs:     make(map[string]*FriendRequest),
	}
}

func (m *memProfileStore) GetProfiles(_ context.Context, sdkAppID string, userIDs []string) ([]*Profile, error) {
	var out []*Profile
	for _, id := range userIDs {
		if p, ok := m.profiles[sdkAppID+":"+id]; ok {
			cp := *p
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *memProfileStore) UpsertProfile(_ context.Context, p *Profile) error {
	cp := *p
	m.profiles[p.SDKAppID+":"+p.UserID] = &cp
	return nil
}

func (m *memProfileStore) CreateFriendRequest(_ context.Context, req *FriendRequest) error {
	cp := *req
	m.reqs[req.SDKAppID+":"+req.RequestID] = &cp
	return nil
}

func (m *memProfileStore) GetFriendRequest(_ context.Context, sdkAppID, requestID string) (*FriendRequest, error) {
	r, ok := m.reqs[sdkAppID+":"+requestID]
	if !ok {
		return nil, nil
	}
	cp := *r
	return &cp, nil
}

func (m *memProfileStore) ListFriendRequests(_ context.Context, sdkAppID, toID, status string, limit int) ([]*FriendRequest, error) {
	var out []*FriendRequest
	for _, r := range m.reqs {
		if r.SDKAppID != sdkAppID || r.ToID != toID {
			continue
		}
		if status != "" && status != "all" && r.Status != status {
			continue
		}
		cp := *r
		out = append(out, &cp)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memProfileStore) AcceptFriendRequest(_ context.Context, sdkAppID, requestID, toID, toRemark string, now time.Time) (*FriendRequest, bool, error) {
	r, ok := m.reqs[sdkAppID+":"+requestID]
	if !ok {
		return nil, false, nil
	}
	if r.ToID != toID || r.Status != RequestPending {
		cp := *r
		return &cp, false, nil
	}
	r.Status = RequestAccepted
	r.HandledAt = &now
	m.rels[sdkAppID+":"+r.FromID+":"+r.ToID+":"+RelationFriend] = &Relation{
		SDKAppID: sdkAppID, UserID: r.FromID, PeerID: r.ToID, Type: RelationFriend, Remark: r.Remark, Status: "normal", CreatedAt: now, UpdatedAt: now,
	}
	m.rels[sdkAppID+":"+r.ToID+":"+r.FromID+":"+RelationFriend] = &Relation{
		SDKAppID: sdkAppID, UserID: r.ToID, PeerID: r.FromID, Type: RelationFriend, Remark: toRemark, Status: "normal", CreatedAt: now, UpdatedAt: now,
	}
	cp := *r
	return &cp, true, nil
}

func (m *memProfileStore) RejectFriendRequest(_ context.Context, sdkAppID, requestID, toID string, now time.Time) (bool, error) {
	r, ok := m.reqs[sdkAppID+":"+requestID]
	if !ok || r.ToID != toID || r.Status != RequestPending {
		return false, nil
	}
	r.Status = RequestRejected
	r.HandledAt = &now
	return true, nil
}

func (m *memProfileStore) DeleteFriendBidirectional(_ context.Context, sdkAppID, userA, userB string) error {
	delete(m.rels, sdkAppID+":"+userA+":"+userB+":"+RelationFriend)
	delete(m.rels, sdkAppID+":"+userB+":"+userA+":"+RelationFriend)
	return nil
}

func (m *memProfileStore) ListRelations(_ context.Context, sdkAppID, userID, relType, afterPeerID string, limit int) ([]*Relation, error) {
	var out []*Relation
	for _, r := range m.rels {
		if r.SDKAppID != sdkAppID || r.UserID != userID || r.Type != relType {
			continue
		}
		if afterPeerID != "" && r.PeerID <= afterPeerID {
			continue
		}
		cp := *r
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PeerID < out[j].PeerID })
	if len(out) > limit+1 {
		out = out[:limit+1]
	}
	return out, nil
}

func (m *memProfileStore) AddBlacklist(_ context.Context, sdkAppID, userID, peerID string, now time.Time) error {
	m.rels[sdkAppID+":"+userID+":"+peerID+":"+RelationBlacklist] = &Relation{
		SDKAppID: sdkAppID, UserID: userID, PeerID: peerID, Type: RelationBlacklist, Status: "normal", CreatedAt: now, UpdatedAt: now,
	}
	return nil
}

func (m *memProfileStore) RemoveBlacklist(_ context.Context, sdkAppID, userID, peerID string) error {
	delete(m.rels, sdkAppID+":"+userID+":"+peerID+":"+RelationBlacklist)
	return nil
}

func (m *memProfileStore) IsFriend(_ context.Context, sdkAppID, userA, userB string) (bool, error) {
	_, ok := m.rels[sdkAppID+":"+userA+":"+userB+":"+RelationFriend]
	return ok, nil
}

func (m *memProfileStore) IsBlocked(_ context.Context, sdkAppID, userA, userB string) (bool, error) {
	_, ab := m.rels[sdkAppID+":"+userA+":"+userB+":"+RelationBlacklist]
	_, ba := m.rels[sdkAppID+":"+userB+":"+userA+":"+RelationBlacklist]
	return ab || ba, nil
}

func TestProfileFriendAndBlacklistFlow(t *testing.T) {
	store := newMemProfileStore()
	svc := New(store, nil, slog.New(slog.NewJSONHandler(io.Discard, nil)), &metrics.Counters{})
	ctx := context.Background()

	// 1. 资料设置与批量查询
	_, code := svc.SetProfile(ctx, "10001", "u_a", json.RawMessage(`{"nick":"Alice","gender":2,"custom":{"vip":1}}`))
	if code != errcode.OK {
		t.Fatalf("SetProfile code=%d", code)
	}
	respAny, code := svc.GetProfile(ctx, "10001", "u_b", json.RawMessage(`{"user_ids":["u_a"]}`))
	if code != errcode.OK {
		t.Fatalf("GetProfile code=%d", code)
	}
	profiles := respAny.(map[string]any)["profiles"].([]*Profile)
	if len(profiles) != 1 || profiles[0].Nick != "Alice" {
		t.Fatalf("unexpected profiles: %+v", profiles)
	}

	// 2. 好友申请被拒后可重新发起并同意，验证双向关系一致性
	fr1Any, code := svc.AddFriend(ctx, "10001", "u_a", json.RawMessage(`{"to_user_id":"u_b","message":"hi"}`))
	if code != errcode.OK {
		t.Fatalf("AddFriend 1 code=%d", code)
	}
	fr1 := fr1Any.(*FriendRequest)
	_, code = svc.RespondFriend(ctx, "10001", "u_b", json.RawMessage(`{"request_id":"`+fr1.RequestID+`","action":"reject"}`))
	if code != errcode.OK {
		t.Fatalf("Reject code=%d", code)
	}

	fr2Any, code := svc.AddFriend(ctx, "10001", "u_a", json.RawMessage(`{"to_user_id":"u_b","message":"again","remark":"Bob"}`))
	if code != errcode.OK {
		t.Fatalf("AddFriend 2 code=%d", code)
	}
	fr2 := fr2Any.(*FriendRequest)
	_, code = svc.RespondFriend(ctx, "10001", "u_b", json.RawMessage(`{"request_id":"`+fr2.RequestID+`","action":"accept","remark":"Alice"}`))
	if code != errcode.OK {
		t.Fatalf("Accept code=%d", code)
	}

	aFriends, code := svc.ListFriends(ctx, "10001", "u_a", json.RawMessage(`{}`))
	bFriends, code2 := svc.ListFriends(ctx, "10001", "u_b", json.RawMessage(`{}`))
	if code != errcode.OK || code2 != errcode.OK {
		t.Fatalf("ListFriends codes=%d,%d", code, code2)
	}
	if len(aFriends.(map[string]any)["friends"].([]*Relation)) != 1 || len(bFriends.(map[string]any)["friends"].([]*Relation)) != 1 {
		t.Fatalf("expected bidirectional friends")
	}

	// 3. 双向删除好友
	_, code = svc.DeleteFriend(ctx, "10001", "u_a", json.RawMessage(`{"peer_id":"u_b"}`))
	if code != errcode.OK {
		t.Fatalf("DeleteFriend code=%d", code)
	}
	bFriendsAfter, _ := svc.ListFriends(ctx, "10001", "u_b", json.RawMessage(`{}`))
	if len(bFriendsAfter.(map[string]any)["friends"].([]*Relation)) != 0 {
		t.Fatalf("expected peer friend deleted too")
	}

	// 4. 黑名单双向拦截检查
	_, code = svc.AddBlacklist(ctx, "10001", "u_b", json.RawMessage(`{"peer_id":"u_a"}`))
	if code != errcode.OK {
		t.Fatalf("AddBlacklist code=%d", code)
	}
	blocked, err := svc.IsBlocked(ctx, "10001", "u_a", "u_b")
	if err != nil || !blocked {
		t.Fatalf("IsBlocked=%v err=%v, want true", blocked, err)
	}
	_, code = svc.RemoveBlacklist(ctx, "10001", "u_b", json.RawMessage(`{"peer_id":"u_a"}`))
	if code != errcode.OK {
		t.Fatalf("RemoveBlacklist code=%d", code)
	}
	blocked, _ = svc.IsBlocked(ctx, "10001", "u_a", "u_b")
	if blocked {
		t.Fatalf("expected unblocked after remove")
	}
}
