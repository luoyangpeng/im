package mq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"im/internal/config"
	"im/internal/pkg/metrics"
)

// RedisStreams 基于 Redis Streams + 消费组实现 Broker。
type RedisStreams struct {
	rdb     *redis.Client
	cfg     config.MQConfig
	log     *slog.Logger
	metrics *metrics.Counters
}

// NewRedisStreams 创建 Redis Streams Broker。
func NewRedisStreams(rdb *redis.Client, cfg config.MQConfig, log *slog.Logger, m *metrics.Counters) *RedisStreams {
	return &RedisStreams{rdb: rdb, cfg: cfg, log: log, metrics: m}
}

func (b *RedisStreams) streamKey(topic string) string {
	return "mq:" + topic
}

func (b *RedisStreams) dlqKey(topic string) string {
	return "mq:" + topic + ".dlq"
}

// Publish 将信封写入对应 Stream（带近似 MAXLEN）。
func (b *RedisStreams) Publish(ctx context.Context, env Envelope) error {
	if strings.TrimSpace(env.Topic) == "" {
		return fmt.Errorf("mq publish: empty topic")
	}
	if strings.TrimSpace(env.SDKAppID) == "" {
		return fmt.Errorf("mq publish: empty sdk_app_id")
	}
	if env.TraceID == "" {
		env.TraceID = fmt.Sprintf("t_%d", time.Now().UTC().UnixNano())
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("mq marshal envelope: %w", err)
	}
	args := &redis.XAddArgs{
		Stream: b.streamKey(env.Topic),
		Values: map[string]any{"envelope": string(raw)},
	}
	if b.cfg.Maxlen > 0 {
		args.MaxLen = b.cfg.Maxlen
		args.Approx = true
	}
	if err := b.rdb.XAdd(ctx, args).Err(); err != nil {
		return fmt.Errorf("mq xadd %s: %w", env.Topic, err)
	}
	if b.metrics != nil {
		b.metrics.MQPublishOK.Add(1)
	}
	return nil
}

// Consume 创建消费组并循环拉取消息，失败时指数退避重入队，超限写入 DLQ。
func (b *RedisStreams) Consume(ctx context.Context, topic, group, consumer string, h Handler) error {
	stream := b.streamKey(topic)
	if err := b.ensureGroup(ctx, stream, group); err != nil {
		return err
	}
	block := b.cfg.Block
	if block <= 0 {
		block = 2 * time.Second
	}
	count := b.cfg.ReadCount
	if count <= 0 {
		count = 16
	}
	retryMax := b.cfg.RetryMax
	if retryMax < 0 {
		retryMax = 3
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		streams, err := b.rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    group,
			Consumer: consumer,
			Streams:  []string{stream, ">"},
			Count:    count,
			Block:    block,
		}).Result()
		if err != nil {
			if errors.Is(err, redis.Nil) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				continue
			}
			// 短暂故障后重试读，避免 worker 直接退出。
			b.log.Warn("mq xreadgroup failed", "topic", topic, "group", group, "err", err)
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
			continue
		}
		for _, xs := range streams {
			for _, msg := range xs.Messages {
				if err := b.handleOne(ctx, topic, stream, group, msg, retryMax, h); err != nil {
					b.log.Warn("mq handle message failed", "topic", topic, "id", msg.ID, "err", err)
				}
			}
		}
	}
}

func (b *RedisStreams) handleOne(ctx context.Context, topic, stream, group string, msg redis.XMessage, retryMax int, h Handler) error {
	raw, _ := msg.Values["envelope"].(string)
	var env Envelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		_ = b.rdb.XAck(ctx, stream, group, msg.ID).Err()
		if b.metrics != nil {
			b.metrics.MQConsumeFail.Add(1)
		}
		return fmt.Errorf("decode envelope: %w", err)
	}
	if env.Topic == "" {
		env.Topic = topic
	}

	err := h(ctx, env)
	if err == nil {
		if ackErr := b.rdb.XAck(ctx, stream, group, msg.ID).Err(); ackErr != nil {
			return fmt.Errorf("xack: %w", ackErr)
		}
		if b.metrics != nil {
			b.metrics.MQConsumeOK.Add(1)
		}
		return nil
	}

	if env.Retry >= retryMax {
		if dlqErr := b.toDLQ(ctx, env, err); dlqErr != nil {
			b.log.Error("mq dlq write failed", "topic", topic, "err", dlqErr)
		} else if b.metrics != nil {
			b.metrics.MQDLQ.Add(1)
		}
		_ = b.rdb.XAck(ctx, stream, group, msg.ID).Err()
		if b.metrics != nil {
			b.metrics.MQConsumeFail.Add(1)
		}
		return nil
	}

	backoff := 200 * time.Millisecond
	for i := 0; i < env.Retry; i++ {
		backoff *= 2
	}
	timer := time.NewTimer(backoff)
	select {
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	case <-timer.C:
	}

	requeue := env
	requeue.Retry = env.Retry + 1
	if pubErr := b.Publish(ctx, requeue); pubErr != nil {
		if b.metrics != nil {
			b.metrics.MQConsumeFail.Add(1)
		}
		return fmt.Errorf("requeue: %w", pubErr)
	}
	_ = b.rdb.XAck(ctx, stream, group, msg.ID).Err()
	if b.metrics != nil {
		b.metrics.MQRetry.Add(1)
	}
	return nil
}

func (b *RedisStreams) toDLQ(ctx context.Context, env Envelope, cause error) error {
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	args := &redis.XAddArgs{
		Stream: b.dlqKey(env.Topic),
		Values: map[string]any{
			"envelope":  string(raw),
			"error":     cause.Error(),
			"failed_at": time.Now().UTC().Format(time.RFC3339Nano),
		},
	}
	if b.cfg.Maxlen > 0 {
		args.MaxLen = b.cfg.Maxlen
		args.Approx = true
	}
	return b.rdb.XAdd(ctx, args).Err()
}

func (b *RedisStreams) ensureGroup(ctx context.Context, stream, group string) error {
	err := b.rdb.XGroupCreateMkStream(ctx, stream, group, "0").Err()
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "BUSYGROUP") {
		return nil
	}
	return fmt.Errorf("create consumer group: %w", err)
}

// Close 释放 Broker 持有资源（Redis 客户端由外部管理，此处为空操作）。
func (b *RedisStreams) Close() error {
	return nil
}
