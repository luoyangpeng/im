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

	defaultMaxMessageBytes          int64 = 64 * 1024
	defaultMaxTextBytes             int   = 8 * 1024
	defaultMaxCustomBytes           int   = 8 * 1024
	defaultMaxRoamCount             int   = 100
	defaultRevokeWindow                   = 2 * time.Minute
	defaultReadCursorTTL                  = 30 * 24 * time.Hour
	defaultMaxListCount             int   = 100
	defaultUnreadTTL                      = 90 * 24 * time.Hour
	defaultMediaMaxBytes            int64 = 50 * 1024 * 1024
	defaultMediaUploadTTL                 = 15 * time.Minute
	defaultMediaTicketTTL                 = time.Hour
	defaultAdminSkew                      = 5 * time.Minute
	defaultAdminNonceTTL                  = 5 * time.Minute
	defaultCallbackTimeout                = 2 * time.Second
	defaultCallbackRetries                = 3
	defaultBridgeMsgMapTTL                = 7 * 24 * time.Hour
	defaultGroupMaxMember                 = 200
	defaultGroupMaxCreateMembers          = 40
	defaultGroupMaxMemberPublic           = 200
	defaultGroupMaxMemberMeeting          = 2000
	defaultGroupMaxMemberAVChatRoom       = 100000
	defaultGroupJoinRequestTTL            = 7 * 24 * time.Hour
	defaultPresenceTTL                    = 30 * 24 * time.Hour
	defaultMQMaxlen                 int64 = 100000
	defaultMQReadCount              int64 = 16
	defaultMQBlock                        = 2 * time.Second
	defaultMQRetryMax                     = 3
	defaultDiscoveryTTL                   = 15 * time.Second
	defaultDiscoveryHeartbeat             = 5 * time.Second
	defaultGRPCDialTimeout                = 2 * time.Second
	defaultModerationWordCacheTTL         = 30 * time.Second
	defaultAVTimeoutSec             int   = 60
	defaultAVMaxCallees             int   = 9
	defaultAVTokenTTL                     = 2 * time.Hour
	defaultAVCallTTL                      = 24 * time.Hour
	defaultAVTimeoutScanInterval          = time.Second
	defaultDeskSessionTTL                 = 24 * time.Hour
	defaultDeskQueueTimeoutSec      int   = 300
	defaultDeskMaxQueue             int   = 500
	defaultDeskDefaultImPeerID            = "desk_svc_support"
	defaultDeskDefaultSkillGroup          = "sg_support"
	defaultDeskDefaultBotID               = "bot_default"
	defaultDeskFAQMissThreshold     int   = 2
	defaultCampaignBatchSize        int   = 200
	defaultCampaignBatchInterval          = 50 * time.Millisecond
	defaultCampaignMaxTagsPerUser   int   = 20
	defaultCampaignMaxConditionTags int   = 10
)

// Config 为 IM 服务根配置结构，对应 configs/config.yaml。
type Config struct {
	Server       ServerConfig       `yaml:"server"`
	Heartbeat    HeartbeatConfig    `yaml:"heartbeat"`
	MySQL        MySQLConfig        `yaml:"mysql"`
	Redis        RedisConfig        `yaml:"redis"`
	Auth         AuthConfig         `yaml:"auth"`
	C2C          C2CConfig          `yaml:"c2c"`
	Conversation ConversationConfig `yaml:"conversation"`
	Group        GroupConfig        `yaml:"group"`
	Media        MediaConfig        `yaml:"media"`
	Admin        AdminConfig        `yaml:"admin"`
	Callback     CallbackConfig     `yaml:"callback"`
	Bridge       BridgeConfig       `yaml:"bridge"`
	Presence     PresenceConfig     `yaml:"presence"`
	Moderation   ModerationConfig   `yaml:"moderation"`
	AV           AVConfig           `yaml:"av"`
	Desk         DeskConfig         `yaml:"desk"`
	Campaign     CampaignConfig     `yaml:"campaign"`
	Access       AccessConfig       `yaml:"access"`
	MQ           MQConfig           `yaml:"mq"`
	Worker       WorkerConfig       `yaml:"worker"`
	Log          LogConfig          `yaml:"log"`
}

