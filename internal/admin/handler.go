package admin

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"im/internal/audit"
	"im/internal/c2c"
	"im/internal/callback"
	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

const (
	maxAdminBodyBytes  = 1 * 1024 * 1024
	maxImportBatchSize = 500
	maxBatchSendSize   = 500
)

// AuthInvalidator 定义 Admin 失效用户登录态的最小依赖接口。
type AuthInvalidator interface {
	InvalidateAccount(ctx context.Context, sdkAppID, userID string, invalidBefore int64, ttl time.Duration) error
}

// UserKicker 定义实时踢掉在线连接的最小依赖接口，由 gateway.Server 实现。
type UserKicker interface {
	KickUser(sdkAppID, userID, reason string) int
}

// C2CAdmin 定义 Admin 对单聊领域的最小依赖接口。
type C2CAdmin interface {
	SendSystem(ctx context.Context, sdkAppID, fromID string, req c2c.SendReq, opts c2c.SystemSendOptions) (*c2c.SendResp, int)
	ForceRevoke(ctx context.Context, sdkAppID, msgID, bridgeOrigin string) (*c2c.RevokeResp, int)
	QueryHistory(ctx context.Context, sdkAppID, convKey string, startSeq int64, limit int) ([]c2c.RoamMsg, bool, int)
}

// CallbackConfigurator 定义 Admin 动态调整租户回调配置的最小接口。
type CallbackConfigurator interface {
	SetAppConfig(sdkAppID string, c callback.AppCallbackConfig)
}

