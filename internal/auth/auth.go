package auth

import (
	"errors"
	"strings"
	"time"

	"im/internal/config"
	"im/internal/pkg/errcode"
)

// Service 提供多租户 UserSig 登录校验与多端登录策略查询能力。
type Service struct {
	cfg *config.Config
}

// New 创建鉴权服务实例。
func New(cfg *config.Config) *Service {
	return &Service{cfg: cfg}
}

// Secret 按 sdk_app_id 查询租户签名密钥。
func (s *Service) Secret(sdkAppID string) (string, bool) {
	secret, ok := s.cfg.Auth.Secrets[sdkAppID]
	return secret, ok
}

// VerifyLogin 校验客户端登录请求中的租户、用户标识与 UserSig。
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
	err := Verify(secret, sdkAppID, userID, userSig, time.Now().UTC())
	if err == nil {
		return errcode.OK
	}
	if errors.Is(err, ErrExpired) {
		return errcode.AuthExpired
	}
	return errcode.AuthInvalidSig
}

// MultiLoginPolicy 返回当前生效的多端登录策略。
func (s *Service) MultiLoginPolicy() string {
	if s.cfg.Auth.MultiLoginPolicy == "" {
		return config.MultiLoginKickSamePlatform
	}
	return s.cfg.Auth.MultiLoginPolicy
}
