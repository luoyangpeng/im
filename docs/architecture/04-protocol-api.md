# 04 协议与 API 约定

## 1. 传输与帧格式

### 1.1 长连接

- 默认 **WebSocket + TLS**（`wss://`）；原生端可增补 TCP 私有协议，语义与帧一致
- 心跳：客户端 30s 发心跳，服务端超时 90s 断连（可配）；同时支持应用层 JSON 帧（`cmd: "ping"`）与 WebSocket 控制帧 Ping/Pong，服务端对两类心跳均须刷新内存活跃时间及节流续期 Redis 在线路由
- 压缩：大包可选 per-message deflate 或业务层压缩

### 1.2 应用层帧（JSON 示例，生产可换 Protobuf）

```json
{
  "ver": 1,
  "cmd": "c2c.send",
  "req_id": "uuid",
  "sdk_app_id": "10001",
  "user_id": "u_1001",
  "body": {}
}
```

响应：

```json
{
  "ver": 1,
  "cmd": "c2c.send",
  "req_id": "uuid",
  "code": 0,
  "msg": "ok",
  "body": {}
}
```

下行推送使用 `cmd` 前缀 `push.` 或 `notify.`，无 `req_id` 或带 `push_id`。

### 1.3 错误码分段

| 段 | 含义 |
| --- | --- |
| 0 | 成功 |
| 1000–1099 | 鉴权 / 登录 |
| 1100–1199 | 限流 / 过载 |
| 2000–2099 | 单聊 |
| 2100–2199 | 群聊 |
| 2200–2299 | 关系链 |
| 2300–2399 | 会话未读 |
| 2400–2499 | Presence / 在线状态 |
| 3000–3099 | 推送 / 设备 |
| 4000–4099 | 音视频信令 |
| 5000–5099 | 审核拒绝 / 处置中（`5001` 同步拦截；`5002` 管理参数非法；`5003` 资源不存在） |
| 6000–6099 | 智能客服 Desk（`6001` 参数非法；`6002` 会话/坐席不存在；`6003` 状态冲突；`6004` 无权操作；`6005` 队列已满；`6006` 无可用坐席/达并发上限；`6007` 功能未启用） |
| 9000–9099 | 内部错误 |

---

## 2. 客户端核心命令清单

### 2.1 连接、账号与设备

| cmd | 说明 |
| --- | --- |
| `ping` | 应用层心跳，返回服务端 UTC 时间戳并触发路由续期 |
| `auth.login` | UserSig 登录，返回 session / 多端策略结果 |
| `auth.logout` | 主动登出 |
| `push.auth.kick` | 下行被踢通知（同账号多端策略或管理端失效触发） |
| `auth.kick_ack` | 被踢确认 |
| `presence.set` | 设置自定义状态 / 隐身标记 |
| `presence.query` | 批量查状态 |
| `push.token.register` | 客户端上报离线推送设备 Token（`device_id`、`platform`、`vendor`、`token`） |
| `push.token.unregister` | 客户端登出或关闭通知时解绑设备 Token |

#### `push.token.register` 请求 / 响应

```json
// req body
{
  "device_id": "d_iphone_1",
  "platform": "ios|android|web|windows|macos|harmony",
  "vendor": "apns|fcm|huawei|xiaomi|oppo|vivo|honor|getui|jpush|mock",
  "token": "device-push-token"
}

// resp body
{
  "device_id": "d_iphone_1",
  "platform": "ios",
  "vendor": "apns",
  "updated_at": "2026-05-01T12:00:00.000000Z"
}
```

- 所有字段必填；`device_id` / `token` 禁止包含 `:`；`token` 最长 512 字符
- 按 `(sdk_app_id, user_id, device_id)` upsert；同一 `(sdk_app_id, vendor, token)` 先解绑旧绑定再写入，防止账号切换串推

#### `push.token.unregister` 请求 / 响应

```json
// req body
{ "device_id": "d_iphone_1" }

// resp body
{ "device_id": "d_iphone_1", "removed": true }
```

- 仅解绑当前登录用户下的指定 `device_id`；记录不存在时仍返回成功（`removed=false`，幂等）

> S9c：异步回调与离线推送走 Redis Streams（逻辑 topic `im.callback` / `im.msg.push`，失败入 `*.dlq`）；发前 `BeforeSendMsg` 仍为同步 HTTP。详见 [05-data-model.md](./05-data-model.md) §5.1。

推送设备 / 运营推送错误码（3000–3099，与媒体共用该段；媒体占用 `3001–3003`，推送占用 `3011+`）：

| 码 | 含义 |
| --- | --- |
| `3011` | 推送设备参数非法 |
| `3012` | 推送设备不存在（Admin 解绑目标不存在时） |
| `3013` | 运营推送 / 用户标签参数非法 |
| `3014` | 运营推送任务不存在 |
| `3015` | 运营推送功能开关关闭 |

#### `presence.set` 请求 / 响应

```json
// req body
{
  "custom_status": "busy|invisible|custom|\"\"",
  "custom_text": "开会中"
}

// resp body
{
  "custom_status": "busy",
  "custom_text": "开会中",
  "updated_at": "2026-05-01T12:00:00.000000Z"
}
```

