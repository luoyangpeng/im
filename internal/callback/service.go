// Package callback 实现发前同步回调（BeforeSendMsg）与发后异步事件回调（AfterSendMsg 等），
// 支持 HMAC-SHA256 签名、超时控制、fail-open/fail-close；异步事件优先走 MQ，失败入 DLQ。
package callback

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"im/internal/c2c"
	"im/internal/config"
	"im/internal/mq"
	"im/internal/pkg/metrics"
)

const (
	// EventBeforeSendMsg 表示单聊发前同步回调事件名。
	EventBeforeSendMsg = "BeforeSendMsg"
	// EventAfterSendMsg 表示单聊发后异步回调事件名。
	EventAfterSendMsg = "AfterSendMsg"
	// EventAfterProfileChanged 表示资料变更异步回调事件名。
	EventAfterProfileChanged = "AfterProfileChanged"
	// EventAfterFriendAdd 表示好友建立异步回调事件名。
	EventAfterFriendAdd = "AfterFriendAdd"

	asyncQueueSize = 1024
)

// AppCallbackConfig 表示单个租户的回调订阅配置，支持通过 Admin REST 热更新。
type AppCallbackConfig struct {
	URL      string        `json:"url"`
	Secret   string        `json:"secret"`
	KeyID    string        `json:"key_id"`
	Events   []string      `json:"events"`
	Timeout  time.Duration `json:"timeout"`
	FailOpen bool          `json:"fail_open"`
	RetryMax int           `json:"retry_max"`
}

func (c AppCallbackConfig) hasEvent(ev string) bool {
	if c.URL == "" {
		return false
	}
	if len(c.Events) == 0 {
		return true
	}
	for _, item := range c.Events {
		if item == ev {
			return true
		}
	}
	return false
}

type asyncTask struct {
	sdkAppID string
	event    string
	data     map[string]any
}

// Publisher 定义异步回调投递到 MQ 的最小接口。
type Publisher interface {
	Publish(ctx context.Context, env mq.Envelope) error
}

// Dispatcher 编排同步与异步第三方业务回调。
type Dispatcher struct {
	cfg     *config.Config
	client  *http.Client
	log     *slog.Logger
	metrics *metrics.Counters
	broker  Publisher

	mu      sync.RWMutex
	appCfgs map[string]AppCallbackConfig // 受 mu 保护：sdk_app_id -> 覆盖配置

	queue chan asyncTask
	wg    sync.WaitGroup
}

// New 创建回调分发器；调用 Start 启动异步重试工作协程（仅 MQ 关闭时），停机时取消 ctx 并 Wait。
func New(cfg *config.Config, log *slog.Logger, m *metrics.Counters) *Dispatcher {
	return &Dispatcher{
		cfg:     cfg,
		client:  &http.Client{},
		log:     log,
		metrics: m,
		appCfgs: make(map[string]AppCallbackConfig),
		queue:   make(chan asyncTask, asyncQueueSize),
	}
}

// SetBroker 注入 MQ 发布器；注入后异步事件走 MQ，不再使用进程内队列。
func (d *Dispatcher) SetBroker(p Publisher) {
	d.broker = p
}

// Start 启动后台异步回调发送协程；MQ 启用时为空操作（由 worker 消费）。
func (d *Dispatcher) Start(ctx context.Context) {
	if d.broker != nil && d.cfg.MQ.Enabled {
		return
	}
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case task := <-d.queue:
				d.deliverAsync(ctx, task)
			}
		}
	}()
}

// Wait 等待后台异步回调协程优雅退出。
func (d *Dispatcher) Wait() {
	d.wg.Wait()
}

// SetAppConfig 更新指定租户的回调订阅配置（供 Admin REST 调用）。
func (d *Dispatcher) SetAppConfig(sdkAppID string, c AppCallbackConfig) {
	if c.Timeout <= 0 {
		c.Timeout = d.cfg.Callback.Timeout
	}
	if c.KeyID == "" {
		c.KeyID = d.cfg.Callback.KeyID
	}
	if c.RetryMax < 0 {
		c.RetryMax = d.cfg.Callback.RetryMax
	}
	d.mu.Lock()
	d.appCfgs[sdkAppID] = c
	d.mu.Unlock()
}

