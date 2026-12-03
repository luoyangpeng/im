package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"im/internal/group"
	"im/internal/pkg/errcode"
)

// GroupAdmin 定义 Admin 对群领域的最小依赖接口。
type GroupAdmin interface {
	ListByAdmin(ctx context.Context, sdkAppID string, f group.AdminListFilter) (any, int)
	GetByAdmin(ctx context.Context, sdkAppID, groupID string) (any, int)
	CreateByAdmin(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int)
	DismissByAdmin(ctx context.Context, sdkAppID, groupID string) (any, int)
	MemberListByAdmin(ctx context.Context, sdkAppID, groupID, cursor string, limit int) (any, int)
	MembersByAdmin(ctx context.Context, sdkAppID, groupID string, body json.RawMessage) (any, int)
	MuteByAdmin(ctx context.Context, sdkAppID, groupID string, body json.RawMessage) (any, int)
	TransferByAdmin(ctx context.Context, sdkAppID, groupID string, body json.RawMessage) (any, int)
	RoleSetByAdmin(ctx context.Context, sdkAppID, groupID string, body json.RawMessage) (any, int)
	SendByAdmin(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int)
	QueryHistoryByAdmin(ctx context.Context, sdkAppID, groupID string, startSeq int64, limit int) (any, int)
	ForceRevoke(ctx context.Context, sdkAppID, msgID string) (any, int)
}

// SetGroupAdmin 注入群管理扩展处理器。
func (h *Handler) SetGroupAdmin(g GroupAdmin) {
	h.groups = g
}

func (h *Handler) writeGroupResp(w http.ResponseWriter, resp any, code int) {
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		status := http.StatusBadRequest
		switch code {
		case errcode.Internal:
			status = http.StatusInternalServerError
		case errcode.GroupNotFound, errcode.GroupMsgNotFound:
			status = http.StatusNotFound
		case errcode.GroupPermissionDenied, errcode.GroupNotMember:
			status = http.StatusForbidden
		}
		h.writeResp(w, status, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) requireGroupAdmin(w http.ResponseWriter) bool {
	if h.groups == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "group admin not configured", nil)
		return false
	}
	return true
}

func (h *Handler) handleListGroups(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if !h.requireGroupAdmin(w) {
		return
	}
	q := r.URL.Query()
	limit := 50
	if l := q.Get("limit"); l != "" {
		v, err := strconv.Atoi(l)
		if err != nil || v <= 0 {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.GroupInvalidParam, "invalid limit", nil)
			return
		}
		limit = v
	}
	resp, code := h.groups.ListByAdmin(r.Context(), sdkAppID, group.AdminListFilter{
		Cursor:  strings.TrimSpace(q.Get("cursor")),
		Limit:   limit,
		Type:    strings.TrimSpace(q.Get("type")),
		Status:  strings.TrimSpace(q.Get("status")),
		OwnerID: strings.TrimSpace(q.Get("owner_id")),
		Query:   strings.TrimSpace(q.Get("q")),
	})
	h.writeGroupResp(w, resp, code)
}

func (h *Handler) handleGetGroup(w http.ResponseWriter, r *http.Request, sdkAppID, groupID string) {
	if !h.requireGroupAdmin(w) {
		return
	}
	resp, code := h.groups.GetByAdmin(r.Context(), sdkAppID, groupID)
	h.writeGroupResp(w, resp, code)
}

func (h *Handler) handleCreateGroup(w http.ResponseWriter, r *http.Request, sdkAppID string, rawBody []byte) {
	if !h.requireGroupAdmin(w) {
		return
	}
	resp, code := h.groups.CreateByAdmin(r.Context(), sdkAppID, rawBody)
	h.writeGroupResp(w, resp, code)
}

func (h *Handler) handleDismissGroup(w http.ResponseWriter, r *http.Request, sdkAppID, groupID string) {
	if !h.requireGroupAdmin(w) {
		return
	}
	resp, code := h.groups.DismissByAdmin(r.Context(), sdkAppID, groupID)
	h.writeGroupResp(w, resp, code)
}

func (h *Handler) handleListGroupMembers(w http.ResponseWriter, r *http.Request, sdkAppID, groupID string) {
	if !h.requireGroupAdmin(w) {
		return
	}
	q := r.URL.Query()
	limit := 50
	if l := q.Get("limit"); l != "" {
		v, err := strconv.Atoi(l)
		if err != nil || v <= 0 {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.GroupInvalidParam, "invalid limit", nil)
			return
		}
		limit = v
	}
	resp, code := h.groups.MemberListByAdmin(r.Context(), sdkAppID, groupID, strings.TrimSpace(q.Get("cursor")), limit)
	h.writeGroupResp(w, resp, code)
}

func (h *Handler) handleMutateGroupMembers(w http.ResponseWriter, r *http.Request, sdkAppID, groupID string, rawBody []byte) {
	if !h.requireGroupAdmin(w) {
		return
	}
	resp, code := h.groups.MembersByAdmin(r.Context(), sdkAppID, groupID, rawBody)
	h.writeGroupResp(w, resp, code)
}

func (h *Handler) handleMuteGroupMember(w http.ResponseWriter, r *http.Request, sdkAppID, groupID string, rawBody []byte) {
	if !h.requireGroupAdmin(w) {
		return
	}
	resp, code := h.groups.MuteByAdmin(r.Context(), sdkAppID, groupID, rawBody)
	h.writeGroupResp(w, resp, code)
}

func (h *Handler) handleTransferGroup(w http.ResponseWriter, r *http.Request, sdkAppID, groupID string, rawBody []byte) {
	if !h.requireGroupAdmin(w) {
		return
	}
	resp, code := h.groups.TransferByAdmin(r.Context(), sdkAppID, groupID, rawBody)
	h.writeGroupResp(w, resp, code)
}

func (h *Handler) handleSetGroupRole(w http.ResponseWriter, r *http.Request, sdkAppID, groupID string, rawBody []byte) {
	if !h.requireGroupAdmin(w) {
		return
	}
	resp, code := h.groups.RoleSetByAdmin(r.Context(), sdkAppID, groupID, rawBody)
	h.writeGroupResp(w, resp, code)
}

func (h *Handler) handleSendGroup(w http.ResponseWriter, r *http.Request, sdkAppID string, rawBody []byte) {
	if !h.requireGroupAdmin(w) {
		return
	}
	resp, code := h.groups.SendByAdmin(r.Context(), sdkAppID, rawBody)
	h.writeGroupResp(w, resp, code)
}

func (h *Handler) handleQueryGroupHistory(w http.ResponseWriter, r *http.Request, sdkAppID, groupID string) {
	if !h.requireGroupAdmin(w) {
		return
	}
	q := r.URL.Query()
	var startSeq int64
	if s := q.Get("start_seq"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v < 0 {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.GroupInvalidParam, "invalid start_seq", nil)
			return
		}
		startSeq = v
	}
	limit := 20
	if l := q.Get("limit"); l != "" {
		v, err := strconv.Atoi(l)
		if err != nil || v <= 0 {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.GroupInvalidParam, "invalid limit", nil)
			return
		}
		limit = v
	}
	resp, code := h.groups.QueryHistoryByAdmin(r.Context(), sdkAppID, groupID, startSeq, limit)
	h.writeGroupResp(w, resp, code)
}