// ServerConfig 定义 HTTP/WebSocket 监听、超时与连接安全参数。
type ServerConfig struct {
	HTTPAddr           string        `yaml:"http_addr"`           // HTTP 监听地址，如 ":8080"
	WSPath             string        `yaml:"ws_path"`             // WebSocket 接入路径，如 "/ws"
	NodeID             string        `yaml:"node_id"`             // 接入节点唯一标识，用于在线路由
	RegionID           string        `yaml:"region_id"`           // 机房/区域标识，写入 online 路由
	GRPCAddr           string        `yaml:"grpc_addr"`           // 对内 gRPC 监听地址；为空则关闭跨节点 RoutePush/Kick
	GRPCAdvertiseAddr  string        `yaml:"grpc_advertise_addr"` // 注册到服务发现的地址；为空则由 grpc_addr 推导
	DiscoveryTTL       time.Duration `yaml:"discovery_ttl"`       // Conn 节点服务发现租约 TTL，默认 15s
	DiscoveryHeartbeat time.Duration `yaml:"discovery_heartbeat"` // 服务发现心跳间隔，默认 5s
	GRPCDialTimeout    time.Duration `yaml:"grpc_dial_timeout"`   // 跨节点 gRPC 调用超时，默认 2s
	ReadTimeout        time.Duration `yaml:"read_timeout"`        // HTTP 读超时
	WriteTimeout       time.Duration `yaml:"write_timeout"`       // HTTP/WS 写超时
	ShutdownTimeout    time.Duration `yaml:"shutdown_timeout"`    // 优雅停机最大等待时间
	MaxMessageBytes    int64         `yaml:"max_message_bytes"`   // 单条 WebSocket 帧最大字节数，默认 64KB
	AllowedOrigins     []string      `yaml:"allowed_origins"`     // WebSocket Origin 白名单，为空表示放行所有来源（仅建议本地开发）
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
	IdemTTL        time.Duration `yaml:"idem_ttl"`         // Redis 幂等键过期时间，默认 24h
	MaxTextBytes   int           `yaml:"max_text_bytes"`   // 文本消息最大字节数，默认 8KB
	MaxCustomBytes int           `yaml:"max_custom_bytes"` // 自定义消息内容最大字节数，默认 8KB
	MaxRoamCount   int           `yaml:"max_roam_count"`   // 单次漫游拉取条数上限，默认 100
	RevokeWindow   time.Duration `yaml:"revoke_window"`    // 发送方可撤回的时限窗口，默认 2m
	ReadCursorTTL  time.Duration `yaml:"read_cursor_ttl"`  // Redis 已读游标 TTL，默认 30d
}

// ConversationConfig 定义会话列表与未读热路径参数。
type ConversationConfig struct {
	MaxListCount         int           `yaml:"max_list_count"`         // 单次会话列表拉取条数上限，默认 100
	UnreadTTL            time.Duration `yaml:"unread_ttl"`             // Redis 未读键 TTL，默认 90d
	RevokeUnreadRollback bool          `yaml:"revoke_unread_rollback"` // 撤回未读消息时是否回退接收方未读，默认 true
}

// GroupConfig 定义群成员上限、幂等与漫游参数（含 S10 多类型默认值）。
type GroupConfig struct {
	MaxMember           int           `yaml:"max_member"`            // 新建 Work 群默认成员上限，默认 200
	MaxMemberPublic     int           `yaml:"max_member_public"`     // 新建 Public 群默认成员上限，默认 200
	MaxMemberMeeting    int           `yaml:"max_member_meeting"`    // 新建 Meeting 群默认成员上限，默认 2000
	MaxMemberAVChatRoom int           `yaml:"max_member_avchatroom"` // AVChatRoom 成员软上限（统计/夹紧），默认 100000
	MaxCreateMembers    int           `yaml:"max_create_members"`    // 建群/邀请单次最多附带成员数，默认 40
	JoinRequestTTL      time.Duration `yaml:"join_request_ttl"`      // Public 入群申请有效期，默认 7d
	IdemTTL             time.Duration `yaml:"idem_ttl"`              // Redis 群消息幂等键过期时间，默认复用 c2c.idem_ttl
	MaxRoamCount        int           `yaml:"max_roam_count"`        // 单次群漫游拉取条数上限，默认复用 c2c.max_roam_count
	RevokeWindow        time.Duration `yaml:"revoke_window"`         // 群消息撤回时限，默认复用 c2c.revoke_window
	MaxListCount        int           `yaml:"max_list_count"`        // 群列表/成员列表单次上限，默认 100
}

