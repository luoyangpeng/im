-- +goose Up
-- 历史版本：早期曾为单聊表补 COMMENT；现 00001 建表已含完整 COMMENT。
-- 保留本版本以维持 goose 版本号连续；对 im_c2c_messages 再执行一次幂等 COMMENT 对齐。
-- +goose StatementBegin
ALTER TABLE im_c2c_messages
    MODIFY COLUMN id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    MODIFY COLUMN sdk_app_id VARCHAR(64) NOT NULL COMMENT '租户应用 ID',
    MODIFY COLUMN msg_id VARCHAR(64) NOT NULL COMMENT '服务端消息 ID',
    MODIFY COLUMN client_msg_id VARCHAR(128) NOT NULL COMMENT '客户端消息 ID（发送幂等键）',
    MODIFY COLUMN from_id VARCHAR(64) NOT NULL COMMENT '发送方用户 ID',
    MODIFY COLUMN to_id VARCHAR(64) NOT NULL COMMENT '接收方用户 ID',
    MODIFY COLUMN conv_key VARCHAR(130) NOT NULL COMMENT '会话归一化键，格式 min(from_id,to_id):max(from_id,to_id)',
    MODIFY COLUMN msg_seq BIGINT NOT NULL COMMENT '会话内消息序列号',
    MODIFY COLUMN msg_type SMALLINT NOT NULL COMMENT '消息类型：1=文本（后续扩展富媒体）',
    MODIFY COLUMN content JSON NOT NULL COMMENT '消息内容（JSON）',
    MODIFY COLUMN status VARCHAR(16) NOT NULL DEFAULT 'normal' COMMENT '消息状态：normal / pending / revoked / rejected',
    MODIFY COLUMN created_at DATETIME(6) NOT NULL COMMENT '创建时间（UTC）',
    MODIFY COLUMN expire_at DATETIME(6) NULL DEFAULT NULL COMMENT '过期时间（UTC）；为空表示未设置过期',
    MODIFY COLUMN revoked_at DATETIME(6) NULL DEFAULT NULL COMMENT '撤回时间（UTC）；为空表示未撤回',
    COMMENT='单聊消息持久化表';
-- +goose StatementEnd

-- +goose Down
-- 回滚时显式清空表/字段备注（MySQL 省略 COMMENT 子句会保留原备注）
-- +goose StatementBegin
ALTER TABLE im_c2c_messages
    MODIFY COLUMN id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '',
    MODIFY COLUMN sdk_app_id VARCHAR(64) NOT NULL COMMENT '',
    MODIFY COLUMN msg_id VARCHAR(64) NOT NULL COMMENT '',
    MODIFY COLUMN client_msg_id VARCHAR(128) NOT NULL COMMENT '',
    MODIFY COLUMN from_id VARCHAR(64) NOT NULL COMMENT '',
    MODIFY COLUMN to_id VARCHAR(64) NOT NULL COMMENT '',
    MODIFY COLUMN conv_key VARCHAR(130) NOT NULL COMMENT '',
    MODIFY COLUMN msg_seq BIGINT NOT NULL COMMENT '',
    MODIFY COLUMN msg_type SMALLINT NOT NULL COMMENT '',
    MODIFY COLUMN content JSON NOT NULL COMMENT '',
    MODIFY COLUMN status VARCHAR(16) NOT NULL DEFAULT 'normal' COMMENT '',
    MODIFY COLUMN created_at DATETIME(6) NOT NULL COMMENT '',
    MODIFY COLUMN expire_at DATETIME(6) NULL DEFAULT NULL COMMENT '',
    MODIFY COLUMN revoked_at DATETIME(6) NULL DEFAULT NULL COMMENT '',
    COMMENT='';
-- +goose StatementEnd
