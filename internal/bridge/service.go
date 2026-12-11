package bridge

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"im/internal/c2c"
	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
	"im/internal/tencentim"
)

// C2CDeliverer 定义桥接层向自建单聊投递与撤回消息的最小接口。
type C2CDeliverer interface {
	SendSystem(ctx context.Context, sdkAppID, fromID string, req c2c.SendReq, opts c2c.SystemSendOptions) (*c2c.SendResp, int)
	ForceRevoke(ctx context.Context, sdkAppID, msgID, bridgeOrigin string) (*c2c.RevokeResp, int)
}

// TencentSender 定义桥接层向腾讯云 IM 发送与撤回单聊消息的最小接口。
type TencentSender interface {
	SendC2C(ctx context.Context, req tencentim.SendC2CReq) (*tencentim.SendC2CResp, error)
	WithdrawC2C(ctx context.Context, fromAccount, toAccount, msgKey string) error
}

type outboundTask struct {
	kind     string // "send" | "revoke"
	sendEv   c2c.AfterSendEvent
	revokeEv c2c.AfterRevokeEvent
}

// Service 编排腾讯云 IM 与自建 IM 之间的双向消息/撤回桥接与防环逻辑。
type Service struct {
	cfg     *config.Config
	store   BridgeStore
	c2cSvc  C2CDeliverer
	tx      TencentSender
	log     *slog.Logger
	metrics *metrics.Counters

	queue chan outboundTask
	wg    sync.WaitGroup
}

// New 创建双轨桥接服务实例。
func New(
	cfg *config.Config,
	store BridgeStore,
	c2cSvc C2CDeliverer,
	tx TencentSender,
	log *slog.Logger,
	m *metrics.Counters,
) *Service {
	return &Service{
		cfg:     cfg,
		store:   store,
		c2cSvc:  c2cSvc,
		tx:      tx,
		log:     log,
		metrics: m,
		queue:   make(chan outboundTask, asyncBridgeBufCap),
	}
}

// Start 启动自建 -> 腾讯异步桥接消费协程，响应 ctx.Done() 优雅退出。
func (s *Service) Start(ctx context.Context) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case task := <-s.queue:
				s.processOutbound(ctx, task)
			}
		}
	}()
}

// Wait 等待异步桥接协程退出。
func (s *Service) Wait() {
	s.wg.Wait()
}

// UpdateRoutes 实现 admin.BridgeRouteAdmin：批量增删已切自建的用户集合。
func (s *Service) UpdateRoutes(ctx context.Context, sdkAppID string, add, remove []string) error {
	return s.store.UpdateRoutes(ctx, sdkAppID, add, remove)
}

// IsSelfHosted 实现 admin.BridgeRouteAdmin：查询用户当前路由是否已切自建。
func (s *Service) IsSelfHosted(ctx context.Context, sdkAppID, userID string) (bool, error) {
	return s.store.IsSelfHosted(ctx, sdkAppID, userID)
}

// ListSelfRoutes 实现 admin.BridgeRouteAdmin：列出全部已切自建的用户（S17）。
func (s *Service) ListSelfRoutes(ctx context.Context, sdkAppID string) ([]string, error) {
	return s.store.ListSelfRoutes(ctx, sdkAppID)
}

// OnC2CAfterSend 实现 c2c.AfterSendHook：将发往老版腾讯端用户的自建消息异步桥接至腾讯云。
func (s *Service) OnC2CAfterSend(_ context.Context, ev c2c.AfterSendEvent) {
	if !s.cfg.Bridge.Enabled || s.tx == nil {
		return
	}
	// 防死循环：源自腾讯云桥接写入自建的消息严禁再次回流腾讯。
	if ev.BridgeOrigin == bridgeOriginTx {
		return
	}
	select {
	case s.queue <- outboundTask{kind: "send", sendEv: ev}:
	default:
		s.metrics.BridgeSelfToTxFail.Add(1)
		s.log.Warn("bridge outbound queue full, dropped send", "sdk_app_id", ev.SDKAppID, "msg_id", ev.MsgID)
	}
}

// OnC2CAfterRevoke 实现 c2c.AfterRevokeHook：将自建端撤回同步至腾讯云老版用户。
func (s *Service) OnC2CAfterRevoke(_ context.Context, ev c2c.AfterRevokeEvent) {
	if !s.cfg.Bridge.Enabled || s.tx == nil {
		return
	}
	if ev.BridgeOrigin == bridgeOriginTx {
		return
	}
	select {
	case s.queue <- outboundTask{kind: "revoke", revokeEv: ev}:
	default:
		s.metrics.BridgeSelfToTxFail.Add(1)
		s.log.Warn("bridge outbound queue full, dropped revoke", "sdk_app_id", ev.SDKAppID, "msg_id", ev.MsgID)
	}
}

