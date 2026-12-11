package desk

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

	"im/internal/admin"
	"im/internal/audit"
	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

const maxDeskBodyBytes = 1 * 1024 * 1024

// NonceStore 定义 AdminSig Nonce 防重放最小接口。
type NonceStore interface {
	ClaimNonce(ctx context.Context, sdkAppID, nonce string, ttl time.Duration) (bool, error)
}

// Handler 提供 /v1/desk/* HTTP 路由（AdminSig 鉴权）。
type Handler struct {
	cfg      *config.Config
	svc      *Service
	nonces   NonceStore
	auditRec *audit.Recorder
	log      *slog.Logger
	metrics  *metrics.Counters
}

// NewHandler 创建 Desk REST 处理器。
func NewHandler(cfg *config.Config, svc *Service, nonces NonceStore, log *slog.Logger, m *metrics.Counters) *Handler {
	return &Handler{cfg: cfg, svc: svc, nonces: nonces, log: log, metrics: m}
}

// SetAuditRecorder 注入操作审计写入器（S17：写方法异步落审计日志）。
func (h *Handler) SetAuditRecorder(r *audit.Recorder) {
	h.auditRec = r
}

// deskAuditActionFor 将 Desk 写请求映射为审计动作标识；非写请求返回空串（不落审计）。
func deskAuditActionFor(method, relPath string) string {
	if method != http.MethodPost && method != http.MethodPut && method != http.MethodDelete {
		return ""
	}
	switch {
	case relPath == "/skill_groups":
		return "desk.skill_group_upsert"
	case relPath == "/agents":
		return "desk.agent_upsert"
	case relPath == "/sessions":
		return "desk.session_create"
	case strings.HasPrefix(relPath, "/sessions/") && strings.HasSuffix(relPath, "/assign"):
		return "desk.session_assign"
	case strings.HasPrefix(relPath, "/sessions/") && strings.HasSuffix(relPath, "/reply"):
		return "desk.session_reply"
	case relPath == "/agent/presence":
		return "desk.agent_presence"
	case relPath == "/bots":
		return "desk.bot_upsert"
	case relPath == "/knowledge":
		return "desk.knowledge_upsert"
	}
	return ""
}

