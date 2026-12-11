# 05 数据模型与存储选型

## 1. 存储职责划分

| 存储 | 职责 | 典型数据 |
| --- | --- | --- |
| MySQL 8.0 | 持久化主存 | 账号映射、资料、好友、群元数据、消息、审核记录 |
| Redis | 热数据与路由 | 在线状态、连接路由、未读、限流、UserSig 校验缓存 |
| MQ | 异步解耦 | 推送、扇出、审核、回调、运营推送 |
| S3 兼容 OSS | 二进制对象 | 图片、语音、视频、文件、头像 |

默认不引入强依赖的自研分布式存储，便于私有化交付与运维（对齐腾讯云私有化「开源组件替代」思路）。

## 2. 多租户键设计与分库分表策略

- 所有业务表、索引、Redis 键、MQ 消息体均必须包含 `sdk_app_id` 作为第一隔离维度。
- **表基础约定**：业务表物理名统一 `im_` 前缀（如 `im_c2c_messages`）；统一使用 InnoDB 存储引擎、`utf8mb4` / `utf8mb4_unicode_ci` 字符集；时间字段统一 `DATETIME(6)`（UTC 存储）；半结构化动态字段（如 `content`、`custom`、`extra`、`last_msg_summary`）使用 MySQL 8.0 原生 `JSON` 类型；所有业务表使用 `BIGINT UNSIGNED AUTO_INCREMENT` 作为聚簇主键 `id`，保证顺序追加写避免页分裂。**表与字段必须带中文 `COMMENT`**，命名、类型与迁移约定详见 [MySQL 表设计规范](../standards/mysql-table-design.md)。
- **ID 分隔符约束**：`sdk_app_id`、`user_id`、`device_id`、`group_id`、`client_msg_id` 均**严禁包含 `:` 分隔符**，避免破坏签名载荷、`conv_key` 归一化及 Redis 键边界。
- **分库分表与分区设计原则**（面向会话查询局部性，避免按 `msg_id` 随机路由导致漫游跨分片广播）：
  - `im_c2c_messages`：单表阶段直接靠复合索引支撑；大数据量阶段按 `(sdk_app_id, conv_key)` 哈希分表或叠加按月时间分区（方便整分区归档/淘汰）
  - `im_group_messages`：按 `(sdk_app_id, group_id)` 哈希分表或叠加按月时间分区
  - 用户维表（`im_accounts` / `im_profiles` / `im_relations` / `im_conversations`）：按 `(sdk_app_id, user_id)` 哈希分片

## 3. MySQL 表设计

> 下列小节标题使用逻辑简称；**物理表名一律加 `im_` 前缀**（如逻辑 `accounts` → 物理 `im_accounts`，逻辑 `groups` → 物理 `im_groups`）。

### 3.1 accounts（物理表 `im_accounts`）

```json
{
  "id": "BIGINT UNSIGNED AUTO_INCREMENT (PK)",
  "sdk_app_id": "10001",
  "user_id": "u_1001",
  "status": "active",
  "created_at": "DATETIME(6) UTC",
  "updated_at": "DATETIME(6) UTC"
}
```

索引：`unique(sdk_app_id, user_id)`

### 3.2 profiles（物理表 `im_profiles`）

```json
{
  "sdk_app_id": "10001",
  "user_id": "u_1001",
  "nick": "Alice",
  "avatar": "https://...",
  "gender": 1,
  "signature": "",
  "custom": { "level": 3 },
  "updated_at": "ISODate"
}
```

索引：`unique(sdk_app_id, user_id)`

### 3.3 relations（物理表 `im_relations`）与 friend_requests（物理表 `im_friend_requests`）

`relations` 仅存储生效中的关系状态（`friend` | `blacklist`）；双向好友场景下新增/删除须通过 MySQL 事务（按固定用户序加锁防死锁）同步维护 `A→B` 与 `B→A` 两条记录。

```json
{
  "sdk_app_id": "10001",
  "user_id": "u_1001",
  "peer_id": "u_1002",
  "type": "friend",
  "remark": "老王",
  "status": "normal",
  "created_at": "ISODate"
}
```

索引：`unique(sdk_app_id, user_id, peer_id, type)`；`{sdk_app_id, peer_id, type}` 用于反向查询。

`friend_requests` 独立建表（避免放入 `relations` 导致被拒绝后再次申请触发唯一键冲突）：

```json
{
  "sdk_app_id": "10001",
  "request_id": "fr_...",
  "from_id": "u_1001",
  "to_id": "u_1002",
  "message": "你好，我是 Alice",
  "status": "pending|accepted|rejected|expired",
  "expire_at": "ISODate",
  "created_at": "ISODate",
  "handled_at": null
}
```

