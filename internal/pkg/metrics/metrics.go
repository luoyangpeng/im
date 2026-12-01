// Package metrics 提供 IM 进程内轻量级原子指标计数器，满足各切片 DoD 可观测性要求。
package metrics

import "sync/atomic"

// Counters 保存网关连接、登录、踢下线及单聊发送的核心计数器，所有字段均并发安全。
type Counters struct {
	Connections atomic.Int64 // 当前存活的 WebSocket 连接数
	LoginOK     atomic.Int64 // 登录成功累计次数
	LoginFail   atomic.Int64 // 登录失败累计次数
	C2CSendOK   atomic.Int64 // 单聊发送成功（含幂等命中）累计次数
	C2CSendFail atomic.Int64 // 单聊发送失败累计次数
	Kick        atomic.Int64 // 触发踢下线累计次数
}

// Snapshot 返回当前各指标计数器的瞬时快照，键名统一使用 snake_case。
func (c *Counters) Snapshot() map[string]int64 {
	return map[string]int64{
		"connections":   c.Connections.Load(),
		"login_ok":      c.LoginOK.Load(),
		"login_fail":    c.LoginFail.Load(),
		"c2c_send_ok":   c.C2CSendOK.Load(),
		"c2c_send_fail": c.C2CSendFail.Load(),
		"kick":          c.Kick.Load(),
	}
}