// deskAuditTargetFor 提取 Desk 操作目标（会话 ID 或 body 中的业务 ID）。
func deskAuditTargetFor(relPath string, rawBody []byte) string {
	if strings.HasPrefix(relPath, "/sessions/") {
		rest := strings.TrimPrefix(relPath, "/sessions/")
		if i := strings.IndexByte(rest, '/'); i > 0 {
			return rest[:i]
		}
		return rest
	}
	var body map[string]any
	if err := json.Unmarshal(rawBody, &body); err == nil {
		for _, k := range []string{"session_id", "agent_id", "skill_group_id", "bot_id", "user_id"} {
			if v, ok := body[k].(string); ok && v != "" {
				return v
			}
		}
	}
	return ""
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

// ServeHTTP 统一鉴权后分发 Desk 管理/坐席端点。
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxDeskBodyBytes+1))
	if err != nil {
		h.writeResp(w, http.StatusBadRequest, errcode.AuthInvalidParam, "read body failed", nil)
		return
	}
	if len(rawBody) > maxDeskBodyBytes {
		h.writeResp(w, http.StatusRequestEntityTooLarge, errcode.AuthInvalidParam, "body too large", nil)
		return
	}
	sdkAppID, ok := h.authenticate(r.Context(), w, r, rawBody)
	if !ok {
		return
	}
	if !h.cfg.Desk.Enabled {
		h.writeResp(w, http.StatusOK, errcode.DeskDisabled, errcode.Message(errcode.DeskDisabled), nil)
		return
	}

	relPath := strings.TrimPrefix(r.URL.Path, "/v1/desk")
	relPath = strings.TrimSuffix(relPath, "/")
	if relPath == "" {
		relPath = "/"
	}

	// S17 审计：写方法在响应完成后异步落审计日志（不阻塞请求路径）。
	start := time.Now()
	aw := &statusCaptureWriter{ResponseWriter: w, status: http.StatusOK}
	auditAction := deskAuditActionFor(r.Method, relPath)
	defer func() {
		if auditAction == "" || h.auditRec == nil {
			return
		}
		result := audit.ResultOK
		if aw.status >= 400 {
			result = audit.ResultFailed
		}
		h.auditRec.Record(audit.Entry{
			SDKAppID:  sdkAppID,
			Domain:    audit.DomainDesk,
			Operator:  strings.TrimSpace(r.Header.Get("X-Admin-User")),
			Action:    auditAction,
			Target:    deskAuditTargetFor(relPath, rawBody),
			IP:        audit.ClientIP(r),
			Result:    result,
			LatencyMS: time.Since(start).Milliseconds(),
		})
	}()
	w = aw

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	switch {
	case r.Method == http.MethodPost && relPath == "/skill_groups":
		body, code := h.svc.UpsertSkillGroup(ctx, sdkAppID, rawBody)
		h.writeBiz(w, code, body)
	case r.Method == http.MethodPost && relPath == "/agents":
		body, code := h.svc.UpsertAgent(ctx, sdkAppID, rawBody)
		h.writeBiz(w, code, body)
	case r.Method == http.MethodPost && relPath == "/sessions":
		body, code := h.svc.CreateSessionAdmin(ctx, sdkAppID, rawBody)
		h.writeBiz(w, code, body)
	case r.Method == http.MethodGet && relPath == "/sessions":
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		body, code := h.svc.ListSessions(ctx, sdkAppID, q.Get("user_id"), q.Get("agent_id"), q.Get("state"), limit)
		h.writeBiz(w, code, body)
	case r.Method == http.MethodPost && strings.HasPrefix(relPath, "/sessions/") && strings.HasSuffix(relPath, "/assign"):
		sid := strings.TrimSuffix(strings.TrimPrefix(relPath, "/sessions/"), "/assign")
		body, code := h.svc.AssignSession(ctx, sdkAppID, sid, rawBody)
		h.writeBiz(w, code, body)
	case r.Method == http.MethodPost && strings.HasPrefix(relPath, "/sessions/") && strings.HasSuffix(relPath, "/reply"):
		sid := strings.TrimSuffix(strings.TrimPrefix(relPath, "/sessions/"), "/reply")
		body, code := h.svc.ReplySession(ctx, sdkAppID, sid, rawBody)
		h.writeBiz(w, code, body)
	case r.Method == http.MethodGet && relPath == "/agent/queue":
		body, code := h.svc.AgentQueue(ctx, sdkAppID, r.URL.Query().Get("agent_id"))
		h.writeBiz(w, code, body)
	case r.Method == http.MethodPut && relPath == "/agent/presence":
		body, code := h.svc.SetAgentPresence(ctx, sdkAppID, rawBody)
		h.writeBiz(w, code, body)
	case r.Method == http.MethodPost && relPath == "/bots":
		body, code := h.svc.UpsertBot(ctx, sdkAppID, rawBody)
		h.writeBiz(w, code, body)
	case r.Method == http.MethodGet && relPath == "/bots":
		body, code := h.svc.GetBots(ctx, sdkAppID, r.URL.Query().Get("bot_id"))
		h.writeBiz(w, code, body)
	case r.Method == http.MethodPost && relPath == "/knowledge":
		body, code := h.svc.UpsertKnowledge(ctx, sdkAppID, rawBody)
		h.writeBiz(w, code, body)
	case r.Method == http.MethodGet && relPath == "/knowledge":
		body, code := h.svc.ListKnowledge(ctx, sdkAppID, r.URL.Query().Get("bot_id"))
		h.writeBiz(w, code, body)
	default:
		h.writeResp(w, http.StatusNotFound, errcode.AuthUnknownCommand, "unknown desk endpoint", nil)
	}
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
	if !admin.VerifyRequest(secret, r.Method, r.URL.Path, r.URL.RawQuery, sdkAppID, adminUser, tsStr, nonce, rawBody, sig) {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusUnauthorized, errcode.AuthInvalidSig, "invalid admin signature", nil)
		return "", false
	}
	claimed, err := h.nonces.ClaimNonce(ctx, sdkAppID, nonce, h.cfg.Admin.NonceTTL)
	if err != nil {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusInternalServerError, errcode.Internal, "nonce store failed", nil)
		return "", false
	}
	if !claimed {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusUnauthorized, errcode.AuthInvalidSig, "nonce replayed", nil)
		return "", false
	}
	return sdkAppID, true
}

func (h *Handler) resolveSecret(sdkAppID, keyID string) string {
	keys := h.cfg.Admin.Secrets[sdkAppID]
	if len(keys) == 0 {
		return ""
	}
	if keyID != "" {
		if s, ok := keys[keyID]; ok {
			return s
		}
		return ""
	}
	for _, s := range keys {
		return s
	}
	return ""
}

func (h *Handler) writeBiz(w http.ResponseWriter, code int, body any) {
	status := http.StatusOK
	if code == errcode.Internal {
		status = http.StatusInternalServerError
	}
	if code == errcode.OK {
		h.metrics.AdminReqOK.Add(1)
	} else {
		h.metrics.AdminReqFail.Add(1)
	}
	h.writeResp(w, status, code, errcode.Message(code), body)
}

func (h *Handler) writeResp(w http.ResponseWriter, httpStatus, code int, msg string, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code": code,
		"msg":  msg,
		"body": body,
	})
}
