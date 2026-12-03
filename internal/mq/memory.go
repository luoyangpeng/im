package mq

import (
	"context"
	"sync"
)

// MemoryBroker 为单测用的进程内 Broker（不持久化）。
type MemoryBroker struct {
	mu    sync.Mutex
	topic map[string][]Envelope
	dlq   map[string][]Envelope
}

// NewMemoryBroker 创建内存 Broker。
func NewMemoryBroker() *MemoryBroker {
	return &MemoryBroker{
		topic: make(map[string][]Envelope),
		dlq:   make(map[string][]Envelope),
	}
}

// Publish 将消息追加到内存队列。
func (b *MemoryBroker) Publish(_ context.Context, env Envelope) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	cp := env
	if len(env.Payload) > 0 {
		cp.Payload = append([]byte(nil), env.Payload...)
	}
	b.topic[env.Topic] = append(b.topic[env.Topic], cp)
	return nil
}

// Pop 弹出指定 topic 的全部消息（测试辅助）。
func (b *MemoryBroker) Pop(topic string) []Envelope {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.topic[topic]
	b.topic[topic] = nil
	return out
}

// Consume 顺序处理当前积压消息（测试辅助，非阻塞循环）。
func (b *MemoryBroker) Consume(ctx context.Context, topic, _, _ string, h Handler) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		b.mu.Lock()
		var env Envelope
		ok := false
		if len(b.topic[topic]) > 0 {
			env = b.topic[topic][0]
			b.topic[topic] = b.topic[topic][1:]
			ok = true
		}
		b.mu.Unlock()
		if !ok {
			return nil
		}
		if err := h(ctx, env); err != nil {
			return err
		}
	}
}

// Close 空操作。
func (b *MemoryBroker) Close() error { return nil }
