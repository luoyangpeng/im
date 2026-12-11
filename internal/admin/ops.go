package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"im/internal/audit"
	"im/internal/pkg/errcode"
)

// PresenceReader 定义批量在线状态查询的最小接口（由 gateway.RouteStore 实现）。
type PresenceReader interface {
	IsOnline(ctx context.Context, sdkAppID, userID string) (bool, error)
}

// SetOpsStore 注入运维数据面存储（S17）。
func (h *Handler) SetOpsStore(o *OpsStore) {
	h.ops = o
}

// SetPresenceReader 注入在线状态查询能力（S17）。
func (h *Handler) SetPresenceReader(p PresenceReader) {
	h.presence = p
}

// SetAudit 注入操作审计能力（S17）：recorder 异步落库，store 提供查询。
func (h *Handler) SetAudit(recorder *audit.Recorder, store *audit.Store) {
	h.auditRec = recorder
	h.auditStore = store
}

func (h *Handler) requireOps(w http.ResponseWriter) bool {
	if h.ops == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "ops store not configured", nil)
		return false
	}
	return true
}

// clampLimit 解析并夹紧分页大小。
func clampLimit(raw string, def, max int) (int, bool) {
	if raw == "" {
		return def, true
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 || v > max {
		return 0, false
	}
	return v, true
}

// startOfUTCDay 返回 t 所在 UTC 日的零点。
func startOfUTCDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

/* ---------------- 账号列表 / 在线状态 ---------------- */

func (h *Handler) handleListAccounts(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if !h.requireOps(w) {
		return
	}
	q := r.URL.Query()
	limit, ok := clampLimit(q.Get("limit"), 50, 200)
	if !ok {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.AdminOpsInvalidParam, "invalid limit", nil)
		return
	}
	items, hasMore, err := h.ops.ListAccounts(r.Context(), sdkAppID, strings.TrimSpace(q.Get("q")), strings.TrimSpace(q.Get("cursor")), limit)
	if err != nil {
		h.log.Error("admin list accounts failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "list accounts failed", nil)
		return
	}
	resp := map[string]any{"accounts": items, "has_more": hasMore}
	if hasMore && len(items) > 0 {
		resp["next_cursor"] = items[len(items)-1].UserID
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handlePresence(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if h.presence == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "presence reader not configured", nil)
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("user_ids"))
	if raw == "" {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.AdminOpsInvalidParam, "user_ids required", nil)
		return
	}
	ids := strings.Split(raw, ",")
	if len(ids) > 100 {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.AdminOpsInvalidParam, "too many user_ids", nil)
		return
	}
	online := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || strings.Contains(id, ":") {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.AdminOpsInvalidParam, "invalid user_id", nil)
			return
		}
		on, err := h.presence.IsOnline(r.Context(), sdkAppID, id)
		if err != nil {
			h.log.Warn("admin presence query failed", "sdk_app_id", sdkAppID, "user", id, "err", err)
			on = false
		}
		online[id] = on
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{"online": online})
}

/* ---------------- 审计日志 ---------------- */

