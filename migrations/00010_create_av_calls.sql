-- +goose Up
CREATE TABLE IF NOT EXISTS im_av_calls (
    id                BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id        VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    call_id           VARCHAR(64)     NOT NULL COMMENT '通话唯一 ID',
    media_type        VARCHAR(16)     NOT NULL COMMENT '媒体类型：audio|video',
    caller_id         VARCHAR(64)     NOT NULL COMMENT '主叫用户 ID',
    callees_json      JSON            NOT NULL COMMENT '被叫 user_id 列表（JSON 数组）',
    participants_json JSON            NOT NULL COMMENT '参与者状态快照（含 role/state/updated_at）',
    state             VARCHAR(16)     NOT NULL COMMENT '通话整体状态：calling|active|ended|canceled|failed',
    media_room_id     VARCHAR(128)    NOT NULL DEFAULT '' COMMENT '媒体面房间 ID（MediaAdapter 返回）',
    timeout_sec       INT UNSIGNED    NOT NULL COMMENT '振铃超时秒数',
    timeout_at        DATETIME(6)     NULL COMMENT '振铃截止时间（UTC）',
    end_reason        VARCHAR(32)     NOT NULL DEFAULT '' COMMENT '结束原因：hangup|cancel|reject|busy|timeout|failed；进行中为空',
    created_at        DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    updated_at        DATETIME(6)     NOT NULL COMMENT '最近更新时间（UTC）',
    ended_at          DATETIME(6)     NULL COMMENT '结束时间（UTC）；进行中为空',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_call (sdk_app_id, call_id),
    KEY idx_app_state_created (sdk_app_id, state, created_at),
    KEY idx_app_caller_created (sdk_app_id, caller_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='音视频通话信令元数据与详单表';

-- +goose Down
DROP TABLE IF EXISTS im_av_calls;
