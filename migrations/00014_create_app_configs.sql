-- +goose Up
CREATE TABLE IF NOT EXISTS im_app_configs (
    id                   BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id           VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    multi_login_policy   VARCHAR(32)     NOT NULL DEFAULT 'kick_same_platform' COMMENT '多端登录策略：kick_same_platform / allow_multi / kick_all',
    retention_days       INT UNSIGNED    NOT NULL DEFAULT 180 COMMENT '消息保留天数（UTC 语义；清理任务可后续增强）',
    feature_flags_json   JSON            NOT NULL COMMENT '功能开关 JSON：read_receipt/moderation/desk/av 等布尔项',
    updated_at           DATETIME(6)     NOT NULL COMMENT '最近更新时间（UTC）',
    created_at           DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_sdk_app_id (sdk_app_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='应用运行时配置（多端登录、保留天数、功能开关）';

-- +goose Down
DROP TABLE IF EXISTS im_app_configs;
