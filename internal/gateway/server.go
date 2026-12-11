package gateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"im/internal/config"
	"im/internal/pkg/errcode"
	"im/internal/pkg/metrics"
)

const (
	connSendBufSize = 64
	kickCloseDelay  = 200 * time.Millisecond
)

// Authenticator 定义网关对鉴权领域的最小依赖接口。
type Authenticator interface {
	VerifyLogin(sdkAppID, userID, userSig string) int
	MultiLoginPolicyFor(sdkAppID string) string
}

// C2CHandler 定义网关对单聊领域的最小依赖接口。
type C2CHandler interface {
	Send(ctx context.Context, sdkAppID, fromID string, body json.RawMessage) (any, int)
	Roam(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Revoke(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Read(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
}

// ConversationHandler 定义网关对会话领域的最小依赖接口。
type ConversationHandler interface {
	List(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Pin(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Mute(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Delete(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Read(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	SyncPull(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
}

// MediaHandler 定义网关对媒体预签名上传领域的最小依赖接口。
type MediaHandler interface {
	Prepare(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Finish(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
}

// ProfileHandler 定义网关对资料与关系链领域的最小依赖接口。
type ProfileHandler interface {
	GetProfile(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	SetProfile(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	AddFriend(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	RespondFriend(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	DeleteFriend(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	ListFriends(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	ListFriendApplications(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	AddBlacklist(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	RemoveBlacklist(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	ListBlacklist(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
}

// GroupHandler 定义网关对群聊领域的最小依赖接口。
type GroupHandler interface {
	Create(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Dismiss(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Invite(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Apply(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Approve(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Quit(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Kick(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Mute(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	RoleSet(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Transfer(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	List(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	MemberList(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Send(ctx context.Context, sdkAppID, fromID string, body json.RawMessage) (any, int)
	Roam(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Revoke(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Read(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
}

// PresenceHandler 定义网关对 Presence 领域的最小依赖接口。
type PresenceHandler interface {
	SetPresence(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	QueryPresence(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
}

// PushHandler 定义网关对推送设备 Token 领域的最小依赖接口。
type PushHandler interface {
	RegisterToken(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	UnregisterToken(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
}

// AVHandler 定义网关对音视频通话信令领域的最小依赖接口。
type AVHandler interface {
	Invite(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Accept(ctx context.Context, sdkAppID, userID, connID string, body json.RawMessage) (any, int)
	Reject(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Cancel(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	Hangup(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
}

// DeskHandler 定义网关对智能客服 Desk 领域的最小依赖接口。
type DeskHandler interface {
	StartSession(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	CloseSession(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	TransferHuman(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
	RateSession(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)
}

// Router 定义网关对分布式在线路由与会话存储的最小依赖接口。
type Router interface {
	SetOnline(ctx context.Context, sdkAppID, userID string, route OnlineRoute, ttl time.Duration) error
	RefreshOnline(ctx context.Context, sdkAppID, userID, deviceID, connID string, ttl time.Duration) error
	GetOnline(ctx context.Context, sdkAppID, userID string) ([]OnlineRoute, error)
	ClearOnlineIfConn(ctx context.Context, sdkAppID, userID, connID string) error
	SetSession(ctx context.Context, sdkAppID, userID, deviceID, connID string, ttl time.Duration) error
	DelSessionIfConn(ctx context.Context, sdkAppID, userID, deviceID, connID string) error
	TrackOnlinePlatform(ctx context.Context, sdkAppID, platform string, delta int64) error
}

// ClusterKicker 定义跨节点踢下线能力（由 connrpc.Cluster 实现）；为空时仅踢本机。
type ClusterKicker interface {
	KickMatching(sdkAppID, userID, reason string, match func(OnlineRoute) bool) int
}

// Server 为 WebSocket 接入网关，负责连接生命周期管理、帧分发、心跳巡检及本机下行推送。
type Server struct {
	cfg      *config.Config
	auth     Authenticator
	c2c      C2CHandler
	conv     ConversationHandler
	media    MediaHandler
	profile  ProfileHandler
	group    GroupHandler
	presence PresenceHandler
	push     PushHandler
	av       AVHandler
	desk     DeskHandler
	hub      *Hub
	routes   Router
	cluster  ClusterKicker
	log      *slog.Logger
	metrics  *metrics.Counters
	upgrader websocket.Upgrader

	wg       sync.WaitGroup
	stopOnce sync.Once
	stopCh   chan struct{}
}

// NewServer 创建 WebSocket 接入网关实例。
func NewServer(cfg *config.Config, authSvc Authenticator, routes Router, log *slog.Logger, m *metrics.Counters) *Server {
	s := &Server{
		cfg:     cfg,
		auth:    authSvc,
		hub:     NewHub(),
		routes:  routes,
		log:     log,
		metrics: m,
		stopCh:  make(chan struct{}),
	}
	s.upgrader = websocket.Upgrader{
		CheckOrigin: s.checkOrigin,
	}
	return s
}

func (s *Server) checkOrigin(r *http.Request) bool {
	if len(s.cfg.Server.AllowedOrigins) == 0 {
		return true
	}
	origin := r.Header.Get("Origin")
	for _, allowed := range s.cfg.Server.AllowedOrigins {
		if origin == allowed {
			return true
		}
	}
	return false
}

// SetC2C 注入单聊业务处理器（由 cmd/im 在启动装配阶段调用）。
func (s *Server) SetC2C(svc C2CHandler) {
	s.c2c = svc
}

// SetConversation 注入会话业务处理器（由 cmd/im 在启动装配阶段调用）。
func (s *Server) SetConversation(svc ConversationHandler) {
	s.conv = svc
}

// SetMedia 注入媒体上传业务处理器（由 cmd/im 在启动装配阶段调用）。
func (s *Server) SetMedia(svc MediaHandler) {
	s.media = svc
}

// SetProfile 注入资料与关系链业务处理器（由 cmd/im 在启动装配阶段调用）。
func (s *Server) SetProfile(svc ProfileHandler) {
	s.profile = svc
}

// SetGroup 注入群聊业务处理器（由 cmd/im 在启动装配阶段调用）。
func (s *Server) SetGroup(svc GroupHandler) {
	s.group = svc
}

// SetPresence 注入 Presence 业务处理器（由 cmd/im 在启动装配阶段调用）。
func (s *Server) SetPresence(svc PresenceHandler) {
	s.presence = svc
}

// SetClusterKicker 注入跨节点踢人能力（S9d）；登录多端策略会同时踢远端旧连接。
func (s *Server) SetClusterKicker(k ClusterKicker) {
	s.cluster = k
}

// SetPush 注入推送设备 Token 业务处理器（由 cmd/im 在启动装配阶段调用）。
func (s *Server) SetPush(svc PushHandler) {
	s.push = svc
}

// SetAV 注入音视频通话信令业务处理器（由 cmd/im 在启动装配阶段调用）。
func (s *Server) SetAV(svc AVHandler) {
	s.av = svc
}

// SetDesk 注入智能客服 Desk 业务处理器（由 cmd/im 在启动装配阶段调用）。
func (s *Server) SetDesk(svc DeskHandler) {
	s.desk = svc
}

// Hub 返回本机连接表实例。
func (s *Server) Hub() *Hub { return s.hub }

// HandleWS 处理 HTTP 到 WebSocket 的协议升级，并启动单连接读写协程。
func (s *Server) HandleWS(w http.ResponseWriter, r *http.Request) {
	ws, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.log.Error("ws upgrade failed", "err", err)
		return
	}
	conn := newConn(uuid.NewString(), ws, connSendBufSize)
	s.hub.Add(conn)
	s.metrics.Connections.Add(1)
	s.log.Info("ws connected", "conn_id", conn.ID, "remote", r.RemoteAddr)

	s.wg.Add(2)
	go func() {
		defer s.wg.Done()
		s.writeLoop(conn)
	}()
	defer s.wg.Done()
	s.readLoop(conn)
}

func (s *Server) writeLoop(c *Conn) {
	defer c.closeWS()
	for data := range c.sendCh {
		_ = c.ws.SetWriteDeadline(time.Now().Add(s.cfg.Server.WriteTimeout))
		if err := c.ws.WriteMessage(websocket.TextMessage, data); err != nil {
			return
		}
	}
	// 队列优雅关闭后尽力向对端发送标准 Close 控制帧。
	_ = c.ws.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
		time.Now().Add(time.Second),
	)
}

func (s *Server) readLoop(c *Conn) {
	defer s.cleanup(c)
	c.ws.SetReadLimit(s.cfg.Server.MaxMessageBytes)
	_ = c.ws.SetReadDeadline(time.Now().Add(s.cfg.Heartbeat.ServerTimeout))
	c.ws.SetPongHandler(func(string) error {
		c.touch()
		_ = c.ws.SetReadDeadline(time.Now().Add(s.cfg.Heartbeat.ServerTimeout))
		return nil
	})

	for {
		_, data, err := c.ws.ReadMessage()
		if err != nil {
			return
		}
		c.touch()
		_ = c.ws.SetReadDeadline(time.Now().Add(s.cfg.Heartbeat.ServerTimeout))

		frame, err := DecodeFrame(data)
		if err != nil {
			s.replyCode(c, &Frame{Ver: 1, Cmd: "error"}, errcode.Internal, "bad frame", nil)
			continue
		}
		s.dispatch(c, frame)
	}
}

func (s *Server) cleanup(c *Conn) {
	s.hub.Remove(c)
	c.Close()
	s.metrics.Connections.Add(-1)

	sess, wasLoggedIn := c.Logout()
	if wasLoggedIn {
		s.clearSessionRoutes(sess, c.ID)
		s.log.Info("ws disconnected",
			"sdk_app_id", sess.SDKAppID,
			"user", sess.UserID,
			"conn_id", c.ID,
		)
	}
}

func (s *Server) clearSessionRoutes(sess Session, connID string) {
	if s.routes == nil || sess.SDKAppID == "" || sess.UserID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.routes.ClearOnlineIfConn(ctx, sess.SDKAppID, sess.UserID, connID); err != nil {
		s.log.Warn("clear online route failed",
			"sdk_app_id", sess.SDKAppID,
			"user", sess.UserID,
			"conn_id", connID,
			"err", err,
		)
	}
	if sess.DeviceID != "" {
		if err := s.routes.DelSessionIfConn(ctx, sess.SDKAppID, sess.UserID, sess.DeviceID, connID); err != nil {
			s.log.Warn("del session failed",
				"sdk_app_id", sess.SDKAppID,
				"user", sess.UserID,
				"conn_id", connID,
				"err", err,
			)
		}
	}
	if err := s.routes.TrackOnlinePlatform(ctx, sess.SDKAppID, sess.Platform, -1); err != nil {
		s.log.Warn("untrack online platform failed",
			"sdk_app_id", sess.SDKAppID,
			"user", sess.UserID,
			"platform", sess.Platform,
			"err", err,
		)
	}
}

func (s *Server) refreshSessionRoutes(c *Conn, sess Session, force bool) {
	if s.routes == nil || !sess.LoggedIn {
		return
	}
	interval := s.cfg.Heartbeat.ServerTimeout / 3
	if interval <= 0 {
		interval = 10 * time.Second
	}
	if !force && !c.ShouldRefreshRoute(interval) {
		return
	}
	if force {
		c.MarkRouteRefreshed()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ttl := s.cfg.Heartbeat.ServerTimeout * 2
	if err := s.routes.RefreshOnline(ctx, sess.SDKAppID, sess.UserID, sess.DeviceID, c.ID, ttl); err != nil {
		s.log.Warn("refresh online route failed",
			"sdk_app_id", sess.SDKAppID,
			"user", sess.UserID,
			"conn_id", c.ID,
			"err", err,
		)
	}
}

func (s *Server) dispatch(c *Conn, f *Frame) {
	switch f.Cmd {
	case "ping":
		sess := c.Session()
		s.replyCode(c, f, errcode.OK, "ok", map[string]any{"ts": time.Now().UTC().Unix()})
		s.refreshSessionRoutes(c, sess, true)
	case "auth.login":
		s.handleLogin(c, f)
	case "auth.logout":
		s.handleLogout(c, f)
	case "auth.kick_ack":
		s.replyCode(c, f, errcode.OK, "ok", nil)
	case "presence.set":
		s.handlePresenceCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.presence.SetPresence(ctx, sdkAppID, userID, body)
		})
	case "presence.query":
		s.handlePresenceCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.presence.QueryPresence(ctx, sdkAppID, userID, body)
		})
	case "push.token.register":
		s.handlePushCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.push.RegisterToken(ctx, sdkAppID, userID, body)
		})
	case "push.token.unregister":
		s.handlePushCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.push.UnregisterToken(ctx, sdkAppID, userID, body)
		})
	case "c2c.send":
		s.handleC2CSend(c, f)
	case "c2c.roam":
		s.handleC2CRoam(c, f)
	case "c2c.revoke":
		s.handleC2CRevoke(c, f)
	case "c2c.read":
		s.handleC2CRead(c, f)
	case "conv.list":
		s.handleConvList(c, f)
	case "conv.pin":
		s.handleConvPin(c, f)
	case "conv.mute":
		s.handleConvMute(c, f)
	case "conv.delete":
		s.handleConvDelete(c, f)
	case "conv.read":
		s.handleConvRead(c, f)
	case "sync.pull":
		s.handleSyncPull(c, f)
	case "media.prepare":
		s.handleMediaCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.media.Prepare(ctx, sdkAppID, userID, body)
		})
	case "media.finish":
		s.handleMediaCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.media.Finish(ctx, sdkAppID, userID, body)
		})
	case "profile.get":
		s.handleProfileCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.profile.GetProfile(ctx, sdkAppID, userID, body)
		})
	case "profile.set":
		s.handleProfileCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.profile.SetProfile(ctx, sdkAppID, userID, body)
		})
	case "friend.add":
		s.handleProfileCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.profile.AddFriend(ctx, sdkAppID, userID, body)
		})
	case "friend.response":
		s.handleProfileCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.profile.RespondFriend(ctx, sdkAppID, userID, body)
		})
	case "friend.delete":
		s.handleProfileCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.profile.DeleteFriend(ctx, sdkAppID, userID, body)
		})
	case "friend.list":
		s.handleProfileCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.profile.ListFriends(ctx, sdkAppID, userID, body)
		})
	case "friend.application.list":
		s.handleProfileCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.profile.ListFriendApplications(ctx, sdkAppID, userID, body)
		})
	case "blacklist.add":
		s.handleProfileCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.profile.AddBlacklist(ctx, sdkAppID, userID, body)
		})
	case "blacklist.remove":
		s.handleProfileCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.profile.RemoveBlacklist(ctx, sdkAppID, userID, body)
		})
	case "blacklist.list":
		s.handleProfileCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.profile.ListBlacklist(ctx, sdkAppID, userID, body)
		})
	case "av.invite":
		s.handleAVCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.av.Invite(ctx, sdkAppID, userID, body)
		})
	case "av.accept":
		s.handleAVCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.av.Accept(ctx, sdkAppID, userID, c.ID, body)
		})
	case "av.reject":
		s.handleAVCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.av.Reject(ctx, sdkAppID, userID, body)
		})
	case "av.cancel":
		s.handleAVCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.av.Cancel(ctx, sdkAppID, userID, body)
		})
	case "av.hangup":
		s.handleAVCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.av.Hangup(ctx, sdkAppID, userID, body)
		})
	case "desk.session.start":
		s.handleDeskCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.desk.StartSession(ctx, sdkAppID, userID, body)
		})
	case "desk.session.close":
		s.handleDeskCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.desk.CloseSession(ctx, sdkAppID, userID, body)
		})
	case "desk.transfer.human":
		s.handleDeskCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.desk.TransferHuman(ctx, sdkAppID, userID, body)
		})
	case "desk.rate":
		s.handleDeskCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.desk.RateSession(ctx, sdkAppID, userID, body)
		})
	case "group.create":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.Create(ctx, sdkAppID, userID, body)
		})
	case "group.dismiss":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.Dismiss(ctx, sdkAppID, userID, body)
		})
	case "group.invite":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.Invite(ctx, sdkAppID, userID, body)
		})
	case "group.apply":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.Apply(ctx, sdkAppID, userID, body)
		})
	case "group.approve":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.Approve(ctx, sdkAppID, userID, body)
		})
	case "group.quit":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.Quit(ctx, sdkAppID, userID, body)
		})
	case "group.kick":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.Kick(ctx, sdkAppID, userID, body)
		})
	case "group.mute":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.Mute(ctx, sdkAppID, userID, body)
		})
	case "group.role.set":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.RoleSet(ctx, sdkAppID, userID, body)
		})
	case "group.transfer":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.Transfer(ctx, sdkAppID, userID, body)
		})
	case "group.list":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.List(ctx, sdkAppID, userID, body)
		})
	case "group.member.list":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.MemberList(ctx, sdkAppID, userID, body)
		})
	case "group.send":
		s.handleGroupSend(c, f)
	case "group.roam":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.Roam(ctx, sdkAppID, userID, body)
		})
	case "group.revoke":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.Revoke(ctx, sdkAppID, userID, body)
		})
	case "group.read":
		s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
			return s.group.Read(ctx, sdkAppID, userID, body)
		})
	default:
		s.replyCode(c, f, errcode.AuthUnknownCommand, errcode.Message(errcode.AuthUnknownCommand), nil)
	}
}

