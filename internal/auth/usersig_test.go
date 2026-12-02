package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"im/internal/config"
	"im/internal/pkg/errcode"
)

func TestSignVerify(t *testing.T) {
	secret := "test_secret_value"
	now := time.Unix(1700000000, 0).UTC()
	expire := now.Add(time.Hour).Unix()
	validSig := Sign(secret, "10001", "u_a", expire)

	// 伪造一个把 expire_at 改成过去时间但未重签的 token，验证先验签名再判过期。
	parts := strings.Split(validSig, ".")
	forgedPastExp := base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(now.Unix()-10, 10)))
	forgedSig := forgedPastExp + "." + parts[1]

	tests := []struct {
		name     string
		secret   string
		sdkAppID string
		userID   string
		sig      string
		now      time.Time
		wantErr  error
	}{
		{
			name:     "valid",
			secret:   secret,
			sdkAppID: "10001",
			userID:   "u_a",
			sig:      validSig,
			now:      now,
			wantErr:  nil,
		},
		{
			name:     "expired valid signature",
			secret:   secret,
			sdkAppID: "10001",
			userID:   "u_a",
			sig:      validSig,
			now:      time.Unix(expire+1, 0).UTC(),
			wantErr:  ErrExpired,
		},
		{
			name:     "forged past expire must return ErrInvalidSig",
			secret:   secret,
			sdkAppID: "10001",
			userID:   "u_a",
			sig:      forgedSig,
			now:      now,
			wantErr:  ErrInvalidSig,
		},
		{
			name:     "other user",
			secret:   secret,
			sdkAppID: "10001",
			userID:   "u_b",
			sig:      validSig,
			now:      now,
			wantErr:  ErrInvalidSig,
		},
		{
			name:     "other app",
			secret:   secret,
			sdkAppID: "10002",
			userID:   "u_a",
			sig:      validSig,
			now:      now,
			wantErr:  ErrInvalidSig,
		},
		{
			name:     "empty secret",
			secret:   "",
			sdkAppID: "10001",
			userID:   "u_a",
			sig:      validSig,
			now:      now,
			wantErr:  ErrInvalidSig,
		},
		{
			name:     "malformed format",
			secret:   secret,
			sdkAppID: "10001",
			userID:   "u_a",
			sig:      "not-a-valid-sig",
			now:      now,
			wantErr:  ErrInvalidSig,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := Verify(tc.secret, tc.sdkAppID, tc.userID, tc.sig, tc.now)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Verify() err=%v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestServiceVerifyLogin(t *testing.T) {
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "s1"}
	svc := New(cfg)

	validSig := Sign("s1", "10001", "u_a", time.Now().UTC().Add(time.Hour).Unix())
	expiredSig := Sign("s1", "10001", "u_a", time.Now().UTC().Add(-time.Minute).Unix())

	tests := []struct {
		name     string
		sdkAppID string
		userID   string
		userSig  string
		wantCode int
	}{
		{"ok", "10001", "u_a", validSig, errcode.OK},
		{"expired", "10001", "u_a", expiredSig, errcode.AuthExpired},
		{"bad sig", "10001", "u_a", validSig + "x", errcode.AuthInvalidSig},
		{"unknown app", "99999", "u_a", validSig, errcode.AuthInvalidParam},
		{"empty app", "", "u_a", validSig, errcode.AuthInvalidParam},
		{"colon in user", "10001", "u:a", validSig, errcode.AuthInvalidParam},
		{"colon in app", "10:01", "u_a", validSig, errcode.AuthInvalidParam},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := svc.VerifyLogin(tc.sdkAppID, tc.userID, tc.userSig); got != tc.wantCode {
				t.Fatalf("VerifyLogin()=%d, want %d", got, tc.wantCode)
			}
		})
	}
}

type memRevStore struct {
	m map[string]int64
}

func (r *memRevStore) GetInvalidBefore(_ context.Context, sdkAppID, userID string) (int64, error) {
	return r.m[sdkAppID+":"+userID], nil
}

func (r *memRevStore) SetInvalidBefore(_ context.Context, sdkAppID, userID string, ts int64, _ time.Duration) error {
	r.m[sdkAppID+":"+userID] = ts
	return nil
}

func TestVerifyLoginRevocation(t *testing.T) {
	cfg := config.Default()
	cfg.Auth.Secrets = map[string]string{"10001": "s1"}
	svc := New(cfg)
	rs := &memRevStore{m: make(map[string]int64)}
	svc.SetRevocationStore(rs)

	now := time.Now().UTC()
	oldSig := SignWithIssuedAt("s1", "10001", "u_a", now.Unix()-10, now.Add(time.Hour).Unix())
	newSig := SignWithIssuedAt("s1", "10001", "u_a", now.Unix()+10, now.Add(time.Hour).Unix())
	_ = svc.InvalidateAccount(context.Background(), "10001", "u_a", now.Unix(), time.Hour)

	if got := svc.VerifyLogin("10001", "u_a", oldSig); got != errcode.AuthAccountInvalidated {
		t.Fatalf("oldSig code=%d, want %d", got, errcode.AuthAccountInvalidated)
	}
	if got := svc.VerifyLogin("10001", "u_a", newSig); got != errcode.OK {
		t.Fatalf("newSig code=%d, want 0", got)
	}
}