// ProfileAdmin 定义 Admin 写入资料的最小接口（由 S8 profile 领域实现并注入）。
type ProfileAdmin interface {
	SetProfileByAdmin(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
}

// BridgeRouteAdmin 定义迁移期灰度路由集合管理接口（由 bridge 领域实现并注入）。
type BridgeRouteAdmin interface {
	UpdateRoutes(ctx context.Context, sdkAppID string, add, remove []string) error
	IsSelfHosted(ctx context.Context, sdkAppID, userID string) (bool, error)
	ListSelfRoutes(ctx context.Context, sdkAppID string) ([]string, error)
}

// PushDeviceAdmin 定义 Admin 查询/解绑推送设备 Token 的最小接口（由 push 领域实现并注入）。
type PushDeviceAdmin interface {
	ListDevicesByAdmin(ctx context.Context, sdkAppID, userID string) (any, int)
	DeleteDeviceByAdmin(ctx context.Context, sdkAppID, userID, deviceID string) (any, int)
}

// ModerationAdmin 定义 Admin 审核策略/词库/命中查询的最小接口（由 moderation 领域实现并注入）。
type ModerationAdmin interface {
	UpsertStrategyByAdmin(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int)
	UpsertWordsByAdmin(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int)
	ListHitsByAdmin(ctx context.Context, sdkAppID, fromID string, limit int) (any, int)
	GetStrategyByAdmin(ctx context.Context, sdkAppID string) (any, int)
	ListWordsByAdmin(ctx context.Context, sdkAppID, afterWord string, limit int) (any, int)
}

// CampaignAdmin 定义 Admin 运营推送与用户标签的最小接口（由 push 领域实现并注入）。
type CampaignAdmin interface {
	SetUserTagsByAdmin(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	GetUserTagsByAdmin(ctx context.Context, sdkAppID, userID string) (any, int)
	CreateCampaignByAdmin(ctx context.Context, sdkAppID, adminUser string, body json.RawMessage) (any, int)
	GetCampaignByAdmin(ctx context.Context, sdkAppID, campaignID string) (any, int)
	ListCampaignsByAdmin(ctx context.Context, sdkAppID string, afterID int64, limit int) (any, int)
	TagStatsByAdmin(ctx context.Context, sdkAppID string) (any, int)
}

// Handler 提供 /v1/admin/* 的统一 HTTP 路由与 AdminSig 鉴权。
type Handler struct {
	cfg        *config.Config
	store      AccountStore
	auth       AuthInvalidator
	kicker     UserKicker
	c2cSvc     C2CAdmin
	cbCfg      CallbackConfigurator
	profiles   ProfileAdmin
	bridge     BridgeRouteAdmin
	push       PushDeviceAdmin
	moderation ModerationAdmin
	campaign   CampaignAdmin
	groups     GroupAdmin
	appCfg     AppConfigAdmin
	ops        *OpsStore
	presence   PresenceReader
	auditRec   *audit.Recorder
	auditStore *audit.Store
	log        *slog.Logger
	metrics    *metrics.Counters
}

// NewHandler 创建 Admin REST 处理器。
func NewHandler(
	cfg *config.Config,
	store AccountStore,
	authSvc AuthInvalidator,
	kicker UserKicker,
	c2cSvc C2CAdmin,
	cbCfg CallbackConfigurator,
	log *slog.Logger,
	m *metrics.Counters,
) *Handler {
	return &Handler{
		cfg:     cfg,
		store:   store,
		auth:    authSvc,
		kicker:  kicker,
		c2cSvc:  c2cSvc,
		cbCfg:   cbCfg,
		log:     log,
		metrics: m,
	}
}

// SetProfileAdmin 注入资料管理扩展处理器（S8）。
func (h *Handler) SetProfileAdmin(p ProfileAdmin) {
	h.profiles = p
}

// SetBridgeRouteAdmin 注入双轨桥接路由管理处理器。
func (h *Handler) SetBridgeRouteAdmin(b BridgeRouteAdmin) {
	h.bridge = b
}

// SetPushDeviceAdmin 注入推送设备管理处理器（S9b）。
func (h *Handler) SetPushDeviceAdmin(p PushDeviceAdmin) {
	h.push = p
}

// SetModerationAdmin 注入内容审核管理处理器（S11）。
func (h *Handler) SetModerationAdmin(m ModerationAdmin) {
	h.moderation = m
}

// SetCampaignAdmin 注入运营推送与用户标签管理处理器（S16）。
func (h *Handler) SetCampaignAdmin(c CampaignAdmin) {
	h.campaign = c
}

// ServeHTTP 统一执行 AdminSig 鉴权、Nonce 防重放后分发至各管理端点。
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxAdminBodyBytes+1))
	if err != nil {
		h.writeResp(w, http.StatusBadRequest, errcode.AuthInvalidParam, "read body failed", nil)
		return
	}
	if len(rawBody) > maxAdminBodyBytes {
		h.writeResp(w, http.StatusRequestEntityTooLarge, errcode.AuthInvalidParam, "body too large", nil)
		return
	}

	sdkAppID, ok := h.authenticate(r.Context(), w, r, rawBody)
	if !ok {
		return
	}

	relPath := strings.TrimPrefix(r.URL.Path, "/v1/admin")

	// S17 审计：写方法在响应完成后异步落审计日志（记录状态码与耗时，不阻塞请求路径）。
	start := time.Now()
	aw := &statusCaptureWriter{ResponseWriter: w, status: http.StatusOK}
	action := auditActionFor(r.Method, relPath)
	defer func() {
		if action == "" || h.auditRec == nil {
			return
		}
		result := audit.ResultOK
		if aw.status >= 400 {
			result = audit.ResultFailed
		}
		h.auditRec.Record(audit.Entry{
			SDKAppID:  sdkAppID,
			Domain:    audit.DomainAdmin,
			Operator:  strings.TrimSpace(r.Header.Get("X-Admin-User")),
			Action:    action,
			Target:    auditTargetFor(relPath, rawBody),
			IP:        audit.ClientIP(r),
			Result:    result,
			LatencyMS: time.Since(start).Milliseconds(),
		})
	}()
	w = aw

	switch {
	case r.Method == http.MethodPost && relPath == "/accounts/import":
		h.handleImportAccounts(w, r, sdkAppID, rawBody)
	case r.Method == http.MethodPost && relPath == "/accounts/invalidate":
		h.handleInvalidateAccount(w, r, sdkAppID, rawBody)
	case r.Method == http.MethodGet && strings.HasPrefix(relPath, "/accounts/"):
		userID := strings.TrimPrefix(relPath, "/accounts/")
		h.handleGetAccount(w, r, sdkAppID, userID)
	case r.Method == http.MethodPost && relPath == "/messages/c2c":
		h.handleSendC2C(w, r, sdkAppID, rawBody)
	case r.Method == http.MethodPost && relPath == "/messages/batch":
		h.handleBatchSendC2C(w, r, sdkAppID, rawBody)
	case r.Method == http.MethodPost && relPath == "/messages/revoke":
		h.handleRevokeMessage(w, r, sdkAppID, rawBody)
	case r.Method == http.MethodGet && relPath == "/messages/c2c":
		h.handleQueryC2CHistory(w, r, sdkAppID)
	case r.Method == http.MethodPost && relPath == "/messages/group":
		h.handleSendGroup(w, r, sdkAppID, rawBody)
	case r.Method == http.MethodGet && strings.HasPrefix(relPath, "/messages/group/"):
		groupID := strings.TrimPrefix(relPath, "/messages/group/")
		h.handleQueryGroupHistory(w, r, sdkAppID, groupID)
	case r.Method == http.MethodGet && relPath == "/groups":
		h.handleListGroups(w, r, sdkAppID)
	case r.Method == http.MethodPost && relPath == "/groups":
		h.handleCreateGroup(w, r, sdkAppID, rawBody)
	case r.Method == http.MethodGet && strings.HasPrefix(relPath, "/groups/") && strings.HasSuffix(relPath, "/members"):
		groupID := strings.TrimSuffix(strings.TrimPrefix(relPath, "/groups/"), "/members")
		h.handleListGroupMembers(w, r, sdkAppID, groupID)
	case r.Method == http.MethodPost && strings.HasPrefix(relPath, "/groups/") && strings.HasSuffix(relPath, "/members"):
		groupID := strings.TrimSuffix(strings.TrimPrefix(relPath, "/groups/"), "/members")
		h.handleMutateGroupMembers(w, r, sdkAppID, groupID, rawBody)
	case r.Method == http.MethodPost && strings.HasPrefix(relPath, "/groups/") && strings.HasSuffix(relPath, "/mute"):
		groupID := strings.TrimSuffix(strings.TrimPrefix(relPath, "/groups/"), "/mute")
		h.handleMuteGroupMember(w, r, sdkAppID, groupID, rawBody)
	case r.Method == http.MethodPost && strings.HasPrefix(relPath, "/groups/") && strings.HasSuffix(relPath, "/transfer"):
		groupID := strings.TrimSuffix(strings.TrimPrefix(relPath, "/groups/"), "/transfer")
		h.handleTransferGroup(w, r, sdkAppID, groupID, rawBody)
	case r.Method == http.MethodPost && strings.HasPrefix(relPath, "/groups/") && strings.HasSuffix(relPath, "/roles"):
		groupID := strings.TrimSuffix(strings.TrimPrefix(relPath, "/groups/"), "/roles")
		h.handleSetGroupRole(w, r, sdkAppID, groupID, rawBody)
	case r.Method == http.MethodDelete && strings.HasPrefix(relPath, "/groups/"):
		groupID := strings.TrimPrefix(relPath, "/groups/")
		h.handleDismissGroup(w, r, sdkAppID, groupID)
	case r.Method == http.MethodGet && strings.HasPrefix(relPath, "/groups/"):
		groupID := strings.TrimPrefix(relPath, "/groups/")
		h.handleGetGroup(w, r, sdkAppID, groupID)
	case r.Method == http.MethodGet && strings.HasPrefix(relPath, "/apps/") && strings.HasSuffix(relPath, "/config"):
		pathAppID := strings.TrimSuffix(strings.TrimPrefix(relPath, "/apps/"), "/config")
		h.handleGetAppConfig(w, r, sdkAppID, pathAppID)
	case r.Method == http.MethodPut && strings.HasPrefix(relPath, "/apps/") && strings.HasSuffix(relPath, "/config"):
		pathAppID := strings.TrimSuffix(strings.TrimPrefix(relPath, "/apps/"), "/config")
		h.handlePutAppConfig(w, r, sdkAppID, pathAppID, rawBody)
	case r.Method == http.MethodGet && strings.HasPrefix(relPath, "/apps/") && strings.HasSuffix(relPath, "/callback"):
		pathAppID := strings.TrimSuffix(strings.TrimPrefix(relPath, "/apps/"), "/callback")
		h.handleGetCallback(w, sdkAppID, pathAppID)
	case r.Method == http.MethodPut && strings.HasPrefix(relPath, "/apps/") && strings.HasSuffix(relPath, "/callback"):
		pathAppID := strings.TrimSuffix(strings.TrimPrefix(relPath, "/apps/"), "/callback")
		h.handleSetCallback(w, sdkAppID, pathAppID, rawBody)
	case r.Method == http.MethodPut && strings.HasPrefix(relPath, "/profiles/"):
		userID := strings.TrimPrefix(relPath, "/profiles/")
		h.handleSetProfile(w, r, sdkAppID, userID, rawBody)
	case r.Method == http.MethodPut && relPath == "/bridge/routes":
		h.handleUpdateBridgeRoutes(w, r, sdkAppID, rawBody)
	case r.Method == http.MethodGet && strings.HasPrefix(relPath, "/bridge/routes/"):
		userID := strings.TrimPrefix(relPath, "/bridge/routes/")
		h.handleGetBridgeRoute(w, r, sdkAppID, userID)
	case r.Method == http.MethodGet && relPath == "/push/devices":
		h.handleListPushDevices(w, r, sdkAppID)
	case r.Method == http.MethodDelete && strings.HasPrefix(relPath, "/push/devices/"):
		deviceID := strings.TrimPrefix(relPath, "/push/devices/")
		h.handleDeletePushDevice(w, r, sdkAppID, deviceID)
	case r.Method == http.MethodPut && strings.HasPrefix(relPath, "/users/") && strings.HasSuffix(relPath, "/tags"):
		userID := strings.TrimSuffix(strings.TrimPrefix(relPath, "/users/"), "/tags")
		h.handleSetUserTags(w, r, sdkAppID, userID, rawBody)
	case r.Method == http.MethodGet && strings.HasPrefix(relPath, "/users/") && strings.HasSuffix(relPath, "/tags"):
		userID := strings.TrimSuffix(strings.TrimPrefix(relPath, "/users/"), "/tags")
		h.handleGetUserTags(w, r, sdkAppID, userID)
	case r.Method == http.MethodPost && relPath == "/push/campaigns":
		h.handleCreateCampaign(w, r, sdkAppID, rawBody)
	case r.Method == http.MethodGet && strings.HasPrefix(relPath, "/push/campaigns/"):
		campaignID := strings.TrimPrefix(relPath, "/push/campaigns/")
		h.handleGetCampaign(w, r, sdkAppID, campaignID)
	case r.Method == http.MethodPost && relPath == "/moderation/strategies":
		h.handleUpsertModerationStrategy(w, r, sdkAppID, rawBody)
	case r.Method == http.MethodPost && relPath == "/moderation/words":
		h.handleUpsertModerationWords(w, r, sdkAppID, rawBody)
	case r.Method == http.MethodGet && relPath == "/moderation/hits":
		h.handleListModerationHits(w, r, sdkAppID)
	// S17 运维数据面
	case r.Method == http.MethodGet && relPath == "/accounts":
		h.handleListAccounts(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/presence":
		h.handlePresence(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/audit-logs":
		h.handleListAuditLogs(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/dashboard/summary":
		h.handleDashboardSummary(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/dashboard/trend":
		h.handleDashboardTrend(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/dashboard/platforms":
		h.handleDashboardPlatforms(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/dashboard/events":
		h.handleDashboardEvents(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/calls":
		h.handleListCalls(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/calls/stats":
		h.handleCallStats(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/moderation/strategies":
		h.handleGetModerationStrategy(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/moderation/words":
		h.handleListModerationWords(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/push/campaigns":
		h.handleListCampaigns(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/push/tags/stats":
		h.handleTagStats(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/bridge/routes":
		h.handleListBridgeRoutes(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/nodes":
		h.handleListNodes(w, r, sdkAppID)
	case r.Method == http.MethodGet && relPath == "/keys":
		h.handleListKeys(w, r, sdkAppID)
	default:
		h.writeResp(w, http.StatusNotFound, errcode.AuthUnknownCommand, "unknown admin endpoint", nil)
	}
}

// statusCaptureWriter 包装 ResponseWriter 以捕获最终状态码（供审计结果判定）。
type statusCaptureWriter struct {
	http.ResponseWriter
	status int
}

// WriteHeader 记录状态码后透传。
func (w *statusCaptureWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (h *Handler) authenticate(ctx context.Context, w http.ResponseWriter, r *http.Request, rawBody []byte) (string, bool) {
	sdkAppID := strings.TrimSpace(r.Header.Get("X-SDK-App-Id"))
	adminUser := strings.TrimSpace(r.Header.Get("X-Admin-User"))
	tsStr := strings.TrimSpace(r.Header.Get("X-Timestamp"))
	nonce := strings.TrimSpace(r.Header.Get("X-Nonce"))
	keyID := strings.TrimSpace(r.Header.Get("X-Key-Id"))
	sig := strings.TrimSpace(r.Header.Get("X-Admin-Sig"))

	if sdkAppID == "" || strings.Contains(sdkAppID, ":") || adminUser == "" || tsStr == "" || nonce == "" || sig == "" {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusUnauthorized, errcode.AuthInvalidParam, "missing admin auth headers", nil)
		return "", false
	}

	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusUnauthorized, errcode.AuthInvalidParam, "invalid timestamp", nil)
		return "", false
	}
	if math.Abs(float64(time.Now().UTC().Unix()-ts)) > h.cfg.Admin.MaxSkew.Seconds() {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusUnauthorized, errcode.AuthExpired, "timestamp skew exceeded", nil)
		return "", false
	}

	secret := h.resolveSecret(sdkAppID, keyID)
	if !VerifyRequest(secret, r.Method, r.URL.Path, r.URL.RawQuery, sdkAppID, adminUser, tsStr, nonce, rawBody, sig) {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusUnauthorized, errcode.AuthInvalidSig, "invalid admin signature", nil)
		return "", false
	}

	claimed, err := h.store.ClaimNonce(ctx, sdkAppID, nonce, h.cfg.Admin.NonceTTL)
	if err != nil {
		h.log.Error("admin claim nonce failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "internal error", nil)
		return "", false
	}
	if !claimed {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusUnauthorized, errcode.AuthInvalidSig, "replayed nonce", nil)
		return "", false
	}
	return sdkAppID, true
}

func (h *Handler) resolveSecret(sdkAppID, keyID string) string {
	if appSecrets, ok := h.cfg.Admin.Secrets[sdkAppID]; ok {
		if keyID != "" {
			if s, ok2 := appSecrets[keyID]; ok2 {
				return s
			}
		}
		for _, s := range appSecrets {
			if keyID == "" {
				return s
			}
		}
	}
	// 未单独配置 admin.secrets 时回退租户主密钥（兼容最小开发环境配置）
	if len(h.cfg.Admin.Secrets) == 0 {
		return h.cfg.Auth.Secrets[sdkAppID]
	}
	return ""
}

func (h *Handler) handleImportAccounts(w http.ResponseWriter, r *http.Request, sdkAppID string, rawBody []byte) {
	var req struct {
		UserIDs []string `json:"user_ids"`
	}
	if err := json.Unmarshal(rawBody, &req); err != nil || len(req.UserIDs) == 0 || len(req.UserIDs) > maxImportBatchSize {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.AuthInvalidParam, "invalid user_ids", nil)
		return
	}
	cleaned := make([]string, 0, len(req.UserIDs))
	for _, u := range req.UserIDs {
		u = strings.TrimSpace(u)
		if u == "" || strings.Contains(u, ":") {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.AuthInvalidParam, "invalid user_id", nil)
			return
		}
		cleaned = append(cleaned, u)
	}
	n, err := h.store.UpsertAccounts(r.Context(), sdkAppID, cleaned, time.Now().UTC())
	if err != nil {
		h.log.Error("admin import accounts failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "import failed", nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{"imported": n})
}

func (h *Handler) handleInvalidateAccount(w http.ResponseWriter, r *http.Request, sdkAppID string, rawBody []byte) {
	var req struct {
		UserID  string `json:"user_id"`
		Reason  string `json:"reason"`
		Disable bool   `json:"disable"`
	}
	if err := json.Unmarshal(rawBody, &req); err != nil || strings.TrimSpace(req.UserID) == "" || strings.Contains(req.UserID, ":") {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.AuthInvalidParam, "invalid user_id", nil)
		return
	}
	now := time.Now().UTC()
	// invalid_before 设为当前秒 + 1，使同秒或此前签发的旧 UserSig 立即失效。
	invalidBefore := now.Unix() + 1
	if err := h.auth.InvalidateAccount(r.Context(), sdkAppID, req.UserID, invalidBefore, 30*24*time.Hour); err != nil {
		h.log.Error("admin invalidate account failed", "sdk_app_id", sdkAppID, "user", req.UserID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "invalidate failed", nil)
		return
	}
	if req.Disable {
		if err := h.store.SetAccountStatus(r.Context(), sdkAppID, req.UserID, "disabled", now); err != nil {
			h.log.Warn("admin set account disabled failed", "sdk_app_id", sdkAppID, "user", req.UserID, "err", err)
		}
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "admin_invalidated"
	}
	kicked := 0
	if h.kicker != nil {
		kicked = h.kicker.KickUser(sdkAppID, req.UserID, reason)
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{
		"user_id":        req.UserID,
		"invalid_before": invalidBefore,
		"kicked":         kicked,
	})
}

func (h *Handler) handleGetAccount(w http.ResponseWriter, r *http.Request, sdkAppID, userID string) {
	if userID == "" || strings.Contains(userID, ":") || strings.Contains(userID, "/") {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.AuthInvalidParam, "invalid user_id", nil)
		return
	}
	acc, err := h.store.GetAccount(r.Context(), sdkAppID, userID)
	if err != nil {
		h.log.Error("admin get account failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "get account failed", nil)
		return
	}
	if acc == nil {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusNotFound, errcode.AuthInvalidParam, "account not found", nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", acc)
}

func (h *Handler) handleSendC2C(w http.ResponseWriter, r *http.Request, sdkAppID string, rawBody []byte) {
	var req struct {
		From               string         `json:"from"`
		To                 string         `json:"to"`
		Type               int            `json:"type"`
		Content            map[string]any `json:"content"`
		ClientMsgID        string         `json:"client_msg_id"`
		SkipBeforeCallback bool           `json:"skip_before_callback"`
		SkipBlacklist      bool           `json:"skip_blacklist"`
		SkipAccountCheck   bool           `json:"skip_account_check"`
	}
	if err := json.Unmarshal(rawBody, &req); err != nil || strings.TrimSpace(req.From) == "" || strings.Contains(req.From, ":") {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.C2CInvalidParam, "invalid send body", nil)
		return
	}
	if strings.TrimSpace(req.ClientMsgID) == "" {
		req.ClientMsgID = "adm_" + uuid.NewString()
	}
	resp, code := h.c2cSvc.SendSystem(r.Context(), sdkAppID, req.From, c2c.SendReq{
		To:          req.To,
		Type:        req.Type,
		Content:     req.Content,
		ClientMsgID: req.ClientMsgID,
	}, c2c.SystemSendOptions{
		SkipBlacklist:      req.SkipBlacklist,
		SkipAccountCheck:   req.SkipAccountCheck,
		SkipBeforeCallback: req.SkipBeforeCallback,
	})
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleBatchSendC2C(w http.ResponseWriter, r *http.Request, sdkAppID string, rawBody []byte) {
	var req struct {
		From               string         `json:"from"`
		ToList             []string       `json:"to_list"`
		Type               int            `json:"type"`
		Content            map[string]any `json:"content"`
		ClientMsgPrefix    string         `json:"client_msg_prefix"`
		SkipBeforeCallback bool           `json:"skip_before_callback"`
		SkipBlacklist      bool           `json:"skip_blacklist"`
		SkipAccountCheck   bool           `json:"skip_account_check"`
	}
	if err := json.Unmarshal(rawBody, &req); err != nil || req.From == "" || len(req.ToList) == 0 || len(req.ToList) > maxBatchSendSize {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.C2CInvalidParam, "invalid batch send body", nil)
		return
	}
	prefix := strings.TrimSpace(req.ClientMsgPrefix)
	if prefix == "" {
		prefix = "admb_" + uuid.NewString()
	}
	type itemRes struct {
		To    string `json:"to"`
		Code  int    `json:"code"`
		MsgID string `json:"msg_id,omitempty"`
	}
	results := make([]itemRes, 0, len(req.ToList))
	for _, to := range req.ToList {
		resp, code := h.c2cSvc.SendSystem(r.Context(), sdkAppID, req.From, c2c.SendReq{
			To:          to,
			Type:        req.Type,
			Content:     req.Content,
			ClientMsgID: prefix + "_" + to,
		}, c2c.SystemSendOptions{
			SkipBlacklist:      req.SkipBlacklist,
			SkipAccountCheck:   req.SkipAccountCheck,
			SkipBeforeCallback: req.SkipBeforeCallback,
		})
		ir := itemRes{To: to, Code: code}
		if resp != nil {
			ir.MsgID = resp.MsgID
		}
		results = append(results, ir)
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{"results": results})
}

func (h *Handler) handleRevokeMessage(w http.ResponseWriter, r *http.Request, sdkAppID string, rawBody []byte) {
	var req struct {
		MsgID    string `json:"msg_id"`
		ChatType string `json:"chat_type"` // c2c | group；空则先 C2C 再 group
	}
	if err := json.Unmarshal(rawBody, &req); err != nil || strings.TrimSpace(req.MsgID) == "" {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.C2CInvalidParam, "invalid msg_id", nil)
		return
	}
	msgID := strings.TrimSpace(req.MsgID)
	chatType := strings.ToLower(strings.TrimSpace(req.ChatType))

	tryC2C := chatType == "" || chatType == "c2c"
	tryGroup := chatType == "" || chatType == "group"

	if tryC2C {
		resp, code := h.c2cSvc.ForceRevoke(r.Context(), sdkAppID, msgID, "")
		if code == errcode.OK {
			h.metrics.AdminReqOK.Add(1)
			h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
			return
		}
		if chatType == "c2c" || code != errcode.C2CMsgNotFound {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, code, errcode.Message(code), nil)
			return
		}
	}
	if tryGroup && h.groups != nil {
		resp, code := h.groups.ForceRevoke(r.Context(), sdkAppID, msgID)
		h.writeGroupResp(w, resp, code)
		return
	}
	h.metrics.AdminReqFail.Add(1)
	h.writeResp(w, http.StatusBadRequest, errcode.C2CMsgNotFound, errcode.Message(errcode.C2CMsgNotFound), nil)
}

func (h *Handler) handleQueryC2CHistory(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	q := r.URL.Query()
	convKey := strings.TrimSpace(q.Get("conv_key"))
	if convKey == "" {
		fromID := strings.TrimSpace(q.Get("from_id"))
		toID := strings.TrimSpace(q.Get("to_id"))
		if fromID == "" || toID == "" || strings.Contains(fromID, ":") || strings.Contains(toID, ":") {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.C2CInvalidParam, "conv_key or from_id+to_id required", nil)
			return
		}
		convKey = c2c.ConvKey(fromID, toID)
	}
	var startSeq int64
	if s := q.Get("start_seq"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v < 0 {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.C2CInvalidParam, "invalid start_seq", nil)
			return
		}
		startSeq = v
	}
	limit := 20
	if l := q.Get("limit"); l != "" {
		v, err := strconv.Atoi(l)
		if err != nil || v <= 0 {
			h.metrics.AdminReqFail.Add(1)
			h.writeResp(w, http.StatusBadRequest, errcode.C2CInvalidParam, "invalid limit", nil)
			return
		}
		limit = v
	}
	msgs, hasMore, code := h.c2cSvc.QueryHistory(r.Context(), sdkAppID, convKey, startSeq, limit)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{
		"conv_key": convKey,
		"messages": msgs,
		"has_more": hasMore,
	})
}

func (h *Handler) handleSetCallback(w http.ResponseWriter, sdkAppID, pathAppID string, rawBody []byte) {
	// 租户一致性校验：防止跨租户修改回调配置
	if pathAppID != sdkAppID {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusForbidden, errcode.AuthUnauthorized, "sdk_app_id mismatch", nil)
		return
	}
	var req struct {
		URL       string   `json:"url"`
		Secret    string   `json:"secret"`
		KeyID     string   `json:"key_id"`
		Events    []string `json:"events"`
		TimeoutMS int      `json:"timeout_ms"`
		FailOpen  *bool    `json:"fail_open"`
		RetryMax  *int     `json:"retry_max"`
	}
	if err := json.Unmarshal(rawBody, &req); err != nil {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.AuthInvalidParam, "invalid callback config", nil)
		return
	}
	failOpen := h.cfg.Callback.FailOpen
	if req.FailOpen != nil {
		failOpen = *req.FailOpen
	}
	retryMax := h.cfg.Callback.RetryMax
	if req.RetryMax != nil {
		retryMax = *req.RetryMax
	}
	timeout := h.cfg.Callback.Timeout
	if req.TimeoutMS > 0 {
		timeout = time.Duration(req.TimeoutMS) * time.Millisecond
	}
	if h.cbCfg != nil {
		// 管理端回读的 secret 为脱敏值（****后缀），约定提交空 secret 表示保留现值，
		// 避免脱敏回读-保存回路把真实密钥覆盖掉。
		secret := req.Secret
		if secret == "" {
			if reader, ok := h.cbCfg.(CallbackReader); ok {
				secret = reader.GetAppConfig(sdkAppID).Secret
			}
		}
		h.cbCfg.SetAppConfig(sdkAppID, callback.AppCallbackConfig{
			URL:      strings.TrimSpace(req.URL),
			Secret:   secret,
			KeyID:    strings.TrimSpace(req.KeyID),
			Events:   req.Events,
			Timeout:  timeout,
			FailOpen: failOpen,
			RetryMax: retryMax,
		})
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{"sdk_app_id": sdkAppID})
}

func (h *Handler) handleSetProfile(w http.ResponseWriter, r *http.Request, sdkAppID, userID string, rawBody []byte) {
	if h.profiles == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "profile admin not configured", nil)
		return
	}
	resp, code := h.profiles.SetProfileByAdmin(r.Context(), sdkAppID, userID, rawBody)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleUpdateBridgeRoutes(w http.ResponseWriter, r *http.Request, sdkAppID string, rawBody []byte) {
	if h.bridge == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "bridge not configured", nil)
		return
	}
	var req struct {
		Add    []string `json:"add"`
		Remove []string `json:"remove"`
	}
	if err := json.Unmarshal(rawBody, &req); err != nil {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusBadRequest, errcode.AuthInvalidParam, "invalid route payload", nil)
		return
	}
	if err := h.bridge.UpdateRoutes(r.Context(), sdkAppID, req.Add, req.Remove); err != nil {
		h.log.Error("admin update bridge routes failed", "sdk_app_id", sdkAppID, "err", err)
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "update routes failed", nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{
		"added":   len(req.Add),
		"removed": len(req.Remove),
	})
}