type loginBody struct {
	UserID   string `json:"user_id"`
	UserSig  string `json:"user_sig"`
	Platform string `json:"platform"`
	DeviceID string `json:"device_id"`
}

func (s *Server) handleLogin(c *Conn, f *Frame) {
	if c.Session().LoggedIn {
		s.metrics.LoginFail.Add(1)
		s.replyCode(c, f, errcode.AuthAlreadyLogin, errcode.Message(errcode.AuthAlreadyLogin), nil)
		return
	}

	var body loginBody
	if err := json.Unmarshal(f.Body, &body); err != nil {
		s.metrics.LoginFail.Add(1)
		s.replyCode(c, f, errcode.AuthInvalidParam, errcode.Message(errcode.AuthInvalidParam), nil)
		return
	}
	sdkAppID := strings.TrimSpace(f.SDKAppID)
	if sdkAppID == "" {
		s.metrics.LoginFail.Add(1)
		s.replyCode(c, f, errcode.AuthInvalidParam, errcode.Message(errcode.AuthInvalidParam), nil)
		return
	}
	platform := NormalizePlatform(body.Platform)
	if platform == "" {
		platform = "web"
	}
	deviceID := strings.TrimSpace(body.DeviceID)
	if deviceID == "" {
		deviceID = "d_" + c.ID
	}
	if strings.Contains(deviceID, ":") {
		s.metrics.LoginFail.Add(1)
		s.replyCode(c, f, errcode.AuthInvalidParam, errcode.Message(errcode.AuthInvalidParam), nil)
		return
	}
	userID := strings.TrimSpace(body.UserID)
	if userID == "" {
		userID = strings.TrimSpace(f.UserID)
	}

	code := s.auth.VerifyLogin(sdkAppID, userID, body.UserSig)
	if code != errcode.OK {
		s.metrics.LoginFail.Add(1)
		s.replyCode(c, f, code, errcode.Message(code), nil)
		return
	}

	// 按配置策略踢掉同账号旧连接（本机 Hub + 跨节点 Cluster）
	policy := s.auth.MultiLoginPolicyFor(sdkAppID)
	switch policy {
	case config.MultiLoginKickSamePlatform:
		for _, old := range s.hub.FindByUserPlatform(sdkAppID, userID, platform) {
			if old.ID != c.ID {
				s.kickConn(old, "same_platform_login")
			}
		}
		if s.cluster != nil {
			localNode := s.cfg.Server.NodeID
			s.cluster.KickMatching(sdkAppID, userID, "same_platform_login", func(r OnlineRoute) bool {
				return r.Platform == platform && r.ConnID != c.ID && r.NodeID != localNode
			})
		}
	case config.MultiLoginKickAll:
		for _, old := range s.hub.FindByUser(sdkAppID, userID) {
			if old.ID != c.ID {
				s.kickConn(old, "kick_all_login")
			}
		}
		if s.cluster != nil {
			localNode := s.cfg.Server.NodeID
			s.cluster.KickMatching(sdkAppID, userID, "kick_all_login", func(r OnlineRoute) bool {
				return r.ConnID != c.ID && r.NodeID != localNode
			})
		}
	case config.MultiLoginAllowMulti:
	}

	if !c.Login(sdkAppID, userID, platform, deviceID) {
		s.metrics.LoginFail.Add(1)
		s.replyCode(c, f, errcode.AuthAlreadyLogin, errcode.Message(errcode.AuthAlreadyLogin), nil)
		return
	}
	s.hub.BindUser(c)

	if s.routes != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		ttl := s.cfg.Heartbeat.ServerTimeout * 2
		now := time.Now().UTC().Unix()
		if err := s.routes.SetOnline(ctx, sdkAppID, userID, OnlineRoute{
			RegionID: s.cfg.Server.RegionID,
			NodeID:   s.cfg.Server.NodeID,
			ConnID:   c.ID,
			DeviceID: deviceID,
			Platform: platform,
			LastHB:   now,
			ExpireAt: now + int64(ttl.Seconds()),
		}, ttl); err != nil {
			s.log.Warn("set online route failed",
				"sdk_app_id", sdkAppID,
				"user", userID,
				"conn_id", c.ID,
				"err", err,
			)
		}
		if err := s.routes.SetSession(ctx, sdkAppID, userID, deviceID, c.ID, ttl); err != nil {
			s.log.Warn("set session failed",
				"sdk_app_id", sdkAppID,
				"user", userID,
				"conn_id", c.ID,
				"err", err,
			)
		}
		if err := s.routes.TrackOnlinePlatform(ctx, sdkAppID, platform, 1); err != nil {
			s.log.Warn("track online platform failed",
				"sdk_app_id", sdkAppID,
				"user", userID,
				"platform", platform,
				"err", err,
			)
		}
		cancel()
	}

	s.metrics.LoginOK.Add(1)
	s.log.Info("login ok",
		"sdk_app_id", sdkAppID,
		"user", userID,
		"platform", platform,
		"conn_id", c.ID,
	)
	s.replyCode(c, f, errcode.OK, "ok", map[string]any{
		"session_id": c.ID,
		"user_id":    userID,
		"sdk_app_id": sdkAppID,
		"policy":     policy,
	})
}

