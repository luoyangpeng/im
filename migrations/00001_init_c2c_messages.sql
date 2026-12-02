-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS im_c2c_messages (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id    VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    msg_id        VARCHAR(64)     NOT NULL COMMENT '服务端消息 ID',
    client_msg_id VARCHAR(128)    NOT NULL COMMENT '客户端消息 ID（发送幂等键）',
    from_id       VARCHAR(64)     NOT NULL COMMENT '发送方用户 ID',
    to_id         VARCHAR(64)     NOT NULL COMMENT '接收方用户 ID',
    conv_key      VARCHAR(130)    NOT NULL COMMENT '会话归一化键，格式 min(from_id,to_id):max(from_id,to_id)',
    msg_seq       BIGINT          NOT NULL COMMENT '会话内消息序列号',
    msg_type      SMALLINT        NOT NULL COMMENT '消息类型：1=文本（后续扩展富媒体）',
    content       JSON            NOT NULL COMMENT '消息内容（JSON）',
    status        VARCHAR(16)     NOT NULL DEFAULT 'normal' COMMENT '消息状态：normal / pending / revoked / rejected',
    created_at    DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    expire_at     DATETIME(6)     NULL DEFAULT NULL COMMENT '过期时间（UTC）；为空表示未设置过期',
    revoked_at    DATETIME(6)     NULL DEFAULT NULL COMMENT '撤回时间（UTC）；为空表示未撤回',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_client_msg (sdk_app_id, from_id, to_id, client_msg_id),
    UNIQUE KEY uniq_conv_seq (sdk_app_id, conv_key, msg_seq),
    UNIQUE KEY uniq_msg_id (sdk_app_id, msg_id),
    KEY idx_expire_at (expire_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='单聊消息持久化表';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS im_c2c_messages;
-- +goose StatementEnd