索引：`unique(sdk_app_id, request_id)`；`{sdk_app_id, to_id, status, created_at: -1}`；`{sdk_app_id, from_id, to_id, status}`。

### 3.4 groups（物理表 `im_groups`）

```json
{
  "sdk_app_id": "10001",
  "group_id": "g_2001",
  "type": "Work",
  "name": "产品交流",
  "owner_id": "u_1001",
  "notification": "群公告",
  "face_url": "",
  "max_member": 200,
  "apply_mode": "free",
  "invite_mode": "member",
  "custom": {},
  "msg_seq": 12086,
  "status": "normal|dismissed",
  "created_at": "ISODate",
  "updated_at": "ISODate",
  "dismissed_at": null
}
```

索引：`unique(sdk_app_id, group_id)`；`{sdk_app_id, owner_id}`；`msg_seq` 仅作为异步快照，高频分配由 Redis `seq:group:{app}:{group_id}` 承担（避免打爆单行写锁）。

群类型默认策略（S10）：

| type | apply_mode | invite_mode | 默认 max_member | 消息存储 |
| --- | --- | --- | --- | --- |
| `Work` | `free` | `member` | 200 | 强持久化 |
| `Public` | `need_approve` | `member` | 200 | 强持久化 |
| `Meeting` | `free` | `member` | 2000 | 强持久化（成员可漫游入群前历史） |
| `AVChatRoom` | `free` | `admin_only`（业务上禁用 invite） | 100000（软上限） | 不落 `im_group_messages`，仅实时广播 |

### 3.5 group_members（物理表 `im_group_members`）

```json
{
  "sdk_app_id": "10001",
  "group_id": "g_2001",
  "user_id": "u_1002",
  "role": "Member",
  "mute_until": 0,
  "join_time": "ISODate",
  "nickname_in_group": ""
}
```

索引：`unique(sdk_app_id, group_id, user_id)`；`{sdk_app_id, user_id}` 用于「我的群」。角色取值：`Owner` / `Admin` / `Member`。

### 3.5.1 group_join_requests（物理表 `im_group_join_requests`，S10）

```json
{
  "sdk_app_id": "10001",
  "request_id": "gjr_...",
  "group_id": "g_2001",
  "from_id": "u_1002",
  "message": "申请加入",
  "status": "pending|accepted|rejected",
  "handled_by": "u_1001",
  "expire_at": "ISODate",
  "created_at": "ISODate",
  "handled_at": null
}
```

索引：`unique(sdk_app_id, request_id)`；`{sdk_app_id, group_id, status, created_at}`；`{sdk_app_id, from_id, group_id, status}`。仅 Public 群的审批流写入本表；Meeting / AVChatRoom 的 `group.apply` 免审直入不落申请。

### 3.6 c2c_messages（物理表 `im_c2c_messages`）

```json
{
  "sdk_app_id": "10001",
  "msg_id": "m_...",
  "client_msg_id": "c_...",
  "from_id": "u_1001",
  "to_id": "u_1002",
  "conv_key": "u_1001:u_1002",
  "msg_seq": 55,
  "msg_type": 1,
  "content": { "text": "hello" },
  "status": "normal|pending|revoked|rejected",
  "created_at": "ISODate",
  "expire_at": "ISODate",
  "revoked_at": null
}
```

索引：

- `unique(sdk_app_id, from_id, to_id, client_msg_id)`（发送幂等去重；分表时确保分表键 `conv_key` 一并携带或纳入唯一约束）
- `unique(sdk_app_id, conv_key, msg_seq)`（同时承担漫游范围查询与 Redis 故障切换时的 `msg_seq` 防回退兜底；先审后发 `pending` 态未分配 `msg_seq` 时可置 `NULL`，利用 MySQL 唯一索引允许多个 `NULL` 的特性避免冲突）
- `unique(sdk_app_id, msg_id)`（供撤回、审核处置与 Admin 强撤精确定位）
- 普通索引 `idx_expire_at(expire_at)`（写入时按租户 `retention_days` 计算 `expire_at`，由后台清理任务按主键/过期时间小批量分批 `DELETE` 或结合按月分区 `DROP PARTITION` 回收）

`conv_key` 规范化：`min(from,to):max(from,to)`。

### 3.7 group_messages（物理表 `im_group_messages`）

```json
{
  "sdk_app_id": "10001",
  "group_id": "g_2001",
  "msg_id": "m_...",
  "client_msg_id": "c_...",
  "from_id": "u_1001",
  "msg_seq": 12086,
  "msg_type": 1,
  "content": {},
  "status": "normal|pending|revoked|rejected",
  "created_at": "ISODate",
  "expire_at": "ISODate",
  "revoked_at": null
}
```

