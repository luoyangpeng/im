// Package config 负责加载、合并默认值与环境变量并校验 IM 服务运行配置。
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	// MultiLoginKickSamePlatform 表示同平台二次登录踢掉旧连接，不同平台可共存。
	MultiLoginKickSamePlatform = "kick_same_platform"
	// MultiLoginAllowMulti 表示允许同账号多端同时在线。
	MultiLoginAllowMulti = "allow_multi"
	// MultiLoginKickAll 表示任意端新登录时踢掉该账号所有旧连接。
	MultiLoginKickAll = "kick_all"

	defaultMaxMessageBytes int64 = 64 * 1024
	defaultMaxTextBytes    int   = 8 * 1024
	defaultMaxRoamCount    int   = 100
	defaultRevokeWindow          = 2 * time.Minute
	defaultReadCursorTTL         = 30 * 24 * time.Hour
)

// Config 为 IM 服务根配置结构，对应 configs/config.yaml。
type Config struct {
	Server    ServerConfig    `yaml:"server"`
	Heartbeat HeartbeatConfig `yaml:"heartbeat"`
	MySQL     MySQLConfig     `yaml:"mysql"`
	Redis     RedisConfig     `yaml:"redis"`
	Auth      AuthConfig      `yaml:"auth"`
	C2C       C2CConfig       `yaml:"c2c"`
	Log       LogConfig       `yaml:"log"`
}

// ServerConfig 定义 HTTP/WebSocket 监听、超时与连接安全参数。
type ServerConfig struct {
	HTTPAddr        string        `yaml:"http_addr"`         // HTTP 监听地址，如 ":8080"
	WSPath          string        `yaml:"ws_path"`           // WebSocket 接入路径，如 "/ws"
	NodeID          string        `yaml:"node_id"`           // 接入节点唯一标识，用于在线路由
	ReadTimeout     time.Duration `yaml:"read_timeout"`      // HTTP 读超时
	WriteTimeout    time.Duration `yaml:"write_timeout"`     // HTTP/WS 写超时
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout"`  // 优雅停机最大等待时间
	MaxMessageBytes int64         `yaml:"max_message_bytes"` // 单条 WebSocket 帧最大字节数，默认 64KB
	AllowedOrigins  []string      `yaml:"allowed_origins"`   // WebSocket Origin 白名单，为空表示放行所有来源（仅建议本地开发）
}

// HeartbeatConfig 定义客户端心跳间隔与服务端判超时阈值。
type HeartbeatConfig struct {
	ClientInterval time.Duration `yaml:"client_interval"` // 客户端建议心跳周期
	ServerTimeout  time.Duration `yaml:"server_timeout"`  // 服务端超过该时间无活跃即断开连接
}

// MySQLConfig 定义 MySQL 连接、连接池及迁移参数。
type MySQLConfig struct {
	DSN             string        `yaml:"dsn"`               // MySQL DSN，需包含 charset=utf8mb4&parseTime=true&loc=UTC
	MaxOpenConns    int           `yaml:"max_open_conns"`    // 最大打开连接数，默认 50
	MaxIdleConns    int           `yaml:"max_idle_conns"`    // 最大空闲连接数，默认 10
	ConnMaxLifetime time.Duration `yaml:"conn_max_lifetime"` // 单连接最大复用时长，默认 30m
	AutoMigrate     bool          `yaml:"auto_migrate"`      // 是否在进程启动时自动执行 SQL 迁移；生产环境建议 false 并使用 cmd/migrate 独立执行
}

// RedisConfig 定义 Redis 连接参数。
type RedisConfig struct {
	Addr     string `yaml:"addr"`
	Password string `yaml:"password"`
	DB       int    `yaml:"db"`
}

// AuthConfig 定义多端登录策略及租户签名密钥。
type AuthConfig struct {
	MultiLoginPolicy string            `yaml:"multi_login_policy"` // kick_same_platform | allow_multi | kick_all
	Secrets          map[string]string `yaml:"secrets"`            // 租户密钥映射：sdk_app_id -> secret
}

