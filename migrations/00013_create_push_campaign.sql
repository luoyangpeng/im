-- +goose Up
CREATE TABLE IF NOT EXISTS im_user_tags (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id  VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    user_id     VARCHAR(64)     NOT NULL COMMENT '用户 ID',
    tag         VARCHAR(64)     NOT NULL COMMENT '用户标签（如 vip/active；同租户下用户+标签唯一）',
    created_at  DATETIME(6)     NOT NULL COMMENT '打标时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_user_tag (sdk_app_id, user_id, tag),
    KEY idx_app_tag_user (sdk_app_id, tag, user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='用户运营标签表（标签推送受众）';

CREATE TABLE IF NOT EXISTS im_push_campaigns (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id      VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    campaign_id     VARCHAR(64)     NOT NULL COMMENT '运营推送任务业务 ID',
    title           VARCHAR(128)    NOT NULL DEFAULT '' COMMENT '任务名称（运维可见，不下行）',
    from_id         VARCHAR(64)     NOT NULL DEFAULT '' COMMENT '下行展示发送方账号；空则用 admin',
    body_json       JSON            NOT NULL COMMENT '下行 push.campaign 的 body JSON',
    audience_type   VARCHAR(16)     NOT NULL COMMENT '受众类型：all=全员 tags=按标签条件',
    condition_json  JSON            NOT NULL COMMENT '标签条件 JSON：tags_and/tags_or/tags_not；全员时为空对象',
    online_only     TINYINT(1)      NOT NULL DEFAULT 1 COMMENT '是否仅在线推送：1=仅在线 0=在线失败时走离线 stub',
    status          VARCHAR(16)     NOT NULL COMMENT '任务状态：pending/running/done/failed/cancelled',
    total_targets   INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT '预估目标用户数；0 表示尚未统计或未知',
    sent_count      INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT '已成功投递（在线入队或离线 stub）用户数',
    fail_count      INT UNSIGNED    NOT NULL DEFAULT 0 COMMENT '投递失败用户数',
    cursor_user_id  VARCHAR(64)     NOT NULL DEFAULT '' COMMENT '分批扇出游标（上一批最大 user_id）',
    created_by      VARCHAR(64)     NOT NULL DEFAULT '' COMMENT '创建者 Admin 账号',
    error_message   VARCHAR(512)    NOT NULL DEFAULT '' COMMENT '失败原因摘要；成功时为空',
    created_at      DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    updated_at      DATETIME(6)     NOT NULL COMMENT '最近更新时间（UTC）',
    finished_at     DATETIME(6)     NULL COMMENT '完成/失败时间（UTC）；进行中为空',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_campaign (sdk_app_id, campaign_id),
    KEY idx_app_status_created (sdk_app_id, status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='运营推送任务表（全员/标签推送，独立 MQ topic 消费）';

-- +goose Down
DROP TABLE IF EXISTS im_push_campaigns;
DROP TABLE IF EXISTS im_user_tags;
