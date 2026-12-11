// Package bridge 实现灰度切换期腾讯云 IM 与自建 IM 的双向单聊/撤回桥接与路由管理。
// 全部逻辑与核心业务域解耦；待四端全量切换并下线腾讯云 IM 后，关闭 bridge.enabled 即可停用。
package bridge

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	routeSelfKeyFmt   = "im:route:self:%s"         // im:route:self:{sdk_app_id} (Set)
	msgMapTxKeyFmt    = "bridge:msgmap:%s:tx:%s"   // tx MsgKey -> self msg_id
	msgMapSelfKeyFmt  = "bridge:msgmap:%s:self:%s" // self msg_id -> tx MsgKey
	bridgeOriginTx    = "tencent"
	bridgeOriginSelf  = "self"
	txCustomTagKey    = "_im_bridge"
	asyncBridgeBufCap = 1024
)

// BridgeStore 定义灰度路由集合与双向消息 ID 映射的最小存储接口。
type BridgeStore interface {
	UpdateRoutes(ctx context.Context, sdkAppID string, add, remove []string) error
	IsSelfHosted(ctx context.Context, sdkAppID, userID string) (bool, error)
	ListSelfRoutes(ctx context.Context, sdkAppID string) ([]string, error)
	SaveMsgMapping(ctx context.Context, sdkAppID, txMsgKey, selfMsgID string, ttl time.Duration) error
	GetSelfMsgID(ctx context.Context, sdkAppID, txMsgKey string) (string, error)
	GetTxMsgKey(ctx context.Context, sdkAppID, selfMsgID string) (string, error)
}

// Store 基于 Redis 存储双轨路由表与短期撤回映射。
type Store struct {
	rdb *redis.Client
}

// NewStore 创建双轨桥接存储实例。
func NewStore(rdb *redis.Client) *Store {
	return &Store{rdb: rdb}
}

// UpdateRoutes 批量添加或移除已切入自建 IM 的用户集合。
func (s *Store) UpdateRoutes(ctx context.Context, sdkAppID string, add, remove []string) error {
	key := fmt.Sprintf(routeSelfKeyFmt, sdkAppID)
	pipe := s.rdb.Pipeline()
	if len(add) > 0 {
		members := make([]any, len(add))
		for i, u := range add {
			members[i] = u
		}
		pipe.SAdd(ctx, key, members...)
	}
	if len(remove) > 0 {
		members := make([]any, len(remove))
		for i, u := range remove {
			members[i] = u
		}
		pipe.SRem(ctx, key, members...)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("bridge update routes: %w", err)
	}
	return nil
}

// ListSelfRoutes 列出全部已切入自建 IM 的用户（管理后台 S17；集合规模受灰度批次控制）。
func (s *Store) ListSelfRoutes(ctx context.Context, sdkAppID string) ([]string, error) {
	users, err := s.rdb.SMembers(ctx, fmt.Sprintf(routeSelfKeyFmt, sdkAppID)).Result()
	if err != nil {
		return nil, fmt.Errorf("bridge list routes: %w", err)
	}
	return users, nil
}

// IsSelfHosted 判断指定用户是否已切入自建 IM。
func (s *Store) IsSelfHosted(ctx context.Context, sdkAppID, userID string) (bool, error) {
	ok, err := s.rdb.SIsMember(ctx, fmt.Sprintf(routeSelfKeyFmt, sdkAppID), userID).Result()
	if err != nil {
		return false, fmt.Errorf("bridge check route: %w", err)
	}
	return ok, nil
}

// SaveMsgMapping 双向记录腾讯云 MsgKey 与自建 msg_id 的短期映射，用于撤回透传。
func (s *Store) SaveMsgMapping(ctx context.Context, sdkAppID, txMsgKey, selfMsgID string, ttl time.Duration) error {
	if txMsgKey == "" || selfMsgID == "" {
		return nil
	}
	pipe := s.rdb.Pipeline()
	pipe.Set(ctx, fmt.Sprintf(msgMapTxKeyFmt, sdkAppID, txMsgKey), selfMsgID, ttl)
	pipe.Set(ctx, fmt.Sprintf(msgMapSelfKeyFmt, sdkAppID, selfMsgID), txMsgKey, ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("bridge save msg mapping: %w", err)
	}
	return nil
}

// GetSelfMsgID 根据腾讯云 MsgKey 查找对应的自建 msg_id；未命中返回 ("", nil)。
func (s *Store) GetSelfMsgID(ctx context.Context, sdkAppID, txMsgKey string) (string, error) {
	val, err := s.rdb.Get(ctx, fmt.Sprintf(msgMapTxKeyFmt, sdkAppID, txMsgKey)).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("bridge get self msg id: %w", err)
	}
	return val, nil
}

// GetTxMsgKey 根据自建 msg_id 查找对应的腾讯云 MsgKey；未命中返回 ("", nil)。
func (s *Store) GetTxMsgKey(ctx context.Context, sdkAppID, selfMsgID string) (string, error) {
	val, err := s.rdb.Get(ctx, fmt.Sprintf(msgMapSelfKeyFmt, sdkAppID, selfMsgID)).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("bridge get tx msg key: %w", err)
	}
	return val, nil
}