- `custom_status` 允许：`busy` / `invisible` / `custom` / 空字符串（清空自定义状态并删除 `presence:*`）
- `custom_text` 最长 64 字符；`invisible` 时忽略正文；清空状态时正文一并清除
- 仅写入 Redis `presence:{sdk_app_id}:{user_id}`，**不**随心跳双写 `online:*`

#### `presence.query` 请求 / 响应

```json
// req body
{
  "user_ids": ["u_a", "u_b"]
}

// resp body
{
  "presences": [
    {
      "user_id": "u_a",
      "online": true,
      "custom_status": "busy",
      "custom_text": "开会中",
      "updated_at": "2026-05-01T12:00:00.000000Z"
    }
  ]
}
```

- `user_ids` 必填，1–100，禁止包含 `:`
- `online` 由 `online:*` 是否存在有效路由决定；自定义字段来自 `presence:*`
- 隐身：目标 `custom_status=invisible` 且查询者不是本人时，对外返回 `online=false` 且 `custom_status` / `custom_text` / `updated_at` 为空
- 查询自己时返回真实在线态与自定义状态

错误码（2400–2499）：

| 码 | 含义 |
| --- | --- |
| `2401` | Presence 请求参数非法 |

### 2.2 单聊

| cmd | 说明 |
| --- | --- |
| `c2c.send` | 发送；body 含 `to`, `type`, `content`, `client_msg_id` |
| `c2c.revoke` | 时限撤回（仅发送方；超时或非发送方拒绝）；下行 `push.c2c.revoke`；会话摘要刷新与未读回退见 S4 |
| `c2c.read` | 上报已读至某 `msg_seq`；服务端单调推进已读游标并下行 `push.c2c.read`；会话未读清零见 S4 |
| `c2c.roam` | 漫游拉取（`peer`, `last_seq`, `count`, `direction`） |
| `push.c2c.msg` | 下行新消息（接收方及多端登录时发送方其他端） |
| `push.c2c.revoke` | 下行撤回 |
| `push.c2c.read` | 下行已读回执 |

#### `c2c.roam` 请求 / 响应

```json
// req body
{
  "peer": "u_1002",
  "last_seq": 0,
  "count": 20,
  "direction": "older"
}
```

| 字段 | 说明 |
| --- | --- |
| `peer` | 对端 user_id；与当前登录用户组成 `conv_key` |
| `last_seq` | 游标：`older` 取严格小于该值的消息；`newer` 取严格大于该值的消息。`0` 表示从最新端起拉（`older`）或从最早端起拉（`newer`） |
| `count` | 期望条数；服务端夹紧到 `[1, max_roam_count]`（默认上限 100） |
| `direction` | `older`（默认，按 `msg_seq` 降序）或 `newer`（按 `msg_seq` 升序） |

```json
// resp body
{
  "peer": "u_1002",
  "messages": [
    {
      "msg_id": "m_...",
      "client_msg_id": "c_...",
      "from_id": "u_1001",
      "to_id": "u_1002",
      "msg_seq": 55,
      "msg_type": 1,
      "content": { "text": "hello" },
      "status": "normal",
      "created_at": "2026-05-01T12:00:00.000000Z",
      "revoked_at": null
    }
  ],
  "has_more": false
}
```

已撤回消息仍会出现在漫游结果中，`status` 为 `revoked` 并带 `revoked_at`。

#### `c2c.revoke` 请求 / 响应

```json
// req body
{ "msg_id": "m_..." }

// resp body
{
  "msg_id": "m_...",
  "msg_seq": 55,
  "peer": "u_1002",
  "revoked_at": "2026-05-01T12:01:00.000000Z",
  "duplicate": false
}
```

仅消息发送方可撤回；超过配置的 `revoke_window`（默认 2m）返回 `2005`；消息不存在或不属于当前会话参与方返回 `2004`；非发送方返回 `2006`。已撤回再次请求返回成功并 `duplicate=true`（幂等）。

下行 `push.c2c.revoke` body：`msg_id`、`msg_seq`、`from_id`、`to_id`、`peer`（对端视角的会话对方）、`revoked_at`。

#### `c2c.read` 请求 / 响应

```json
// req body
{ "peer": "u_1002", "read_seq": 55 }

// resp body
{ "peer": "u_1002", "read_seq": 55 }
```

`read_seq` 必须 `> 0`；服务端对 Redis 键 `read:{sdk_app_id}:{user_id}:{peer}` 做单调推进（只升不降）。下行 `push.c2c.read` body：`from_id`（已读上报方）、`peer`、`read_seq`。

单聊错误码补充：

| 码 | 含义 |
| --- | --- |
| 2001 | 参数非法 |
| 2002 | 发送持久化失败 |
| 2003 | 消息类型不支持 |
| 2004 | 消息不存在 |
| 2005 | 撤回超过时限 |
| 2006 | 无权撤回（非发送方） |
| 2007 | 被对方或己方拉黑，禁止发送单聊消息 |
| 2008 | 发前回调（BeforeSendMsg）拒绝发送 |
| 2009 | 接收方账号未导入 / 不存在，或状态非 `active` |

鉴权补充：`1008` 表示账号登录态已失效或被封禁（命中 `auth:invalid_before` 或账号状态非 `active`）。

单聊发送补充：`c2c.send` 与 Admin 代发默认校验接收方 `im_accounts` 已导入且 `status=active`；未导入返回 `2009`。系统代发可通过 `skip_account_check` 跳过。

关系链错误码（2200–2299）：

