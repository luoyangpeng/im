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
| 3000–3099 | 推送 / 设备 |
| 4000–4099 | 音视频信令 |
| 5000–5099 | 审核拒绝 / 处置中 |
| 6000–6099 | 智能客服 Desk |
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

### 2.3 群聊

| cmd | 说明 |
| --- | --- |
| `group.create` / `group.dismiss` | 创建 / 解散 |
| `group.list` | 查询当前用户已加入的群列表（分页） |
| `group.apply` / `group.invite` / `group.quit` | 入退群 |
| `group.approve` | 审批入群 |
| `group.send` / `group.revoke` | 发消息（带 `client_msg_id` 幂等）/ 撤回 |
| `group.roam` | 按 `group_id + last_seq` 拉取群历史消息 |
| `group.read` | 上报群消息已读游标（可选） |
| `group.mute` / `group.kick` | 禁言 / 踢人 |
| `group.role.set` / `group.transfer` | 设置管理员 / 转让群主 |
| `group.info.set` / `group.member.list` | 资料与成员分页 |
| `push.group.*` | 群消息与系统通知下行 |

### 2.4 关系链与资料

| cmd | 说明 |
| --- | --- |
| `profile.get` / `profile.set` | 资料查询（支持 `user_ids` 批量查询）与更新 |
| `friend.add` / `friend.delete` / `friend.list` | 好友申请、删除与好友列表 |
| `friend.application.list` | 查询待处理及历史好友申请列表 |
| `friend.response` | 同意 / 拒绝好友申请 |
| `blacklist.add` / `blacklist.remove` / `blacklist.list` | 黑名单 |

### 2.5 会话与增量同步

| cmd | 说明 |
| --- | --- |
| `sync.pull` | 登录后或断网重连增量同步（按 `sync_cursor` 拉取有变更的会话摘要、撤回/已读等系统事件，客户端再按会话 `last_msg_seq` 差值调用 `c2c.roam`/`group.roam` 补齐空洞） |
| `conv.list` | 会话列表（全量分页） |
| `conv.pin` / `conv.mute` / `conv.delete` | 置顶 / 免打扰 / 删除 |
| `conv.read` | 通用会话清未读（适用于群聊或显式标记会话已读；单聊优先使用 `c2c.read` 同步已读游标） |
| `push.conv.update` | 会话序、摘要或未读变更（同步用户多端） |

### 2.6 音视频信令

| cmd | 说明 |
| --- | --- |
| `av.invite` / `av.accept` / `av.reject` / `av.cancel` / `av.hangup` | 通话 |
| `av.timeout` / `av.busy` | 超时 / 忙线（服务端或对端） |
| `room.create` / `room.join` / `room.leave` | 会议房间 |
| `room.kick` / `room.mute` / `room.state` | 房间控制与状态同步 |
| `push.av.*` / `push.room.*` | 信令下行 |

### 2.7 媒体上传辅助

| cmd | 说明 |
| --- | --- |
| `media.prepare` | 申请预签名上传 URL、object_key |
| `media.finish` | 确认上传完成，返回可下载 URL |

### 2.8 智能客服 Desk（用户端）

| cmd | 说明 |
| --- | --- |
| `desk.session.start` | 发起咨询；指定渠道 / 技能组 / 附加业务字段 |
| `desk.session.close` | 用户结束会话 |
| `desk.transfer.human` | 请求转人工 |
| `desk.rate` | 满意度评价 |
| `push.desk.session` | 下行：排队位次、已分配坐席、机器人提示等系统通知 |

坐席侧主要走 HTTPS（工作台），实时消息仍通过 IM 登录后的 `push.c2c.msg` 接收。详见 [11-desk.md](./11-desk.md)。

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
| POST | `/groups` | 创建群 |
| DELETE | `/groups/{group_id}` | 解散 |
| POST | `/groups/{group_id}/members` | 加减员 |
| PUT | `/profiles/{user_id}` | 改资料 |

### 4.4 推送与审核

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/push/devices` | 查询设备 Token（Query：`user_id`） |
| DELETE | `/push/devices/{device_id}` | 解绑指定设备 Token |
| POST | `/moderation/strategies` | 配置审核策略 |
| POST | `/moderation/words` | 维护敏感词库 |
| GET | `/moderation/hits` | 审核命中记录 |

### 4.5 应用配置

| Method | Path | 说明 |
| --- | --- | --- |
| GET/PUT | `/apps/{sdk_app_id}/config` | 功能开关、保留天数、密钥轮换等（非超管强制校验与 `X-SDK-App-Id` 一致） |
| PUT | `/apps/{sdk_app_id}/callback` | 回调 URL、密钥版本与事件订阅 |

### 4.6 Desk 管理与坐席

Base 亦可挂载：`/v1/desk`

| Method | Path | 说明 |
| --- | --- | --- |
| POST | `/desk/sessions` | 创建客服会话 |
| GET | `/desk/sessions` | 查询客服会话列表（支持按 `user_id`/`agent_id`/`state` 过滤与分页） |
| POST | `/desk/sessions/{id}/assign` | 手动分配 / 转接 |
| POST | `/desk/sessions/{id}/reply` | 坐席回复（服务端代发 C2C） |
| GET | `/desk/agent/queue` | 坐席拉取排队与进行中会话 |
| PUT | `/desk/agent/presence` | 坐席置忙 / 置闲 / 离线 |
| POST | `/desk/bots` | 配置机器人与欢迎语 |
| POST | `/desk/knowledge` | 知识库文档导入 |
| GET/POST | `/desk/tickets` | 工单查询与流转 |
| GET | `/desk/stats` | 接通率、首响、满意度等 |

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
