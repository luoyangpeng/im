-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS im_accounts (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id  VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    user_id     VARCHAR(64)     NOT NULL COMMENT '用户唯一标识（禁止包含冒号）',
    status      VARCHAR(16)     NOT NULL DEFAULT 'active' COMMENT '账号状态：active=正常 disabled=封禁/失效',
    created_at  DATETIME(6)     NOT NULL COMMENT '账号创建时间（UTC）',
    updated_at  DATETIME(6)     NOT NULL COMMENT '账号更新时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_user (sdk_app_id, user_id),
    KEY idx_app_status (sdk_app_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='IM 多租户账号注册与状态表';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS im_accounts;
-- +goose StatementEnd
