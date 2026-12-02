// Package tencentim 封装腾讯云 IM 服务端 REST API 客户端、TLSSigAPIv2 UserSig 签发与
// 消息体双向格式转换器，供迁移 CLI（cmd/txmigrate）与双轨桥接层（internal/bridge）复用。
package tencentim

import (
	"bytes"
	"compress/zlib"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// GenUserSig 按腾讯云 TLSSigAPIv2 规范生成服务端管理员或客户端 UserSig。
// 算法：构造 JSON（含 HMAC-SHA256 签名） -> zlib 压缩 -> 腾讯云定制 URL 安全 Base64 编码。
func GenUserSig(sdkAppID, secretKey, userID string, expireSeconds int64, now time.Time) (string, error) {
	if sdkAppID == "" || secretKey == "" || userID == "" {
		return "", fmt.Errorf("sdkAppID, secretKey and userID are required")
	}
	appIDNum, err := strconv.ParseInt(sdkAppID, 10, 64)
	if err != nil {
		return "", fmt.Errorf("parse tencent sdkAppID %q: %w", sdkAppID, err)
	}
	if expireSeconds <= 0 {
		expireSeconds = 3600
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	currTime := now.Unix()
	sigContent := fmt.Sprintf("TLS.identifier:%s\nTLS.sdkappid:%d\nTLS.time:%d\nTLS.expire:%d\n",
		userID, appIDNum, currTime, expireSeconds)
	mac := hmac.New(sha256.New, []byte(secretKey))
	_, _ = mac.Write([]byte(sigContent))
	sig := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	doc := map[string]any{
		"TLS.ver":        "2.0",
		"TLS.identifier": userID,
		"TLS.sdkappid":   appIDNum,
		"TLS.expire":     expireSeconds,
		"TLS.time":       currTime,
		"TLS.sig":        sig,
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("marshal tls doc: %w", err)
	}
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	if _, err := zw.Write(raw); err != nil {
		_ = zw.Close()
		return "", fmt.Errorf("zlib compress: %w", err)
	}
	if err := zw.Close(); err != nil {
		return "", fmt.Errorf("zlib close: %w", err)
	}
	return base64URLTencent(compressed.Bytes()), nil
}

// base64URLTencent 执行腾讯云 IM 专用的 Base64 字符替换（+ -> *, / -> -, = -> _）。
func base64URLTencent(data []byte) string {
	s := base64.StdEncoding.EncodeToString(data)
	r := strings.NewReplacer("+", "*", "/", "-", "=", "_")
	return r.Replace(s)
}