// GetAppConfig 返回指定租户当前生效的回调配置（未单独覆盖时回退全局配置）。
func (d *Dispatcher) GetAppConfig(sdkAppID string) AppCallbackConfig {
	d.mu.RLock()
	c, ok := d.appCfgs[sdkAppID]
	d.mu.RUnlock()
	if ok {
		return c
	}
	return AppCallbackConfig{
		URL:      d.cfg.Callback.URL,
		Secret:   d.cfg.Callback.Secret,
		KeyID:    d.cfg.Callback.KeyID,
		Events:   d.cfg.Callback.Events,
		Timeout:  d.cfg.Callback.Timeout,
		FailOpen: d.cfg.Callback.FailOpen,
		RetryMax: d.cfg.Callback.RetryMax,
	}
}

// SignPayload 按协议约定计算回调请求签名：HMAC-SHA256(secret, timestamp + "." + reqID + "." + rawBody)。
func SignPayload(secret, timestamp, reqID string, rawBody []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp))
	_, _ = mac.Write([]byte("."))
	_, _ = mac.Write([]byte(reqID))
	_, _ = mac.Write([]byte("."))
	_, _ = mac.Write(rawBody)
	return hex.EncodeToString(mac.Sum(nil))
}

type beforeResp struct {
	Action          string         `json:"action"`
	ErrorCode       int            `json:"error_code"`
	ErrorInfo       string         `json:"error_info"`
	ModifiedContent map[string]any `json:"modified_content"`
}

// BeforeSendC2C 实现 c2c.BeforeSendHook：同步调用业务方发前回调。
func (d *Dispatcher) BeforeSendC2C(ctx context.Context, sdkAppID, fromID, toID string, msgType int, content map[string]any) (*c2c.BeforeSendDecision, error) {
	ac := d.GetAppConfig(sdkAppID)
	if !ac.hasEvent(EventBeforeSendMsg) {
		return nil, nil
	}

	data := map[string]any{
		"from":      fromID,
		"to":        toID,
		"chat_type": "c2c",
		"msg_type":  msgType,
		"content":   content,
	}
	reqCtx, cancel := context.WithTimeout(ctx, ac.Timeout)
	defer cancel()

	respBody, err := d.post(reqCtx, ac, sdkAppID, EventBeforeSendMsg, data)
	if err != nil {
		d.metrics.CallbackBeforeFail.Add(1)
		return nil, err
	}
	var out beforeResp
	if err := json.Unmarshal(respBody, &out); err != nil {
		d.metrics.CallbackBeforeFail.Add(1)
		return nil, fmt.Errorf("decode before-send response: %w", err)
	}
	action := strings.ToLower(strings.TrimSpace(out.Action))
	if action == "" {
		action = "pass"
	}
	if action == "reject" {
		d.metrics.CallbackBeforeReject.Add(1)
	} else {
		d.metrics.CallbackBeforeOK.Add(1)
	}
	return &c2c.BeforeSendDecision{
		Action:          action,
		ModifiedContent: out.ModifiedContent,
	}, nil
}

// OnC2CAfterSend 实现 c2c.AfterSendHook：将发后事件投递至 MQ 或进程内异步队列。
func (d *Dispatcher) OnC2CAfterSend(_ context.Context, ev c2c.AfterSendEvent) {
	d.Enqueue(ev.SDKAppID, EventAfterSendMsg, map[string]any{
		"msg_id":        ev.MsgID,
		"client_msg_id": ev.ClientMsgID,
		"from":          ev.FromID,
		"to":            ev.ToID,
		"chat_type":     "c2c",
		"msg_seq":       ev.MsgSeq,
		"msg_type":      ev.MsgType,
		"content":       ev.Content,
		"created_at":    ev.CreatedAt,
	})
}

