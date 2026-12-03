package auth

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"im/internal/config"
	"im/internal/pkg/errcode"
)

const invalidBeforeKeyFmt = "auth:invalid_before:%s:%s" // auth:invalid_before:{sdk_app_id}:{user_id}

// RevocationStore 定义账号登录态吊销时间线的读取与写入抽象。
type RevocationStore interface {
	GetInvalidBefore(ctx context.Context, sdkAppID, userID string) (int64, error)
	SetInvalidBefore(ctx context.Context, sdkAppID, userID string, ts int64, ttl time.Duration) error
}

// RedisRevocationStore 基于 Redis 存储 auth:invalid_before 时间线。
type RedisRevocationStore struct {
	rdb *redis.Client
}

// NewRedisRevocationStore 创建基于 Redis 的账号失效时间线存储。
func NewRedisRevocationStore(rdb *redis.Client) *RedisRevocationStore {
	return &RedisRevocationStore{rdb: rdb}
}

// GetInvalidBefore 读取账号失效时间线（Unix 秒）；不存在返回 0。
func (r *RedisRevocationStore) GetInvalidBefore(ctx context.Context, sdkAppID, userID string) (int64, error) {
	val, err := r.rdb.Get(ctx, fmt.Sprintf(invalidBeforeKeyFmt, sdkAppID, userID)).Result()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get auth invalid_before: %w", err)
	}
	ts, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse auth invalid_before: %w", err)
	}
	return ts, nil
}

// SetInvalidBefore 写入账号失效时间线并设置 TTL。
func (r *RedisRevocationStore) SetInvalidBefore(ctx context.Context, sdkAppID, userID string, ts int64, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	if err := r.rdb.Set(ctx, fmt.Sprintf(invalidBeforeKeyFmt, sdkAppID, userID), ts, ttl).Err(); err != nil {
		return fmt.Errorf("set auth invalid_before: %w", err)
	}
	return nil
}

// Service 提供多租户 UserSig 登录校验与多端登录策略查询能力。
type Service struct {
	cfg        *config.Config
	revocation RevocationStore

	mu              sync.RWMutex
	multiLoginByApp map[string]string // 受 mu 保护：sdk_app_id -> 热覆盖多端策略
}

// New 创建鉴权服务实例。
func New(cfg *config.Config) *Service {
	return &Service{cfg: cfg}
}

// SetRevocationStore 注入账号失效吊销存储（由 cmd/im 在启动阶段注入；可为空）。
func (s *Service) SetRevocationStore(store RevocationStore) {
	s.revocation = store
}

// Secret 按 sdk_app_id 查询租户签名密钥。
func (s *Service) Secret(sdkAppID string) (string, bool) {
	secret, ok := s.cfg.Auth.Secrets[sdkAppID]
	return secret, ok
}

// VerifyLogin 校验客户端登录请求中的租户、用户标识、UserSig 与失效时间线。
// 禁止 sdkAppID 或 userID 包含冒号分隔符，以防破坏签名载荷与 Redis 键边界。
// 返回 internal/pkg/errcode 中定义的业务错误码。
func (s *Service) VerifyLogin(sdkAppID, userID, userSig string) int {
	if sdkAppID == "" || userID == "" || userSig == "" {
		return errcode.AuthInvalidParam
	}
	if strings.Contains(sdkAppID, ":") || strings.Contains(userID, ":") {
		return errcode.AuthInvalidParam
	}
	secret, ok := s.Secret(sdkAppID)
	if !ok || secret == "" {
		return errcode.AuthInvalidParam
	}
	claims, err := VerifyWithClaims(secret, sdkAppID, userID, userSig, time.Now().UTC())
	if err != nil {
		if errors.Is(err, ErrExpired) {
			return errcode.AuthExpired
		}
		return errcode.AuthInvalidSig
	}
	if s.revocation != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		invalidBefore, rerr := s.revocation.GetInvalidBefore(ctx, sdkAppID, userID)
		cancel()
		if rerr != nil {
			return errcode.Internal
		}
		if invalidBefore > 0 {
			if claims.IssuedAt == 0 || claims.IssuedAt < invalidBefore {
				return errcode.AuthAccountInvalidated
			}
		}
	}
	return errcode.OK
}

// InvalidateAccount 将账号失效时间线推进至指定时间，早于该时间签发的 UserSig 将被拒绝登录。
func (s *Service) InvalidateAccount(ctx context.Context, sdkAppID, userID string, invalidBefore int64, ttl time.Duration) error {
	if s.revocation == nil {
		return nil
	}
	return s.revocation.SetInvalidBefore(ctx, sdkAppID, userID, invalidBefore, ttl)
}

// MultiLoginPolicy 返回全局 YAML 默认多端登录策略（无租户覆盖时使用）。
func (s *Service) MultiLoginPolicy() string {
	return s.MultiLoginPolicyFor("")
}

// MultiLoginPolicyFor 返回指定租户生效的多端登录策略（热覆盖优先，否则 YAML 默认）。
func (s *Service) MultiLoginPolicyFor(sdkAppID string) string {
	if sdkAppID != "" {
		s.mu.RLock()
		p, ok := s.multiLoginByApp[sdkAppID]
		s.mu.RUnlock()
		if ok && p != "" {
			return p
		}
	}
	if s.cfg.Auth.MultiLoginPolicy == "" {
		return config.MultiLoginKickSamePlatform
	}
	return s.cfg.Auth.MultiLoginPolicy
}

// SetMultiLoginPolicyOverride 热覆盖指定租户的多端登录策略（供 Admin 应用配置写入）。
func (s *Service) SetMultiLoginPolicyOverride(sdkAppID, policy string) {
	sdkAppID = strings.TrimSpace(sdkAppID)
	policy = strings.TrimSpace(policy)
	if sdkAppID == "" || policy == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.multiLoginByApp == nil {
		s.multiLoginByApp = make(map[string]string)
	}
	s.multiLoginByApp[sdkAppID] = policy
}