func (h *Handler) handleGetBridgeRoute(w http.ResponseWriter, r *http.Request, sdkAppID, userID string) {
	if h.bridge == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "bridge not configured", nil)
		return
	}
	self, err := h.bridge.IsSelfHosted(r.Context(), sdkAppID, userID)
	if err != nil {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "query route failed", nil)
		return
	}
	provider := "tencent"
	if self {
		provider = "self"
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{
		"user_id":  userID,
		"provider": provider,
	})
}

func (h *Handler) handleListPushDevices(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if h.push == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "push admin not configured", nil)
		return
	}
	userID := strings.TrimSpace(r.URL.Query().Get("user_id"))
	resp, code := h.push.ListDevicesByAdmin(r.Context(), sdkAppID, userID)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		status := http.StatusBadRequest
		if code == errcode.Internal {
			status = http.StatusInternalServerError
		}
		h.writeResp(w, status, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleDeletePushDevice(w http.ResponseWriter, r *http.Request, sdkAppID, deviceID string) {
	if h.push == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "push admin not configured", nil)
		return
	}
	userID := strings.TrimSpace(r.URL.Query().Get("user_id"))
	resp, code := h.push.DeleteDeviceByAdmin(r.Context(), sdkAppID, userID, deviceID)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		status := http.StatusBadRequest
		switch code {
		case errcode.PushDeviceNotFound:
			status = http.StatusNotFound
		case errcode.Internal:
			status = http.StatusInternalServerError
		}
		h.writeResp(w, status, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleUpsertModerationStrategy(w http.ResponseWriter, r *http.Request, sdkAppID string, rawBody []byte) {
	if h.moderation == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "moderation admin not configured", nil)
		return
	}
	resp, code := h.moderation.UpsertStrategyByAdmin(r.Context(), sdkAppID, rawBody)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		status := http.StatusBadRequest
		if code == errcode.Internal {
			status = http.StatusInternalServerError
		}
		h.writeResp(w, status, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleUpsertModerationWords(w http.ResponseWriter, r *http.Request, sdkAppID string, rawBody []byte) {
	if h.moderation == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "moderation admin not configured", nil)
		return
	}
	resp, code := h.moderation.UpsertWordsByAdmin(r.Context(), sdkAppID, rawBody)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		status := http.StatusBadRequest
		if code == errcode.Internal {
			status = http.StatusInternalServerError
		}
		h.writeResp(w, status, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleListModerationHits(w http.ResponseWriter, r *http.Request, sdkAppID string) {
	if h.moderation == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "moderation admin not configured", nil)
		return
	}
	fromID := strings.TrimSpace(r.URL.Query().Get("from_id"))
	limit := 50
	if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	resp, code := h.moderation.ListHitsByAdmin(r.Context(), sdkAppID, fromID, limit)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		status := http.StatusBadRequest
		if code == errcode.Internal {
			status = http.StatusInternalServerError
		}
		h.writeResp(w, status, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleSetUserTags(w http.ResponseWriter, r *http.Request, sdkAppID, userID string, rawBody []byte) {
	if h.campaign == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "campaign admin not configured", nil)
		return
	}
	resp, code := h.campaign.SetUserTagsByAdmin(r.Context(), sdkAppID, userID, rawBody)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		status := http.StatusBadRequest
		if code == errcode.Internal {
			status = http.StatusInternalServerError
		}
		h.writeResp(w, status, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleGetUserTags(w http.ResponseWriter, r *http.Request, sdkAppID, userID string) {
	if h.campaign == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "campaign admin not configured", nil)
		return
	}
	resp, code := h.campaign.GetUserTagsByAdmin(r.Context(), sdkAppID, userID)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		status := http.StatusBadRequest
		if code == errcode.Internal {
			status = http.StatusInternalServerError
		}
		h.writeResp(w, status, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleCreateCampaign(w http.ResponseWriter, r *http.Request, sdkAppID string, rawBody []byte) {
	if h.campaign == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "campaign admin not configured", nil)
		return
	}
	adminUser := strings.TrimSpace(r.Header.Get("X-Admin-User"))
	resp, code := h.campaign.CreateCampaignByAdmin(r.Context(), sdkAppID, adminUser, rawBody)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		status := http.StatusBadRequest
		switch code {
		case errcode.Internal:
			status = http.StatusInternalServerError
		case errcode.PushCampaignDisabled:
			status = http.StatusServiceUnavailable
		}
		h.writeResp(w, status, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) handleGetCampaign(w http.ResponseWriter, r *http.Request, sdkAppID, campaignID string) {
	if h.campaign == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "campaign admin not configured", nil)
		return
	}
	resp, code := h.campaign.GetCampaignByAdmin(r.Context(), sdkAppID, campaignID)
	if code != errcode.OK {
		h.metrics.AdminReqFail.Add(1)
		status := http.StatusBadRequest
		if code == errcode.PushCampaignNotFound {
			status = http.StatusNotFound
		} else if code == errcode.Internal {
			status = http.StatusInternalServerError
		}
		h.writeResp(w, status, code, errcode.Message(code), nil)
		return
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", resp)
}

func (h *Handler) writeResp(w http.ResponseWriter, status, code int, msg string, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code": code,
		"msg":  msg,
		"data": data,
	})
}