// MediaConfig 定义 S3 兼容对象存储预签名上传参数。
type MediaConfig struct {
	Endpoint      string        `yaml:"endpoint"`        // 对象存储 S3 兼容 Endpoint，如 https://cos.ap-guangzhou.myqcloud.com
	PublicBaseURL string        `yaml:"public_base_url"` // 对外可访问下载域名，为空时回退 endpoint/bucket
	Bucket        string        `yaml:"bucket"`          // 存储桶名称
	Region        string        `yaml:"region"`          // 区域，默认 us-east-1
	AccessKey     string        `yaml:"access_key"`      // S3 AccessKey（生产建议通过环境变量注入）
	SecretKey     string        `yaml:"secret_key"`      // S3 SecretKey（生产建议通过环境变量注入）
	UsePathStyle  bool          `yaml:"use_path_style"`  // 是否使用 Path-Style URL（MinIO/本地通常为 true）
	UploadTTL     time.Duration `yaml:"upload_ttl"`      // 预签名 PUT URL 有效期，默认 15m
	TicketTTL     time.Duration `yaml:"ticket_ttl"`      // Redis 上传票据 TTL，默认 1h
	MaxFileBytes  int64         `yaml:"max_file_bytes"`  // 单文件大小上限，默认 50MB
	AllowedMIMEs  []string      `yaml:"allowed_mimes"`   // 允许的 MIME 白名单；为空使用内置安全白名单
}

// AdminConfig 定义 Admin REST 鉴权与防重放参数。
type AdminConfig struct {
	Secrets  map[string]map[string]string `yaml:"secrets"`   // sdk_app_id -> key_id -> admin_secret
	MaxSkew  time.Duration                `yaml:"max_skew"`  // 允许的客户端时钟偏差，默认 5m
	NonceTTL time.Duration                `yaml:"nonce_ttl"` // Nonce 防重放 Redis TTL，默认 5m
	// UIDir 为管理后台静态资源目录（如 web/admin/dist）；为空或目录不存在时不托管。
	UIDir string `yaml:"ui_dir"`
}

// CallbackConfig 定义业务后台事件回调参数（BeforeSendMsg / AfterSendMsg）。
type CallbackConfig struct {
	URL      string        `yaml:"url"`       // 业务回调地址；为空表示关闭外部 HTTP 回调
	Secret   string        `yaml:"secret"`    // 回调 HMAC-SHA256 签名密钥
	KeyID    string        `yaml:"key_id"`    // 回调密钥版本标识，如 cb_2026_01
	Events   []string      `yaml:"events"`    // 订阅事件列表，如 ["BeforeSendMsg", "AfterSendMsg"]
	Timeout  time.Duration `yaml:"timeout"`   // 同步/异步回调 HTTP 超时，默认 2s
	FailOpen bool          `yaml:"fail_open"` // 发前回调超时/故障时是否放行，默认 true
	RetryMax int           `yaml:"retry_max"` // 异步回调失败最大重试次数，默认 3
}

// BridgeConfig 定义迁移期腾讯云 IM ↔ 自建 IM 双轨桥接参数。
type BridgeConfig struct {
	Enabled           bool          `yaml:"enabled"`              // 是否启用双轨桥接，默认 false
	SDKAppID          string        `yaml:"sdk_app_id"`           // 自建 IM 租户 ID
	TencentSDKAppID   string        `yaml:"tencent_sdk_app_id"`   // 腾讯云 IM SDKAppID
	TencentSecretKey  string        `yaml:"tencent_secret_key"`   // 腾讯云 IM 密钥（用于签发管理员 UserSig）
	TencentAdminUser  string        `yaml:"tencent_admin_user"`   // 腾讯云 IM 管理员账号，如 administrator
	TencentAPIBaseURL string        `yaml:"tencent_api_base_url"` // 腾讯云 REST API 域名，默认 https://console.tim.qq.com
	CallbackToken     string        `yaml:"callback_token"`       // 校验腾讯云回调请求的 Token（可选）
	MsgMapTTL         time.Duration `yaml:"msg_map_ttl"`          // 撤回映射 Redis TTL，默认 7d
}

// PresenceConfig 定义用户自定义在线状态参数。
type PresenceConfig struct {
	TTL time.Duration `yaml:"ttl"` // Redis presence:* TTL，默认 30d，每次 set 刷新
}

// ModerationConfig 定义内容审核总开关与词库缓存参数（S11）。
type ModerationConfig struct {
	Enabled      bool          `yaml:"enabled"`        // 全局功能开关；关闭时跳过同步/异步审核
	FailOpen     bool          `yaml:"fail_open"`      // 引擎/存储异常时是否放行发送，默认 true
	WordCacheTTL time.Duration `yaml:"word_cache_ttl"` // 进程内敏感词缓存 TTL，默认 30s
}