| 码 | 含义 |
| --- | --- |
| 2201 | 资料或关系链参数非法 |
| 2202 | 好友申请不存在或已处理 |
| 2203 | 无权处理该好友申请 |
| 2204 | 关系目标非法（如不能添加/拉黑自己） |

媒体上传错误码（3000–3099）：

| 码 | 含义 |
| --- | --- |
| 3001 | 媒体上传参数非法（不支持的 MIME、后缀或超大小上限） |
| 3002 | 媒体上传会话不存在或已过期 |
| 3003 | 媒体对象存储服务不可用 |

群聊错误码（2100–2199）：

| 码 | 含义 |
| --- | --- |
| 2101 | 群请求参数非法 |
| 2102 | 群不存在或已解散 |
| 2103 | 非群成员，无权操作 |
| 2104 | 权限不足（如非群主踢人/禁言/解散） |
| 2105 | 目标用户已是群成员 |
| 2106 | 群成员已达上限 |
| 2107 | 发送方当前被禁言 |
| 2108 | 群消息不存在 |
| 2109 | 撤回超过时限 |
| 2110 | 无权撤回（非发送方） |
| 2111 | 群消息发送持久化失败 |
| 2112 | 群主不可直接退群（需先解散或转让） |
| 2113 | 入群申请不存在或已处理 |
| 2114 | 无权审批入群申请 |
| 2115 | 当前群类型不支持该操作 |
| 2116 | 直播群禁止漫游历史 |

### 2.3 群聊

| cmd | 说明 |
| --- | --- |
| `group.create` / `group.dismiss` | 创建 / 解散（`create` 支持 `type`：Work / Public / Meeting / AVChatRoom） |
| `group.list` | 查询当前用户已加入的群列表（分页） |
| `group.apply` / `group.invite` / `group.quit` | 入退群（Work：仅 `invite`；Public：`apply` 需审批；Meeting/AVChatRoom：`apply` 免审直入） |
| `group.approve` | 审批入群（Public；Owner/Admin） |
| `group.send` / `group.revoke` | 发消息（带 `client_msg_id` 幂等）/ 撤回（AVChatRoom 消息不落库，仅实时广播且不支持撤回/漫游） |
| `group.roam` | 按 `group_id + last_seq` 拉取群历史（Meeting 可看入群前；AVChatRoom 返回 2116） |
| `group.read` | 上报群消息已读游标（联动会话未读清零；AVChatRoom 不联动会话） |
| `group.mute` / `group.kick` | 禁言 / 踢人（Owner/Admin；AVChatRoom 不支持） |
| `group.role.set` / `group.transfer` | 设置管理员 / 转让群主 |
| `group.info.set` / `group.member.list` | 资料与成员分页（S6 先实现 `member.list`） |
| `push.group.msg` / `push.group.revoke` / `push.group.tips` | 群消息、撤回与系统提示下行 |

#### 群协议摘要（S6 + S10）

```json
// group.create req: { "type": "Work|Public|Meeting|AVChatRoom", "name": "产品组", "member_ids": ["u_b","u_c"], "notification": "", "face_url": "" }
// group.create resp: { "group_id": "g_...", "type": "Work", "name": "产品组", "owner_id": "u_a", "member_count": 3 }
// 说明：type 缺省为 Work；AVChatRoom 建群不可附带 member_ids（仅群主）

// group.invite req: { "group_id": "g_...", "member_ids": ["u_d"] }   // AVChatRoom 不支持
// group.apply req: { "group_id": "g_...", "message": "申请加入" }
// group.apply resp(Public pending): { "group_id": "g_...", "request_id": "gjr_...", "status": "pending" }
// group.apply resp(Meeting/AV 直入): { "group_id": "g_...", "status": "joined", "member_count": N }
// group.approve req: { "request_id": "gjr_...", "action": "accept|reject" }

// group.quit req: { "group_id": "g_..." }
// group.dismiss req: { "group_id": "g_..." }
// group.kick req: { "group_id": "g_...", "user_id": "u_b" }
// group.mute req: { "group_id": "g_...", "user_id": "u_b", "mute_seconds": 600 }  // 0=解除禁言
// group.role.set req: { "group_id": "g_...", "user_id": "u_b", "role": "Admin|Member" }
// group.transfer req: { "group_id": "g_...", "new_owner_id": "u_b" }

// group.send req: { "group_id": "g_...", "type": 1, "content": {"text":"hi"}, "client_msg_id": "c_..." }
// group.send resp: { "msg_id": "m_...", "msg_seq": 1, "created_at": "...", "duplicate": false }
// group.roam req: { "group_id": "g_...", "last_seq": 0, "count": 20, "direction": "older|newer" }
// group.read req: { "group_id": "g_...", "read_seq": 12 }
// group.member.list req: { "group_id": "g_...", "limit": 50, "cursor": "" }
// group.list req: { "limit": 50, "cursor": "" }
```

### 2.4 关系链与资料

| cmd | 说明 |
| --- | --- |
| `profile.get` / `profile.set` | 资料查询（支持 `user_ids` 批量查询）与更新 |
| `friend.add` / `friend.delete` / `friend.list` | 好友申请、删除与好友列表 |
| `friend.application.list` | 查询待处理及历史好友申请列表 |
| `friend.response` | 同意 / 拒绝好友申请 |
| `blacklist.add` / `blacklist.remove` / `blacklist.list` | 黑名单 |

