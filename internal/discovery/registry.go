// Package discovery 提供基于 Redis 的 Conn 节点注册与发现（S9d）。
package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	nodeKeyFmt = "discovery:conn:%s" // discovery:conn:{node_id}
	indexKey   = "discovery:conn:index"
)

// NodeInfo 描述一个存活的 Conn 节点。
type NodeInfo struct {
	NodeID    string `json:"node_id"`
	GRPCAddr  string `json:"grpc_addr"`
	RegionID  string `json:"region_id,omitempty"`
	UpdatedAt int64  `json:"updated_at"` // Unix 秒（UTC）
}

// Registry 基于 Redis 键租约维护 Conn 节点目录。
type Registry struct {
	rdb *redis.Client
	ttl time.Duration
}

// NewRegistry 创建节点注册表；ttl 为节点租约时长，心跳需在到期前续约。
func NewRegistry(rdb *redis.Client, ttl time.Duration) *Registry {
	if ttl <= 0 {
		ttl = 15 * time.Second
	}
	return &Registry{rdb: rdb, ttl: ttl}
}

// Register 注册或刷新本节点；失败时返回包装错误。
func (r *Registry) Register(ctx context.Context, info NodeInfo) error {
	if info.NodeID == "" || info.GRPCAddr == "" {
		return fmt.Errorf("node_id and grpc_addr are required")
	}
	info.UpdatedAt = time.Now().UTC().Unix()
	payload, err := json.Marshal(info)
	if err != nil {
		return fmt.Errorf("marshal node info: %w", err)
	}
	key := fmt.Sprintf(nodeKeyFmt, info.NodeID)
	pipe := r.rdb.Pipeline()
	pipe.Set(ctx, key, payload, r.ttl)
	pipe.SAdd(ctx, indexKey, info.NodeID)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("register conn node: %w", err)
	}
	return nil
}

// Deregister 主动摘除本节点（优雅停机时调用）。
func (r *Registry) Deregister(ctx context.Context, nodeID string) error {
	if nodeID == "" {
		return nil
	}
	key := fmt.Sprintf(nodeKeyFmt, nodeID)
	pipe := r.rdb.Pipeline()
	pipe.Del(ctx, key)
	pipe.SRem(ctx, indexKey, nodeID)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("deregister conn node: %w", err)
	}
	return nil
}

// Resolve 查询指定 node_id 的存活地址；不存在或租约过期返回 (nil, nil)。
func (r *Registry) Resolve(ctx context.Context, nodeID string) (*NodeInfo, error) {
	if nodeID == "" {
		return nil, nil
	}
	key := fmt.Sprintf(nodeKeyFmt, nodeID)
	raw, err := r.rdb.Get(ctx, key).Bytes()
	if err == redis.Nil {
		_ = r.rdb.SRem(ctx, indexKey, nodeID).Err()
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("resolve conn node: %w", err)
	}
	var info NodeInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return nil, fmt.Errorf("decode conn node: %w", err)
	}
	return &info, nil
}

// ListAlive 返回当前租约仍有效的全部 Conn 节点；同步清理索引中的僵尸条目。
func (r *Registry) ListAlive(ctx context.Context) ([]NodeInfo, error) {
	ids, err := r.rdb.SMembers(ctx, indexKey).Result()
	if err != nil {
		return nil, fmt.Errorf("list conn nodes: %w", err)
	}
	out := make([]NodeInfo, 0, len(ids))
	for _, id := range ids {
		info, err := r.Resolve(ctx, id)
		if err != nil {
			return nil, err
		}
		if info == nil {
			continue
		}
		out = append(out, *info)
	}
	return out, nil
}

// AliveSet 返回存活 node_id 集合，便于过滤 online 路由中的失活节点。
func (r *Registry) AliveSet(ctx context.Context) (map[string]struct{}, error) {
	nodes, err := r.ListAlive(ctx)
	if err != nil {
		return nil, err
	}
	set := make(map[string]struct{}, len(nodes))
	for _, n := range nodes {
		set[n.NodeID] = struct{}{}
	}
	return set, nil
}

// RunHeartbeat 按 interval 周期续约注册，直到 ctx 取消；返回后不再续约。
func (r *Registry) RunHeartbeat(ctx context.Context, info NodeInfo, interval time.Duration) {
	if interval <= 0 {
		interval = r.ttl / 3
		if interval < time.Second {
			interval = time.Second
		}
	}
	_ = r.Register(ctx, info)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = r.Register(ctx, info)
		}
	}
}
