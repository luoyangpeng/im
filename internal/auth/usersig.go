// Package auth 实现基于 HMAC-SHA256 的 UserSig 签发校验及租户登录鉴权服务。
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrExpired 表示 UserSig 签名合法但 expire_at 早于当前时间，客户端需重新签发。
	ErrExpired = errors.New("usersig expired")
	// ErrInvalidSig 表示 UserSig 格式异常、密钥为空或 HMAC 签名校验未通过。
	ErrInvalidSig = errors.New("invalid usersig")
)

// Claims 表示解析校验通过后的 UserSig 声明信息。
type Claims struct {
	ExpireAt int64
	IssuedAt int64 // 旧版单字段格式为 0
}

// Sign 生成基于 HMAC-SHA256 的 UserSig。
// 载荷明文格式为 "sdk_app_id:user_id:expire_at"，返回格式为 "base64url(expire_at).hex(hmac)"。
func Sign(secret, sdkAppID, userID string, expireAt int64) string {
	payload := fmt.Sprintf("%s:%s:%d", sdkAppID, userID, expireAt)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))
	expPart := base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(expireAt, 10)))
	return expPart + "." + sig
}

// SignWithIssuedAt 生成包含签发时间（issued_at）的 UserSig，用于支持按 auth:invalid_before 精准吊销旧票据。
// 载荷明文格式为 "sdk_app_id:user_id:expire_at:issued_at"，返回格式为 "base64url(expire_at:issued_at).hex(hmac)"。
func SignWithIssuedAt(secret, sdkAppID, userID string, issuedAt, expireAt int64) string {
	payload := fmt.Sprintf("%s:%s:%d:%d", sdkAppID, userID, expireAt, issuedAt)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))
	metaPart := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d:%d", expireAt, issuedAt)))
	return metaPart + "." + sig
}

// Verify 校验 UserSig 的格式、HMAC 签名及有效期。
// 为防止篡改过期时间触发时序/状态探测，会先以常量时间校验 HMAC 签名，通过后再判断过期时间。
// 返回 nil 表示有效，否则返回 ErrInvalidSig 或 ErrExpired。
func Verify(secret, sdkAppID, userID, userSig string, now time.Time) error {
	_, err := VerifyWithClaims(secret, sdkAppID, userID, userSig, now)
	return err
}

// VerifyWithClaims 校验 UserSig 并返回解析后的 Claims（同时兼容旧版 expire_at 与新版 expire_at:issued_at）。
func VerifyWithClaims(secret, sdkAppID, userID, userSig string, now time.Time) (*Claims, error) {
	if secret == "" || sdkAppID == "" || userID == "" || userSig == "" {
		return nil, ErrInvalidSig
	}
	parts := strings.Split(userSig, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, ErrInvalidSig
	}
	metaBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalidSig
	}
	metaParts := strings.Split(string(metaBytes), ":")
	var claims Claims
	var expected string
	switch len(metaParts) {
	case 1:
		exp, err := strconv.ParseInt(metaParts[0], 10, 64)
		if err != nil {
			return nil, ErrInvalidSig
		}
		claims.ExpireAt = exp
		expected = Sign(secret, sdkAppID, userID, exp)
	case 2:
		exp, err1 := strconv.ParseInt(metaParts[0], 10, 64)
		iat, err2 := strconv.ParseInt(metaParts[1], 10, 64)
		if err1 != nil || err2 != nil || iat <= 0 {
			return nil, ErrInvalidSig
		}
		claims.ExpireAt = exp
		claims.IssuedAt = iat
		expected = SignWithIssuedAt(secret, sdkAppID, userID, iat, exp)
	default:
		return nil, ErrInvalidSig
	}

	if !hmac.Equal([]byte(expected), []byte(userSig)) {
		return nil, ErrInvalidSig
	}
	if now.Unix() > claims.ExpireAt {
		return nil, ErrExpired
	}
	return &claims, nil
}