#### `profile.get` / `profile.set`

```json
// profile.get req: { "user_ids": ["u_1001", "u_1002"] }
// profile.get resp: { "profiles": [ { "user_id": "u_1001", "nick": "Alice", "avatar": "https://...", "gender": 1, "signature": "", "custom": {}, "updated_at": "..." } ] }
// profile.set req: { "nick": "Alice", "avatar": "https://...", "gender": 1, "signature": "hi", "custom": {"level": 3} }
```

#### `friend.*` 与 `blacklist.*`

```json
// friend.add req: { "to_user_id": "u_1002", "message": "你好", "remark": "老王" }
// friend.response req: { "request_id": "fr_...", "action": "accept|reject", "remark": "" }
// friend.delete req: { "peer_id": "u_1002" }
// friend.list req: { "limit": 50, "cursor": "" }
// friend.application.list req: { "status": "pending|all", "limit": 50 }
// blacklist.add / blacklist.remove req: { "peer_id": "u_1002" }
// blacklist.list req: { "limit": 50, "cursor": "" }
```

### 2.5 会话与增量同步

| cmd | 说明 |
| --- | --- |
| `sync.pull` | 登录后或断网重连增量同步（按 `updated_after` 游标拉取变更会话列表与总未读，客户端对比本地 `last_msg_seq` 后调用 `c2c.roam(direction="newer")` 补齐消息空洞） |
| `conv.list` | 会话列表（游标分页；排除已软删会话） |
| `conv.pin` / `conv.mute` / `conv.delete` | 置顶 / 免打扰 / 软删 |
| `conv.read` | 通用会话清未读（适用于群聊或显式标记会话已读；单聊优先使用 `c2c.read` 同步已读游标） |
| `push.conv.update` | 会话序、摘要或未读变更（同步用户多端） |

#### `sync.pull` 请求 / 响应

```json
// req body
{
  "updated_after": "2026-05-01T12:00:00.000000Z",
  "limit": 100
}

// resp body
{
  "conversations": [],
  "server_time": "2026-05-01T12:05:00.000000Z",
  "next_updated_after": "2026-05-01T12:04:59.000000Z",
  "has_more": false,
  "unread_total": 5
}
```

错误码（2300–2399）：

| 码 | 含义 |
| --- | --- |
| `2301` | 会话请求参数非法 |
| `2302` | 会话不存在（或已软删且尚未被新消息复活） |

#### `conv.list` 请求 / 响应

```json
// req body
{
  "limit": 20,
  "cursor": ""
}

// resp body
{
  "conversations": [
    {
      "conv_id": "c2c:u_a:u_b",
      "conv_type": "c2c",
      "peer_id": "u_b",
      "last_msg_id": "m_...",
      "last_msg_seq": 12,
      "last_msg_summary": { "msg_type": 1, "text": "hello", "from_id": "u_a", "status": "normal" },
      "last_time": "2026-03-01T12:00:00.000000Z",
      "self_read_seq": 10,
      "peer_read_seq": 12,
      "unread": 2,
      "pinned": false,
      "muted": false,
      "updated_at": "2026-03-01T12:00:00.000000Z"
    }
  ],
  "next_cursor": "base64url...",
  "has_more": true,
  "unread_total": 5
}
```

排序：`pinned DESC, last_time DESC, conv_id DESC`。`limit` 默认 20，服务端夹紧上限（默认 100）。`cursor` / `next_cursor` 为不透明游标；首页传空。热路径 `unread` / `unread_total` 以 Redis 为准。

#### `conv.pin` / `conv.mute` / `conv.delete` / `conv.read`

```json
// conv.pin / conv.mute
{ "conv_id": "c2c:u_a:u_b", "enabled": true }

// conv.delete / conv.read
{ "conv_id": "c2c:u_a:u_b" }
```

- `conv.delete`：软删（写 `deleted_at`）并清零该会话未读；列表不可见，直至新消息 upsert 复活。
- `conv.read`：仅清零指定会话 Redis/MySQL 未读镜像，**不**推进 `self_read_seq`。
- 成功响应 body 返回更新后的会话摘要（字段同 `conv.list` 单项，可省略部分只读字段）。

#### `push.conv.update`

```json
{
  "conv_id": "c2c:u_a:u_b",
  "conv_type": "c2c",
  "peer_id": "u_b",
  "last_msg_id": "m_...",
  "last_msg_seq": 12,
  "last_msg_summary": { "msg_type": 1, "text": "hello", "from_id": "u_a", "status": "normal" },
  "last_time": "2026-03-01T12:00:00.000000Z",
  "self_read_seq": 10,
  "peer_read_seq": 12,
  "unread": 2,
  "pinned": false,
  "muted": false,
  "unread_total": 5,
  "reason": "msg|read|revoke|pin|mute|delete|conv_read"
}
```

### 2.6 音视频信令

S12 落地 **1v1/多人通话信令**（`av.*`）；会议房间 `room.*` 为后续增强，本切片可不实现。

