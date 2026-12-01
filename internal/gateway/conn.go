package gateway

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// Session 表示单条连接的登录会话快照，为值类型，可安全跨协程读取。
type Session struct {
	SDKAppID string
	UserID   string
	Platform string // 规范化后的客户端平台标识，如 web / ios / android
	DeviceID string
	LoggedIn bool
}

// Conn 表示网关层维护的单条 WebSocket 长连接及其并发安全的会话状态。
// 所有下行写操作必须经由 Send 投递到有界 sendCh，并由唯一 writeLoop 串行写回客户端。
type Conn struct {
	ID string // 连接全局唯一标识（UUID），初始化后只读

	ws          *websocket.Conn
	sendCh      chan []byte  // 有界下行队列，仅允许 writeLoop 消费
	lastActive  atomic.Int64 // 最近一次收包/Pong 活跃时间戳（UnixNano）
	lastRefresh atomic.Int64 // 最近一次续期 Redis 在线路由的时间戳（UnixNano）

	// mu 同时保护 session 与 closed/sendCh 关闭状态，避免 Send 与 Close 产生 send on closed channel panic。
	mu          sync.RWMutex
	session     Session
	closed      bool
	closeWSOnce sync.Once
}

func newConn(id string, ws *websocket.Conn, sendBuf int) *Conn {
	c := &Conn{
		ID:     id,
		ws:     ws,
		sendCh: make(chan []byte, sendBuf),
	}
	c.touch()
	return c
}

func (c *Conn) touch() {
	c.lastActive.Store(time.Now().UnixNano())
}

// LastActive 返回该连接最近一次活跃时间。
func (c *Conn) LastActive() time.Time {
	return time.Unix(0, c.lastActive.Load())
}

// Session 返回当前连接登录状态的线程安全快照。
func (c *Conn) Session() Session {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.session
}

// Login 原子地将连接标记为已登录并写入会话信息。
// 若连接已处于登录态则返回 false，用于阻止同连接重复登录或切换账号。
func (c *Conn) Login(sdkAppID, userID, platform, deviceID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session.LoggedIn {
		return false
	}
	c.session = Session{
		SDKAppID: sdkAppID,
		UserID:   userID,
		Platform: platform,
		DeviceID: deviceID,
		LoggedIn: true,
	}
	c.lastRefresh.Store(time.Now().UnixNano())
	return true
}

// Logout 原子地将连接从登录态切换为未登录态，返回切换前的会话快照以及是否原本处于登录态。
// 仅当返回 true 的调用方负责清理该连接对应的 Redis 路由与会话，避免重复清理。
func (c *Conn) Logout() (Session, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	prev := c.session
	if !c.session.LoggedIn {
		return prev, false
	}
	c.session.LoggedIn = false
	return prev, true
}

// ShouldRefreshRoute 判断距离上次续期 Redis 路由是否已超过 interval，并原子推进刷新时间戳。
func (c *Conn) ShouldRefreshRoute(interval time.Duration) bool {
	now := time.Now().UnixNano()
	last := c.lastRefresh.Load()
	if now-last < interval.Nanoseconds() {
		return false
	}
	return c.lastRefresh.CompareAndSwap(last, now)
}

// MarkRouteRefreshed 显式记录一次 Redis 路由续期完成时间。
func (c *Conn) MarkRouteRefreshed() {
	c.lastRefresh.Store(time.Now().UnixNano())
}

// Send 非阻塞地向连接下行队列投递一帧数据。
// 若连接已关闭或下行缓冲区已满则立即返回 false，防止慢客户端阻塞业务协程或引发 panic。
func (c *Conn) Send(data []byte) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.closed {
		return false
	}
	select {
	case c.sendCh <- data:
		return true
	default:
		return false
	}
}

// CloseGraceful 关闭下行发送队列，待 writeLoop 刷写完队列中已有消息后再关闭底层 WebSocket 连接。
// 该方法具备幂等性。
func (c *Conn) CloseGraceful() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	close(c.sendCh)
	c.mu.Unlock()
}

// Close 立即关闭下行队列并强制断开底层 WebSocket 连接（用于心跳超时、异常断开与停机）。
// 该方法具备幂等性，且不在持锁期间执行网络 I/O。
func (c *Conn) Close() {
	c.CloseGraceful()
	c.closeWS()
}

func (c *Conn) closeWS() {
	c.closeWSOnce.Do(func() {
		if c.ws != nil {
			// 底层连接关闭时忽略已断连场景产生的非关键错误。
			_ = c.ws.Close()
		}
	})
}
