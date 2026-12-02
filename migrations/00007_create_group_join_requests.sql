-- +goose Up
CREATE TABLE IF NOT EXISTS im_group_join_requests (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id  VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    request_id  VARCHAR(64)     NOT NULL COMMENT '入群申请唯一 ID（前缀 gjr_）',
    group_id    VARCHAR(64)     NOT NULL COMMENT '目标群唯一标识',
    from_id     VARCHAR(64)     NOT NULL COMMENT '申请人用户 ID',
    message     VARCHAR(256)    NOT NULL DEFAULT '' COMMENT '申请附言',
    status      VARCHAR(16)     NOT NULL DEFAULT 'pending' COMMENT '申请状态：pending=待处理 accepted=已同意 rejected=已拒绝',
    handled_by  VARCHAR(64)     NOT NULL DEFAULT '' COMMENT '审批人用户 ID；待处理时为空串',
    expire_at   DATETIME(6)     NOT NULL COMMENT '申请过期时间（UTC）',
    created_at  DATETIME(6)     NOT NULL COMMENT '申请发起时间（UTC）',
    handled_at  DATETIME(6)     NULL DEFAULT NULL COMMENT '申请处理时间（UTC）；待处理时为空',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_request (sdk_app_id, request_id),
    KEY idx_app_group_status_time (sdk_app_id, group_id, status, created_at),
    KEY idx_app_from_group_status (sdk_app_id, from_id, group_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='入群申请记录表';

-- +goose Down
DROP TABLE IF EXISTS im_group_join_requests;
