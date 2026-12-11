package admin

import (
	"net/http"
	"testing"
	"time"
)

func TestAuditActionFor(t *testing.T) {
	t.Run("写方法映射", func(t *testing.T) {
		cases := []struct {
			method  string
			relPath string
			want    string
		}{
			{http.MethodPost, "/accounts/import", "account.import"},
			{http.MethodPost, "/accounts/invalidate", "account.invalidate"},
			{http.MethodPost, "/messages/revoke", "message.revoke"},
			{http.MethodPost, "/messages/c2c", "message.send_c2c"},
			{http.MethodPost, "/messages/batch", "message.batch_send"},
			{http.MethodPost, "/messages/group", "message.send_group"},
			{http.MethodPost, "/groups", "group.create"},
			{http.MethodDelete, "/groups/g_1", "group.dismiss"},
			{http.MethodPost, "/groups/g_1/mute", "group.mute"},
			{http.MethodPost, "/groups/g_1/members", "group.members_update"},
			{http.MethodPost, "/groups/g_1/transfer", "group.transfer"},
			{http.MethodPost, "/groups/g_1/roles", "group.role_set"},
			{http.MethodPut, "/apps/10001/config", "app.config_update"},
			{http.MethodPut, "/apps/10001/callback", "app.callback_update"},
			{http.MethodPut, "/profiles/u_1", "profile.update"},
			{http.MethodPut, "/users/u_1/tags", "user.tags_update"},
			{http.MethodDelete, "/push/devices/d_1", "push.device_unbind"},
			{http.MethodPost, "/push/campaigns", "push.campaign_create"},
			{http.MethodPost, "/moderation/strategies", "moderation.strategy_update"},
			{http.MethodPost, "/moderation/words", "moderation.words_update"},
			{http.MethodPut, "/bridge/routes", "bridge.route_update"},
		}
		for _, c := range cases {
			if got := auditActionFor(c.method, c.relPath); got != c.want {
				t.Errorf("auditActionFor(%s, %s) = %q, want %q", c.method, c.relPath, got, c.want)
			}
		}
	})
	t.Run("读方法不落审计", func(t *testing.T) {
		if got := auditActionFor(http.MethodGet, "/accounts/import"); got != "" {
			t.Errorf("GET 应返回空串, got %q", got)
		}
	})
	t.Run("未映射写方法返回空串", func(t *testing.T) {
		if got := auditActionFor(http.MethodPost, "/unknown"); got != "" {
			t.Errorf("未知路径应返回空串, got %q", got)
		}
	})
}

func TestAuditTargetFor(t *testing.T) {
	t.Run("路径参数优先", func(t *testing.T) {
		if got := auditTargetFor("/groups/g_20001/mute", nil); got != "g_20001" {
			t.Errorf("got %q", got)
		}
		if got := auditTargetFor("/profiles/u_10001", nil); got != "u_10001" {
			t.Errorf("got %q", got)
		}
		if got := auditTargetFor("/push/devices/d_9", nil); got != "d_9" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("body 字段回退", func(t *testing.T) {
		body := []byte(`{"user_id":"u_10001","reason":"spam"}`)
		if got := auditTargetFor("/accounts/invalidate", body); got != "u_10001" {
			t.Errorf("got %q", got)
		}
		body = []byte(`{"msg_id":"m_123"}`)
		if got := auditTargetFor("/messages/revoke", body); got != "m_123" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("无目标返回空串", func(t *testing.T) {
		if got := auditTargetFor("/accounts/import", []byte(`{"user_ids":["u_1"]}`)); got != "" {
			t.Errorf("got %q", got)
		}
	})
}

func TestClampLimit(t *testing.T) {
	t.Run("默认值", func(t *testing.T) {
		v, ok := clampLimit("", 50, 200)
		if !ok || v != 50 {
			t.Errorf("got %d,%v", v, ok)
		}
	})
	t.Run("合法值", func(t *testing.T) {
		v, ok := clampLimit("20", 50, 200)
		if !ok || v != 20 {
			t.Errorf("got %d,%v", v, ok)
		}
	})
	t.Run("超限与非法拒绝", func(t *testing.T) {
		if _, ok := clampLimit("201", 50, 200); ok {
			t.Error("应拒绝超限 limit")
		}
		if _, ok := clampLimit("abc", 50, 200); ok {
			t.Error("应拒绝非数字 limit")
		}
		if _, ok := clampLimit("0", 50, 200); ok {
			t.Error("应拒绝 0")
		}
	})
}

func TestSecretFingerprint(t *testing.T) {
	t.Run("稳定且不可逆", func(t *testing.T) {
		fp := secretFingerprint("sk_super_secret_value")
		if len(fp) != 12 {
			t.Errorf("指纹长度应为 12, got %d", len(fp))
		}
		if fp == secretFingerprint("sk_other_secret") {
			t.Error("不同密钥指纹不应相同")
		}
		if fp != secretFingerprint("sk_super_secret_value") {
			t.Error("相同密钥指纹应稳定")
		}
	})
}

func TestStartOfUTCDay(t *testing.T) {
	t.Run("归零到 UTC 零点", func(t *testing.T) {
		in, err := time.Parse(time.RFC3339, "2026-12-11T15:04:05+08:00")
		if err != nil {
			t.Fatal(err)
		}
		v := startOfUTCDay(in)
		if v.Hour() != 0 || v.Minute() != 0 || v.Second() != 0 || v.Location() != time.UTC {
			t.Errorf("got %v", v)
		}
		if v.Day() != 11 {
			t.Errorf("UTC 日期应为 11, got %d", v.Day())
		}
	})
}
