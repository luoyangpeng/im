package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultHasNoSecrets(t *testing.T) {
	cfg := Default()
	if len(cfg.Auth.Secrets) != 0 {
		t.Fatalf("expected Default().Auth.Secrets to be empty, got %v", cfg.Auth.Secrets)
	}
}

func TestLoadDoesNotLeakDefaultSecret(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yamlContent := `
auth:
  multi_login_policy: "kick_all"
  secrets:
    "20001": "prod_secret_only"
`
	if err := os.WriteFile(path, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if _, exists := cfg.Auth.Secrets["10001"]; exists {
		t.Fatal("default dev secret 10001 leaked into loaded config")
	}
	if got := cfg.Auth.Secrets["20001"]; got != "prod_secret_only" {
		t.Fatalf("expected secret for 20001, got %q", got)
	}
	if cfg.Auth.MultiLoginPolicy != MultiLoginKickAll {
		t.Fatalf("expected policy %q, got %q", MultiLoginKickAll, cfg.Auth.MultiLoginPolicy)
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yamlContent := `
auth:
  secrets:
    "10001": "secret_1"
`
	if err := os.WriteFile(path, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	t.Setenv("IM_HTTP_ADDR", ":9090")
	t.Setenv("IM_WS_PATH", "/imws")
	t.Setenv("IM_NODE_ID", "node-9")
	t.Setenv("IM_MYSQL_DSN", "im:prod@tcp(10.0.0.2:3306)/im_prod?charset=utf8mb4&parseTime=true&loc=UTC")
	t.Setenv("IM_MYSQL_MAX_OPEN_CONNS", "80")
	t.Setenv("IM_MYSQL_MAX_IDLE_CONNS", "20")
	t.Setenv("IM_MYSQL_AUTO_MIGRATE", "true")
	t.Setenv("IM_REDIS_PASSWORD", "rpass")
	t.Setenv("IM_REDIS_DB", "3")
	t.Setenv("IM_LOG_LEVEL", "debug")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Server.HTTPAddr != ":9090" || cfg.Server.WSPath != "/imws" || cfg.Server.NodeID != "node-9" {
		t.Fatalf("unexpected server config: %+v", cfg.Server)
	}
	if cfg.MySQL.DSN != "im:prod@tcp(10.0.0.2:3306)/im_prod?charset=utf8mb4&parseTime=true&loc=UTC" ||
		cfg.MySQL.MaxOpenConns != 80 || cfg.MySQL.MaxIdleConns != 20 || !cfg.MySQL.AutoMigrate ||
		cfg.Redis.Password != "rpass" || cfg.Redis.DB != 3 {
		t.Fatalf("unexpected store config: mysql=%+v redis=%+v", cfg.MySQL, cfg.Redis)
	}
	if cfg.Log.Level != "debug" {
		t.Fatalf("unexpected log level: %q", cfg.Log.Level)
	}
}

func TestValidate(t *testing.T) {
	validBase := func() *Config {
		cfg := Default()
		cfg.Auth.Secrets = map[string]string{"10001": "s1"}
		return cfg
	}

	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr bool
	}{
		{
			name:    "valid config",
			mutate:  func(c *Config) {},
			wantErr: false,
		},
		{
			name:    "missing secrets",
			mutate:  func(c *Config) { c.Auth.Secrets = nil },
			wantErr: true,
		},
		{
			name:    "colon in sdk_app_id",
			mutate:  func(c *Config) { c.Auth.Secrets = map[string]string{"10:01": "s1"} },
			wantErr: true,
		},
		{
			name:    "empty secret value",
			mutate:  func(c *Config) { c.Auth.Secrets = map[string]string{"10001": ""} },
			wantErr: true,
		},
		{
			name:    "invalid multi_login_policy",
			mutate:  func(c *Config) { c.Auth.MultiLoginPolicy = "invalid_policy" },
			wantErr: true,
		},
		{
			name:    "ws_path without leading slash",
			mutate:  func(c *Config) { c.Server.WSPath = "ws" },
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validBase()
			tc.mutate(cfg)
			err := cfg.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Validate() err=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}
