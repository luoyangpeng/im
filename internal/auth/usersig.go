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

// Verify 校验 UserSig 的格式、HMAC 签名及有效期。
// 为防止篡改过期时间触发时序/状态探测，会先以常量时间校验 HMAC 签名，通过后再判断过期时间。
// 返回 nil 表示有效，否则返回 ErrInvalidSig 或 ErrExpired。
func Verify(secret, sdkAppID, userID, userSig string, now time.Time) error {
	if secret == "" || sdkAppID == "" || userID == "" || userSig == "" {
		return ErrInvalidSig
	}
	parts := strings.Split(userSig, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ErrInvalidSig
	}
	expBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return ErrInvalidSig
	}
	expireAt, err := strconv.ParseInt(string(expBytes), 10, 64)
	if err != nil {
		return ErrInvalidSig
	}
	expected := Sign(secret, sdkAppID, userID, expireAt)
	if !hmac.Equal([]byte(expected), []byte(userSig)) {
		return ErrInvalidSig
	}
	if now.Unix() > expireAt {
		return ErrExpired
	}
	return nil
}