| cmd | 说明 |
| --- | --- |
| `av.invite` | 发起呼叫；服务端创建媒体房、签发主叫 Token，并向被叫下行 `push.av.invite` |
| `av.accept` | 被叫接听；签发被叫 Token，向主叫下行 `push.av.accepted`，同账号其他端 `push.av.accepted_by_other` |
| `av.reject` | 被叫拒绝；向主叫下行 `push.av.rejected`；全员拒绝则结束通话并回收媒体房 |
| `av.cancel` | 主叫在无人接通前取消；向被叫下行 `push.av.canceled` 并回收媒体房 |
| `av.hangup` | 接通后任一方挂断；向其余参与方下行 `push.av.hangup` 并关闭媒体房 |
| `push.av.timeout` / `push.av.busy` | 服务端超时扫描 / 忙线通知 |
| `room.create` / `room.join` / `room.leave` | 会议房间（后续） |
| `room.kick` / `room.mute` / `room.state` | 房间控制与状态同步（后续） |

```json
// av.invite req: { "callees": ["u_b"], "media_type": "audio|video", "timeout_sec": 60, "extra": {} }
// av.invite resp: { "call_id": "call_...", "media_type": "video", "room_id": "rtc_...", "token": "mock_...", "timeout_sec": 60, "timeout_at": "..." }
// av.accept req: { "call_id": "call_..." }
// av.accept resp: { "call_id": "...", "room_id": "rtc_...", "token": "mock_...", "media_type": "video", "caller": "u_a" }
// av.reject / av.cancel / av.hangup req: { "call_id": "call_..." }
// av.reject / av.cancel / av.hangup resp: { "call_id": "...", "state": "ended|canceled|failed" }
// push.av.invite: { "call_id", "media_type", "caller", "callees", "room_id", "timeout_sec", "timeout_at", "extra" }
// push.av.accepted / rejected / canceled / hangup / timeout / busy / accepted_by_other: 含 call_id、操作者 user_id、state 等
```

错误码（4000–4099）：`4001` 参数非法；`4002` 通话不存在；`4003` 无权操作；`4004` 忙线；`4005` 状态冲突；`4006` 非参与者；`4007` 仅好友可呼叫；`4008` 媒体房/Token 签发失败。

### 2.7 媒体上传辅助

| cmd | 说明 |
| --- | --- |
| `media.prepare` | 申请预签名上传 URL、object_key 与上传令牌 |
| `media.finish` | 确认上传完成，返回可下载 URL 与文件元数据 |

```json
// media.prepare req: { "media_type": "image|sound|video|file", "filename": "a.jpg", "mime": "image/jpeg", "size": 102400 }
// media.prepare resp: { "object_key": "media/10001/2026/05/01/obj_xxx.jpg", "upload_url": "https://...", "method": "PUT", "headers": { "Content-Type": "image/jpeg" }, "expires_at": "..." }
// media.finish req: { "object_key": "media/10001/2026/05/01/obj_xxx.jpg", "size": 102400, "width": 800, "height": 600, "duration": 0, "sha256": "" }
// media.finish resp: { "object_key": "media/10001/2026/05/01/obj_xxx.jpg", "url": "https://...", "mime": "image/jpeg", "size": 102400 }
```

### 4.7 迁移期双轨桥接入口（可选）

| Method | Path | 说明 |
| --- | --- | --- |
| POST | `/v1/bridge/tencent/callback` | 接收腾讯云 IM 发后回调（`C2C.CallbackAfterSendMsg` / 撤回），按灰度路由防环转发至自建 IM |
| PUT | `/v1/admin/bridge/routes` | 批量设置/移除已切入自建 IM 的用户路由集合（灰度开关联动） |
| GET | `/v1/admin/bridge/routes/{user_id}` | 查询指定用户当前路由归属（`self` / `tencent`） |

### 2.8 智能客服 Desk（用户端）

| cmd | 说明 |
| --- | --- |
| `desk.session.start` | 发起咨询；指定渠道 / 技能组 / 附加业务字段。默认受 `desk.skip_bot_on_start` 控制；body 可传 `with_bot=true` 强制进入 `bot_serving` 并下发欢迎语 |
| `desk.session.close` | 用户结束会话 |
| `desk.transfer.human` | 请求转人工（从 `bot_serving`/`created` 进入排队；已在排队/接待中则返回当前状态） |
| `desk.rate` | 满意度评价（会话需已 `closed`；`score` 为 1–5） |
| `push.desk.session` | 下行：`event`=`bot_serving`/`queued`/`assigned`/`closed`；含 `session_id`、`bot_id`、`queue_pos`、`agent_id`、`display_name`、`im_peer_id` 等 |

Bot 路径：用户在 `bot_serving` 期间向虚拟客服号发 C2C 文本 → Desk 经 `AfterSend` 投递 `im.desk.bot` → Worker 按 FAQ/知识库关键词回复（`content.bot_id`/`session_id`）；命中转人工词或 FAQ 连续未命中达阈值则进入排队。

坐席侧主要走 HTTPS（工作台 `/v1/desk/*`，AdminSig），实时消息仍通过 IM 登录后的 `push.c2c.msg` 接收。详见 [11-desk.md](./11-desk.md)。

---

## 3. 消息类型枚举

```text
MSG_TEXT = 1
MSG_IMAGE = 2
MSG_SOUND = 3
MSG_VIDEO = 4
MSG_FILE = 5
MSG_LOCATION = 6
MSG_FACE = 7
MSG_CUSTOM = 8
MSG_GROUP_TIPS = 9      // 系统提示（入群、踢人等）
MSG_AV_SIGNAL = 10      // 可选：信令也可走独立 cmd 而非消息
MSG_DESK_TIPS = 11      // 客服系统提示（排队、转接、结束）
```

