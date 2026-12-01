package c2c

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
)

const (
	seqKeyFmt  = "seq:c2c:%s:%s"    // 会话序列号键：seq:c2c:{sdk_app_id}:{conv_key}
	idemKeyFmt = "idem:%s:%s:%s:%s" // 幂等缓存键：idem:{sdk_app_id}:{from_id}:{to_id}:{client_msg_id}

	mysqlErrDuplicateEntry uint16 = 1062
)

var (
	// ErrDuplicateKey 表示 MySQL 唯一索引冲突（错误码 1062），常用于并发发送时的幂等回查兜底。
	ErrDuplicateKey = errors.New("duplicate key")

	// incrIfExistsScript 仅当序列号键存在时原子自增，否则返回 0 以触发冷路径从 MySQL 恢复基准值。
	incrIfExistsScript = redis.NewScript(`
if redis.call("EXISTS", KEYS[1]) == 1 then
	return redis.call("INCR", KEYS[1])
end
return 0
`)

	// initAndIncrScript 在键不存在时用 MySQL 查得的最大 seq 初始化，再原子自增返回新 seq。
	initAndIncrScript = redis.NewScript(`
redis.call("SETNX", KEYS[1], ARGV[1])
return redis.call("INCR", KEYS[1])
`)
)

// Message 表示持久化在 MySQL c2c_messages 表中的单聊消息实体。
type Message struct {
	SDKAppID    string         `json:"sdk_app_id"`
	MsgID       string         `json:"msg_id"`
	ClientMsgID string         `json:"client_msg_id"`
	FromID      string         `json:"from_id"`
	ToID        string         `json:"to_id"`
	ConvKey     string         `json:"conv_key"` // 经 ConvKey 规范化的双方会话键 "min:max"
	MsgSeq      int64          `json:"msg_seq"`
	MsgType     int            `json:"msg_type"` // 消息类型枚举，当前支持 MsgText = 1
	Content     map[string]any `json:"content"`
	Status      string         `json:"status"` // 消息状态：normal | revoked
	CreatedAt   time.Time      `json:"created_at"`
	RevokedAt   *time.Time     `json:"revoked_at,omitempty"`
}

// IdemResult 表示缓存在 Redis 中的幂等命中结果，用于返回与首次发送一致的元信息。
type IdemResult struct {
	MsgID     string    `json:"msg_id"`
	MsgSeq    int64     `json:"msg_seq"`
	CreatedAt time.Time `json:"created_at"`
}

// Store 封装单聊消息在 MySQL 与 Redis 中的持久化、序列号分配与幂等缓存操作。
type Store struct {
	db  *sql.DB
	rdb *redis.Client
}

// NewStore 创建单聊存储实例，绑定 MySQL 连接池与 Redis 客户端。
func NewStore(db *sql.DB, rdb *redis.Client) *Store {
	return &Store{
		db:  db,
		rdb: rdb,
	}
}

// ConvKey 将单聊双方用户 ID 按字典序归一化为 "min:max"，
// 确保双方互发消息落在同一会话索引与序列号空间下。
func ConvKey(a, b string) string {
	if a < b {
		return a + ":" + b
	}
	return b + ":" + a
}

// NextSeq 为指定租户与会话分配严格单调递增的 msg_seq。
// 当 Redis 键因首次会话、重启或驱逐缺失时，先从 MySQL 查询当前最大 seq 并以 Lua 原子初始化，避免序列号回退。
func (s *Store) NextSeq(ctx context.Context, sdkAppID, convKey string) (int64, error) {
	key := fmt.Sprintf(seqKeyFmt, sdkAppID, convKey)
	seq, err := incrIfExistsScript.Run(ctx, s.rdb, []string{key}).Int64()
	if err != nil {
		return 0, fmt.Errorf("incr seq: %w", err)
	}
	if seq > 0 {
		return seq, nil
	}

	maxSeq, err := s.maxSeqFromMySQL(ctx, sdkAppID, convKey)
	if err != nil {
		return 0, fmt.Errorf("load max seq from mysql: %w", err)
	}
	seq, err = initAndIncrScript.Run(ctx, s.rdb, []string{key}, maxSeq).Int64()
	if err != nil {
		return 0, fmt.Errorf("init and incr seq: %w", err)
	}
	return seq, nil
}