func (h *Handler) handleListAuditLogs(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if h.auditStore == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "audit store not configured", nil)
		return
	}
	q := r.URL.Query()
	limit, ok := clampLimit(q.Get("limit"), 50, 200)
	if !ok {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.AdminOpsInvalidParam, "invalid limit", nil)
		return
	}
	var afterID int64
	if c := strings.TrimSpace(q.Get("cursor")); c != "" {
		v, err := strconv.ParseInt(c, 10, 64)
		if err != nil || v < 0 {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.AdminOpsInvalidParam, "invalid cursor", nil)
			return
		}
		afterID = v
	}
	items, hasMore, err := h.auditStore.List(r.Context(), sdkAppID, strings.TrimSpace(q.Get("operator")), strings.TrimSpace(q.Get("action")), afterID, limit)
	if err != nil {
		h.log.Error("admin list audit logs failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "list audit logs failed", nil)
		return
	}
	resp := map[string]any{"logs": items, "has_more": hasMore}
	if hasMore && len(items) > 0 {
		resp["next_cursor"] = strconv.FormatInt(items[len(items)-1].ID, 10)
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

/* ---------------- 仪表盘 ---------------- */

func (h *Handler) handleDashboardSummary(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if !h.requireOps(w) {
		return
	}
	ctx := r.Context()
	today := startOfUTCDay(time.Now())

	platforms, err := h.ops.PlatformCounts(ctx, sdkAppID)
	if err != nil {
		h.log.Warn("admin dashboard platforms failed", "sdk_app_id", sdkAppID, "err", err)
		platforms = map[string]int64{}
	}
	var onlineTotal int64
	for _, n := range platforms {
		onlineTotal += n
	}

	type countRes struct {
		n   int64
		err error
	}
	c2cCh := make(chan countRes, 1)
	grpCh := make(chan countRes, 1)
	newCh := make(chan countRes, 1)
	agCh := make(chan countRes, 1)
	hitCh := make(chan countRes, 1)
	go func() { n, err := h.ops.countSince(ctx, "im_c2c_messages", sdkAppID, today); c2cCh <- countRes{n, err} }()
	go func() {
		n, err := h.ops.countSince(ctx, "im_group_messages", sdkAppID, today)
		grpCh <- countRes{n, err}
	}()
	go func() { n, err := h.ops.countSince(ctx, "im_accounts", sdkAppID, today); newCh <- countRes{n, err} }()
	go func() { n, err := h.ops.CountActiveGroupsSince(ctx, sdkAppID, today); agCh <- countRes{n, err} }()
	go func() {
		n, err := h.ops.countSince(ctx, "im_moderation_hits", sdkAppID, today)
		hitCh <- countRes{n, err}
	}()

	c2cN, grpN, newN, agN, hitN := <-c2cCh, <-grpCh, <-newCh, <-agCh, <-hitCh
	for _, res := range []countRes{c2cN, grpN, newN, agN, hitN} {
		if res.err != nil {
			h.log.Error("admin dashboard summary failed", "sdk_app_id", sdkAppID, "err", res.err)
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "summary failed", nil)
			return
		}
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{
		"online":                onlineTotal,
		"online_by_platform":    platforms,
		"msg_today":             c2cN.n + grpN.n,
		"c2c_msg_today":         c2cN.n,
		"group_msg_today":       grpN.n,
		"new_users_today":       newN.n,
		"active_groups_today":   agN.n,
		"moderation_hits_today": hitN.n,
	})
}

func (h *Handler) handleDashboardTrend(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if !h.requireOps(w) {
		return
	}
	days := 7
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 30 {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.AdminOpsInvalidParam, "invalid days", nil)
			return
		}
		days = v
	}
	ctx := r.Context()
	today := startOfUTCDay(time.Now())
	startDay := today.AddDate(0, 0, -(days - 1))

	c2cTrend, err := h.ops.countByDay(ctx, "im_c2c_messages", sdkAppID, startDay)
	if err != nil {
		h.log.Error("admin trend c2c failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "trend failed", nil)
		return
	}
	grpTrend, err := h.ops.countByDay(ctx, "im_group_messages", sdkAppID, startDay)
	if err != nil {
		h.log.Error("admin trend group failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "trend failed", nil)
		return
	}
	newTrend, err := h.ops.countByDay(ctx, "im_accounts", sdkAppID, startDay)
	if err != nil {
		h.log.Error("admin trend accounts failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "trend failed", nil)
		return
	}

	labels := make([]string, 0, days)
	c2cData := make([]int64, 0, days)
	grpData := make([]int64, 0, days)
	newData := make([]int64, 0, days)
	for i := 0; i < days; i++ {
		d := startDay.AddDate(0, 0, i)
		key := d.Format("2006-01-02")
		labels = append(labels, d.Format("01-02"))
		c2cData = append(c2cData, c2cTrend[key])
		grpData = append(grpData, grpTrend[key])
		newData = append(newData, newTrend[key])
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{
		"labels":    labels,
		"c2c":       c2cData,
		"group":     grpData,
		"new_users": newData,
	})
}

func (h *Handler) handleDashboardPlatforms(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if !h.requireOps(w) {
		return
	}
	platforms, err := h.ops.PlatformCounts(r.Context(), sdkAppID)
	if err != nil {
		h.log.Error("admin platforms failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "platforms failed", nil)
		return
	}
	var total int64
	for _, n := range platforms {
		total += n
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{
		"platforms": platforms,
		"total":     total,
	})
}

// dashboardEvent 表示实时动态事件流中的一个事件。
type dashboardEvent struct {
	Kind      string    `json:"kind"` // audit | moderation
	Actor     string    `json:"actor"`
	Action    string    `json:"action"`
	Target    string    `json:"target"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"created_at"`
}

func (h *Handler) handleDashboardEvents(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	events := make([]dashboardEvent, 0, 16)
	if h.auditStore != nil {
		logs, _, err := h.auditStore.List(r.Context(), sdkAppID, "", "", 0, 8)
		if err != nil {
			h.log.Warn("admin events audit failed", "sdk_app_id", sdkAppID, "err", err)
		} else {
			for _, l := range logs {
				events = append(events, dashboardEvent{
					Kind: "audit", Actor: l.Operator, Action: l.Action, Target: l.Target, Detail: l.Detail, CreatedAt: l.CreatedAt,
				})
			}
		}
	}
	if h.moderation != nil {
		resp, code := h.moderation.ListHitsByAdmin(r.Context(), sdkAppID, "", 6)
		if code == errcode.OK {
			if m, ok := resp.(map[string]any); ok {
				if hits, ok := m["hits"].([]map[string]any); ok {
					for _, hit := range hits {
						ev := dashboardEvent{Kind: "moderation", Action: "moderation.hit"}
						if v, ok := hit["from_id"].(string); ok {
							ev.Actor = v
						}
						if v, ok := hit["target_id"].(string); ok {
							ev.Target = v
						}
						if v, ok := hit["detail"].(string); ok {
							ev.Detail = v
						}
						if v, ok := hit["created_at"].(time.Time); ok {
							ev.CreatedAt = v
						}
						events = append(events, ev)
					}
				}
			}
		}
	}
	sort.Slice(events, func(i, j int) bool { return events[i].CreatedAt.After(events[j].CreatedAt) })
	if len(events) > 12 {
		events = events[:12]
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{"events": events})
}

/* ---------------- 音视频通话 ---------------- */

func (h *Handler) handleListCalls(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if !h.requireOps(w) {
		return
	}
	q := r.URL.Query()
	limit, ok := clampLimit(q.Get("limit"), 50, 200)
	if !ok {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.AdminOpsInvalidParam, "invalid limit", nil)
		return
	}
	mediaType := strings.ToLower(strings.TrimSpace(q.Get("type")))
	if mediaType != "" && mediaType != "audio" && mediaType != "video" {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.AdminOpsInvalidParam, "invalid type", nil)
		return
	}
	var afterID int64
	if c := strings.TrimSpace(q.Get("cursor")); c != "" {
		v, err := strconv.ParseInt(c, 10, 64)
		if err != nil || v < 0 {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.AdminOpsInvalidParam, "invalid cursor", nil)
			return
		}
		afterID = v
	}
	items, hasMore, err := h.ops.ListCalls(r.Context(), sdkAppID, mediaType, strings.TrimSpace(q.Get("q")), afterID, limit)
	if err != nil {
		h.log.Error("admin list calls failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "list calls failed", nil)
		return
	}
	resp := map[string]any{"calls": items, "has_more": hasMore}
	if hasMore && len(items) > 0 {
		resp["next_cursor"] = strconv.FormatInt(items[len(items)-1].ID, 10)
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleCallStats(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if !h.requireOps(w) {
		return
	}
	days := 1
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 30 {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.AdminOpsInvalidParam, "invalid days", nil)
			return
		}
		days = v
	}
	since := startOfUTCDay(time.Now()).AddDate(0, 0, -(days - 1))
	st, err := h.ops.CallStatsSince(r.Context(), sdkAppID, since)
	if err != nil {
		h.log.Error("admin call stats failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "call stats failed", nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", st)
}

/* ---------------- 审核策略 / 词库回读 ---------------- */

func (h *Handler) handleGetModerationStrategy(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if h.moderation == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "moderation admin not configured", nil)
		return
	}
	resp, code := h.moderation.GetStrategyByAdmin(r.Context(), sdkAppID)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleListModerationWords(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if h.moderation == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "moderation admin not configured", nil)
		return
	}
	q := r.URL.Query()
	limit, ok := clampLimit(q.Get("limit"), 50, 200)
	if !ok {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.ModerationInvalidParam, "invalid limit", nil)
		return
	}
	resp, code := h.moderation.ListWordsByAdmin(r.Context(), sdkAppID, strings.TrimSpace(q.Get("cursor")), limit)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