func (s *Server) kickConn(c *Conn, reason string) {
	sess, wasLoggedIn := c.Logout()
	if !wasLoggedIn {
		return
	}

	s.metrics.Kick.Add(1)
	push, err := Push("push.auth.kick", sess.SDKAppID, sess.UserID, "kick_"+uuid.NewString(), map[string]any{
		"reason": reason,
	})
	if err != nil {
		s.log.Error("build kick push failed", "sdk_app_id", sess.SDKAppID, "user", sess.UserID, "err", err)
	} else if data, err := EncodeFrame(push); err != nil {
		s.log.Error("encode kick push failed", "sdk_app_id", sess.SDKAppID, "user", sess.UserID, "err", err)
	} else {
		c.Send(data)
	}

	s.log.Info("kick",
		"sdk_app_id", sess.SDKAppID,
		"user", sess.UserID,
		"conn_id", c.ID,
		"reason", reason,
	)

	s.clearSessionRoutes(sess, c.ID)
	s.scheduleGracefulClose(c, kickCloseDelay)
}

func (s *Server) scheduleGracefulClose(c *Conn, delay time.Duration) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		// 延迟短暂窗口，确保 push.auth.kick 已送达且允许客户端回复 auth.kick_ack；停机时立即唤醒。
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
			c.CloseGraceful()
		case <-s.stopCh:
			c.Close()
		}
	}()
}

