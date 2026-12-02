-- +goose Up
CREATE TABLE IF NOT EXISTS im_groups (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id    VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    group_id      VARCHAR(64)     NOT NULL COMMENT '群唯一标识（前缀 g_）',
    type          VARCHAR(16)     NOT NULL DEFAULT 'Work' COMMENT '群类型：Work=好友工作群 Public=陌生人社交群 Meeting=临时会议群 AVChatRoom=直播音视频聊天室',
    name          VARCHAR(128)    NOT NULL COMMENT '群名称',
    owner_id      VARCHAR(64)     NOT NULL COMMENT '群主用户 ID',
    notification  VARCHAR(512)    NOT NULL DEFAULT '' COMMENT '群公告',
    face_url      VARCHAR(512)    NOT NULL DEFAULT '' COMMENT '群头像 URL',
    max_member    INT UNSIGNED    NOT NULL DEFAULT 200 COMMENT '成员上限；Work 默认 200',
    apply_mode    VARCHAR(32)     NOT NULL DEFAULT 'free' COMMENT '入群申请模式：free=免审批 need_approve=需审批',
    invite_mode   VARCHAR(32)     NOT NULL DEFAULT 'member' COMMENT '邀请权限：member=成员可邀 admin_only=仅管理员/群主',
    custom        JSON            NULL DEFAULT NULL COMMENT '业务自定义扩展字段（JSON 对象）',
    msg_seq       BIGINT          NOT NULL DEFAULT 0 COMMENT '群消息序列号异步快照；高频分配由 Redis seq:group 承担',
    status        VARCHAR(16)     NOT NULL DEFAULT 'normal' COMMENT '群状态：normal=正常 dismissed=已解散',
    created_at    DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    updated_at    DATETIME(6)     NOT NULL COMMENT '更新时间（UTC）',
    dismissed_at  DATETIME(6)     NULL DEFAULT NULL COMMENT '解散时间（UTC）；未解散为空',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_group (sdk_app_id, group_id),
    KEY idx_app_owner (sdk_app_id, owner_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='群基础资料与状态表';

CREATE TABLE IF NOT EXISTS im_group_members (
    id                BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id        VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    group_id          VARCHAR(64)     NOT NULL COMMENT '群唯一标识',
    user_id           VARCHAR(64)     NOT NULL COMMENT '成员用户 ID',
    role              VARCHAR(16)     NOT NULL DEFAULT 'Member' COMMENT '角色：Owner=群主 Admin=管理员 Member=普通成员',
    mute_until        BIGINT          NOT NULL DEFAULT 0 COMMENT '禁言截止 Unix 秒（UTC）；0=未禁言',
    nickname_in_group VARCHAR(64)     NOT NULL DEFAULT '' COMMENT '群内昵称',
    join_time         DATETIME(6)     NOT NULL COMMENT '入群时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_app_group_user (sdk_app_id, group_id, user_id),
    KEY idx_app_user (sdk_app_id, user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='群成员关系表';

CREATE TABLE IF NOT EXISTS im_group_messages (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id    VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    group_id      VARCHAR(64)     NOT NULL COMMENT '群唯一标识',
    msg_id        VARCHAR(64)     NOT NULL COMMENT '服务端消息 ID（前缀 m_）',
    client_msg_id VARCHAR(128)    NOT NULL COMMENT '客户端消息 ID（发送幂等键）',
    from_id       VARCHAR(64)     NOT NULL COMMENT '发送方用户 ID',
    msg_seq       BIGINT          NOT NULL COMMENT '群内消息序列号',
    msg_type      SMALLINT        NOT NULL COMMENT '消息类型：1=文本 2=图片 3=语音 4=视频 5=文件 6=位置 7=表情 8=自定义 9=群系统提示',
    content       JSON            NOT NULL COMMENT '消息内容（JSON）',
    status        VARCHAR(16)     NOT NULL DEFAULT 'normal' COMMENT '消息状态：normal / pending / revoked / rejected',
    created_at    DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    expire_at     DATETIME(6)     NULL DEFAULT NULL COMMENT '过期时间（UTC）；为空表示未设置过期',
    revoked_at    DATETIME(6)     NULL DEFAULT NULL COMMENT '撤回时间（UTC）；未撤回为空',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_group_client_msg (sdk_app_id, group_id, from_id, client_msg_id),
    UNIQUE KEY uniq_group_seq (sdk_app_id, group_id, msg_seq),
    UNIQUE KEY uniq_msg_id (sdk_app_id, msg_id),
    KEY idx_expire_at (expire_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='群聊消息持久化表';

-- +goose Down
DROP TABLE IF EXISTS im_group_messages;
DROP TABLE IF EXISTS im_group_members;
DROP TABLE IF EXISTS im_groups;