自定义消息 `content` 为不透明 JSON；服务端默认知情转发，可按业务配置大小上限（如 8KB）。

---

## 4. Admin REST API

Base：`https://{api-host}/v1/admin`

管理后台 UI（S13）：`web/admin` SPA；本地 `pnpm dev`，生产构建后由 `admin.ui_dir` 托管至 `GET /admin/`（详见 [08-admin-console.md](./08-admin-console.md)）。

鉴权头示例：

```http
X-SDK-App-Id: 10001
X-Admin-User: administrator
X-Timestamp: 1730000000
X-Nonce: 9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d
X-Key-Id: k_2026_01
X-Admin-Sig: {hex_hmac_sha256}
```

签名与防重放约定：

- 规范化签名串（`canonical_string`）：
  `METHOD + "\n" + PATH + "\n" + SORTED_QUERY + "\n" + SDK_APP_ID + "\n" + ADMIN_USER + "\n" + TIMESTAMP + "\n" + NONCE + "\n" + HEX(SHA256(RAW_BODY))`
- `X-Admin-Sig = hex(HMAC_SHA256(admin_secret[kid], canonical_string))`，服务端以常量时间比对。
- 防重放：校验 `|now - X-Timestamp| <= 300s`，并用 Redis `admin:nonce:{app}:{nonce}`（TTL 300s）执行 `SETNX` 拒绝重复 Nonce。
- 租户一致性校验：所有带路径参数 `{sdk_app_id}` 的接口，若调用方非跨租户超级管理员，服务端必须强制校验 `path.sdk_app_id == header.X-SDK-App-Id`，防止越权操作其他租户。

### 4.1 账号

| Method | Path | 说明 |
| --- | --- | --- |
| POST | `/accounts/import` | 批量导入 UserID |
| POST | `/accounts/invalidate` | 失效登录态 |
| GET | `/accounts/{user_id}` | 查询账号状态 |

### 4.2 消息

| Method | Path | 说明 |
| --- | --- | --- |
| POST | `/messages/c2c` | 管理员单发 |
| POST | `/messages/batch` | 批量单发 |
| POST | `/messages/group` | 群发 |
| POST | `/messages/revoke` | 强制撤回 |
| GET | `/messages/c2c` | 查询单聊历史（Query：`from_id`+`to_id` 或 `conv_key`，`start_seq`、`limit`） |
| GET | `/messages/group/{group_id}` | 查询群历史（Query：`start_seq`、`limit`） |

### 4.3 群与资料

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/groups` | 租户级群列表（Query：`cursor`、`limit`、`type`、`status`、`owner_id`、`q`） |
| GET | `/groups/{group_id}` | 群详情（含 `member_count`） |
| POST | `/groups` | 创建群（body：`owner_id`、`type`、`name`、`member_ids`、`notification`、`face_url`） |
| DELETE | `/groups/{group_id}` | 管理员解散 |
| GET | `/groups/{group_id}/members` | 成员分页（Query：`cursor`、`limit`） |
| POST | `/groups/{group_id}/members` | 加减员（body：`op=add\|remove`，`user_ids[]`） |
| POST | `/groups/{group_id}/mute` | 禁言/解禁（body：`user_id`、`mute_seconds`；`0` 解禁） |
| POST | `/groups/{group_id}/transfer` | 转让群主（body：`new_owner_id`） |
| POST | `/groups/{group_id}/roles` | 设置管理员（body：`user_id`、`role=Admin\|Member`） |
| PUT | `/profiles/{user_id}` | 改资料 |

`POST /messages/group` body：`from`、`group_id`、`type`、`content`、`client_msg_id?`。  
`POST /messages/revoke`：先按 C2C 强制撤回，未命中再试群消息；可选 body `chat_type=c2c|group`。

### 4.4 推送与审核

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/push/devices` | 查询设备 Token（Query：`user_id`；响应含 `devices` 列表，`token` 脱敏仅回末 4 位） |
| DELETE | `/push/devices/{device_id}` | 解绑指定设备 Token（Query：`user_id` 必填；不存在返回 `3012`） |
| PUT | `/users/{user_id}/tags` | 设置用户运营标签（body：`op=replace\|add\|remove`，`tags[]`；默认 `replace`） |
| GET | `/users/{user_id}/tags` | 查询用户运营标签 |
| POST | `/push/campaigns` | 创建运营推送任务（全员或标签；投递 `im.push.campaign`，与聊天推送隔离） |
| GET | `/push/campaigns/{campaign_id}` | 查询运营推送任务进度与状态 |
| POST | `/moderation/strategies` | 配置审核策略（body：`sync`/`async`/`actions`/`fail_mode`/`enabled`） |
| POST | `/moderation/words` | 维护敏感词库（body：`op=upsert\|delete`，`words[{word,match_mode,label,action,enabled}]`） |
| GET | `/moderation/hits` | 审核命中记录（Query：`from_id` 可选、`limit` 默认 50） |

#### 运营推送（S16）

`POST /push/campaigns` body 示例：

```json
{
  "title": "会员活动",
  "from_id": "admin",
  "online_only": true,
  "condition": {
    "tags_and": ["vip"],
    "tags_or": [],
    "tags_not": ["churned"]
  },
  "content": {
    "title": "活动开始",
    "desc": "点击查看详情",
    "data": {"url": "https://example.com/promo"}
  }
}
```