// C2CConfig 定义单聊消息幂等、漫游、撤回与已读游标参数。
type C2CConfig struct {
	IdemTTL       time.Duration `yaml:"idem_ttl"`        // Redis 幂等键过期时间，默认 24h
	MaxTextBytes  int           `yaml:"max_text_bytes"`  // 文本消息最大字节数，默认 8KB
	MaxRoamCount  int           `yaml:"max_roam_count"`  // 单次漫游拉取条数上限，默认 100
	RevokeWindow  time.Duration `yaml:"revoke_window"`   // 发送方可撤回的时限窗口，默认 2m
	ReadCursorTTL time.Duration `yaml:"read_cursor_ttl"` // Redis 已读游标 TTL，默认 30d
}

// LogConfig 定义日志输出配置。
type LogConfig struct {
	Level string `yaml:"level"` // debug | info | warn | error
}

// Load 从指定 YAML 文件加载配置，依次应用默认值、YAML 配置与环境变量覆盖，并执行启动校验。
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	cfg := Default()
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.applyEnv(); err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Default 返回安全的基础默认配置。
// NOTE: 默认不包含任何 Auth.Secrets，避免 yaml.v3 合并 map 时将开发弱密钥残留到生产配置。
func Default() *Config {
	return &Config{
		Server: ServerConfig{
			HTTPAddr:        ":8080",
			WSPath:          "/ws",
			NodeID:          "im-1",
			ReadTimeout:     10 * time.Second,
			WriteTimeout:    10 * time.Second,
			ShutdownTimeout: 10 * time.Second,
			MaxMessageBytes: defaultMaxMessageBytes,
		},
		Heartbeat: HeartbeatConfig{
			ClientInterval: 30 * time.Second,
			ServerTimeout:  90 * time.Second,
		},
		MySQL: MySQLConfig{
			DSN:             "im:im123456@tcp(127.0.0.1:3306)/im?charset=utf8mb4&parseTime=true&loc=UTC",
			MaxOpenConns:    50,
			MaxIdleConns:    10,
			ConnMaxLifetime: 30 * time.Minute,
		},
		Redis: RedisConfig{
			Addr: "127.0.0.1:6379",
			DB:   0,
		},
		Auth: AuthConfig{
			MultiLoginPolicy: MultiLoginKickSamePlatform,
		},
		C2C: C2CConfig{
			IdemTTL:       24 * time.Hour,
			MaxTextBytes:  defaultMaxTextBytes,
			MaxRoamCount:  defaultMaxRoamCount,
			RevokeWindow:  defaultRevokeWindow,
			ReadCursorTTL: defaultReadCursorTTL,
		},
		Log: LogConfig{Level: "info"},
	}
}

func (c *Config) applyEnv() error {
	if v := os.Getenv("IM_HTTP_ADDR"); v != "" {
		c.Server.HTTPAddr = v
	}
	if v := os.Getenv("IM_WS_PATH"); v != "" {
		c.Server.WSPath = v
	}
	if v := os.Getenv("IM_NODE_ID"); v != "" {
		c.Server.NodeID = v
	}
	if v := os.Getenv("IM_MYSQL_DSN"); v != "" {
		c.MySQL.DSN = v
	}
	if v := os.Getenv("IM_MYSQL_MAX_OPEN_CONNS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return fmt.Errorf("invalid IM_MYSQL_MAX_OPEN_CONNS %q", v)
		}
		c.MySQL.MaxOpenConns = n
	}
	if v := os.Getenv("IM_MYSQL_MAX_IDLE_CONNS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return fmt.Errorf("invalid IM_MYSQL_MAX_IDLE_CONNS %q", v)
		}
		c.MySQL.MaxIdleConns = n
	}
	if v := os.Getenv("IM_MYSQL_AUTO_MIGRATE"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("invalid IM_MYSQL_AUTO_MIGRATE %q", v)
		}
		c.MySQL.AutoMigrate = b
	}
	if v := os.Getenv("IM_REDIS_ADDR"); v != "" {
		c.Redis.Addr = v
	}
	if v := os.Getenv("IM_REDIS_PASSWORD"); v != "" {
		c.Redis.Password = v
	}
	if v := os.Getenv("IM_REDIS_DB"); v != "" {
		db, err := strconv.Atoi(v)
		if err != nil || db < 0 {
			return fmt.Errorf("invalid IM_REDIS_DB %q", v)
		}
		c.Redis.DB = db
	}
	if v := os.Getenv("IM_LOG_LEVEL"); v != "" {
		c.Log.Level = v
	}
	return nil
}