// AVConfig 定义音视频通话信令参数（S12）。
type AVConfig struct {
	Enabled             bool          `yaml:"enabled"`               // 功能开关；关闭时信令返回内部错误
	DefaultTimeoutSec   int           `yaml:"default_timeout_sec"`   // 默认振铃超时秒数，默认 60
	MaxCallees          int           `yaml:"max_callees"`           // 单次邀请最多被叫数，默认 9
	FriendsOnly         bool          `yaml:"friends_only"`          // 是否仅好友可呼叫，默认 false
	TokenTTL            time.Duration `yaml:"token_ttl"`             // 媒体 Token 有效期，默认 2h
	CallTTL             time.Duration `yaml:"call_ttl"`              // Redis 进行态兜底 TTL，默认 24h
	TimeoutScanInterval time.Duration `yaml:"timeout_scan_interval"` // 分布式超时扫描间隔，默认 1s
	Provider            string        `yaml:"provider"`              // 媒体适配器：mock（默认）
}

// DeskConfig 定义智能客服参数（S14 人工 + S15 Bot）。
type DeskConfig struct {
	Enabled           bool          `yaml:"enabled"`             // 功能开关；关闭时 desk.* 与 /v1/desk 返回 DeskDisabled
	DefaultImPeerID   string        `yaml:"default_im_peer_id"`  // 默认虚拟客服服务号
	DefaultSkillGroup string        `yaml:"default_skill_group"` // 默认技能组 ID
	DefaultBotID      string        `yaml:"default_bot_id"`      // 默认机器人 ID（S15）
	SessionTTL        time.Duration `yaml:"session_ttl"`         // Redis 会话热状态兜底 TTL，默认 24h
	QueueTimeoutSec   int           `yaml:"queue_timeout_sec"`   // 默认排队超时秒数，默认 300
	MaxQueueSize      int           `yaml:"max_queue_size"`      // 单技能组排队上限，默认 500
	SkipBotOnStart    bool          `yaml:"skip_bot_on_start"`   // 进线是否跳过 Bot 直接排队（人工 MVP 默认 true；可被 with_bot 覆盖）
	FAQMissThreshold  int           `yaml:"faq_miss_threshold"`  // FAQ 连续未命中转人工阈值默认值，默认 2
}

// CampaignConfig 定义运营推送（全员/标签）参数（S16）。
type CampaignConfig struct {
	Enabled          bool          `yaml:"enabled"`            // 功能开关；关闭时创建任务返回 PushCampaignDisabled
	BatchSize        int           `yaml:"batch_size"`         // 单批扇出用户数，默认 200
	BatchInterval    time.Duration `yaml:"batch_interval"`     // 批间续跑间隔，默认 50ms（限流，避免头堵聊天推送）
	MaxTagsPerUser   int           `yaml:"max_tags_per_user"`  // 单用户标签数上限，默认 20
	MaxConditionTags int           `yaml:"max_condition_tags"` // 单个条件数组（and/or/not）标签数上限，默认 10
}

// AccessEndpoint 描述一个区域的客户端接入地址。
type AccessEndpoint struct {
	RegionID string `yaml:"region_id"` // 机房/区域标识
	WSURL    string `yaml:"ws_url"`    // WebSocket 完整 URL
	HTTPBase string `yaml:"http_base"` // HTTP API 根地址
	Priority int    `yaml:"priority"`  // 优先级，数值越大越优先
}

// AccessConfig 定义多机房就近接入发现（S16）。
type AccessConfig struct {
	Endpoints []AccessEndpoint `yaml:"endpoints"` // 公开 /v1/access/endpoints 返回的列表
}

// MQConfig 定义异步消息队列参数（S9c 默认 Redis Streams）。
type MQConfig struct {
	Enabled           bool          `yaml:"enabled"`             // 是否启用 MQ；关闭时回调回退进程内队列
	Driver            string        `yaml:"driver"`              // redis_streams（预留 kafka）
	Maxlen            int64         `yaml:"maxlen"`              // Stream 近似最大长度，默认 100000
	ReadCount         int64         `yaml:"read_count"`          // 每次 XREADGROUP 条数，默认 16
	Block             time.Duration `yaml:"block"`               // XREADGROUP 阻塞等待，默认 2s
	RetryMax          int           `yaml:"retry_max"`           // 消费失败最大重试次数，默认 3
	TopicMsgPush      string        `yaml:"topic_msg_push"`      // 逻辑 topic，默认 im.msg.push
	TopicCallback     string        `yaml:"topic_callback"`      // 逻辑 topic，默认 im.callback
	TopicMsgAudit     string        `yaml:"topic_msg_audit"`     // 逻辑 topic，默认 im.msg.audit
	TopicDeskBot      string        `yaml:"topic_desk_bot"`      // 逻辑 topic，默认 im.desk.bot（S15）
	TopicPushCampaign string        `yaml:"topic_push_campaign"` // 逻辑 topic，默认 im.push.campaign（S16）
}