- 省略 `condition`（或全空）表示**全员**推送（`im_accounts.status=active`）。
- `tags_and` / `tags_or` / `tags_not` 各最多 10 个；最终受众 = `(TagsAnd) ∧ (TagsOr) ∧ ¬(TagsNot)`（空集合该子条件恒真）。
- 默认 `online_only=true`：不计会话未读、不落漫游，仅下行 `push.campaign`；在线投递为 0 且 `online_only=false` 时走离线 stub。
- 任务异步分批扇出，独立 MQ topic `im.push.campaign` + 消费组 `cg-campaign`，避免堵塞 `im.msg.push`。

客户端下行：

```json
// push.campaign body
{
  "campaign_id": "camp_...",
  "from_id": "admin",
  "title": "活动开始",
  "desc": "点击查看详情",
  "data": {"url": "https://example.com/promo"}
}
```

多机房就近接入（公开只读，无需 AdminSig）：

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/v1/access/endpoints` | 返回配置的多区域接入地址列表（`region_id`/`ws_url`/`http_base`/`priority`），供客户端探测与故障切换 |

#### 审核错误码（5000–5099）

| code | 说明 |
| --- | --- |
| 5001 | 同步敏感词/规则拦截，消息未落库 |
| 5002 | 审核管理接口参数非法 |
| 5003 | 审核词条等资源不存在 |

发送路径顺序：业务校验 → **同步审核** → BeforeSendMsg → 落库 →（富媒体）投递 `im.msg.audit` → Worker 异步审，违规则强制撤回并下行 `push.*.revoke`。

### 4.5 应用配置

| Method | Path | 说明 |
| --- | --- | --- |
| GET/PUT | `/apps/{sdk_app_id}/config` | 功能开关、保留天数、多端登录策略等（强制 `path.sdk_app_id == X-SDK-App-Id`）；落库 `im_app_configs` |
| GET | `/apps/{sdk_app_id}/callback` | 回读当前回调配置（`secret` 脱敏） |
| PUT | `/apps/{sdk_app_id}/callback` | 回调 URL、密钥版本与事件订阅（进程内热更新；可与 config 中 callback 字段联动） |

`GET/PUT /apps/{sdk_app_id}/config` 主体字段：

```json
{
  "sdk_app_id": "10001",
  "multi_login_policy": "kick_same_platform",
  "retention_days": 180,
  "feature_flags": { "read_receipt": true, "moderation": true, "desk": false, "av": true },
  "updated_at": "2026-01-01T00:00:00Z"
}
```

- `multi_login_policy`：`kick_same_platform` / `allow_multi` / `kick_all`；PUT 后热覆盖 Auth 运行时策略。
- `retention_days`：先存库；按 `expire_at` 清理任务可后续增强。
- 一期不做密钥轮换 KMS 写入；密钥仍走 YAML / 环境变量。

### 4.6 Desk 管理与坐席

Base：`/v1/desk`（鉴权同 Admin REST：AdminSig + Nonce）

| Method | Path | 说明 |
| --- | --- | --- |
| POST | `/skill_groups` | 创建/更新技能组（含 `im_peer_id`、排队超时） |
| POST | `/agents` | 创建/更新坐席（绑定 `user_id`、技能组、`max_concurrent`） |
| POST | `/sessions` | 管理端代建客服会话（可选；用户主路径走 WS） |
| GET | `/sessions` | 查询客服会话列表（支持按 `user_id`/`agent_id`/`state` 过滤与分页） |
| POST | `/sessions/{id}/assign` | 手动分配 / 转接（body：`agent_id`） |
| POST | `/sessions/{id}/reply` | 坐席回复（服务端以会话 `im_peer_id` 代发 C2C；content 携带 `session_id`/`agent_id`） |
| GET | `/agent/queue` | 坐席拉取排队与进行中会话（query：`agent_id`） |
| PUT | `/agent/presence` | 坐席置忙 / 置闲 / 离线（`ready`/`busy`/`offline`）；置 `ready` 时尝试自动接单 |
| POST | `/bots` | 创建/更新机器人（欢迎语、FAQ、转人工规则；S15） |
| GET | `/bots` | 查询机器人列表或按 `bot_id` 查询单个（query：`bot_id` 可选） |
| POST | `/knowledge` | 知识库文档导入（标题/关键词/正文；状态默认 `indexed`；S15） |
| GET | `/knowledge` | 按 `bot_id` 列举知识文档（query：`bot_id` 必填） |
| GET/POST | `/tickets` | 工单查询与流转（后续） |
| GET | `/stats` | 接通率、首响、满意度等（后续） |

### 4.7 管理后台运维扩展（S17）

Base：`/v1/admin`（鉴权同前：AdminSig + Nonce）。为新版管理控制台（Nebula UI 1:1）提供列表/统计/审计数据面。

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/accounts` | 账号列表（Query：`q` 前缀/子串搜索、`cursor`、`limit`；响应 `accounts[]`、`next_cursor`、`has_more`） |
| GET | `/presence` | 批量在线状态（Query：`user_ids` 逗号分隔，≤100；响应 `online: {user_id: true|false}`） |
| GET | `/audit-logs` | 管理操作审计日志（Query：`operator`、`action`、`cursor`、`limit`；游标分页） |
| GET | `/dashboard/summary` | 概览统计卡：在线数、今日消息量（c2c+群）、今日新增账号、今日活跃群、待处置审核 |
| GET | `/dashboard/trend` | 近 N 天按日趋势（Query：`days=7\|30`，默认 7；按日 `c2c`/`group`/`new_users`） |
| GET | `/dashboard/platforms` | 在线平台分布（Redis `online:pf:{app}:{platform}` 计数，网关登录/连接关闭维护） |
| GET | `/dashboard/events` | 实时动态（最近审计日志与审核命中聚合成事件流） |
| GET | `/calls` | 音视频通话记录（Query：`type=audio\|video`、`q`（call_id/主被叫）、`cursor`、`limit`；基于 `im_av_calls`） |
| GET | `/calls/stats` | 通话统计：今日通话数、接通率、平均时长（秒）、异常中断数（Query：`days` 默认 1） |
| GET | `/moderation/strategies` | 回读当前审核策略（未落库返回运行默认值） |
| GET | `/moderation/words` | 敏感词列表（Query：`cursor`、`limit`） |
| GET | `/push/campaigns` | 运营推送任务列表（Query：`cursor`、`limit`） |
| GET | `/push/tags/stats` | 运营标签人数统计（响应 `tags[]`：`name`/`count`） |
| GET | `/bridge/routes` | 灰度路由列表与迁移进度（Query：`cursor`、`limit`；响应含 `self_count`/`total`） |
| GET | `/nodes` | 集群节点自上报列表（进程角色/区域/runtime 内存/协程/连接数/uptime；Redis `node:{node_id}` TTL 续约） |
| GET | `/keys` | AdminSig 密钥脱敏列表（`key_id`/指纹/最近使用；来自 `admin.secrets` 配置，不含明文） |