索引：

- `unique(sdk_app_id, group_id, from_id, client_msg_id)`（群消息发送幂等去重）
- `unique(sdk_app_id, group_id, msg_seq)`（`pending` 态可置 `NULL`，兼顾漫游与 seq 防回退）
- `unique(sdk_app_id, msg_id)`
- 普通索引 `idx_expire_at(expire_at)`（供定时小批量清理或按月分区淘汰）

AVChatRoom（S10）：消息**不写入**本表，仅分配 Redis `seq:group` 并向当前订阅成员实时广播；禁止 `group.roam` / `group.revoke`，且不联动会话未读。

### 3.8 conversations（物理表 `im_conversations`，云端会话镜像与已读游标）

逻辑模型：

```json
{
  "sdk_app_id": "10001",
  "user_id": "u_1001",
  "conv_id": "c2c:u_1001:u_1002",
  "conv_type": "c2c",
  "peer_id": "u_1002",
  "last_msg_id": "m_...",
  "last_msg_seq": 55,
  "last_msg_summary": { "msg_type": 1, "text": "hello", "from_id": "u_1001", "status": "normal" },
  "last_time": "ISODate",
  "self_read_seq": 52,
  "peer_read_seq": 55,
  "unread": 3,
  "pinned": false,
  "muted": false,
  "deleted_at": null,
  "created_at": "ISODate",
  "updated_at": "ISODate"
}
```

MySQL 表 `conversations`（S4）：

| 列 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `BIGINT UNSIGNED` | 主键 |
| `sdk_app_id` | `VARCHAR(64)` | 租户 |
| `user_id` | `VARCHAR(64)` | 会话归属用户 |
| `conv_id` | `VARCHAR(160)` | `c2c:{min}:{max}` 或 `group:{group_id}` |
| `conv_type` | `VARCHAR(16)` | `c2c` / `group` |
| `peer_id` | `VARCHAR(64)` | 单聊对端；群聊可空 |
| `last_msg_id` | `VARCHAR(64)` | 最近消息 ID |
| `last_msg_seq` | `BIGINT` | 最近消息 seq |
| `last_msg_summary` | `JSON` | 列表摘要（文本已截断预览） |
| `last_time` | `DATETIME(6)` | 最近消息时间（UTC） |
| `self_read_seq` | `BIGINT` | 本端已读游标 |
| `peer_read_seq` | `BIGINT` | 对端已读游标（单聊） |
| `unread` | `BIGINT` | 未读镜像（热路径以 Redis 为准） |
| `pinned` | `TINYINT(1)` | 是否置顶 |
| `muted` | `TINYINT(1)` | 是否免打扰 |
| `deleted_at` | `DATETIME(6)` | 软删时间；空表示可见 |
| `created_at` / `updated_at` | `DATETIME(6)` | UTC |

索引：

- `uniq_user_conv(sdk_app_id, user_id, conv_id)`
- `idx_user_list(sdk_app_id, user_id, pinned, last_time)`（会话列表：`ORDER BY pinned DESC, last_time DESC, conv_id DESC`）
- `idx_user_updated(sdk_app_id, user_id, updated_at)`（断网重连 `sync.pull` 增量同步游标，S9）

规范：`conv_id` 统一为 `c2c:{min}:{max}` 或 `group:{group_id}`；热路径未读以 Redis `unread:*` / `unread_total:*` 为准（默认 TTL 90d，更新时刷新），MySQL 持久化已读游标、摘要与列表排序并作冷启动与重建源。软删后新消息 upsert 清空 `deleted_at` 复活会话。

### 3.9 devices（推送 Token）

物理表：`im_devices`。

```json
{
  "sdk_app_id": "10001",
  "user_id": "u_1001",
  "device_id": "d_...",
  "platform": "ios",
  "vendor": "apns",
  "token": "...",
  "created_at": "ISODate",
  "updated_at": "ISODate"
}
```

索引：

- `uniq_app_user_device(sdk_app_id, user_id, device_id)`
- `uniq_app_vendor_token(sdk_app_id, vendor, token)`（同一物理 Token 切换账号登录时，注册路径先解绑旧绑定再 upsert 到新账号，防止向旧账号串推）
- `idx_app_user_updated(sdk_app_id, user_id, updated_at)`（Admin 按用户列举设备）

### 3.9.1 user_tags（运营标签，S16）

物理表：`im_user_tags`（迁移 `00013_create_push_campaign.sql`）。

