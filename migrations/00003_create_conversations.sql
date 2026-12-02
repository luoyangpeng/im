-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS im_conversations (
    id                BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id        VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    user_id           VARCHAR(64)     NOT NULL COMMENT '会话归属用户 ID',
    conv_id           VARCHAR(160)    NOT NULL COMMENT '会话 ID，格式 c2c:{min}:{max} 或 group:{group_id}',
    conv_type         VARCHAR(16)     NOT NULL COMMENT '会话类型：c2c / group',
    peer_id           VARCHAR(64)     NULL DEFAULT NULL COMMENT '单聊对端用户 ID；群聊为空',
    last_msg_id       VARCHAR(64)     NULL DEFAULT NULL COMMENT '最近一条消息 ID',
    last_msg_seq      BIGINT          NOT NULL DEFAULT 0 COMMENT '最近一条消息会话内序列号',
    last_msg_summary  JSON            NULL DEFAULT NULL COMMENT '最近消息摘要（msg_type/text/from_id/status；文本已截断预览）',
    last_time         DATETIME(6)     NULL DEFAULT NULL COMMENT '最近消息时间（UTC）',
    self_read_seq     BIGINT          NOT NULL DEFAULT 0 COMMENT '本端已读游标（单调递增）',
    peer_read_seq     BIGINT          NOT NULL DEFAULT 0 COMMENT '对端已读游标（单聊；单调递增）',
    unread            BIGINT          NOT NULL DEFAULT 0 COMMENT '未读数镜像（热路径以 Redis 为准）',
    pinned            TINYINT(1)      NOT NULL DEFAULT 0 COMMENT '是否置顶：0=否 1=是',
    muted             TINYINT(1)      NOT NULL DEFAULT 0 COMMENT '是否免打扰：0=否 1=是',
    deleted_at        DATETIME(6)     NULL DEFAULT NULL COMMENT '软删时间（UTC）；为空表示列表可见',
    created_at        DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    updated_at        DATETIME(6)     NOT NULL COMMENT '更新时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_user_conv (sdk_app_id, user_id, conv_id),
    KEY idx_user_list (sdk_app_id, user_id, pinned, last_time),
    KEY idx_user_updated (sdk_app_id, user_id, updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='云端会话镜像与已读游标表';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS im_conversations;
-- +goose StatementEnd
