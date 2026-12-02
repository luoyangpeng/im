-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS profiles (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id  VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    user_id     VARCHAR(64)     NOT NULL COMMENT '用户唯一标识',
    nick        VARCHAR(128)    NOT NULL DEFAULT '' COMMENT '用户昵称',
    avatar      VARCHAR(512)    NOT NULL DEFAULT '' COMMENT '用户头像 URL',
    gender      TINYINT         NOT NULL DEFAULT 0 COMMENT '性别：0=未知 1=男 2=女',
    signature   VARCHAR(256)    NOT NULL DEFAULT '' COMMENT '个性签名',
    custom      JSON            NULL DEFAULT NULL COMMENT '业务自定义扩展资料（JSON 对象）',
    created_at  DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    updated_at  DATETIME(6)     NOT NULL COMMENT '更新时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_user (sdk_app_id, user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='用户基础资料与自定义扩展字段表';

CREATE TABLE IF NOT EXISTS relations (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id  VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    user_id     VARCHAR(64)     NOT NULL COMMENT '关系发起方用户 ID',
    peer_id     VARCHAR(64)     NOT NULL COMMENT '关系目标方用户 ID',
    type        VARCHAR(16)     NOT NULL COMMENT '关系类型：friend=好友 blacklist=黑名单',
    remark      VARCHAR(128)    NOT NULL DEFAULT '' COMMENT '好友备注名（仅 friend 类型有效）',
    status      VARCHAR(16)     NOT NULL DEFAULT 'normal' COMMENT '关系状态：normal=生效中',
    created_at  DATETIME(6)     NOT NULL COMMENT '建立时间（UTC）',
    updated_at  DATETIME(6)     NOT NULL COMMENT '更新时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_user_peer_type (sdk_app_id, user_id, peer_id, type),
    KEY idx_app_peer_type (sdk_app_id, peer_id, type)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='生效中的用户好友与黑名单关系链表';

CREATE TABLE IF NOT EXISTS friend_requests (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id  VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    request_id  VARCHAR(64)     NOT NULL COMMENT '好友申请唯一 ID（前缀 fr_）',
    from_id     VARCHAR(64)     NOT NULL COMMENT '申请人用户 ID',
    to_id       VARCHAR(64)     NOT NULL COMMENT '被申请人用户 ID',
    message     VARCHAR(256)    NOT NULL DEFAULT '' COMMENT '申请附言',
    remark      VARCHAR(128)    NOT NULL DEFAULT '' COMMENT '申请人预设好友备注',
    status      VARCHAR(16)     NOT NULL DEFAULT 'pending' COMMENT '申请状态：pending=待处理 accepted=已同意 rejected=已拒绝 expired=已过期',
    expire_at   DATETIME(6)     NOT NULL COMMENT '申请过期时间（UTC）',
    created_at  DATETIME(6)     NOT NULL COMMENT '申请发起时间（UTC）',
    handled_at  DATETIME(6)     NULL DEFAULT NULL COMMENT '申请处理时间（UTC）；待处理时为空',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_request (sdk_app_id, request_id),
    KEY idx_app_to_status_time (sdk_app_id, to_id, status, created_at),
    KEY idx_app_from_to_status (sdk_app_id, from_id, to_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='好友申请记录表（独立于 relations 避免拒绝后重申唯一键冲突）';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS friend_requests;
DROP TABLE IF EXISTS relations;
DROP TABLE IF EXISTS profiles;
-- +goose StatementEnd