| 字段 | 说明 |
| --- | --- |
| `sdk_app_id` / `user_id` / `tag` | 租户下用户标签；`tag` 最长 64，同租户 `(user_id, tag)` 唯一 |
| `created_at` | 打标时间（UTC） |

索引：`uniq_app_user_tag(sdk_app_id, user_id, tag)`；`idx_app_tag_user(sdk_app_id, tag, user_id)`（标签受众分页）。

### 3.9.2 push_campaigns（运营推送任务，S16）

物理表：`im_push_campaigns`（迁移 `00013`）。

| 字段 | 说明 |
| --- | --- |
| `campaign_id` | 任务业务 ID |
| `title` / `from_id` | 运维标题与下行展示发送方 |
| `body_json` | 下行 `push.campaign` body |
| `audience_type` | `all` \| `tags` |
| `condition_json` | `{tags_and,tags_or,tags_not}` |
| `online_only` | 仅在线推送时不计未读/漫游 |
| `status` | `pending` / `running` / `done` / `failed` / `cancelled` |
| `total_targets` / `sent_count` / `fail_count` | 进度计数 |
| `cursor_user_id` | 分批扇出游标 |

索引：`uniq_app_campaign(sdk_app_id, campaign_id)`；`idx_app_status_created(sdk_app_id, status, created_at)`。

### 3.10 moderation_hits

```json
{
  "sdk_app_id": "10001",
  "msg_id": "m_...",
  "chat_type": "c2c",
  "from_id": "u_1001",
  "scene": "text",
  "labels": ["politics"],
  "action": "revoke",
  "operator": "system|admin@corp.com",
  "created_at": "ISODate"
}
```

索引：`{sdk_app_id, msg_id}`；`{sdk_app_id, created_at: -1}`；`{sdk_app_id, from_id, created_at: -1}`。

### 3.11 av_calls（信令元数据，物理表 `im_av_calls`，S12）

```json
{
  "sdk_app_id": "10001",
  "call_id": "call_...",
  "media_type": "audio|video",
  "caller_id": "u_1001",
  "callees": ["u_1002"],
  "participants": [
    { "user_id": "u_1001", "role": "caller", "state": "accepted|left", "updated_at": "ISODate" },
    { "user_id": "u_1002", "role": "callee", "state": "ringing|accepted|joined|left|rejected|busy|timeout|canceled", "updated_at": "ISODate" }
  ],
  "state": "calling|active|ended|canceled|failed",
  "media_room_id": "rtc_...",
  "timeout_sec": 60,
  "timeout_at": "ISODate",
  "end_reason": "hangup|cancel|reject|busy|timeout|failed|",
  "created_at": "ISODate",
  "updated_at": "ISODate",
  "ended_at": null
}
```

索引：`unique(sdk_app_id, call_id)`；`{sdk_app_id, state, created_at}`；`{sdk_app_id, caller_id, created_at}`。  
热路径进行态以 Redis `call:{app}:{call_id}` 为准；MySQL 在创建与终态落库，供通话详单查询。会议房间 `rooms` 表留待 `room.*` 切片。

### 3.12 desk_sessions（S14 落地）

表名：`im_desk_sessions`（迁移 `00011_create_desk.sql`）。

```json
{
  "sdk_app_id": "10001",
  "session_id": "ds_...",
  "user_id": "u_1001",
  "channel": "app|web|miniapp",
  "skill_group_id": "sg_support",
  "state": "created|bot_serving|queuing|agent_serving|closed",
  "bot_id": "bot_default",
  "agent_id": "agent_21",
  "im_peer_id": "desk_svc_support",
  "queue_joined_at": "ISODate",
  "assigned_at": null,
  "closed_at": null,
  "rate_score": null,
  "rate_comment": "",
  "extra": {},
  "created_at": "ISODate"
}
```

说明：`im_peer_id` 为稳定的虚拟客服服务号（按应用或技能组固定），转人工与坐席转接时不切换 `im_peer_id`，保持用户端单会话上下文连贯；真实处理坐席通过消息 content 中的 `session_id`/`agent_id` 与本表 `agent_id` 追踪。  
索引：`unique(sdk_app_id, session_id)`；`{sdk_app_id, user_id, created_at}`；`{sdk_app_id, agent_id, state}`；`{sdk_app_id, state, queue_joined_at}`。

### 3.13 desk_agents / desk_skill_groups（S14 落地）

表名：`im_desk_agents`、`im_desk_skill_groups`（迁移 `00011_create_desk.sql`）。

`im_desk_agents`：

```json
{
  "sdk_app_id": "10001",
  "agent_id": "agent_21",
  "user_id": "staff_21",
  "display_name": "客服小王",
  "skill_group_ids": ["sg_support"],
  "max_concurrent": 5,
  "status": "ready|busy|offline",
  "updated_at": "ISODate"
}
```

