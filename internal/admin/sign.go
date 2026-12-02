// Package admin 实现多租户 Admin REST API（AdminSig 鉴权、Nonce 防重放、账号导入/失效、
// 单聊代发/批量发送/强撤/历史查询及回调配置管理）。
package admin

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"sort"
	"strings"
)

// SignRequest 按协议规范计算 AdminSig（hex(HMAC-SHA256(secret, canonical_string))）。
// canonical_string = METHOD + "\n" + PATH + "\n" + SORTED_QUERY + "\n" + SDK_APP_ID + "\n" + ADMIN_USER + "\n" + TIMESTAMP + "\n" + NONCE + "\n" + HEX(SHA256(RAW_BODY))
func SignRequest(secret, method, path, rawQuery, sdkAppID, adminUser, timestamp, nonce string, rawBody []byte) string {
	sortedQuery := canonicalQuery(rawQuery)
	bodyHash := sha256.Sum256(rawBody)
	canonical := strings.Join([]string{
		strings.ToUpper(method),
		path,
		sortedQuery,
		sdkAppID,
		adminUser,
		timestamp,
		nonce,
		hex.EncodeToString(bodyHash[:]),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyRequest 使用常量时间比对验证 AdminSig。
func VerifyRequest(secret, method, path, rawQuery, sdkAppID, adminUser, timestamp, nonce string, rawBody []byte, sig string) bool {
	if secret == "" || sig == "" {
		return false
	}
	expected := SignRequest(secret, method, path, rawQuery, sdkAppID, adminUser, timestamp, nonce, rawBody)
	return hmac.Equal([]byte(expected), []byte(sig))
}

func canonicalQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	vals, err := url.ParseQuery(rawQuery)
	if err != nil {
		return rawQuery
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		vs := append([]string(nil), vals[k]...)
		sort.Strings(vs)
		for _, v := range vs {
			parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
	}
	return strings.Join(parts, "&")
}
