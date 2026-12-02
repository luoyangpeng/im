package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const uploadTicketKeyFmt = "media:upload:%s:%s" // media:upload:{sdk_app_id}:{object_key}

// UploadTicket 记录预签名上传临时票据，用于 media.finish 时校验归属与元数据。
type UploadTicket struct {
	SDKAppID  string    `json:"sdk_app_id"`
	UserID    string    `json:"user_id"`
	MediaType string    `json:"media_type"`
	ObjectKey string    `json:"object_key"`
	MIME      string    `json:"mime"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

// TicketStore 定义媒体上传票据存储抽象，便于单测替换。
type TicketStore interface {
	SaveTicket(ctx context.Context, ticket UploadTicket, ttl time.Duration) error
	ConsumeTicket(ctx context.Context, sdkAppID, objectKey string) (*UploadTicket, error)
}

// Store 基于 Redis 存储预签名上传票据。
type Store struct {
	rdb *redis.Client
}

// NewStore 创建媒体票据存储实例。
func NewStore(rdb *redis.Client) *Store {
	return &Store{rdb: rdb}
}

func ticketKey(sdkAppID, objectKey string) string {
	return fmt.Sprintf(uploadTicketKeyFmt, sdkAppID, objectKey)
}

// SaveTicket 保存上传票据并设置过期时间。
func (s *Store) SaveTicket(ctx context.Context, ticket UploadTicket, ttl time.Duration) error {
	raw, err := json.Marshal(ticket)
	if err != nil {
		return fmt.Errorf("marshal upload ticket: %w", err)
	}
	if err := s.rdb.Set(ctx, ticketKey(ticket.SDKAppID, ticket.ObjectKey), raw, ttl).Err(); err != nil {
		return fmt.Errorf("redis set upload ticket: %w", err)
	}
	return nil
}

// consumeTicketScript 兼容 Redis < 6.2（无 GETDEL）的原子读删脚本。
var consumeTicketScript = redis.NewScript(`
local v = redis.call("GET", KEYS[1])
if v then
  redis.call("DEL", KEYS[1])
end
return v
`)

// ConsumeTicket 原子读取并消费上传票据；不存在或已过期时返回 (nil, nil)。
func (s *Store) ConsumeTicket(ctx context.Context, sdkAppID, objectKey string) (*UploadTicket, error) {
	val, err := consumeTicketScript.Run(ctx, s.rdb, []string{ticketKey(sdkAppID, objectKey)}).Text()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("redis consume upload ticket: %w", err)
	}
	if val == "" {
		return nil, nil
	}
	var ticket UploadTicket
	if err := json.Unmarshal([]byte(val), &ticket); err != nil {
		return nil, fmt.Errorf("unmarshal upload ticket: %w", err)
	}
	return &ticket, nil
}