索引：`unique(sdk_app_id, agent_id)`；`unique(sdk_app_id, user_id)`；`{sdk_app_id, status}`。

`im_desk_skill_groups`：存储技能组名称、绑定的虚拟客服号 `im_peer_id`、排队超时秒数与扩展排班/溢出配置；索引 `unique(sdk_app_id, skill_group_id)`。

### 3.14 desk_tickets

```json
{
  "sdk_app_id": "10001",
  "ticket_id": "tk_...",
  "session_id": "ds_...",
  "user_id": "u_1001",
  "assignee": "agent_21",
  "status": "open|pending|resolved|closed",
  "priority": "normal",
  "subject": "退款咨询",
  "created_at": "ISODate",
  "updated_at": "ISODate"
}
```

索引：`unique(sdk_app_id, ticket_id)`；`{sdk_app_id, status, updated_at: -1}`；`{sdk_app_id, session_id}`。

### 3.15 desk_knowledge_docs / desk_bots / desk_session_notes（S15 落地 bots/knowledge）

表名：`im_desk_bots`、`im_desk_knowledge_docs`（迁移 `00012_create_desk_bot.sql`）。

- `im_desk_bots`：

```json
{
  "sdk_app_id": "10001",
  "bot_id": "bot_default",
  "name": "默认机器人",
  "welcome": "您好，我是智能客服，请问有什么可以帮您？",
  "faq": [{"keywords": ["退货", "退款"], "answer": "7 天无理由退货…"}],
  "transfer_rules": {
    "keywords": ["人工", "转人工", "客服"],
    "faq_miss_threshold": 2,
    "fallback_reply": "抱歉未能理解，您可换个问法或回复「人工」转接坐席。"
  },
  "prompt_version": "",
  "llm_quota_daily": 0,
  "enabled": true,
  "updated_at": "ISODate"
}
```

索引：`unique(sdk_app_id, bot_id)`。L1/L2 以 FAQ 关键词匹配为主；LLM/RAG Adapter 预留字段。

- `im_desk_knowledge_docs`：

```json
{
  "sdk_app_id": "10001",
  "doc_id": "kd_...",
  "bot_id": "bot_default",
  "title": "退货政策",
  "keywords": ["退货", "退款"],
  "content": "7 天无理由退货…",
  "source": "upload|url|api",
  "status": "indexed|failed|pending",
  "updated_at": "ISODate"
}
```

MVP 用标题/关键词匹配答复；向量片段存外部向量库留后续。索引：`unique(sdk_app_id, doc_id)`、`{sdk_app_id, bot_id, status}`。

- `desk_session_notes`：存储坐席内部备注（不下发给终端用户），字段含 `sdk_app_id`、`session_id`、`agent_id`、`content`、`created_at`；索引 `{sdk_app_id, session_id, created_at}`（后续切片）。

### 3.16 app_configs（应用配置；S13 增强落地）

表名：`im_app_configs`（迁移 `00014_create_app_configs.sql`）。

```json
{
  "sdk_app_id": "10001",
  "multi_login_policy": "kick_same_platform",
  "retention_days": 180,
  "feature_flags": { "read_receipt": true, "moderation": true, "desk": false, "av": true },
  "updated_at": "ISODate"
}
```

- 索引：`unique(sdk_app_id)`。
- Admin：`GET/PUT /v1/admin/apps/{sdk_app_id}/config`；`multi_login_policy` 热覆盖 Auth 进程内策略。
- 回调仍由 `callback.Dispatcher` 进程内 map + `PUT/GET .../callback` 管理；完整密钥多版本 / KMS 轮换留后续。

### 3.17 moderation_strategies / moderation_words / moderation_hits（S11 落地）

表名：`im_moderation_strategies`、`im_moderation_words`、`im_moderation_hits`（迁移 `00009_create_moderation.sql`）。

- `im_moderation_strategies`：按 `sdk_app_id` 存储 `sync_json` / `async_json` / `actions_json`、`fail_mode`（`open|closed`）、`enabled`；索引 `unique(sdk_app_id)`。未落库时运行时使用代码默认策略（文本同步词库 + 富媒体异步先发后审）。
- `im_moderation_words`：敏感词底表，含 `word`、`match_mode`（`exact`/`fuzzy`）、`label`、`action`（`block`/`replace`）、`version`、`enabled`；索引 `unique(sdk_app_id, word)`、`idx_app_version`。词库变更时递增 Redis `mod:words_ver:{sdk_app_id}` 使进程内缓存失效。
- `im_moderation_hits`：命中与处置记录，含 `msg_id`、`chat_type`、`from_id`、`target_id`、`scene`、`labels_json`、`action`、`operator`、`detail`；索引 `{sdk_app_id,msg_id}`、`{sdk_app_id,created_at}`、`{sdk_app_id,from_id,created_at}`。