func (s *Service) processOutbound(ctx context.Context, task outboundTask) {
	switch task.kind {
	case "send":
		s.forwardSelfToTencent(ctx, task.sendEv)
	case "revoke":
		s.forwardRevokeSelfToTencent(ctx, task.revokeEv)
	}
}

func (s *Service) forwardSelfToTencent(ctx context.Context, ev c2c.AfterSendEvent) {
	rCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	toSelf, err := s.store.IsSelfHosted(rCtx, ev.SDKAppID, ev.ToID)
	cancel()
	if err != nil {
		s.metrics.BridgeSelfToTxFail.Add(1)
		s.log.Warn("bridge check receiver route failed", "sdk_app_id", ev.SDKAppID, "to", ev.ToID, "err", err)
		return
	}
	if toSelf {
		// 接收方已在自建 IM，无需桥接至腾讯云。
		return
	}

	elems := tencentim.ConvertSelfToTxMsgBody(ev.MsgType, ev.Content)
	customTag, _ := json.Marshal(map[string]string{txCustomTagKey: bridgeOriginSelf})
	req := tencentim.SendC2CReq{
		FromAccount:     ev.FromID,
		ToAccount:       ev.ToID,
		MsgBody:         elems,
		CloudCustomData: string(customTag),
		SyncOther:       2, // 仅投递给接收方，不回写发送方
	}

	backoff := 200 * time.Millisecond
	for attempt := 0; attempt < 3; attempt++ {
		sCtx, sCancel := context.WithTimeout(ctx, 8*time.Second)
		resp, err := s.tx.SendC2C(sCtx, req)
		sCancel()
		if err == nil {
			s.metrics.BridgeSelfToTxOK.Add(1)
			if resp != nil && resp.MsgKey != "" {
				mCtx, mCancel := context.WithTimeout(ctx, 2*time.Second)
				_ = s.store.SaveMsgMapping(mCtx, ev.SDKAppID, resp.MsgKey, ev.MsgID, s.cfg.Bridge.MsgMapTTL)
				mCancel()
			}
			return
		}
		if attempt == 2 {
			s.metrics.BridgeSelfToTxFail.Add(1)
			s.log.Warn("bridge self->tencent send failed",
				"sdk_app_id", ev.SDKAppID, "from", ev.FromID, "to", ev.ToID, "msg_id", ev.MsgID, "err", err)
			return
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			backoff *= 2
		}
	}
}

func (s *Service) forwardRevokeSelfToTencent(ctx context.Context, ev c2c.AfterRevokeEvent) {
	mCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	txKey, err := s.store.GetTxMsgKey(mCtx, ev.SDKAppID, ev.MsgID)
	cancel()
	if err != nil || txKey == "" {
		return
	}
	wCtx, wCancel := context.WithTimeout(ctx, 8*time.Second)
	err = s.tx.WithdrawC2C(wCtx, ev.FromID, ev.ToID, txKey)
	wCancel()
	if err != nil {
		s.metrics.BridgeSelfToTxFail.Add(1)
		s.log.Warn("bridge self->tencent withdraw failed",
			"sdk_app_id", ev.SDKAppID, "msg_id", ev.MsgID, "tx_msg_key", txKey, "err", err)
		return
	}
	s.metrics.BridgeSelfToTxOK.Add(1)
}

