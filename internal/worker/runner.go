// Package worker 实现 S9c/S11/S15/S16 MQ 消费者：im.msg.push、im.callback、im.msg.audit、im.desk.bot 与 im.push.campaign。
package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"

	"im/internal/config"
	"im/internal/mq"
	"im/internal/pkg/metrics"
	"im/internal/push"
)

// OnlinePusher 定义本机/同进程下行推送接口（由 gateway.Server 实现）。
type OnlinePusher interface {
	PushToUserExcept(sdkAppID, userID, excludeConnID, cmd, pushID string, body any) int
}

// OfflineDeviceSource 定义按用户列举推送设备的最小接口。
type OfflineDeviceSource interface {
	ListOfflineDevices(ctx context.Context, sdkAppID, userID string) ([]push.OfflineDevice, error)
}

// CallbackDeliverer 定义异步回调 HTTP 投递接口（由 callback.Dispatcher 实现）。
type CallbackDeliverer interface {
	DeliverAsyncEvent(ctx context.Context, sdkAppID, event string, data map[string]any) error
}

// AuditHandler 定义异步内容审核消费接口（由 moderation.Service 实现）。
type AuditHandler interface {
	HandleAudit(ctx context.Context, env mq.Envelope) error
}

// DeskBotHandler 定义 Desk Bot 消费接口（由 desk.Service 实现）。
type DeskBotHandler interface {
	HandleBot(ctx context.Context, env mq.Envelope) error
}

// CampaignHandler 定义运营推送消费接口（由 push.Service 实现）。
type CampaignHandler interface {
	HandleCampaign(ctx context.Context, env mq.Envelope) error
}

// Runner 编排 push / callback / audit / desk-bot / campaign 消费循环。
type Runner struct {
	cfg      *config.Config
	broker   mq.Broker
	pusher   OnlinePusher
	devices  OfflineDeviceSource
	callback CallbackDeliverer
	audit    AuditHandler
	deskBot  DeskBotHandler
	campaign CampaignHandler
	log      *slog.Logger
	metrics  *metrics.Counters
	wg       sync.WaitGroup
}

// New 创建 Worker Runner。
func New(
	cfg *config.Config,
	broker mq.Broker,
	pusher OnlinePusher,
	devices OfflineDeviceSource,
	cb CallbackDeliverer,
	log *slog.Logger,
	m *metrics.Counters,
) *Runner {
	return &Runner{
		cfg:      cfg,
		broker:   broker,
		pusher:   pusher,
		devices:  devices,
		callback: cb,
		log:      log,
		metrics:  m,
	}
}

// SetAuditHandler 注入内容审核消费者（S11；可为空则跳过 audit topic）。
func (r *Runner) SetAuditHandler(h AuditHandler) {
	r.audit = h
}

// SetDeskBotHandler 注入 Desk Bot 消费者（S15；可为空则跳过 desk bot topic）。
func (r *Runner) SetDeskBotHandler(h DeskBotHandler) {
	r.deskBot = h
}

// SetCampaignHandler 注入运营推送消费者（S16；可为空则跳过 campaign topic）。
func (r *Runner) SetCampaignHandler(h CampaignHandler) {
	r.campaign = h
}

