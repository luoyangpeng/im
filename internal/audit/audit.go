// Package audit 提供管理操作审计日志的异步落库与分页查询能力。
// 覆盖 /v1/admin 与 /v1/desk 的全部写方法（POST/PUT/DELETE）：
// 请求路径仅向缓冲通道投递审计条目，由后台协程串行写入 MySQL，失败仅记日志不影响请求。
package audit

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// 审计接口域取值。
const (
	DomainAdmin = "admin" // /v1/admin 管理接口
	DomainDesk  = "desk"  // /v1/desk 客服接口
)

// 审计结果取值。
const (
	ResultOK     = "ok"     // 操作成功（HTTP 2xx）
	ResultFailed = "failed" // 操作失败（其余状态码）
)

const (
	// queueCap 为异步写入缓冲容量；突发写请求超出容量时丢弃并告警，保证请求路径永不被审计阻塞。
	queueCap = 512
	// flushBatch 为后台协程单次最多连续写入的条目数，避免长时间占用连接。
	flushBatch = 64
	maxStrLen  = 500 // detail 等长字段截断保护
)

// Entry 表示一条管理操作审计日志。
type Entry struct {
	ID        int64     `json:"id"`
	SDKAppID  string    `json:"sdk_app_id"`
	Domain    string    `json:"domain"`
	Operator  string    `json:"operator"`
	Action    string    `json:"action"`
	Target    string    `json:"target"`
	Detail    string    `json:"detail"`
	IP        string    `json:"ip"`
	Result    string    `json:"result"`
	LatencyMS int64     `json:"latency_ms"`
	CreatedAt time.Time `json:"created_at"`
}

// Store 基于 MySQL 持久化与查询审计日志。
type Store struct {
	db *sql.DB
}

// NewStore 创建审计存储实例。
func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// Insert 写入单条审计日志。
func (s *Store) Insert(ctx context.Context, e *Entry) error {
	createdAt := e.CreatedAt.UTC().Truncate(time.Microsecond)
	_, err := s.db.ExecContext(ctx, `
INSERT INTO im_admin_audit_logs
	(sdk_app_id, domain, operator, action, target, detail, ip, result, latency_ms, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.SDKAppID, e.Domain, e.Operator, e.Action, e.Target, e.Detail, e.IP, e.Result, e.LatencyMS, createdAt)
	if err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	return nil
}

// List 按 id 倒序游标分页查询审计日志；afterID 为上一页最后一条 id（首页传 0）。
// 返回条目按 created_at 倒序（id 单调近似），hasMore 表示还有后续页。
func (s *Store) List(ctx context.Context, sdkAppID, operator, action string, afterID int64, limit int) ([]Entry, bool, error) {
	query := `
SELECT id, sdk_app_id, domain, operator, action, target, detail, ip, result, latency_ms, created_at
FROM im_admin_audit_logs
WHERE sdk_app_id = ?`
	args := []any{sdkAppID}
	if afterID > 0 {
		query += ` AND id < ?`
		args = append(args, afterID)
	}
	if operator != "" {
		query += ` AND operator = ?`
		args = append(args, operator)
	}
	if action != "" {
		query += ` AND action = ?`
		args = append(args, action)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, fmt.Errorf("list audit logs: %w", err)
	}
	defer rows.Close()

	out := make([]Entry, 0, limit)
	for rows.Next() {
		var e Entry
		if err := rows.Scan(
			&e.ID, &e.SDKAppID, &e.Domain, &e.Operator, &e.Action, &e.Target,
			&e.Detail, &e.IP, &e.Result, &e.LatencyMS, &e.CreatedAt,
		); err != nil {
			return nil, false, fmt.Errorf("scan audit log: %w", err)
		}
		e.CreatedAt = e.CreatedAt.UTC()
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("list audit logs rows: %w", err)
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

// Recorder 异步审计写入器：Record 非阻塞投递，后台协程串行落库。
type Recorder struct {
	store *Store
	log   *slog.Logger
	ch    chan Entry
	wg    sync.WaitGroup
}

// NewRecorder 创建异步审计写入器。
func NewRecorder(store *Store, log *slog.Logger) *Recorder {
	return &Recorder{store: store, log: log, ch: make(chan Entry, queueCap)}
}

// Start 启动后台写入协程，随 ctx 取消而退出（退出前尽量排空缓冲）。
func (r *Recorder) Start(ctx context.Context) {
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		for {
			select {
			case <-ctx.Done():
				r.drain()
				return
			case e := <-r.ch:
				r.writeOne(e)
			}
		}
	}()
}

// drain 在停机时尽量排空剩余缓冲条目。
func (r *Recorder) drain() {
	for {
		select {
		case e := <-r.ch:
			r.writeOne(e)
		default:
			return
		}
	}
}

func (r *Recorder) writeOne(e Entry) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := r.store.Insert(ctx, &e); err != nil {
		// 审计失败仅记日志：审计链路异常不得影响管理接口可用性。
		r.log.Warn("audit insert failed", "sdk_app_id", e.SDKAppID, "action", e.Action, "err", err)
	}
}

// Record 非阻塞投递一条审计日志；缓冲满时丢弃并告警（可安全忽略的场景见队列容量注释）。
func (r *Recorder) Record(e Entry) {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	if len(e.Detail) > maxStrLen {
		e.Detail = e.Detail[:maxStrLen]
	}
	select {
	case r.ch <- e:
	default:
		r.log.Warn("audit queue full, drop entry", "sdk_app_id", e.SDKAppID, "action", e.Action)
	}
}

// Wait 等待后台协程退出（用于优雅停机）。
func (r *Recorder) Wait() {
	r.wg.Wait()
}

// ClientIP 提取请求来源 IP：优先 X-Forwarded-For 首跳，回退 RemoteAddr 主机部分。
func ClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if i := strings.IndexByte(xff, ','); i > 0 {
			return strings.TrimSpace(xff[:i])
		}
		return xff
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