// ServeTencentCallback 处理腾讯云 IM 发后/撤回 HTTP 回调（POST /v1/bridge/tencent/callback），
// 将发往已切自建用户的消息防环转投至自建 IM。
func (s *Service) ServeTencentCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeTxResp(w, http.StatusMethodNotAllowed, 1, "method not allowed")
		return
	}
	if s.cfg.Bridge.CallbackToken != "" && r.URL.Query().Get("token") != s.cfg.Bridge.CallbackToken {
		writeTxResp(w, http.StatusUnauthorized, 1, "invalid token")
		return
	}
	if s.cfg.Bridge.TencentSDKAppID != "" && r.URL.Query().Get("SdkAppid") != "" && r.URL.Query().Get("SdkAppid") != s.cfg.Bridge.TencentSDKAppID {
		writeTxResp(w, http.StatusForbidden, 1, "sdkappid mismatch")
		return
	}

	raw, err := io.ReadAll(io.LimitReader(r.Body, 512*1024))
	if err != nil {
		writeTxResp(w, http.StatusBadRequest, 1, "read body failed")
		return
	}
	var cb struct {
		CallbackCommand string              `json:"CallbackCommand"`
		FromAccount     string              `json:"From_Account"`
		ToAccount       string              `json:"To_Account"`
		MsgKey          string              `json:"MsgKey"`
		CloudCustomData string              `json:"CloudCustomData"`
		MsgBody         []tencentim.MsgElem `json:"MsgBody"`
	}
	if err := json.Unmarshal(raw, &cb); err != nil {
		writeTxResp(w, http.StatusBadRequest, 1, "invalid json")
		return
	}

	sdkAppID := s.cfg.Bridge.SDKAppID
	if sdkAppID == "" {
		sdkAppID = "10001"
	}

	switch cb.CallbackCommand {
	case "C2C.CallbackAfterSendMsg":
		// 防环检查：若是自建桥接投递过去的，立即返回成功不再回流。
		if isBridgeFromSelf(cb.CloudCustomData) {
			writeTxResp(w, http.StatusOK, 0, "ok")
			return
		}
		toSelf, err := s.store.IsSelfHosted(r.Context(), sdkAppID, cb.ToAccount)
		if err != nil {
			s.metrics.BridgeTxToSelfFail.Add(1)
			s.log.Error("bridge tx->self route check failed", "sdk_app_id", sdkAppID, "to", cb.ToAccount, "err", err)
			writeTxResp(w, http.StatusOK, 0, "ok")
			return
		}
		if !toSelf {
			writeTxResp(w, http.StatusOK, 0, "ok")
			return
		}
		msgType, content, err := tencentim.ConvertTxMsgBodyToSelf(cb.MsgBody)
		if err != nil {
			s.metrics.BridgeTxToSelfFail.Add(1)
			writeTxResp(w, http.StatusOK, 0, "ok")
			return
		}
		clientMsgID := "tx_b_" + strings.ReplaceAll(cb.MsgKey, ":", "_")
		if len(clientMsgID) > 120 {
			clientMsgID = clientMsgID[:120]
		}
		resp, code := s.c2cSvc.SendSystem(r.Context(), sdkAppID, cb.FromAccount, c2c.SendReq{
			To:          cb.ToAccount,
			Type:        msgType,
			Content:     content,
			ClientMsgID: clientMsgID,
		}, c2c.SystemSendOptions{
			SkipBeforeCallback: true,
			BridgeOrigin:       bridgeOriginTx,
		})
		if code != errcode.OK {
			s.metrics.BridgeTxToSelfFail.Add(1)
			s.log.Warn("bridge tx->self send failed", "sdk_app_id", sdkAppID, "from", cb.FromAccount, "to", cb.ToAccount, "code", code)
		} else {
			s.metrics.BridgeTxToSelfOK.Add(1)
			if resp != nil && cb.MsgKey != "" {
				_ = s.store.SaveMsgMapping(r.Context(), sdkAppID, cb.MsgKey, resp.MsgID, s.cfg.Bridge.MsgMapTTL)
			}
		}

	case "C2C.CallbackAfterMsgWithDraw":
		selfMsgID, err := s.store.GetSelfMsgID(r.Context(), sdkAppID, cb.MsgKey)
		if err == nil && selfMsgID != "" {
			if _, code := s.c2cSvc.ForceRevoke(r.Context(), sdkAppID, selfMsgID, bridgeOriginTx); code == errcode.OK {
				s.metrics.BridgeTxToSelfOK.Add(1)
			} else {
				s.metrics.BridgeTxToSelfFail.Add(1)
			}
		}
	}

	// 按腾讯云回调约定始终返回 ActionStatus=OK 避免影响老版用户正常发消息。
	writeTxResp(w, http.StatusOK, 0, "ok")
}

func isBridgeFromSelf(cloudCustomData string) bool {
	if strings.TrimSpace(cloudCustomData) == "" {
		return false
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(cloudCustomData), &m); err != nil {
		return false
	}
	v, _ := m[txCustomTagKey].(string)
	return v == bridgeOriginSelf
}

func writeTxResp(w http.ResponseWriter, httpStatus, errCode int, info string) {
	status := "OK"
	if errCode != 0 {
		status = "FAIL"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ActionStatus": status,
		"ErrorCode":    errCode,
		"ErrorInfo":    info,
	})
}