### 3.18 admin_audit_logs（管理操作审计日志，物理表 `im_admin_audit_logs`，S17 落地）

表名：`im_admin_audit_logs`（迁移 `00015_create_admin_audit_logs.sql`）。记录 `/v1/admin`、`/v1/desk` 全部写方法（POST/PUT/DELETE）的操作审计，响应完成后异步写入，失败仅记日志不影响请求路径。

| 列 | 类型 | 说明 |
| --- | --- | --- |
| `id` | BIGINT UNSIGNED AUTO_INCREMENT | 主键 |
| `sdk_app_id` | VARCHAR(64) | 租户应用 ID |
| `domain` | VARCHAR(16) | 接口域：`admin` / `desk` |
| `operator` | VARCHAR(64) | 操作人（`X-Admin-User`；系统任务记 `sys`） |
| `action` | VARCHAR(64) | 动作标识，如 `message.revoke`、`account.invalidate` |
| `target` | VARCHAR(256) | 操作目标（用户/群/消息/任务 ID 等，可空） |
| `detail` | VARCHAR(512) | 操作摘要（脱敏，不记录消息正文与密钥） |
| `ip` | VARCHAR(64) | 来源 IP（取 `X-Forwarded-For` 首跳，回退 `RemoteAddr`） |
| `result` | VARCHAR(16) | 结果：`ok` / `failed` |
| `latency_ms` | INT UNSIGNED | 请求处理耗时（毫秒） |
| `created_at` | DATETIME(6) | 创建时间（UTC） |

索引：`uniq` 无；`idx_app_created (sdk_app_id, created_at)`、`idx_app_operator_created (sdk_app_id, operator, created_at)`；禁止管理端删除；保留 180 天（清理任务后续）。

---

## 4. Redis 键设计