/* ---------------- 推送 Campaign 列表 / 标签统计 ---------------- */

func (h *Handler) handleListCampaigns(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if h.campaign == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "campaign admin not configured", nil)
		return
	}
	q := r.URL.Query()
	limit, ok := clampLimit(q.Get("limit"), 50, 200)
	if !ok {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.PushCampaignInvalidParam, "invalid limit", nil)
		return
	}
	var afterID int64
	if c := strings.TrimSpace(q.Get("cursor")); c != "" {
		v, err := strconv.ParseInt(c, 10, 64)
		if err != nil || v < 0 {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.PushCampaignInvalidParam, "invalid cursor", nil)
			return
		}
		afterID = v
	}
	resp, code := h.campaign.ListCampaignsByAdmin(r.Context(), sdkAppID, afterID, limit)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleTagStats(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if h.campaign == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "campaign admin not configured", nil)
		return
	}
	resp, code := h.campaign.TagStatsByAdmin(r.Context(), sdkAppID)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

/* ---------------- 灰度路由列表 ---------------- */

func (h *Handler) handleListBridgeRoutes(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if h.bridge == nil || h.ops == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "bridge or ops not configured", nil)
		return
	}
	q := r.URL.Query()
	limit, ok := clampLimit(q.Get("limit"), 100, 500)
	if !ok {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.AdminOpsInvalidParam, "invalid limit", nil)
		return
	}
	users, err := h.bridge.ListSelfRoutes(r.Context(), sdkAppID)
	if err != nil {
		h.log.Error("admin list bridge routes failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "list routes failed", nil)
		return
	}
	sort.Strings(users)
	// 基于排序后 user_id 的游标分页（集合真值在 Redis Set，先全量读回再分页）。
	after := strings.TrimSpace(q.Get("cursor"))
	start := 0
	if after != "" {
		start = sort.SearchStrings(users, after+"\x00")
	}
	end := start + limit
	hasMore := end < len(users)
	if !hasMore {
		end = len(users)
	}
	page := users[start:end]
	routes := make([]map[string]any, 0, len(page))
	for _, u := range page {
		routes = append(routes, map[string]any{"user_id": u, "provider": "self"})
	}
	total, err := h.ops.CountAccounts(r.Context(), sdkAppID)
	if err != nil {
		h.log.Warn("admin count accounts failed", "sdk_app_id", sdkAppID, "err", err)
	}
	resp := map[string]any{
		"routes":         routes,
		"self_count":     len(users),
		"total_accounts": total,
		"has_more":       hasMore,
	}
	if hasMore && len(page) > 0 {
		resp["next_cursor"] = page[len(page)-1]
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

/* ---------------- 集群节点 / 密钥 ---------------- */

func (h *Handler) handleListNodes(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if !h.requireOps(w) {
		return
	}
	nodes, err := h.ops.ListNodes(r.Context())
	if err != nil {
		h.log.Error("admin list nodes failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "list nodes failed", nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{"nodes": nodes})
}

// adminKeyInfo 表示一个脱敏后的 AdminSig 密钥条目。
type adminKeyInfo struct {
	KeyID       string `json:"key_id"`
	Fingerprint string `json:"fingerprint"` // sha256(secret) 前 12 位，仅用于区分密钥
	Source      string `json:"source"`      // admin_secrets | auth_secret_fallback
}

func (h *Handler) handleListKeys(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	keys := make([]adminKeyInfo, 0, 4)
	if appSecrets, ok := h.cfg.Admin.Secrets[sdkAppID]; ok {
		for keyID, secret := range appSecrets {
			keys = append(keys, adminKeyInfo{KeyID: keyID, Fingerprint: secretFingerprint(secret), Source: "admin_secrets"})
		}
	}
	if len(keys) == 0 {
		if secret, ok := h.cfg.Auth.Secrets[sdkAppID]; ok && secret != "" {
			keys = append(keys, adminKeyInfo{KeyID: "(tenant_master)", Fingerprint: secretFingerprint(secret), Source: "auth_secret_fallback"})
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].KeyID < keys[j].KeyID })
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{"keys": keys})
}

// secretFingerprint 计算密钥指纹（不可逆，仅用于页面区分与展示）。
func secretFingerprint(secret string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(secret)))
	return hex.EncodeToString(sum[:])[:12]
}