// WorkerConfig 定义后台 Worker 进程/协程参数。
type WorkerConfig struct {
	Enabled          bool   `yaml:"enabled"`           // cmd/im 同进程是否启动消费协程；独立 cmd/worker 忽略此开关并强制消费
	ConsumerPush     string `yaml:"consumer_push"`     // push 消费者名，默认 push-1
	ConsumerCallback string `yaml:"consumer_callback"` // callback 消费者名，默认 callback-1
	ConsumerAudit    string `yaml:"consumer_audit"`    // audit 消费者名，默认 audit-1
	ConsumerDeskBot  string `yaml:"consumer_desk_bot"` // desk bot 消费者名，默认 desk-bot-1
	ConsumerCampaign string `yaml:"consumer_campaign"` // campaign 消费者名，默认 campaign-1
	GroupPush        string `yaml:"group_push"`        // push 消费组，默认 cg-push
	GroupCallback    string `yaml:"group_callback"`    // callback 消费组，默认 cg-callback
	GroupAudit       string `yaml:"group_audit"`       // audit 消费组，默认 cg-audit
	GroupDeskBot     string `yaml:"group_desk_bot"`    // desk bot 消费组，默认 cg-desk-bot
	GroupCampaign    string `yaml:"group_campaign"`    // campaign 消费组，默认 cg-campaign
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
			HTTPAddr:           ":8080",
			WSPath:             "/ws",
			NodeID:             "im-1",
			RegionID:           "r1",
			DiscoveryTTL:       defaultDiscoveryTTL,
			DiscoveryHeartbeat: defaultDiscoveryHeartbeat,
			GRPCDialTimeout:    defaultGRPCDialTimeout,
			ReadTimeout:        10 * time.Second,
			WriteTimeout:       10 * time.Second,
			ShutdownTimeout:    10 * time.Second,
			MaxMessageBytes:    defaultMaxMessageBytes,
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
			IdemTTL:        24 * time.Hour,
			MaxTextBytes:   defaultMaxTextBytes,
			MaxCustomBytes: defaultMaxCustomBytes,
			MaxRoamCount:   defaultMaxRoamCount,
			RevokeWindow:   defaultRevokeWindow,
			ReadCursorTTL:  defaultReadCursorTTL,
		},
		Conversation: ConversationConfig{
			MaxListCount:         defaultMaxListCount,
			UnreadTTL:            defaultUnreadTTL,
			RevokeUnreadRollback: true,
		},
		Group: GroupConfig{
			MaxMember:           defaultGroupMaxMember,
			MaxMemberPublic:     defaultGroupMaxMemberPublic,
			MaxMemberMeeting:    defaultGroupMaxMemberMeeting,
			MaxMemberAVChatRoom: defaultGroupMaxMemberAVChatRoom,
			MaxCreateMembers:    defaultGroupMaxCreateMembers,
			JoinRequestTTL:      defaultGroupJoinRequestTTL,
			MaxListCount:        defaultMaxListCount,
		},
		Media: MediaConfig{
			Endpoint:     "http://127.0.0.1:9000",
			Bucket:       "im-media",
			Region:       "us-east-1",
			UsePathStyle: true,
			UploadTTL:    defaultMediaUploadTTL,
			TicketTTL:    defaultMediaTicketTTL,
			MaxFileBytes: defaultMediaMaxBytes,
		},
		Admin: AdminConfig{
			MaxSkew:  defaultAdminSkew,
			NonceTTL: defaultAdminNonceTTL,
		},
		Callback: CallbackConfig{
			KeyID:    "cb_default",
			Timeout:  defaultCallbackTimeout,
			FailOpen: true,
			RetryMax: defaultCallbackRetries,
		},
		Bridge: BridgeConfig{
			TencentAdminUser:  "administrator",
			TencentAPIBaseURL: "https://console.tim.qq.com",
			MsgMapTTL:         defaultBridgeMsgMapTTL,
		},
		Presence: PresenceConfig{
			TTL: defaultPresenceTTL,
		},
		Moderation: ModerationConfig{
			Enabled:      true,
			FailOpen:     true,
			WordCacheTTL: defaultModerationWordCacheTTL,
		},
		AV: AVConfig{
			Enabled:             true,
			DefaultTimeoutSec:   defaultAVTimeoutSec,
			MaxCallees:          defaultAVMaxCallees,
			FriendsOnly:         false,
			TokenTTL:            defaultAVTokenTTL,
			CallTTL:             defaultAVCallTTL,
			TimeoutScanInterval: defaultAVTimeoutScanInterval,
			Provider:            "mock",
		},
		Desk: DeskConfig{
			Enabled:           true,
			DefaultImPeerID:   defaultDeskDefaultImPeerID,
			DefaultSkillGroup: defaultDeskDefaultSkillGroup,
			DefaultBotID:      defaultDeskDefaultBotID,
			SessionTTL:        defaultDeskSessionTTL,
			QueueTimeoutSec:   defaultDeskQueueTimeoutSec,
			MaxQueueSize:      defaultDeskMaxQueue,
			SkipBotOnStart:    true,
			FAQMissThreshold:  defaultDeskFAQMissThreshold,
		},
		Campaign: CampaignConfig{
			Enabled:          true,
			BatchSize:        defaultCampaignBatchSize,
			BatchInterval:    defaultCampaignBatchInterval,
			MaxTagsPerUser:   defaultCampaignMaxTagsPerUser,
			MaxConditionTags: defaultCampaignMaxConditionTags,
		},
		Access: AccessConfig{
			Endpoints: []AccessEndpoint{
				{RegionID: "r1", WSURL: "ws://127.0.0.1:8080/ws", HTTPBase: "http://127.0.0.1:8080", Priority: 10},
			},
		},
		MQ: MQConfig{
			Enabled:           true,
			Driver:            "redis_streams",
			Maxlen:            defaultMQMaxlen,
			ReadCount:         defaultMQReadCount,
			Block:             defaultMQBlock,
			RetryMax:          defaultMQRetryMax,
			TopicMsgPush:      "im.msg.push",
			TopicCallback:     "im.callback",
			TopicMsgAudit:     "im.msg.audit",
			TopicDeskBot:      "im.desk.bot",
			TopicPushCampaign: "im.push.campaign",
		},
		Worker: WorkerConfig{
			Enabled:          true,
			ConsumerPush:     "push-1",
			ConsumerCallback: "callback-1",
			ConsumerAudit:    "audit-1",
			ConsumerDeskBot:  "desk-bot-1",
			ConsumerCampaign: "campaign-1",
			GroupPush:        "cg-push",
			GroupCallback:    "cg-callback",
			GroupAudit:       "cg-audit",
			GroupDeskBot:     "cg-desk-bot",
			GroupCampaign:    "cg-campaign",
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
	if v := os.Getenv("IM_REGION_ID"); v != "" {
		c.Server.RegionID = v
	}
	if v := os.Getenv("IM_GRPC_ADDR"); v != "" {
		c.Server.GRPCAddr = v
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
	if v := os.Getenv("IM_MEDIA_ENDPOINT"); v != "" {
		c.Media.Endpoint = v
	}
	if v := os.Getenv("IM_MEDIA_PUBLIC_BASE_URL"); v != "" {
		c.Media.PublicBaseURL = v
	}
	if v := os.Getenv("IM_MEDIA_BUCKET"); v != "" {
		c.Media.Bucket = v
	}
	if v := os.Getenv("IM_MEDIA_ACCESS_KEY"); v != "" {
		c.Media.AccessKey = v
	}
	if v := os.Getenv("IM_MEDIA_SECRET_KEY"); v != "" {
		c.Media.SecretKey = v
	}
	if v := os.Getenv("IM_CALLBACK_URL"); v != "" {
		c.Callback.URL = v
	}
	if v := os.Getenv("IM_CALLBACK_SECRET"); v != "" {
		c.Callback.Secret = v
	}
	if v := os.Getenv("IM_BRIDGE_ENABLED"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("invalid IM_BRIDGE_ENABLED %q", v)
		}
		c.Bridge.Enabled = b
	}
	if v := os.Getenv("IM_BRIDGE_TENCENT_SECRET_KEY"); v != "" {
		c.Bridge.TencentSecretKey = v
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
	if c.Server.RegionID == "" {
		c.Server.RegionID = "r1"
	}
	if c.Server.DiscoveryTTL <= 0 {
		c.Server.DiscoveryTTL = defaultDiscoveryTTL
	}
	if c.Server.DiscoveryHeartbeat <= 0 {
		c.Server.DiscoveryHeartbeat = defaultDiscoveryHeartbeat
	}
	if c.Server.GRPCDialTimeout <= 0 {
		c.Server.GRPCDialTimeout = defaultGRPCDialTimeout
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
	if c.C2C.MaxCustomBytes <= 0 {
		c.C2C.MaxCustomBytes = defaultMaxCustomBytes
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
	if c.Conversation.MaxListCount <= 0 {
		c.Conversation.MaxListCount = defaultMaxListCount
	}
	if c.Conversation.UnreadTTL <= 0 {
		c.Conversation.UnreadTTL = defaultUnreadTTL
	}
	if c.Group.MaxMember <= 0 {
		c.Group.MaxMember = defaultGroupMaxMember
	}
	if c.Group.MaxMemberPublic <= 0 {
		c.Group.MaxMemberPublic = defaultGroupMaxMemberPublic
	}
	if c.Group.MaxMemberMeeting <= 0 {
		c.Group.MaxMemberMeeting = defaultGroupMaxMemberMeeting
	}
	if c.Group.MaxMemberAVChatRoom <= 0 {
		c.Group.MaxMemberAVChatRoom = defaultGroupMaxMemberAVChatRoom
	}
	if c.Group.MaxCreateMembers <= 0 {
		c.Group.MaxCreateMembers = defaultGroupMaxCreateMembers
	}
	if c.Group.JoinRequestTTL <= 0 {
		c.Group.JoinRequestTTL = defaultGroupJoinRequestTTL
	}
	if c.Group.IdemTTL <= 0 {
		c.Group.IdemTTL = c.C2C.IdemTTL
	}
	if c.Group.MaxRoamCount <= 0 {
		c.Group.MaxRoamCount = c.C2C.MaxRoamCount
	}
	if c.Group.RevokeWindow <= 0 {
		c.Group.RevokeWindow = c.C2C.RevokeWindow
	}
	if c.Group.MaxListCount <= 0 {
		c.Group.MaxListCount = defaultMaxListCount
	}
	if c.Media.Region == "" {
		c.Media.Region = "us-east-1"
	}
	if c.Media.UploadTTL <= 0 {
		c.Media.UploadTTL = defaultMediaUploadTTL
	}
	if c.Media.TicketTTL <= 0 {
		c.Media.TicketTTL = defaultMediaTicketTTL
	}
	if c.Media.MaxFileBytes <= 0 {
		c.Media.MaxFileBytes = defaultMediaMaxBytes
	}
	if c.Admin.MaxSkew <= 0 {
		c.Admin.MaxSkew = defaultAdminSkew
	}
	if c.Admin.NonceTTL <= 0 {
		c.Admin.NonceTTL = defaultAdminNonceTTL
	}
	if c.Callback.Timeout <= 0 {
		c.Callback.Timeout = defaultCallbackTimeout
	}
	if c.Callback.RetryMax < 0 {
		c.Callback.RetryMax = defaultCallbackRetries
	}
	if c.Bridge.TencentAPIBaseURL == "" {
		c.Bridge.TencentAPIBaseURL = "https://console.tim.qq.com"
	}
	if c.Bridge.TencentAdminUser == "" {
		c.Bridge.TencentAdminUser = "administrator"
	}
	if c.Bridge.MsgMapTTL <= 0 {
		c.Bridge.MsgMapTTL = defaultBridgeMsgMapTTL
	}
	if c.Presence.TTL <= 0 {
		c.Presence.TTL = defaultPresenceTTL
	}
	if c.Moderation.WordCacheTTL <= 0 {
		c.Moderation.WordCacheTTL = defaultModerationWordCacheTTL
	}
	if c.AV.DefaultTimeoutSec <= 0 {
		c.AV.DefaultTimeoutSec = defaultAVTimeoutSec
	}
	if c.AV.MaxCallees <= 0 {
		c.AV.MaxCallees = defaultAVMaxCallees
	}
	if c.AV.TokenTTL <= 0 {
		c.AV.TokenTTL = defaultAVTokenTTL
	}
	if c.AV.CallTTL <= 0 {
		c.AV.CallTTL = defaultAVCallTTL
	}
	if c.AV.TimeoutScanInterval <= 0 {
		c.AV.TimeoutScanInterval = defaultAVTimeoutScanInterval
	}
	if c.AV.Provider == "" {
		c.AV.Provider = "mock"
	}
	if c.Desk.DefaultImPeerID == "" {
		c.Desk.DefaultImPeerID = defaultDeskDefaultImPeerID
	}
	if c.Desk.DefaultSkillGroup == "" {
		c.Desk.DefaultSkillGroup = defaultDeskDefaultSkillGroup
	}
	if c.Desk.DefaultBotID == "" {
		c.Desk.DefaultBotID = defaultDeskDefaultBotID
	}
	if c.Desk.SessionTTL <= 0 {
		c.Desk.SessionTTL = defaultDeskSessionTTL
	}
	if c.Desk.QueueTimeoutSec <= 0 {
		c.Desk.QueueTimeoutSec = defaultDeskQueueTimeoutSec
	}
	if c.Desk.MaxQueueSize <= 0 {
		c.Desk.MaxQueueSize = defaultDeskMaxQueue
	}
	if c.Desk.FAQMissThreshold <= 0 {
		c.Desk.FAQMissThreshold = defaultDeskFAQMissThreshold
	}
	if c.MQ.Driver == "" {
		c.MQ.Driver = "redis_streams"
	}
	if c.MQ.Driver != "redis_streams" {
		return fmt.Errorf("unsupported mq.driver %q", c.MQ.Driver)
	}
	if c.MQ.Maxlen <= 0 {
		c.MQ.Maxlen = defaultMQMaxlen
	}
	if c.MQ.ReadCount <= 0 {
		c.MQ.ReadCount = defaultMQReadCount
	}
	if c.MQ.Block <= 0 {
		c.MQ.Block = defaultMQBlock
	}
	if c.MQ.RetryMax < 0 {
		c.MQ.RetryMax = defaultMQRetryMax
	}
	if c.MQ.TopicMsgPush == "" {
		c.MQ.TopicMsgPush = "im.msg.push"
	}
	if c.MQ.TopicCallback == "" {
		c.MQ.TopicCallback = "im.callback"
	}
	if c.MQ.TopicMsgAudit == "" {
		c.MQ.TopicMsgAudit = "im.msg.audit"
	}
	if c.MQ.TopicDeskBot == "" {
		c.MQ.TopicDeskBot = "im.desk.bot"
	}
	if c.MQ.TopicPushCampaign == "" {
		c.MQ.TopicPushCampaign = "im.push.campaign"
	}
	if c.Campaign.BatchSize <= 0 {
		c.Campaign.BatchSize = defaultCampaignBatchSize
	}
	if c.Campaign.BatchInterval < 0 {
		c.Campaign.BatchInterval = defaultCampaignBatchInterval
	}
	if c.Campaign.BatchInterval == 0 {
		c.Campaign.BatchInterval = defaultCampaignBatchInterval
	}
	if c.Campaign.MaxTagsPerUser <= 0 {
		c.Campaign.MaxTagsPerUser = defaultCampaignMaxTagsPerUser
	}
	if c.Campaign.MaxConditionTags <= 0 {
		c.Campaign.MaxConditionTags = defaultCampaignMaxConditionTags
	}
	if c.Worker.ConsumerPush == "" {
		c.Worker.ConsumerPush = "push-1"
	}
	if c.Worker.ConsumerCallback == "" {
		c.Worker.ConsumerCallback = "callback-1"
	}
	if c.Worker.ConsumerAudit == "" {
		c.Worker.ConsumerAudit = "audit-1"
	}
	if c.Worker.ConsumerDeskBot == "" {
		c.Worker.ConsumerDeskBot = "desk-bot-1"
	}
	if c.Worker.ConsumerCampaign == "" {
		c.Worker.ConsumerCampaign = "campaign-1"
	}
	if c.Worker.GroupPush == "" {
		c.Worker.GroupPush = "cg-push"
	}
	if c.Worker.GroupCallback == "" {
		c.Worker.GroupCallback = "cg-callback"
	}
	if c.Worker.GroupAudit == "" {
		c.Worker.GroupAudit = "cg-audit"
	}
	if c.Worker.GroupDeskBot == "" {
		c.Worker.GroupDeskBot = "cg-desk-bot"
	}
	if c.Worker.GroupCampaign == "" {
		c.Worker.GroupCampaign = "cg-campaign"
	}
	if c.Heartbeat.ServerTimeout <= 0 {
		c.Heartbeat.ServerTimeout = 90 * time.Second
	}
	return nil
}
