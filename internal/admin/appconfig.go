package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"im/internal/callback"
	"im/internal/pkg/errcode"
)

// AppConfigAdmin 定义 Admin 应用配置读写的最小接口。
type AppConfigAdmin interface {
	GetByAdmin(ctx context.Context, sdkAppID string) (any, int)
	PutByAdmin(ctx context.Context, sdkAppID string, body json.RawMessage) (any, int)
}

// CallbackReader 定义回读租户回调配置的最小接口。
type CallbackReader interface {
	GetAppConfig(sdkAppID string) callback.AppCallbackConfig
}

// SetAppConfigAdmin 注入应用配置管理处理器。
func (h *Handler) SetAppConfigAdmin(a AppConfigAdmin) {
	h.appCfg = a
}

func (h *Handler) handleGetAppConfig(w http.ResponseWriter, r *http.Request, sdkAppID, pathAppID string) {
	if pathAppID != sdkAppID {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusForbidden, errcode.AuthUnauthorized, "sdk_app_id mismatch", nil)
		return
	}
	if h.appCfg == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "app config admin not configured", nil)
		return
	}
	resp, code := h.appCfg.GetByAdmin(r.Context(), sdkAppID)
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

func (h *Handler) handlePutAppConfig(w http.ResponseWriter, r *http.Request, sdkAppID, pathAppID string, rawBody []byte) {
	if pathAppID != sdkAppID {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusForbidden, errcode.AuthUnauthorized, "sdk_app_id mismatch", nil)
		return
	}
	if h.appCfg == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "app config admin not configured", nil)
		return
	}
	resp, code := h.appCfg.PutByAdmin(r.Context(), sdkAppID, rawBody)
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

func (h *Handler) handleGetCallback(w http.ResponseWriter, sdkAppID, pathAppID string) {
	if pathAppID != sdkAppID {
		h.metrics.AdminReqFail.Add(1)
		h.writeResp(w, http.StatusForbidden, errcode.AuthUnauthorized, "sdk_app_id mismatch", nil)
		return
	}
	reader, ok := h.cbCfg.(CallbackReader)
	if !ok || h.cbCfg == nil {
		h.writeResp(w, http.StatusNotImplemented, errcode.Internal, "callback reader not configured", nil)
		return
	}
	ac := reader.GetAppConfig(sdkAppID)
	failMode := "closed"
	if ac.FailOpen {
		failMode = "open"
	}
	h.metrics.AdminReqOK.Add(1)
	h.writeResp(w, http.StatusOK, errcode.OK, "ok", map[string]any{
		"sdk_app_id": sdkAppID,
		"url":        ac.URL,
		"key_id":     ac.KeyID,
		"secret":     maskSecret(ac.Secret),
		"events":     ac.Events,
		"timeout_ms": int(ac.Timeout.Milliseconds()),
		"fail_open":  ac.FailOpen,
		"fail_mode":  failMode,
		"retry_max":  ac.RetryMax,
	})
}

func maskSecret(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if len(s) <= 4 {
		return "****"
	}
	return "****" + s[len(s)-4:]
}