func (s *Server) handleLogout(c *Conn, f *Frame) {
	sess, wasLoggedIn := c.Logout()
	if wasLoggedIn {
		s.clearSessionRoutes(sess, c.ID)
		s.log.Info("logout",
			"sdk_app_id", sess.SDKAppID,
			"user", sess.UserID,
			"conn_id", c.ID,
		)
	}
	s.replyCode(c, f, errcode.OK, "ok", nil)
	// 先响应再关闭 sendCh，由 writeLoop 将应答帧刷写完毕后再断开底层连接。
	c.CloseGraceful()
}

func (s *Server) handleC2CCommand(c *Conn, f *Frame, call func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)) {
	sess := c.Session()
	if !sess.LoggedIn {
		s.replyCode(c, f, errcode.AuthUnauthorized, errcode.Message(errcode.AuthUnauthorized), nil)
		return
	}
	if s.c2c == nil {
		s.replyCode(c, f, errcode.Internal, "c2c not ready", nil)
		return
	}
	s.refreshSessionRoutes(c, sess, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body, code := call(ctx, sess.SDKAppID, sess.UserID, f.Body)
	s.replyCode(c, f, code, errcode.Message(code), body)
}

func (s *Server) handleC2CSend(c *Conn, f *Frame) {
	s.handleC2CCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
		type connAwareSender interface {
			SendFromConn(ctx context.Context, sdkAppID, fromID, connID string, body json.RawMessage) (any, int)
		}
		if sender, ok := s.c2c.(connAwareSender); ok {
			return sender.SendFromConn(ctx, sdkAppID, userID, c.ID, body)
		}
		return s.c2c.Send(ctx, sdkAppID, userID, body)
	})
}

