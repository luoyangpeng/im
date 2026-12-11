package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	onlineKeyFmt = "online:%s:%s"  // 在线路由键：online:{sdk_app_id}:{user_id}，Hash field=conn_id, val=JSON(OnlineRoute)
	sessKeyFmt   = "sess:%s:%s:%s" // 登录会话键：sess:{sdk_app_id}:{user_id}:{device_id}，val=conn_id

	onlinePFIdxKeyFmt = "online:pf:idx:%s" // 在线平台索引键：online:pf:idx:{sdk_app_id}（Set，成员为 platform）
	onlinePFKeyFmt    = "online:pf:%s:%s"  // 在线平台计数键：online:pf:{sdk_app_id}:{platform}（String Int）
)

// delSessionIfConnScript 仅当当前设备会话值等于指定 conn_id 时删除该键，防止旧连接清理误删新连接会话。
var delSessionIfConnScript = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("DEL", KEYS[1])
end
return 0
`)

// OnlineRoute 描述某一条在线连接在集群中的接入路由信息。
type OnlineRoute struct {
	RegionID string `json:"region_id,omitempty"`
	NodeID   string `json:"node_id"`
	ConnID   string `json:"conn_id"`
	DeviceID string `json:"device_id"`
	Platform string `json:"platform"`
	LastHB   int64  `json:"last_hb"`   // 最近心跳 Unix 秒（UTC）
	ExpireAt int64  `json:"expire_at"` // 条目过期 Unix 秒（UTC），读取时需校验
}

// RouteStore 基于 Redis 管理用户多端在线路由与设备登录会话。
type RouteStore struct {
	rdb *redis.Client
}

// NewRouteStore 创建基于 Redis 的在线路由存储。
func NewRouteStore(rdb *redis.Client) *RouteStore {
	return &RouteStore{rdb: rdb}
}

// SetOnline 将单条连接的在线路由写入用户路由 Hash，并刷新整键过期时间。
// 使用 conn_id 作为 Hash 字段名，天然支持同一用户多端并存且互不覆盖。
func (s *RouteStore) SetOnline(ctx context.Context, sdkAppID, userID string, route OnlineRoute, ttl time.Duration) error {
	key := fmt.Sprintf(onlineKeyFmt, sdkAppID, userID)
	now := time.Now().UTC().Unix()
	if route.LastHB == 0 {
		route.LastHB = now
	}
	if route.ExpireAt == 0 && ttl > 0 {
		route.ExpireAt = now + int64(ttl.Seconds())
	}
	payload, err := json.Marshal(route)
	if err != nil {
		return fmt.Errorf("marshal online route: %w", err)
	}
	pipe := s.rdb.Pipeline()
	pipe.HSet(ctx, key, route.ConnID, payload)
	pipe.Expire(ctx, key, ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("set online route: %w", err)
	}
	return nil
}

// RefreshOnline 续期在线路由整键 TTL、指定 conn 条目的 last_hb/expire_at，以及设备会话键。
func (s *RouteStore) RefreshOnline(ctx context.Context, sdkAppID, userID, deviceID, connID string, ttl time.Duration) error {
	onlineKey := fmt.Sprintf(onlineKeyFmt, sdkAppID, userID)
	sessKey := fmt.Sprintf(sessKeyFmt, sdkAppID, userID, deviceID)
	now := time.Now().UTC().Unix()
	expireAt := now + int64(ttl.Seconds())

	pipe := s.rdb.Pipeline()
	pipe.Expire(ctx, onlineKey, ttl)
	if deviceID != "" {
		pipe.Expire(ctx, sessKey, ttl)
	}
	var get *redis.StringCmd
	if connID != "" {
		get = pipe.HGet(ctx, onlineKey, connID)
	}
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("refresh online route: %w", err)
	}
	if get == nil {
		return nil
	}
	raw, err := get.Result()
	if errors.Is(err, redis.Nil) || raw == "" {
		return nil
	}
	if err != nil {
		return fmt.Errorf("refresh online hget: %w", err)
	}
	var route OnlineRoute
	if err := json.Unmarshal([]byte(raw), &route); err != nil {
		return nil
	}
	route.LastHB = now
	route.ExpireAt = expireAt
	payload, err := json.Marshal(route)
	if err != nil {
		return fmt.Errorf("marshal refreshed route: %w", err)
	}
	if err := s.rdb.HSet(ctx, onlineKey, connID, payload).Err(); err != nil {
		return fmt.Errorf("refresh online hset: %w", err)
	}
	return nil
}

// GetOnline 查询指定用户在集群中的所有在线连接路由；离线时返回空切片与 nil 错误。
// 自动过滤已过期条目并异步 HDEL 僵尸 field。
func (s *RouteStore) GetOnline(ctx context.Context, sdkAppID, userID string) ([]OnlineRoute, error) {
	key := fmt.Sprintf(onlineKeyFmt, sdkAppID, userID)
	m, err := s.rdb.HGetAll(ctx, key).Result()
	if err != nil {
		return nil, fmt.Errorf("get online routes: %w", err)
	}
	if len(m) == 0 {
		return nil, nil
	}
	now := time.Now().UTC().Unix()
	routes := make([]OnlineRoute, 0, len(m))
	var stale []string
	for field, raw := range m {
		var r OnlineRoute
		if err := json.Unmarshal([]byte(raw), &r); err != nil {
			stale = append(stale, field)
			continue
		}
		if r.ConnID == "" {
			r.ConnID = field
		}
		if r.ExpireAt > 0 && r.ExpireAt < now {
			stale = append(stale, field)
			continue
		}
		routes = append(routes, r)
	}
	if len(stale) > 0 {
		go func() {
			cctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = s.rdb.HDel(cctx, key, stale...).Err()
		}()
	}
	return routes, nil
}

// IsOnline 判断指定用户是否至少有一条有效在线路由。
func (s *RouteStore) IsOnline(ctx context.Context, sdkAppID, userID string) (bool, error) {
	routes, err := s.GetOnline(ctx, sdkAppID, userID)
	if err != nil {
		return false, err
	}
	return len(routes) > 0, nil
}

// ClearOnlineIfConn 原子删除在线路由 Hash 中指定 conn_id 对应的字段，不影响同用户其他端在线路由。
func (s *RouteStore) ClearOnlineIfConn(ctx context.Context, sdkAppID, userID, connID string) error {
	key := fmt.Sprintf(onlineKeyFmt, sdkAppID, userID)
	if err := s.rdb.HDel(ctx, key, connID).Err(); err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("clear online route: %w", err)
	}
	return nil
}

// TrackOnlinePlatform 维护在线平台计数（登录 +1 / 连接关闭 -1），供管理后台平台分布统计。
// 计数为近似值：进程异常退出可能产生少量漂移；计数归零时删除键。
func (s *RouteStore) TrackOnlinePlatform(ctx context.Context, sdkAppID, platform string, delta int64) error {
	if platform == "" || delta == 0 {
		return nil
	}
	idxKey := fmt.Sprintf(onlinePFIdxKeyFmt, sdkAppID)
	key := fmt.Sprintf(onlinePFKeyFmt, sdkAppID, platform)
	pipe := s.rdb.Pipeline()
	pipe.SAdd(ctx, idxKey, platform)
	incr := pipe.IncrBy(ctx, key, delta)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("track online platform: %w", err)
	}
	if incr.Val() <= 0 {
		// 计数归零（或异常为负）时删除键，避免平台分布出现脏数据。
		if err := s.rdb.Del(ctx, key).Err(); err != nil {
			return fmt.Errorf("del empty platform counter: %w", err)
		}
	}
	return nil
}

// SetSession 写入设备级登录会话键并设置 TTL。
func (s *RouteStore) SetSession(ctx context.Context, sdkAppID, userID, deviceID, connID string, ttl time.Duration) error {
	key := fmt.Sprintf(sessKeyFmt, sdkAppID, userID, deviceID)
	if err := s.rdb.Set(ctx, key, connID, ttl).Err(); err != nil {
		return fmt.Errorf("set session: %w", err)
	}
	return nil
}

// DelSessionIfConn 仅当设备登录会话仍属于指定 conn_id 时原子删除该会话键。
func (s *RouteStore) DelSessionIfConn(ctx context.Context, sdkAppID, userID, deviceID, connID string) error {
	key := fmt.Sprintf(sessKeyFmt, sdkAppID, userID, deviceID)
	if err := delSessionIfConnScript.Run(ctx, s.rdb, []string{key}, connID).Err(); err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("del session: %w", err)
	}
	return nil
}