| 键模式 | 类型 | 用途 | TTL |
| --- | --- | --- | --- |
| `online:{app}:{user}` | Hash | 在线连接路由（`field=conn_id`，`val={region_id,node_id,conn_id,device_id,platform,last_hb,expire_at}`） | 整键兜底 TTL + 条目 `expire_at` 校验 |
| `presence:{app}:{user}` | Hash | 用户自定义状态与隐身标记（字段：`custom_status`/`custom_text`/`updated_at`；仅 `presence.set` 写入，不随心跳双写） | 可配（默认 30d，每次 set 刷新；清空时删除整键） |
| `sess:{app}:{user}:{device}` | String | 设备级登录会话（`val=conn_id`） | 心跳刷新（`2 * ServerTimeout`） |
| `auth:invalid_before:{app}:{user}` | String(Int) | 账号失效/封禁吊销时间线（Unix 秒） | ≥ 最大 UserSig TTL |
| `admin:nonce:{app}:{nonce}` | String | Admin REST 请求防重放 | 300s |
| `seq:c2c:{app}:{conv_key}` | String(Int) | 单聊会话递增序列号（缺失时从 `c2c_messages` 回源初始化） | 长期（热键常驻） |
| `seq:group:{app}:{group_id}` | String(Int) | 群聊递增序列号（缺失时从 `group_messages` 回源初始化） | 长期（热键常驻） |
| `unread:{app}:{user}:{conv}` | String/Int | 会话未读（热路径；`conv` 为完整 `conv_id`） | 可配（默认 90d，更新刷新） |
| `unread_total:{app}:{user}` | String/Int | 总未读 | 可配（默认 90d，更新刷新） |
| `read:{app}:{user}:{peer}` | String(Int) | 单聊已读游标（`self_read_seq` 热路径；仅单调递增；S4 同步镜像到 MySQL `conversations.self_read_seq`） | 可配（默认 30d） |
| `idem:{app}:{from}:{to}:{client_msg_id}` | String(JSON) | 单聊发送去重（含 `msg_id`/`msg_seq`/`created_at`） | 24h |
| `idem:group:{app}:{group}:{from}:{client_msg_id}` | String(JSON) | 群聊发送去重 | 24h |
| `rl:{app}:{user}:{api}` | String | 限流计数 | 窗口 |
| `group_online:{app}:{group}` | Set | 直播群在线订阅（可选） | 会话级 |
| `call:{app}:{call_id}` | String(JSON) | 通话进行态快照（含 participants / media_room_id / timeout_at） | 通话结束删除；兜底 TTL=`call_ttl` |
| `av:user:{app}:{user}` | String | 用户当前进行中 `call_id`（忙线检测） | 通话结束删除；兜底 TTL=`call_ttl` |
| `av:timeout:{app}` | ZSet | 分布式呼叫超时延迟队列（`member=call_id:user_id`，`score=deadline_unix_ms`） | 触发后移除 |
| `desk:queue:{app}:{sg}` | List/ZSet | 技能组排队 | 会话结束清理 |
| `desk:agent:{app}:{agent}` | Hash | 坐席并发与状态 | 心跳刷新 |
| `desk:session:{app}:{sid}` | Hash | 会话热状态 | 结束短 TTL |
| `desk:bot:miss:{app}:{sid}` | String(Int) | Bot FAQ 连续未命中次数（达阈值转人工） | 会话 TTL |
| `mq:im.desk.bot` | Stream | S15 Redis Streams：机器人异步回复任务 | 可配 MAXLEN |
| `mq:im.desk.bot.dlq` | Stream | `im.desk.bot` 死信 | 长期 |
| `media:upload:{app}:{object_key}` | String(JSON) | 预签名上传临时票据（含 MIME、预期大小、归属用户） | 可配（默认 1h） |
| `im:route:self:{app}` | Set | 双轨迁移期已切入自建 IM 的 `user_id` 集合（灰度路由真值） | 长期（切换完成下线清理） |
| `bridge:msgmap:{app}:{key}` | String | 双轨期腾讯 `MsgKey` 与自建 `msg_id` 双向映射（支持撤回透传） | 7d |
| `mq:im.msg.push` | Stream | S9c Redis Streams：在线/离线推送任务（逻辑 topic `im.msg.push`） | 可配 MAXLEN |
| `mq:im.callback` | Stream | S9c Redis Streams：异步第三方回调（逻辑 topic `im.callback`） | 可配 MAXLEN |
| `mq:im.msg.audit` | Stream | S11 Redis Streams：异步内容审核（逻辑 topic `im.msg.audit`） | 可配 MAXLEN |
| `mq:im.push.campaign` | Stream | S16 Redis Streams：运营推送分批扇出（逻辑 topic `im.push.campaign`） | 可配 MAXLEN |
| `mq:im.msg.push.dlq` | Stream | `im.msg.push` 死信 | 长期 |
| `mq:im.callback.dlq` | Stream | `im.callback` 死信 | 长期 |
| `mq:im.msg.audit.dlq` | Stream | `im.msg.audit` 死信 | 长期 |
| `mq:im.push.campaign.dlq` | Stream | `im.push.campaign` 死信 | 长期 |
| `mod:words_ver:{app}` | String(Int) | 敏感词库版本号（变更递增，驱动进程内缓存失效） | 90d |
| `discovery:conn:{node_id}` | String(JSON) | S9d Conn 节点租约：`{node_id,grpc_addr,region_id,updated_at}` | `discovery_ttl`（默认 15s，心跳续约） |
| `discovery:conn:index` | Set | 已注册 Conn `node_id` 索引（Resolve 时清理僵尸成员） | 无（随成员删减） |
| `online:pf:{app}:{platform}` | String(Int) | S17 在线平台计数（网关登录 +1 / 登出与连接关闭 -1；平台取连接 `platform` 字段小写） | 长期（计数归零时删除） |
| `node:{node_id}` | String(JSON) | S17 进程自上报：`{node_id,role,region_id,mem_bytes,goroutines,connections,started_at,updated_at}`（im/conn/worker 均上报） | 15s（周期心跳续约，过期视为下线） |

---

## 5. MQ Topic 规划

| Topic | 生产者 | 消费者 | 说明 |
| --- | --- | --- | --- |
| `im.msg.push` | C2C / Group | Push Worker | 在线补偿推送 + 离线厂商通知 |
| `im.msg.audit` | C2C / Group | Moderation | 异步审核 |
| `im.callback` | 多模块 | Callback Worker | 第三方回调（AfterSendMsg 等） |
| `im.group.fanout` | Group | Fanout Worker | 大群扇出 |
| `im.av.signal` | AV Signaling | Push | 信令下行补偿 |
| `im.push.campaign` | Admin / Campaign Worker 自续 | Campaign Push Worker | 运营推送分批扇出（与 `im.msg.push` 物理隔离） |
| `im.desk.bot` | Desk | Bot Worker | 机器人异步回复 / RAG |
| `im.desk.route` | Desk | Routing Worker | 分配、超时升级 |
| `im.*.dlq` | 各消费者 | 运维 | 死信 |

消息体公共字段：`sdk_app_id`、`trace_id`、`retry`。

### 5.1 S9c 落地（Redis Streams MVP）

