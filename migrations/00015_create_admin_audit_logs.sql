-- +goose Up
CREATE TABLE IF NOT EXISTS im_admin_audit_logs (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id  VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    domain      VARCHAR(16)     NOT NULL DEFAULT 'admin' COMMENT '接口域：admin=管理接口，desk=客服接口',
    operator    VARCHAR(64)     NOT NULL COMMENT '操作人（X-Admin-User 头）；系统任务记 sys',
    action      VARCHAR(64)     NOT NULL COMMENT '动作标识，如 message.revoke、account.invalidate',
    target      VARCHAR(256)    NOT NULL DEFAULT '' COMMENT '操作目标（用户/群/消息/任务 ID 等）；无目标为空串',
    detail      VARCHAR(512)    NOT NULL DEFAULT '' COMMENT '操作摘要（已脱敏，不记录消息正文与密钥）；无摘要为空串',
    ip          VARCHAR(64)     NOT NULL DEFAULT '' COMMENT '来源 IP（X-Forwarded-For 首跳，回退 RemoteAddr）；获取失败为空串',
    result      VARCHAR(16)     NOT NULL COMMENT '操作结果：ok=成功，failed=失败',
    latency_ms  INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT '请求处理耗时（毫秒）',
    created_at  DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    PRIMARY KEY (id),
    KEY idx_app_created (sdk_app_id, created_at),
    KEY idx_app_operator_created (sdk_app_id, operator, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='管理后台操作审计日志表（/v1/admin 与 /v1/desk 写操作异步落库，禁止管理端删除）';

-- +goose Down
DROP TABLE IF EXISTS im_admin_audit_logs;
