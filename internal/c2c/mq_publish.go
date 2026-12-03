package c2c

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"im/internal/mq"
)

// MQMsgPushPublisher 将单聊推送任务发布到 im.msg.push。
type MQMsgPushPublisher struct {
	Broker mq.Broker
	Topic  string
}

// PublishMsgPush 实现 MsgPushPublisher。
func (p *MQMsgPushPublisher) PublishMsgPush(ctx context.Context, sdkAppID, pushID, cmd string, targets []MsgPushTarget, body any) error {
	if p == nil || p.Broker == nil {
		return fmt.Errorf("msg push publisher not configured")
	}
	bodyRaw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("marshal push body: %w", err)
	}
	mqTargets := make([]mq.PushTarget, 0, len(targets))
	for _, t := range targets {
		if t.UserID == "" {
			continue
		}
		mqTargets = append(mqTargets, mq.PushTarget{UserID: t.UserID, ExcludeConnID: t.ExcludeConnID})
	}
	payload, err := json.Marshal(mq.MsgPushPayload{
		Cmd:     cmd,
		PushID:  pushID,
		Targets: mqTargets,
		Body:    bodyRaw,
	})
	if err != nil {
		return fmt.Errorf("marshal msg push payload: %w", err)
	}
	topic := p.Topic
	if topic == "" {
		topic = mq.TopicMsgPush
	}
	return p.Broker.Publish(ctx, mq.Envelope{
		Topic:    topic,
		SDKAppID: sdkAppID,
		TraceID:  uuid.NewString(),
		Payload:  payload,
	})
}