func (s *Store) maxSeqFromMySQL(ctx context.Context, sdkAppID, convKey string) (int64, error) {
	var maxSeq int64
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(msg_seq), 0) FROM c2c_messages WHERE sdk_app_id = ? AND conv_key = ?`,
		sdkAppID, convKey,
	).Scan(&maxSeq)
	if err != nil {
		return 0, err
	}
	return maxSeq, nil
}

// Insert 将单聊消息写入 MySQL c2c_messages 表。
// 当触发唯一约束冲突（MySQL 错误码 1062）时，包装返回 ErrDuplicateKey。
func (s *Store) Insert(ctx context.Context, msg *Message) error {
	contentJSON, err := json.Marshal(msg.Content)
	if err != nil {
		return fmt.Errorf("marshal message content: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO c2c_messages (
	sdk_app_id, msg_id, client_msg_id, from_id, to_id, conv_key,
	msg_seq, msg_type, content, status, created_at, revoked_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		msg.SDKAppID,
		msg.MsgID,
		msg.ClientMsgID,
		msg.FromID,
		msg.ToID,
		msg.ConvKey,
		msg.MsgSeq,
		msg.MsgType,
		contentJSON,
		msg.Status,
		msg.CreatedAt.UTC(),
		msg.RevokedAt,
	)
	if err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == mysqlErrDuplicateEntry {
			return fmt.Errorf("insert c2c message: %w", ErrDuplicateKey)
		}
		return fmt.Errorf("insert c2c message: %w", err)
	}
	return nil
}

// FindByClientMsgID 按 (sdk_app_id, from_id, to_id, client_msg_id) 回查已落库消息。
// 未命中时返回 (nil, nil)。
func (s *Store) FindByClientMsgID(ctx context.Context, sdkAppID, fromID, toID, clientMsgID string) (*Message, error) {
	var (
		msg        Message
		contentRaw []byte
		createdAt  time.Time
		revokedAt  sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, `
SELECT sdk_app_id, msg_id, client_msg_id, from_id, to_id, conv_key,
       msg_seq, msg_type, content, status, created_at, revoked_at
FROM c2c_messages
WHERE sdk_app_id = ? AND from_id = ? AND to_id = ? AND client_msg_id = ?
LIMIT 1`,
		sdkAppID, fromID, toID, clientMsgID,
	).Scan(
		&msg.SDKAppID,
		&msg.MsgID,
		&msg.ClientMsgID,
		&msg.FromID,
		&msg.ToID,
		&msg.ConvKey,
		&msg.MsgSeq,
		&msg.MsgType,
		&contentRaw,
		&msg.Status,
		&createdAt,
		&revokedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find by client_msg_id: %w", err)
	}
	if err := json.Unmarshal(contentRaw, &msg.Content); err != nil {
		return nil, fmt.Errorf("unmarshal message content: %w", err)
	}
	msg.CreatedAt = createdAt.UTC()
	if revokedAt.Valid {
		t := revokedAt.Time.UTC()
		msg.RevokedAt = &t
	}
	return &msg, nil
}

func idemKey(sdkAppID, fromID, toID, clientMsgID string) string {
	return fmt.Sprintf(idemKeyFmt, sdkAppID, fromID, toID, clientMsgID)
}

// GetIdem 从 Redis 查询指定发送方、接收方与 client_msg_id 对应的幂等记录。
// 键不存在时返回 (nil, nil)。
func (s *Store) GetIdem(ctx context.Context, sdkAppID, fromID, toID, clientMsgID string) (*IdemResult, error) {
	val, err := s.rdb.Get(ctx, idemKey(sdkAppID, fromID, toID, clientMsgID)).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get idem: %w", err)
	}
	var res IdemResult
	if err := json.Unmarshal([]byte(val), &res); err != nil {
		return nil, fmt.Errorf("unmarshal idem: %w", err)
	}
	return &res, nil
}

// SetIdem 将已落库消息的幂等元信息写入 Redis 并设置过期时间。
func (s *Store) SetIdem(ctx context.Context, sdkAppID, fromID, toID, clientMsgID string, res IdemResult, ttl time.Duration) error {
	data, err := json.Marshal(res)
	if err != nil {
		return fmt.Errorf("marshal idem: %w", err)
	}
	if err := s.rdb.Set(ctx, idemKey(sdkAppID, fromID, toID, clientMsgID), data, ttl).Err(); err != nil {
		return fmt.Errorf("set idem: %w", err)
	}
	return nil
}
