-- +goose Up
CREATE TABLE IF NOT EXISTS im_desk_bots (
    id                   BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id           VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    bot_id               VARCHAR(64)     NOT NULL COMMENT '机器人业务 ID',
    name                 VARCHAR(128)    NOT NULL DEFAULT '' COMMENT '机器人显示名称',
    welcome              VARCHAR(1024)   NOT NULL DEFAULT '' COMMENT '进线欢迎语（纯文本）',
    faq_json             JSON            NOT NULL COMMENT 'FAQ 规则列表 JSON：[{keywords:[],answer}]',
    transfer_rules_json  JSON            NOT NULL COMMENT '转人工规则 JSON：keywords/faq_miss_threshold/fallback_reply',
    prompt_version       VARCHAR(64)     NOT NULL DEFAULT '' COMMENT 'LLM 提示词版本号；未启用 LLM 可为空',
    llm_quota_daily      INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT '每日 LLM Token 配额；0 表示未启用 LLM',
    enabled              TINYINT(1)      NOT NULL DEFAULT 1 COMMENT '是否启用：1=启用 0=停用',
    created_at           DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    updated_at           DATETIME(6)     NOT NULL COMMENT '最近更新时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_bot (sdk_app_id, bot_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='智能客服机器人配置表（欢迎语/FAQ/转人工规则）';

CREATE TABLE IF NOT EXISTS im_desk_knowledge_docs (
    id                   BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id           VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    doc_id               VARCHAR(64)     NOT NULL COMMENT '知识文档业务 ID',
    bot_id               VARCHAR(64)     NOT NULL COMMENT '所属机器人 ID',
    title                VARCHAR(256)    NOT NULL COMMENT '文档标题（可用于关键词匹配）',
    keywords_json        JSON            NOT NULL COMMENT '匹配关键词列表 JSON 数组',
    content              TEXT            NOT NULL COMMENT '文档正文/FAQ 答复内容',
    source               VARCHAR(32)     NOT NULL DEFAULT 'upload' COMMENT '来源：upload|url|api',
    status               VARCHAR(16)     NOT NULL DEFAULT 'indexed' COMMENT '索引状态：indexed|failed|pending',
    created_at           DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    updated_at           DATETIME(6)     NOT NULL COMMENT '最近更新时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_doc (sdk_app_id, doc_id),
    KEY idx_app_bot_status (sdk_app_id, bot_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='智能客服知识库文档元数据表（MVP 用关键词匹配；向量检索后续）';

-- +goose Down
DROP TABLE IF EXISTS im_desk_knowledge_docs;
DROP TABLE IF EXISTS im_desk_bots;