// Enqueue 将任意业务事件投递至 MQ（优先）或进程内异步队列；队列满时丢弃并告警。
func (d *Dispatcher) Enqueue(sdkAppID, event string, data map[string]any) {
	ac := d.GetAppConfig(sdkAppID)
	if !ac.hasEvent(event) {
		return
	}
	if d.broker != nil && d.cfg.MQ.Enabled {
		payload, err := json.Marshal(mq.CallbackPayload{Event: event, Data: data})
		if err != nil {
			d.metrics.CallbackAfterFail.Add(1)
			d.log.Warn("callback marshal mq payload failed", "sdk_app_id", sdkAppID, "event", event, "err", err)
			return
		}
		topic := d.cfg.MQ.TopicCallback
		if topic == "" {
			topic = mq.TopicCallback
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := d.broker.Publish(ctx, mq.Envelope{
			Topic:    topic,
			SDKAppID: sdkAppID,
			TraceID:  uuid.NewString(),
			Payload:  payload,
		}); err != nil {
			d.metrics.CallbackAfterFail.Add(1)
			d.log.Warn("callback mq publish failed", "sdk_app_id", sdkAppID, "event", event, "err", err)
		}
		return
	}
	select {
	case d.queue <- asyncTask{sdkAppID: sdkAppID, event: event, data: data}:
	default:
		d.metrics.CallbackAfterFail.Add(1)
		d.log.Warn("callback async queue full, dropped", "sdk_app_id", sdkAppID, "event", event)
	}
}

// DeliverAsyncEvent 供 Worker 消费 im.callback：单次 HTTP 投递（重试由 MQ 层负责）。
func (d *Dispatcher) DeliverAsyncEvent(ctx context.Context, sdkAppID, event string, data map[string]any) error {
	ac := d.GetAppConfig(sdkAppID)
	if !ac.hasEvent(event) {
		return nil
	}
	reqCtx, cancel := context.WithTimeout(ctx, ac.Timeout)
	defer cancel()
	_, err := d.post(reqCtx, ac, sdkAppID, event, data)
	if err != nil {
		d.metrics.CallbackAfterFail.Add(1)
		return err
	}
	d.metrics.CallbackAfterOK.Add(1)
	return nil
}

func (d *Dispatcher) deliverAsync(ctx context.Context, task asyncTask) {
	ac := d.GetAppConfig(task.sdkAppID)
	if !ac.hasEvent(task.event) {
		return
	}
	attempts := ac.RetryMax + 1
	if attempts < 1 {
		attempts = 1
	}
	backoff := 200 * time.Millisecond
	for i := 0; i < attempts; i++ {
		reqCtx, cancel := context.WithTimeout(ctx, ac.Timeout)
		_, err := d.post(reqCtx, ac, task.sdkAppID, task.event, task.data)
		cancel()
		if err == nil {
			d.metrics.CallbackAfterOK.Add(1)
			return
		}
		if i == attempts-1 {
			d.metrics.CallbackAfterFail.Add(1)
			d.log.Warn("callback async failed after retries",
				"sdk_app_id", task.sdkAppID, "event", task.event, "attempts", attempts, "err", err)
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

func (d *Dispatcher) post(ctx context.Context, ac AppCallbackConfig, sdkAppID, event string, data map[string]any) ([]byte, error) {
	now := time.Now().UTC()
	payload := map[string]any{
		"sdk_app_id": sdkAppID,
		"event":      event,
		"event_time": now.Unix(),
		"data":       data,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal callback payload: %w", err)
	}
	reqID := uuid.NewString()
	ts := strconv.FormatInt(now.Unix(), 10)
	sig := SignPayload(ac.Secret, ts, reqID, raw)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ac.URL, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("new callback request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-IM-Event", event)
	req.Header.Set("X-IM-Request-Id", reqID)
	req.Header.Set("X-IM-Timestamp", ts)
	req.Header.Set("X-IM-Key-Id", ac.KeyID)
	req.Header.Set("X-IM-Signature", sig)

	resp, err := d.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do callback request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return nil, fmt.Errorf("read callback body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("callback status %d", resp.StatusCode)
	}
	return body, nil
}
