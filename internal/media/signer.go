// Package media 实现 S3 兼容对象存储的预签名上传准备与完成确认能力。
package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
)

// PresignInput 表示生成 S3 预签名 PUT URL 所需的参数。
type PresignInput struct {
	Endpoint     string
	Bucket       string
	Region       string
	AccessKey    string
	SecretKey    string
	UsePathStyle bool
	ObjectKey    string
	ContentType  string
	Expires      time.Duration
	Now          time.Time
}

// PresignPUT 生成符合 AWS Signature Version 4 规范的 S3/COS/OSS/MinIO 预签名 PUT URL。
// 使用 UNSIGNED-PAYLOAD 允许客户端直传任意大小二进制而无需预先传输完整签名哈希。
func PresignPUT(in PresignInput) (string, map[string]string, error) {
	if in.Endpoint == "" || in.Bucket == "" || in.ObjectKey == "" {
		return "", nil, fmt.Errorf("endpoint, bucket and object_key are required")
	}
	u, err := url.Parse(strings.TrimRight(in.Endpoint, "/"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", nil, fmt.Errorf("invalid endpoint %q", in.Endpoint)
	}
	region := in.Region
	if region == "" {
		region = "us-east-1"
	}
	expiresSec := int64(in.Expires.Seconds())
	if expiresSec <= 0 {
		expiresSec = 900
	}
	if expiresSec > 7*24*3600 {
		expiresSec = 7 * 24 * 3600
	}
	now := in.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}

	host := u.Host
	keyPath := "/" + encodeS3Path(strings.TrimPrefix(in.ObjectKey, "/"))
	canonicalURI := keyPath
	if in.UsePathStyle {
		canonicalURI = "/" + url.PathEscape(in.Bucket) + keyPath
	} else {
		host = in.Bucket + "." + u.Host
	}

	headers := map[string]string{}
	if in.ContentType != "" {
		headers["Content-Type"] = in.ContentType
	}

	// 若未配置 AK/SK（例如纯本地开发/Mock 环境），返回无签名直连 PUT 地址。
	if in.AccessKey == "" || in.SecretKey == "" {
		return fmt.Sprintf("%s://%s%s", u.Scheme, host, canonicalURI), headers, nil
	}

	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, region)

	signedHeaders := "host"
	canonicalHeaders := fmt.Sprintf("host:%s\n", host)
	if in.ContentType != "" {
		signedHeaders = "content-type;host"
		canonicalHeaders = fmt.Sprintf("content-type:%s\nhost:%s\n", strings.TrimSpace(in.ContentType), host)
	}

	query := map[string]string{
		"X-Amz-Algorithm":     "AWS4-HMAC-SHA256",
		"X-Amz-Credential":    in.AccessKey + "/" + credentialScope,
		"X-Amz-Date":          amzDate,
		"X-Amz-Expires":       fmt.Sprintf("%d", expiresSec),
		"X-Amz-SignedHeaders": signedHeaders,
	}
	canonicalQuery := buildCanonicalQuery(query)
	canonicalRequest := strings.Join([]string{
		"PUT",
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		"UNSIGNED-PAYLOAD",
	}, "\n")

	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sha256Hex(canonicalRequest),
	}, "\n")

	signingKey := deriveSigningKey(in.SecretKey, dateStamp, region, "s3")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
	finalQuery := canonicalQuery + "&X-Amz-Signature=" + signature

	return fmt.Sprintf("%s://%s%s?%s", u.Scheme, host, canonicalURI, finalQuery), headers, nil
}

func buildCanonicalQuery(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, awsURIEncode(k)+"="+awsURIEncode(params[k]))
	}
	return strings.Join(parts, "&")
}

func encodeS3Path(path string) string {
	segs := strings.Split(path, "/")
	for i, seg := range segs {
		segs[i] = awsURIEncode(seg)
	}
	return strings.Join(segs, "/")
}

func awsURIEncode(s string) string {
	escaped := url.QueryEscape(s)
	escaped = strings.ReplaceAll(escaped, "+", "%20")
	escaped = strings.ReplaceAll(escaped, "*", "%2A")
	escaped = strings.ReplaceAll(escaped, "%7E", "~")
	return escaped
}

func deriveSigningKey(secret, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func sha256Hex(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}