// Start 启动 push / callback /（可选）audit / desk-bot / campaign 消费协程。
func (r *Runner) Start(ctx context.Context) {
	n := 2
	if r.audit != nil {
		n++
	}
	if r.deskBot != nil {
		n++
	}
	if r.campaign != nil {
		n++
	}
	r.wg.Add(n)
	go func() {
		defer r.wg.Done()
		topic := r.cfg.MQ.TopicMsgPush
		if topic == "" {
			topic = mq.TopicMsgPush
		}
		err := r.broker.Consume(ctx, topic, r.cfg.Worker.GroupPush, r.cfg.Worker.ConsumerPush, r.handleMsgPush)
		if err != nil && ctx.Err() == nil {
			r.log.Error("push consumer exited", "err", err)
		}
	}()
	go func() {
		defer r.wg.Done()
		topic := r.cfg.MQ.TopicCallback
		if topic == "" {
			topic = mq.TopicCallback
		}
		err := r.broker.Consume(ctx, topic, r.cfg.Worker.GroupCallback, r.cfg.Worker.ConsumerCallback, r.handleCallback)
		if err != nil && ctx.Err() == nil {
			r.log.Error("callback consumer exited", "err", err)
		}
	}()
	if r.audit != nil {
		go func() {
			defer r.wg.Done()
			topic := r.cfg.MQ.TopicMsgAudit
			if topic == "" {
				topic = mq.TopicMsgAudit
			}
			group := r.cfg.Worker.GroupAudit
			if group == "" {
				group = "cg-audit"
			}
			consumer := r.cfg.Worker.ConsumerAudit
			if consumer == "" {
				consumer = "audit-1"
			}
			err := r.broker.Consume(ctx, topic, group, consumer, r.handleAudit)
			if err != nil && ctx.Err() == nil {
				r.log.Error("audit consumer exited", "err", err)
			}
		}()
	}
	if r.deskBot != nil {
		go func() {
			defer r.wg.Done()
			topic := r.cfg.MQ.TopicDeskBot
			if topic == "" {
				topic = mq.TopicDeskBot
			}
			group := r.cfg.Worker.GroupDeskBot
			if group == "" {
				group = "cg-desk-bot"
			}
			consumer := r.cfg.Worker.ConsumerDeskBot
			if consumer == "" {
				consumer = "desk-bot-1"
			}
			err := r.broker.Consume(ctx, topic, group, consumer, r.handleDeskBot)
			if err != nil && ctx.Err() == nil {
				r.log.Error("desk bot consumer exited", "err", err)
			}
		}()
	}
	if r.campaign != nil {
		go func() {
			defer r.wg.Done()
			topic := r.cfg.MQ.TopicPushCampaign
			if topic == "" {
				topic = mq.TopicPushCampaign
			}
			group := r.cfg.Worker.GroupCampaign
			if group == "" {
				group = "cg-campaign"
			}
			consumer := r.cfg.Worker.ConsumerCampaign
			if consumer == "" {
				consumer = "campaign-1"
			}
			err := r.broker.Consume(ctx, topic, group, consumer, r.handleCampaign)
			if err != nil && ctx.Err() == nil {
				r.log.Error("campaign consumer exited", "err", err)
			}
		}()
	}
}

// Wait 等待消费协程退出。
func (r *Runner) Wait() {
	r.wg.Wait()
}

func (r *Runner) handleMsgPush(ctx context.Context, env mq.Envelope) error {
	var p mq.MsgPushPayload
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return fmt.Errorf("decode msg push payload: %w", err)
	}
	if p.Cmd == "" || len(p.Targets) == 0 {
		return fmt.Errorf("invalid msg push payload")
	}
	var body any
	if len(p.Body) > 0 {
		if err := json.Unmarshal(p.Body, &body); err != nil {
			return fmt.Errorf("decode push body: %w", err)
		}
	}
	for _, t := range p.Targets {
		if t.UserID == "" {
			continue
		}
		pushed := 0
		if r.pusher != nil {
			pushed = r.pusher.PushToUserExcept(env.SDKAppID, t.UserID, t.ExcludeConnID, p.Cmd, p.PushID, body)
		}
		if pushed == 0 {
			r.offlineStub(ctx, env.SDKAppID, t.UserID, p.Cmd)
		}
	}
	return nil
}

func (r *Runner) offlineStub(ctx context.Context, sdkAppID, userID, cmd string) {
	if r.devices == nil {
		return
	}
	devs, err := r.devices.ListOfflineDevices(ctx, sdkAppID, userID)
	if err != nil {
		r.log.Warn("list offline devices failed", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		return
	}
	for i := range devs {
		d := devs[i]
		r.log.Info("offline push stub",
			"sdk_app_id", sdkAppID,
			"user", userID,
			"cmd", cmd,
			"device_id", d.DeviceID,
			"platform", d.Platform,
			"vendor", d.Vendor,
			"token_tail", d.TokenTail,
		)
		if r.metrics != nil {
			r.metrics.OfflinePushStub.Add(1)
		}
	}
}

func (r *Runner) handleCallback(ctx context.Context, env mq.Envelope) error {
	if r.callback == nil {
		return fmt.Errorf("callback deliverer not configured")
	}
	var p mq.CallbackPayload
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return fmt.Errorf("decode callback payload: %w", err)
	}
	if p.Event == "" {
		return fmt.Errorf("empty callback event")
	}
	return r.callback.DeliverAsyncEvent(ctx, env.SDKAppID, p.Event, p.Data)
}

func (r *Runner) handleAudit(ctx context.Context, env mq.Envelope) error {
	if r.audit == nil {
		return fmt.Errorf("audit handler not configured")
	}
	return r.audit.HandleAudit(ctx, env)
}

func (r *Runner) handleDeskBot(ctx context.Context, env mq.Envelope) error {
	if r.deskBot == nil {
		return fmt.Errorf("desk bot handler not configured")
	}
	return r.deskBot.HandleBot(ctx, env)
}

func (r *Runner) handleCampaign(ctx context.Context, env mq.Envelope) error {
	if r.campaign == nil {
		return fmt.Errorf("campaign handler not configured")
	}
	return r.campaign.HandleCampaign(ctx, env)
}
