package group

import (
	"context"
	"encoding/json"
	"testing"

	"im/internal/pkg/errcode"
)

func TestAdminCreateListDismiss(t *testing.T) {
	store := newMemStore()
	svc := testSvc(store, &memPusher{})
	ctx := context.Background()

	body, _ := json.Marshal(map[string]any{
		"owner_id":   "u_owner",
		"name":       "admin-group",
		"type":       "Work",
		"member_ids": []string{"u_b"},
	})
	resp, code := svc.CreateByAdmin(ctx, "10001", body)
	if code != errcode.OK {
		t.Fatalf("create by admin code=%d", code)
	}
	m := resp.(map[string]any)
	groupID := m["group_id"].(string)

	list, code := svc.ListByAdmin(ctx, "10001", AdminListFilter{Limit: 10, Status: "normal"})
	if code != errcode.OK {
		t.Fatalf("list by admin code=%d", code)
	}
	groups := list.(map[string]any)["groups"].([]map[string]any)
	if len(groups) != 1 || groups[0]["group_id"] != groupID {
		t.Fatalf("unexpected list: %+v", groups)
	}

	detail, code := svc.GetByAdmin(ctx, "10001", groupID)
	if code != errcode.OK {
		t.Fatalf("get by admin code=%d", code)
	}
	if detail.(map[string]any)["member_count"].(int) != 2 {
		t.Fatalf("member_count=%v", detail.(map[string]any)["member_count"])
	}

	_, code = svc.DismissByAdmin(ctx, "10001", groupID)
	if code != errcode.OK {
		t.Fatalf("dismiss by admin code=%d", code)
	}
}