// Validate 校验配置项完整性与合法性，并对非致命缺省超时/上限项填充默认值。
func (c *Config) Validate() error {
	if c.Server.HTTPAddr == "" {
		return fmt.Errorf("server.http_addr is required")
	}
	if c.Server.WSPath == "" || !strings.HasPrefix(c.Server.WSPath, "/") {
		return fmt.Errorf("server.ws_path must start with '/'")
	}
	if c.Server.NodeID == "" {
		return fmt.Errorf("server.node_id is required")
	}
	if c.Server.MaxMessageBytes <= 0 {
		c.Server.MaxMessageBytes = defaultMaxMessageBytes
	}
	if c.Server.WriteTimeout <= 0 {
		c.Server.WriteTimeout = 10 * time.Second
	}
	if c.Server.ShutdownTimeout <= 0 {
		c.Server.ShutdownTimeout = 10 * time.Second
	}
	if c.MySQL.DSN == "" {
		return fmt.Errorf("mysql.dsn is required")
	}
	if c.MySQL.MaxOpenConns <= 0 {
		c.MySQL.MaxOpenConns = 50
	}
	if c.MySQL.MaxIdleConns <= 0 {
		c.MySQL.MaxIdleConns = 10
	}
	if c.MySQL.MaxIdleConns > c.MySQL.MaxOpenConns {
		c.MySQL.MaxIdleConns = c.MySQL.MaxOpenConns
	}
	if c.MySQL.ConnMaxLifetime <= 0 {
		c.MySQL.ConnMaxLifetime = 30 * time.Minute
	}
	if c.Redis.Addr == "" {
		return fmt.Errorf("redis.addr is required")
	}
	if c.Auth.MultiLoginPolicy == "" {
		c.Auth.MultiLoginPolicy = MultiLoginKickSamePlatform
	}
	switch c.Auth.MultiLoginPolicy {
	case MultiLoginKickSamePlatform, MultiLoginAllowMulti, MultiLoginKickAll:
	default:
		return fmt.Errorf("invalid auth.multi_login_policy %q", c.Auth.MultiLoginPolicy)
	}
	if len(c.Auth.Secrets) == 0 {
		return fmt.Errorf("auth.secrets must contain at least one sdk_app_id")
	}
	for appID, secret := range c.Auth.Secrets {
		if appID == "" || strings.Contains(appID, ":") {
			return fmt.Errorf("invalid sdk_app_id %q in auth.secrets", appID)
		}
		if secret == "" {
			return fmt.Errorf("empty secret for sdk_app_id %q", appID)
		}
	}
	if c.C2C.IdemTTL <= 0 {
		c.C2C.IdemTTL = 24 * time.Hour
	}
	if c.C2C.MaxTextBytes <= 0 {
		c.C2C.MaxTextBytes = defaultMaxTextBytes
	}
	if c.C2C.MaxRoamCount <= 0 {
		c.C2C.MaxRoamCount = defaultMaxRoamCount
	}
	if c.C2C.RevokeWindow <= 0 {
		c.C2C.RevokeWindow = defaultRevokeWindow
	}
	if c.C2C.ReadCursorTTL <= 0 {
		c.C2C.ReadCursorTTL = defaultReadCursorTTL
	}
	if c.Heartbeat.ServerTimeout <= 0 {
		c.Heartbeat.ServerTimeout = 90 * time.Second
	}
	return nil
}
