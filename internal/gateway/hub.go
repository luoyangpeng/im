package gateway

import "sync"

// Hub 维护本机所有存活 WebSocket 连接的内存索引（按 conn_id 与 sdk_app_id:user_id 双索引）。
// NOTE: 若需同时获取 Hub.mu 与 Conn.mu，全包统一遵循先 Hub.mu 后 Conn.mu 的加锁顺序，防止死锁。
type Hub struct {
	mu       sync.RWMutex
	byConn   map[string]*Conn
	byUser   map[string]map[string]*Conn // key: sdk_app_id:user_id -> conn_id -> Conn
	connUser map[string]string           // 记录 conn_id 当前绑定的 userKey，确保 Remove 完整清理无残留
}

// NewHub 创建本机连接索引表。
func NewHub() *Hub {
	return &Hub{
		byConn:   make(map[string]*Conn),
		byUser:   make(map[string]map[string]*Conn),
		connUser: make(map[string]string),
	}
}

func userKey(sdkAppID, userID string) string {
	return sdkAppID + ":" + userID
}

// Add 注册新建立的连接；若连接已带登录会话则同步建立用户索引。
func (h *Hub) Add(c *Conn) {
	sess := c.Session()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.byConn[c.ID] = c
	if sess.UserID == "" {
		return
	}
	h.bindUserLocked(c, userKey(sess.SDKAppID, sess.UserID))
}

// BindUser 在连接完成登录后将其绑定到对应租户与用户的索引表中。
func (h *Hub) BindUser(c *Conn) {
	sess := c.Session()
	if sess.SDKAppID == "" || sess.UserID == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.byConn[c.ID]; !ok {
		return
	}
	h.bindUserLocked(c, userKey(sess.SDKAppID, sess.UserID))
}

func (h *Hub) bindUserLocked(c *Conn, uk string) {
	if oldKey, exists := h.connUser[c.ID]; exists && oldKey != uk {
		h.unlinkUserLocked(oldKey, c.ID)
	}
	if h.byUser[uk] == nil {
		h.byUser[uk] = make(map[string]*Conn)
	}
	h.byUser[uk][c.ID] = c
	h.connUser[c.ID] = uk
}

func (h *Hub) unlinkUserLocked(uk, connID string) {
	if m := h.byUser[uk]; m != nil {
		delete(m, connID)
		if len(m) == 0 {
			delete(h.byUser, uk)
		}
	}
}

// Remove 将连接从 conn_id 索引和用户索引中彻底移除。
func (h *Hub) Remove(c *Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.byConn, c.ID)
	if uk, ok := h.connUser[c.ID]; ok {
		h.unlinkUserLocked(uk, c.ID)
		delete(h.connUser, c.ID)
	}
}

// Get 按 conn_id 查找连接。
func (h *Hub) Get(connID string) *Conn {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.byConn[connID]
}

// FindByUserPlatform 返回指定租户、用户及平台下所有处于登录态的连接快照。
func (h *Hub) FindByUserPlatform(sdkAppID, userID, platform string) []*Conn {
	h.mu.RLock()
	defer h.mu.RUnlock()
	m := h.byUser[userKey(sdkAppID, userID)]
	out := make([]*Conn, 0, len(m))
	for _, c := range m {
		sess := c.Session()
		if sess.LoggedIn && sess.Platform == platform {
			out = append(out, c)
		}
	}
	return out
}

// FindByUser 返回指定租户与用户下所有处于登录态的连接快照。
func (h *Hub) FindByUser(sdkAppID, userID string) []*Conn {
	h.mu.RLock()
	defer h.mu.RUnlock()
	m := h.byUser[userKey(sdkAppID, userID)]
	out := make([]*Conn, 0, len(m))
	for _, c := range m {
		if c.Session().LoggedIn {
			out = append(out, c)
		}
	}
	return out
}

// All 返回本机所有存活连接的快照切片。
// 先释放读锁返回快照，避免调用方在遍历执行 Close/Send 时与 Hub 写锁产生死锁。
func (h *Hub) All() []*Conn {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]*Conn, 0, len(h.byConn))
	for _, c := range h.byConn {
		out = append(out, c)
	}
	return out
}