func (s *Server) handleC2CRoam(c *Conn, f *Frame) {
	s.handleC2CCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
		return s.c2c.Roam(ctx, sdkAppID, userID, body)
	})
}

func (s *Server) handleC2CRevoke(c *Conn, f *Frame) {
	s.handleC2CCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
		return s.c2c.Revoke(ctx, sdkAppID, userID, body)
	})
}

func (s *Server) handleC2CRead(c *Conn, f *Frame) {
	s.handleC2CCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
		return s.c2c.Read(ctx, sdkAppID, userID, body)
	})
}

func (s *Server) handleConvCommand(c *Conn, f *Frame, call func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)) {
	sess := c.Session()
	if !sess.LoggedIn {
		s.replyCode(c, f, errcode.AuthUnauthorized, errcode.Message(errcode.AuthUnauthorized), nil)
		return
	}
	if s.conv == nil {
		s.replyCode(c, f, errcode.Internal, "conversation not ready", nil)
		return
	}
	s.refreshSessionRoutes(c, sess, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body, code := call(ctx, sess.SDKAppID, sess.UserID, f.Body)
	s.replyCode(c, f, code, errcode.Message(code), body)
}

func (s *Server) handleConvList(c *Conn, f *Frame) {
	s.handleConvCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
		return s.conv.List(ctx, sdkAppID, userID, body)
	})
}

