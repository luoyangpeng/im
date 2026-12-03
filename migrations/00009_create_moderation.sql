-- +goose Up
CREATE TABLE IF NOT EXISTS im_moderation_strategies (
    id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id   VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    sync_json    JSON            NOT NULL COMMENT '同步审核开关：text_keyword/regex_rules/max_text_len',
    async_json   JSON            NOT NULL COMMENT '异步审核开关：image/audio/video/text_model',
    actions_json JSON            NOT NULL COMMENT '处置动作：on_block/on_severe 数组',
    fail_mode    VARCHAR(16)     NOT NULL DEFAULT 'open' COMMENT '引擎故障策略：open=失败放行；closed=失败拒绝',
    enabled      TINYINT(1)      NOT NULL DEFAULT 1 COMMENT '是否启用该租户审核策略：1=启用 0=关闭',
    updated_at   DATETIME(6)     NOT NULL COMMENT '最近更新时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_sdk_app_id (sdk_app_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='内容审核策略表（按租户）';

CREATE TABLE IF NOT EXISTS im_moderation_words (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id  VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    word        VARCHAR(128)    NOT NULL COMMENT '敏感词原文',
    match_mode  VARCHAR(16)     NOT NULL DEFAULT 'fuzzy' COMMENT '匹配模式：exact=精确相等；fuzzy=子串包含',
    label       VARCHAR(64)     NOT NULL DEFAULT 'default' COMMENT '分级标签，如 politics/porn/abuse/default',
    action      VARCHAR(16)     NOT NULL DEFAULT 'block' COMMENT '命中动作：block=拒绝；replace=替换后放行',
    version     INT UNSIGNED    NOT NULL DEFAULT 1 COMMENT '词库版本号，变更时递增便于缓存失效',
    enabled     TINYINT(1)      NOT NULL DEFAULT 1 COMMENT '是否启用：1=启用 0=停用',
    created_at  DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    updated_at  DATETIME(6)     NOT NULL COMMENT '最近更新时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_word (sdk_app_id, word),
    KEY idx_app_version (sdk_app_id, version),
    KEY idx_app_enabled (sdk_app_id, enabled)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='内容审核敏感词底表';

CREATE TABLE IF NOT EXISTS im_moderation_hits (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id  VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    msg_id      VARCHAR(64)     NOT NULL COMMENT '关联消息 ID；同步拦截时可为空串',
    chat_type   VARCHAR(16)     NOT NULL COMMENT '会话类型：c2c/group',
    from_id     VARCHAR(64)     NOT NULL COMMENT '发送方用户 ID',
    target_id   VARCHAR(64)     NOT NULL DEFAULT '' COMMENT '单聊对端或群 ID',
    scene       VARCHAR(32)     NOT NULL COMMENT '审核场景：text/image/audio/video/file/custom',
    labels_json JSON            NOT NULL COMMENT '命中标签列表 JSON 数组',
    action      VARCHAR(32)     NOT NULL COMMENT '处置动作：block/revoke/replace/review',
    operator    VARCHAR(128)    NOT NULL DEFAULT 'system' COMMENT '操作者：system 或管理员标识',
    detail      VARCHAR(512)    NOT NULL DEFAULT '' COMMENT '命中摘要（不含完整用户正文）',
    created_at  DATETIME(6)     NOT NULL COMMENT '命中时间（UTC）',
    PRIMARY KEY (id),
    KEY idx_app_msg (sdk_app_id, msg_id),
    KEY idx_app_created (sdk_app_id, created_at),
    KEY idx_app_from_created (sdk_app_id, from_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='内容审核命中与处置记录';

-- +goose Down
DROP TABLE IF EXISTS im_moderation_hits;
DROP TABLE IF EXISTS im_moderation_words;
DROP TABLE IF EXISTS im_moderation_strategies;