/* ---------------- 审计辅助 ---------------- */

// auditActionFor 将写请求映射为审计动作标识；非写请求返回空串（不落审计）。
func auditActionFor(method, relPath string) string {
	if method != http.MethodPost && method != http.MethodPut && method != http.MethodDelete {
		return ""
	}
	switch {
	case relPath == "/accounts/import":
		return "account.import"
	case relPath == "/accounts/invalidate":
		return "account.invalidate"
	case relPath == "/messages/c2c":
		return "message.send_c2c"
	case relPath == "/messages/batch":
		return "message.batch_send"
	case relPath == "/messages/group":
		return "message.send_group"
	case relPath == "/messages/revoke":
		return "message.revoke"
	case relPath == "/groups" && method == http.MethodPost:
		return "group.create"
	case relPath == "/bridge/routes":
		return "bridge.route_update"
	case relPath == "/push/campaigns":
		return "push.campaign_create"
	case relPath == "/moderation/strategies":
		return "moderation.strategy_update"
	case relPath == "/moderation/words":
		return "moderation.words_update"
	case strings.HasPrefix(relPath, "/groups/") && strings.HasSuffix(relPath, "/members"):
		return "group.members_update"
	case strings.HasPrefix(relPath, "/groups/") && strings.HasSuffix(relPath, "/mute"):
		return "group.mute"
	case strings.HasPrefix(relPath, "/groups/") && strings.HasSuffix(relPath, "/transfer"):
		return "group.transfer"
	case strings.HasPrefix(relPath, "/groups/") && strings.HasSuffix(relPath, "/roles"):
		return "group.role_set"
	case strings.HasPrefix(relPath, "/groups/") && method == http.MethodDelete:
		return "group.dismiss"
	case strings.HasPrefix(relPath, "/apps/") && strings.HasSuffix(relPath, "/config"):
		return "app.config_update"
	case strings.HasPrefix(relPath, "/apps/") && strings.HasSuffix(relPath, "/callback"):
		return "app.callback_update"
	case strings.HasPrefix(relPath, "/profiles/"):
		return "profile.update"
	case strings.HasPrefix(relPath, "/users/") && strings.HasSuffix(relPath, "/tags"):
		return "user.tags_update"
	case strings.HasPrefix(relPath, "/push/devices/") && method == http.MethodDelete:
		return "push.device_unbind"
	}
	return ""
}

// auditTargetFor 从路径与请求体中提取操作目标（优先路径参数，其次常见 body 字段）。
func auditTargetFor(relPath string, rawBody []byte) string {
	// 路径参数类：/groups/{id}/...、/profiles/{id}、/users/{id}/tags、/push/devices/{id}
	segs := strings.Split(strings.Trim(relPath, "/"), "/")
	if len(segs) >= 2 {
		switch segs[0] {
		case "groups", "profiles", "users":
			return segs[1]
		case "push":
			if segs[1] == "devices" && len(segs) >= 3 {
				return segs[2]
			}
		}
	}
	// body 字段类
	var body map[string]any
	if err := json.Unmarshal(rawBody, &body); err == nil {
		for _, k := range []string{"user_id", "group_id", "msg_id", "campaign_id", "new_owner_id"} {
			if v, ok := body[k].(string); ok && v != "" {
				return v
			}
		}
	}
	return ""
}
