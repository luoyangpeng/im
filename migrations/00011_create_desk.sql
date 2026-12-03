-- +goose Up
CREATE TABLE IF NOT EXISTS im_desk_skill_groups (
    id                BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id        VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    skill_group_id    VARCHAR(64)     NOT NULL COMMENT '技能组业务 ID',
    name              VARCHAR(128)    NOT NULL COMMENT '技能组显示名称',
    im_peer_id        VARCHAR(64)     NOT NULL COMMENT '绑定的虚拟客服服务号（用户侧固定 peer）',
    queue_timeout_sec INT UNSIGNED    NOT NULL DEFAULT 300 COMMENT '排队超时秒数；超时可关闭或溢出',
    extra_json        JSON            NULL COMMENT '排班/溢出等扩展配置（JSON 对象，可空）',
    created_at        DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    updated_at        DATETIME(6)     NOT NULL COMMENT '最近更新时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_skill_group (sdk_app_id, skill_group_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='智能客服技能组配置表';

CREATE TABLE IF NOT EXISTS im_desk_agents (
    id                BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id        VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    agent_id          VARCHAR(64)     NOT NULL COMMENT '坐席业务 ID',
    user_id           VARCHAR(64)     NOT NULL COMMENT '绑定的 IM 员工 user_id',
    display_name      VARCHAR(128)    NOT NULL DEFAULT '' COMMENT '坐席显示名',
    skill_group_ids   JSON            NOT NULL COMMENT '所属技能组 ID 列表（JSON 数组）',
    max_concurrent    INT UNSIGNED    NOT NULL DEFAULT 5 COMMENT '最大同时接待会话数',
    status            VARCHAR(16)     NOT NULL DEFAULT 'offline' COMMENT '坐席状态：ready|busy|offline',
    created_at        DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    updated_at        DATETIME(6)     NOT NULL COMMENT '最近更新时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_agent (sdk_app_id, agent_id),
    UNIQUE KEY uniq_app_agent_user (sdk_app_id, user_id),
    KEY idx_app_status (sdk_app_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='智能客服坐席账号与状态表';

CREATE TABLE IF NOT EXISTS im_desk_sessions (
    id                BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id        VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    session_id        VARCHAR(64)     NOT NULL COMMENT '客服会话唯一 ID',
    user_id           VARCHAR(64)     NOT NULL COMMENT '咨询用户 ID',
    channel           VARCHAR(32)     NOT NULL DEFAULT 'app' COMMENT '进线渠道：app|web|miniapp 等',
    skill_group_id    VARCHAR(64)     NOT NULL COMMENT '技能组 ID',
    state             VARCHAR(32)     NOT NULL COMMENT '会话状态：created|bot_serving|queuing|agent_serving|closed',
    bot_id            VARCHAR(64)     NOT NULL DEFAULT '' COMMENT '机器人 ID；人工 MVP 可为空',
    agent_id          VARCHAR(64)     NOT NULL DEFAULT '' COMMENT '当前接待坐席 ID；未分配为空',
    im_peer_id        VARCHAR(64)     NOT NULL COMMENT '虚拟客服服务号（转接不切换）',
    queue_joined_at   DATETIME(6)     NULL COMMENT '进入排队时间（UTC）；未排队为空',
    assigned_at       DATETIME(6)     NULL COMMENT '分配坐席时间（UTC）；未分配为空',
    closed_at         DATETIME(6)     NULL COMMENT '结束时间（UTC）；进行中为空',
    rate_score        TINYINT UNSIGNED NULL COMMENT '满意度评分 1-5；未评价为空',
    rate_comment      VARCHAR(512)    NOT NULL DEFAULT '' COMMENT '满意度评价备注',
    extra_json        JSON            NULL COMMENT '业务附加字段（JSON 对象，可空）',
    created_at        DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    updated_at        DATETIME(6)     NOT NULL COMMENT '最近更新时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_session (sdk_app_id, session_id),
    KEY idx_app_user_created (sdk_app_id, user_id, created_at),
    KEY idx_app_agent_state (sdk_app_id, agent_id, state),
    KEY idx_app_state_queue (sdk_app_id, state, queue_joined_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='智能客服会话状态表';

-- +goose Down
DROP TABLE IF EXISTS im_desk_sessions;
DROP TABLE IF EXISTS im_desk_agents;
DROP TABLE IF EXISTS im_desk_skill_groups;
