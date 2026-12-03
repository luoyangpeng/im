package connrpc

import (
	"context"
	"log/slog"
	"time"

	connv1 "im/api/gen/conn/v1"
	"im/internal/gateway"
	"im/internal/pkg/metrics"
)

// RouteReader 读取用户在线路由。
type RouteReader interface {
	GetOnline(ctx context.Context, sdkAppID, userID string) ([]gateway.OnlineRoute, error)
	ClearOnlineIfConn(ctx context.Context, sdkAppID, userID, connID string) error
}

// AliveChecker 判断 node_id 是否在服务发现中存活。
type AliveChecker interface {
	AliveSet(ctx context.Context) (map[string]struct{}, error)
}

// FrameBuilder 构建并编码下行推送帧。
type FrameBuilder interface {
	BuildPushFrame(cmd, sdkAppID, userID, pushID string, body any) ([]byte, error)
}

// Cluster 按 online 路由将推送/踢人分流到本机 Hub 或远端 Conn gRPC。
type Cluster struct {
	localNode  string
	local      LocalHub
	frames     FrameBuilder
	routes     RouteReader
	alive      AliveChecker
	pool       *ClientPool
	log        *slog.Logger
	metrics    *metrics.Counters
	rpcTimeout time.Duration
}

// NewCluster 创建跨节点推送/踢人编排器。
func NewCluster(
	localNode string,
	local LocalHub,
	frames FrameBuilder,
	routes RouteReader,
	alive AliveChecker,
	pool *ClientPool,
	log *slog.Logger,
	m *metrics.Counters,
) *Cluster {
	return &Cluster{
		localNode:  localNode,
		local:      local,
		frames:     frames,
		routes:     routes,
		alive:      alive,
		pool:       pool,
		log:        log,
		metrics:    m,
		rpcTimeout: 2 * time.Second,
	}
}

// PushToUser 向用户全部在线连接投递下行帧。
func (c *Cluster) PushToUser(sdkAppID, userID, cmd, pushID string, body any) int {
	return c.PushToUserExcept(sdkAppID, userID, "", cmd, pushID, body)
}

// PushToUserExcept 向用户在线连接投递下行帧，可排除指定 conn_id。
func (c *Cluster) PushToUserExcept(sdkAppID, userID, excludeConnID, cmd, pushID string, body any) int {
	frame, err := c.frames.BuildPushFrame(cmd, sdkAppID, userID, pushID, body)
	if err != nil {
		c.log.Error("build push frame failed", "sdk_app_id", sdkAppID, "user", userID, "cmd", cmd, "err", err)
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), c.rpcTimeout)
	defer cancel()

	routes, err := c.routes.GetOnline(ctx, sdkAppID, userID)
	if err != nil {
		c.log.Warn("get online routes failed, fallback local", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		return c.local.DeliverFrame(sdkAppID, userID, "", excludeConnID, frame)
	}
	if len(routes) == 0 {
		// 无路由时仍尝试本机 Hub（登录写路由竞态窗口）。
		return c.local.DeliverFrame(sdkAppID, userID, "", excludeConnID, frame)
	}

	alive, err := c.alive.AliveSet(ctx)
	if err != nil {
		c.log.Warn("list alive nodes failed", "err", err)
		alive = map[string]struct{}{c.localNode: {}}
	}

	type target struct {
		connID string
	}
	byNode := map[string][]target{}
	now := time.Now().UTC().Unix()
	for _, r := range routes {
		if excludeConnID != "" && r.ConnID == excludeConnID {
			continue
		}
		if r.ExpireAt > 0 && r.ExpireAt < now {
			c.asyncClearRoute(sdkAppID, userID, r.ConnID)
			continue
		}
		if r.NodeID == "" {
			continue
		}
		if _, ok := alive[r.NodeID]; !ok && r.NodeID != c.localNode {
			c.asyncClearRoute(sdkAppID, userID, r.ConnID)
			continue
		}
		byNode[r.NodeID] = append(byNode[r.NodeID], target{connID: r.ConnID})
	}

	n := 0
	for nodeID, targets := range byNode {
		if nodeID == c.localNode || c.pool == nil {
			for _, t := range targets {
				n += c.local.DeliverFrame(sdkAppID, userID, t.connID, "", frame)
			}
			continue
		}
		for _, t := range targets {
			delivered, err := c.pool.RoutePush(ctx, nodeID, &connv1.RoutePushRequest{
				SdkAppId:      sdkAppID,
				UserId:        userID,
				ConnId:        t.connID,
				ExcludeConnId: "",
				Frame:         frame,
			})
			if err != nil {
				c.log.Warn("remote RoutePush failed",
					"node_id", nodeID,
					"sdk_app_id", sdkAppID,
					"user", userID,
					"conn_id", t.connID,
					"err", err,
				)
				if c.metrics != nil {
					c.metrics.RoutePushFail.Add(1)
				}
				continue
			}
			n += delivered
		}
	}
	return n
}

// KickUser 踢掉用户全部在线连接（本机 + 远端）。
func (c *Cluster) KickUser(sdkAppID, userID, reason string) int {
	return c.KickMatching(sdkAppID, userID, reason, nil)
}

// KickMatching 按可选过滤器踢连接；match 为 nil 时匹配全部路由。
func (c *Cluster) KickMatching(sdkAppID, userID, reason string, match func(gateway.OnlineRoute) bool) int {
	if reason == "" {
		reason = "kick"
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.rpcTimeout)
	defer cancel()

	routes, err := c.routes.GetOnline(ctx, sdkAppID, userID)
	if err != nil {
		c.log.Warn("get online for kick failed, fallback local", "sdk_app_id", sdkAppID, "user", userID, "err", err)
		return c.local.KickLocal(sdkAppID, userID, "", reason)
	}

	alive, _ := c.alive.AliveSet(ctx)
	if alive == nil {
		alive = map[string]struct{}{c.localNode: {}}
	}

	n := 0
	now := time.Now().UTC().Unix()
	for _, r := range routes {
		if match != nil && !match(r) {
			continue
		}
		if r.ExpireAt > 0 && r.ExpireAt < now {
			c.asyncClearRoute(sdkAppID, userID, r.ConnID)
			continue
		}
		if r.NodeID == c.localNode || c.pool == nil {
			n += c.local.KickLocal(sdkAppID, userID, r.ConnID, reason)
			continue
		}
		if _, ok := alive[r.NodeID]; !ok {
			c.asyncClearRoute(sdkAppID, userID, r.ConnID)
			continue
		}
		kicked, err := c.pool.Kick(ctx, r.NodeID, &connv1.KickRequest{
			SdkAppId: sdkAppID,
			UserId:   userID,
			ConnId:   r.ConnID,
			Reason:   reason,
		})
		if err != nil {
			c.log.Warn("remote Kick failed",
				"node_id", r.NodeID,
				"sdk_app_id", sdkAppID,
				"user", userID,
				"conn_id", r.ConnID,
				"err", err,
			)
			continue
		}
		n += kicked
	}
	return n
}

func (c *Cluster) asyncClearRoute(sdkAppID, userID, connID string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = c.routes.ClearOnlineIfConn(ctx, sdkAppID, userID, connID)
	}()
}