func (s *Server) handleConvPin(c *Conn, f *Frame) {
	s.handleConvCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
		return s.conv.Pin(ctx, sdkAppID, userID, body)
	})
}

func (s *Server) handleConvMute(c *Conn, f *Frame) {
	s.handleConvCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
		return s.conv.Mute(ctx, sdkAppID, userID, body)
	})
}

func (s *Server) handleConvDelete(c *Conn, f *Frame) {
	s.handleConvCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
		return s.conv.Delete(ctx, sdkAppID, userID, body)
	})
}

func (s *Server) handleConvRead(c *Conn, f *Frame) {
	s.handleConvCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
		return s.conv.Read(ctx, sdkAppID, userID, body)
	})
}

func (s *Server) handleSyncPull(c *Conn, f *Frame) {
	s.handleConvCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
		return s.conv.SyncPull(ctx, sdkAppID, userID, body)
	})
}

func (s *Server) handleMediaCommand(c *Conn, f *Frame, call func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)) {
	sess := c.Session()
	if !sess.LoggedIn {
		s.replyCode(c, f, errcode.AuthUnauthorized, errcode.Message(errcode.AuthUnauthorized), nil)
		return
	}
	if s.media == nil {
		s.replyCode(c, f, errcode.Internal, "media not ready", nil)
		return
	}
	s.refreshSessionRoutes(c, sess, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body, code := call(ctx, sess.SDKAppID, sess.UserID, f.Body)
	s.replyCode(c, f, code, errcode.Message(code), body)
}

func (s *Server) handleProfileCommand(c *Conn, f *Frame, call func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)) {
	sess := c.Session()
	if !sess.LoggedIn {
		s.replyCode(c, f, errcode.AuthUnauthorized, errcode.Message(errcode.AuthUnauthorized), nil)
		return
	}
	if s.profile == nil {
		s.replyCode(c, f, errcode.Internal, "profile not ready", nil)
		return
	}
	s.refreshSessionRoutes(c, sess, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body, code := call(ctx, sess.SDKAppID, sess.UserID, f.Body)
	s.replyCode(c, f, code, errcode.Message(code), body)
}

func (s *Server) handlePresenceCommand(c *Conn, f *Frame, call func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)) {
	sess := c.Session()
	if !sess.LoggedIn {
		s.replyCode(c, f, errcode.AuthUnauthorized, errcode.Message(errcode.AuthUnauthorized), nil)
		return
	}
	if s.presence == nil {
		s.replyCode(c, f, errcode.Internal, "presence not ready", nil)
		return
	}
	s.refreshSessionRoutes(c, sess, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body, code := call(ctx, sess.SDKAppID, sess.UserID, f.Body)
	s.replyCode(c, f, code, errcode.Message(code), body)
}

func (s *Server) handlePushCommand(c *Conn, f *Frame, call func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)) {
	sess := c.Session()
	if !sess.LoggedIn {
		s.replyCode(c, f, errcode.AuthUnauthorized, errcode.Message(errcode.AuthUnauthorized), nil)
		return
	}
	if s.push == nil {
		s.replyCode(c, f, errcode.Internal, "push not ready", nil)
		return
	}
	s.refreshSessionRoutes(c, sess, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body, code := call(ctx, sess.SDKAppID, sess.UserID, f.Body)
	s.replyCode(c, f, code, errcode.Message(code), body)
}

func (s *Server) handleGroupCommand(c *Conn, f *Frame, call func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)) {
	sess := c.Session()
	if !sess.LoggedIn {
		s.replyCode(c, f, errcode.AuthUnauthorized, errcode.Message(errcode.AuthUnauthorized), nil)
		return
	}
	if s.group == nil {
		s.replyCode(c, f, errcode.Internal, "group not ready", nil)
		return
	}
	s.refreshSessionRoutes(c, sess, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body, code := call(ctx, sess.SDKAppID, sess.UserID, f.Body)
	s.replyCode(c, f, code, errcode.Message(code), body)
}

func (s *Server) handleAVCommand(c *Conn, f *Frame, call func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)) {
	sess := c.Session()
	if !sess.LoggedIn {
		s.replyCode(c, f, errcode.AuthUnauthorized, errcode.Message(errcode.AuthUnauthorized), nil)
		return
	}
	if s.av == nil {
		s.replyCode(c, f, errcode.Internal, "av signaling not ready", nil)
		return
	}
	s.refreshSessionRoutes(c, sess, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body, code := call(ctx, sess.SDKAppID, sess.UserID, f.Body)
	s.replyCode(c, f, code, errcode.Message(code), body)
}

func (s *Server) handleDeskCommand(c *Conn, f *Frame, call func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int)) {
	sess := c.Session()
	if !sess.LoggedIn {
		s.replyCode(c, f, errcode.AuthUnauthorized, errcode.Message(errcode.AuthUnauthorized), nil)
		return
	}
	if s.desk == nil {
		s.replyCode(c, f, errcode.Internal, "desk not ready", nil)
		return
	}
	s.refreshSessionRoutes(c, sess, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body, code := call(ctx, sess.SDKAppID, sess.UserID, f.Body)
	s.replyCode(c, f, code, errcode.Message(code), body)
}

func (s *Server) handleGroupSend(c *Conn, f *Frame) {
	s.handleGroupCommand(c, f, func(ctx context.Context, sdkAppID, userID string, body json.RawMessage) (any, int) {
		type connAwareSender interface {
			SendFromConn(ctx context.Context, sdkAppID, fromID, connID string, body json.RawMessage) (any, int)
		}
		if sender, ok := s.group.(connAwareSender); ok {
			return sender.SendFromConn(ctx, sdkAppID, userID, c.ID, body)
		}
		return s.group.Send(ctx, sdkAppID, userID, body)
	})
}

func (s *Server) replyCode(c *Conn, req *Frame, code int, msg string, body any) {
	sess := c.Session()
	resp, err := Response(req, sess.SDKAppID, sess.UserID, code, msg, body)
	if err != nil {
		s.log.Error("build response failed", "conn_id", c.ID, "cmd", req.Cmd, "err", err)
		return
	}
	data, err := EncodeFrame(resp)
	if err != nil {
		s.log.Error("encode response failed", "conn_id", c.ID, "cmd", req.Cmd, "err", err)
		return
	}
	c.Send(data)
}

// BuildPushFrame 构建并编码下行推送帧，供集群推送复用。
func (s *Server) BuildPushFrame(cmd, sdkAppID, userID, pushID string, body any) ([]byte, error) {
	frame, err := Push(cmd, sdkAppID, userID, pushID, body)
	if err != nil {
		return nil, err
	}
	return EncodeFrame(frame)
}

// DeliverFrame 将已编码帧投递到本机目标连接（connID 为空则投递该用户全部连接）。
// 返回成功入队的连接数；本方法严格非阻塞。
func (s *Server) DeliverFrame(sdkAppID, userID, connID, excludeConnID string, frame []byte) int {
	if len(frame) == 0 {
		return 0
	}
	if connID != "" {
		c := s.hub.Get(connID)
		if c == nil {
			return 0
		}
		sess := c.Session()
		if !sess.LoggedIn || sess.SDKAppID != sdkAppID || sess.UserID != userID {
			return 0
		}
		if excludeConnID != "" && c.ID == excludeConnID {
			return 0
		}
		if c.Send(frame) {
			return 1
		}
		return 0
	}
	conns := s.hub.FindByUser(sdkAppID, userID)
	n := 0
	for _, c := range conns {
		if excludeConnID != "" && c.ID == excludeConnID {
			continue
		}
		if c.Send(frame) {
			n++
		}
	}
	return n
}

// KickLocal 踢掉本机目标连接（connID 为空则踢该用户全部连接）。
func (s *Server) KickLocal(sdkAppID, userID, connID, reason string) int {
	if connID != "" {
		c := s.hub.Get(connID)
		if c == nil {
			return 0
		}
		sess := c.Session()
		if !sess.LoggedIn || sess.SDKAppID != sdkAppID || sess.UserID != userID {
			return 0
		}
		s.kickConn(c, reason)
		return 1
	}
	conns := s.hub.FindByUser(sdkAppID, userID)
	for _, c := range conns {
		s.kickConn(c, reason)
	}
	return len(conns)
}

// PushToUser 实现 c2c.Pusher：向指定租户与用户在本机的全部已登录连接投递下行推送帧。
// 返回成功入队的连接数；本方法严格非阻塞。集群场景请注入 connrpc.Cluster 作为 Pusher。
func (s *Server) PushToUser(sdkAppID, userID, cmd, pushID string, body any) int {
	return s.PushToUserExcept(sdkAppID, userID, "", cmd, pushID, body)
}

// PushToUserExcept 向指定用户在排除 excludeConnID 后的其余本机连接投递下行推送帧（用于发送方多端回显）。
func (s *Server) PushToUserExcept(sdkAppID, userID, excludeConnID, cmd, pushID string, body any) int {
	data, err := s.BuildPushFrame(cmd, sdkAppID, userID, pushID, body)
	if err != nil {
		s.log.Error("build push failed", "sdk_app_id", sdkAppID, "user", userID, "cmd", cmd, "err", err)
		return 0
	}
	return s.DeliverFrame(sdkAppID, userID, "", excludeConnID, data)
}

// KickUser 踢掉指定租户下目标用户的在线连接；若已注入 ClusterKicker 则同时踢远端。
func (s *Server) KickUser(sdkAppID, userID, reason string) int {
	if s.cluster != nil {
		return s.cluster.KickMatching(sdkAppID, userID, reason, nil)
	}
	return s.KickLocal(sdkAppID, userID, "", reason)
}

// WatchHeartbeat 定期巡检本机所有连接的心跳活跃时间，超时连接将被主动关闭并触发清理；
// 当 ctx 被取消时退出循环，用于服务优雅停机。
func (s *Server) WatchHeartbeat(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			timeout := s.cfg.Heartbeat.ServerTimeout
			now := time.Now()
			for _, c := range s.hub.All() {
				if now.Sub(c.LastActive()) > timeout {
					sess := c.Session()
					s.log.Info("heartbeat timeout",
						"sdk_app_id", sess.SDKAppID,
						"user", sess.UserID,
						"conn_id", c.ID,
					)
					c.Close()
				}
			}
		}
	}
}

// CloseAll 通知所有延迟关闭协程退出，并强制关闭本机全部存活连接。
func (s *Server) CloseAll() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
	for _, c := range s.hub.All() {
		c.Close()
	}
}

// Wait 阻塞等待所有连接读写协程及路由清理完成，若 ctx 超时则返回 ctx.Err()。
func (s *Server) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// NormalizePlatform 将客户端上报的平台标识规范化为去首尾空白的小写字符串。
func NormalizePlatform(p string) string {
	return strings.ToLower(strings.TrimSpace(p))
}