- **驱动**：默认 `redis_streams`（复用现有 Redis；抽象 `Broker` 预留后续 Kafka/RocketMQ）
- **物理键**：`mq:{topic}` / `mq:{topic}.dlq`；消费组 `cg-push` / `cg-callback` / `cg-audit`（S11）/ `cg-desk-bot`（S15）/ `cg-campaign`（S16）
- **重试**：消费者失败后 `retry+1` 重新入队并指数退避；超过 `retry_max` 写入对应 DLQ
- **`im.msg.push` payload 示例**：

```json
{
  "sdk_app_id": "10001",
  "trace_id": "t_...",
  "retry": 0,
  "cmd": "push.c2c.msg",
  "push_id": "p_m_...",
  "targets": [
    {"user_id": "u_b", "exclude_conn_id": ""},
    {"user_id": "u_a", "exclude_conn_id": "c_..."}
  ],
  "body": {"msg_id": "m_...", "from_id": "u_a", "to_id": "u_b", "msg_seq": 1}
}
```

- **`im.callback` payload 示例**：

```json
{
  "sdk_app_id": "10001",
  "trace_id": "t_...",
  "retry": 0,
  "event": "AfterSendMsg",
  "data": {"msg_id": "m_...", "from": "u_a", "to": "u_b", "chat_type": "c2c"}
}
```

- 开启 `server.grpc_addr` 后，业务/Worker 的 `PushToUser` 经 `online:*` + 服务发现按 `node_id` 调用目标 Conn `RoutePush`；MQ `im.msg.push` 仍作补偿与离线 stub / 异步回调持久化重试。

### 5.2 S9d 落地（Conn 拆分 + RoutePush / Kick）

- **进程**：`cmd/conn`（接入层，须配置 `grpc_addr`；默认不同进程消费 MQ）与 `cmd/im`（可同进程开启 gRPC）；`cmd/worker` 经发现调用远端 `RoutePush`
- **Proto**：`api/proto/conn/v1/conn.proto` → `ConnInternal.RoutePush` / `Kick`
- **路由**：`online` 条目含 `region_id` / `last_hb` / `expire_at`；读取时过滤过期与失活 `node_id`，并异步 `HDEL` 僵尸 field
- **推送路径**：查 `online` → 本机 `DeliverFrame` / 远端 gRPC `RoutePush(frame)`；登录多端策略对本机 Hub + 远端 `Kick` 一并生效

---

## 6. 对象存储路径约定

```text
s3://{bucket}/tmp/{sdk_app_id}/{yyyy}/{mm}/{dd}/{object_id}.{ext}      // 未确认临时上传路径
s3://{bucket}/media/{sdk_app_id}/{yyyy}/{mm}/{dd}/{object_id}.{ext}    // media.finish 确认后的正式路径
```

- 上传：Client → `media.prepare`（校验 MIME 白名单、后缀与文件大小上限）→ 预签名 PUT 至 `tmp/` → `media.finish`（校验对象存在与大小后转存/标记正式对象）
- 孤儿对象治理：在对象存储桶对 `tmp/` 前缀配置 Lifecycle 规则（如 24h 自动删除），防止客户端上传后未发送造成存储泄漏
- 缩略图 / 视频首帧：由客户端随消息体上传或异步媒体处理 Worker 生成，严禁在 `media.finish` 同步转码阻塞长连接
- 下载：鉴权 URL 或短时签名
- IM 消息仅存元数据（`object_key`、`url`、`size`、`width`、`height`、`duration`、`sha256`）

---

## 7. 数据保留与合规

| 数据类型 | 建议默认保留 | 说明 |
| --- | --- | --- |
| 单聊 / 群聊消息 | 180 天可配 | 写入时按租户 `retention_days` 计算 `expire_at`，由后台清理任务按 `expire_at` 小批量删除或结合按月分区归档淘汰；变更天数默认仅影响新消息 |
| 直播群消息 | 0～7 天 | 或仅实时 |
| 审核命中 | 180 天+ | 审计需要 |
| 通话信令元数据 | 90 天 | 不含媒体录像 |
| Desk 会话 / 工单 | 180 天～1 年可配 | 质检与合规 |
| 操作审计日志 | 180 天+ | 管理后台 |

删除账号时执行：资料匿名化、关系解除、消息按法规策略删除或保留审计摘要。

## 8. 备份与一致性

- MySQL：主从半同步复制或 MGR 高可用；binlog + 定时全量/增量备份到对象存储
- Redis：AOF + 副本；未读允许短暂不一致，以 MySQL 会话镜像可重建
- 跨机房：先单机房强一致，多机房采用主写 + 备读 / 故障切换（见路线图 Phase 3）