审计写入约定：所有 `/v1/admin`、`/v1/desk` 的写方法（POST/PUT/DELETE）在响应完成后**异步**落 `im_admin_audit_logs`（字段：`operator`/`action`/`target`/`detail`/`ip`/`result`/`latency_ms`/`created_at` UTC）；审计写入失败仅记日志，不影响请求路径；审计接口本身与读方法不落审计。

错误码（7000–7099，管理后台运维）：

| code | 说明 |
| --- | --- |
| 7001 | 管理运维接口参数非法 |
| 7002 | 管理运维目标资源不存在 |

---

## 5. 第三方回调约定

### 5.1 请求

```http
POST {customer_callback_url}
Content-Type: application/json
X-IM-Event: BeforeSendMsg
X-IM-Request-Id: {id}
X-IM-Timestamp: 1730000000
X-IM-Key-Id: cb_2026_01
X-IM-Signature: {hex_hmac_sha256}
```

签名与防重放约定：

- `X-IM-Signature = hex(HMAC_SHA256(callback_secret[kid], X-IM-Timestamp + "." + X-IM-Request-Id + "." + RAW_BODY))`
- 客户业务后台验签前应校验 `|now - X-IM-Timestamp| <= 300s`，并可按 `X-IM-Request-Id` 做幂等与防重放；支持回调密钥多版本平滑轮换。

```json
{
  "sdk_app_id": "10001",
  "event": "BeforeSendMsg",
  "event_time": 1730000000,
  "data": {
    "from": "u1",
    "to": "u2",
    "chat_type": "c2c",
    "msg_type": 1,
    "content": {}
  }
}
```

### 5.2 响应（发前回调）

```json
{
  "action": "pass",
  "error_code": 0,
  "error_info": "",
  "modified_content": null
}
```

| action | 含义 |
| --- | --- |
| `pass` | 放行 |
| `reject` | 拒绝发送 |
| `replace` | 使用 `modified_content` 替换后发送 |

超时（如 2s）策略可配：失败开放或失败关闭。

### 5.3 事件清单（首期）

- `BeforeSendMsg` / `AfterSendMsg`
- `BeforeCreateGroup` / `AfterGroupMemberChanged`
- `AfterProfileChanged`
- `AfterFriendAdd`
- `AfterModerationHit`
- `AfterUserOnline` / `AfterUserOffline`（可选，注意风暴）
- `Desk.SessionStarted` / `Desk.TransferredToAgent` / `Desk.SessionClosed` / `Desk.TicketUpdated`

---

## 6. SDK 对外 API 风格（建议对齐腾讯云习惯）

便于从腾讯云 IM 迁移：

```text
init(sdkAppId, config)
login(userId, userSig)
logout()
sendMessage(message)
getConversationList()
getGroupList()
addFriend() / getFriendList()
setFriendApplicationHandler()
inviteCall() / joinRoom()   // 音视频信令封装
```

内部全部转换为上文 `cmd` 帧；UI 层（类 TUIKit）只依赖 SDK，不直连协议细节。

---

## 7. 对内 gRPC（S9d Conn）

Conn 节点注册 `discovery:conn:{node_id}`，对外暴露（仅内网）：

| RPC | 说明 |
| --- | --- |
| `RoutePush(sdk_app_id, user_id, conn_id, exclude_conn_id, frame)` | 投递已编码下行帧；`conn_id` 空则本机该用户全部连接 |
| `Kick(sdk_app_id, user_id, conn_id, reason)` | 下发 `push.auth.kick` 并延迟关闭；供跨节点互踢与 Admin 失效 |

契约见 `api/proto/conn/v1/conn.proto`。
