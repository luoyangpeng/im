# 03 核心业务模块设计

## 1. 模块一览

| 模块 | 对齐能力 | 核心依赖 |
| --- | --- | --- |
| Conn Gateway | 接入长连接 | Redis（连接路由）、Auth |
| Auth / Account | UserSig、账号导入 | Redis、密钥配置 |
| Profile / Relation | 资料、好友、黑名单 | MySQL |
| C2C Chat | 单聊消息与漫游 | MySQL、MQ、OSS |
| Group Chat | 五类群与群消息 | MySQL、MQ、Redis |
| Conversation / Unread | 会话列表与未读 | Redis、MySQL |
| Presence | 在线与自定义状态 | Redis |
| Push | 在线 / 离线推送 | Redis、MQ、厂商 SDK |
| AV Signaling | 通话 / 会议信令 | MQ、外部 RTC Token 服务 |
| Content Moderation | 内容审核 | MQ、审核引擎 / 第三方 |
| Desk | 智能客服 | C2C、Conv、LLM Adapter、向量库 |
| Admin REST + Callback | 管理与第三方回调 | 全模块 |

---

## 2. Conn Gateway（接入层）

### 职责

- 维持客户端 WebSocket（或 TCP 私有协议）长连接
- 帧编解码、心跳、压缩、多路复用
- 将上行请求路由到对应业务服务
- 承接 Push 的在线下行

### 设计要点

1. **无状态优先**：连接句柄存本机内存；用户路由写入 Redis Hash `online:{app}:{user}`（`field = conn_id`，`value = {region_id, node_id, conn_id, device_id, platform, last_hb, expire_at}`）。
2. **防止多端僵尸路由**：整键 TTL 仅作兜底；多端共存时某节点异常宕机不会清理旧 field，因此读取路由时必须校验条目内 `expire_at` 及 `node_id` 在服务发现中的存活状态，命中僵尸条目自动过滤并异步 `HDEL`。心跳续期同时覆盖应用层 `ping` 帧与 WebSocket 控制帧 Pong。
3. **多地址探测**：SDK 配置多个接入点，并行探测后择优；节点摘除后一分钟内静默重连。
4. **背压**：单连接发送队列有界；过载丢弃或返回流控错误码，由客户端增量同步补偿丢帧。
5. **安全**：强制 TLS；握手阶段完成 UserSig 校验后再接受业务帧；生产环境按白名单校验 WebSocket `Origin`。

### 关键接口（对内 gRPC）

Conn 节点向服务发现注册 `node_id -> internal_grpc_addr`，对外暴露内部接口：

- `RoutePush(sdk_app_id, user_id, conn_id, payload)`：按目标 `conn_id` 投递下行帧到具体连接（`conn_id` 为空时投递该用户在本机的全部连接）
- `Kick(sdk_app_id, user_id, conn_id, reason)`：向指定连接下发 `push.auth.kick` 并延迟优雅关闭，供跨节点互踢与管理端强制下线调用

---

## 3. Auth / Account

### 职责

- 校验 UserSig（推荐 HMAC-SHA256）
- 账号导入 / 失效（REST）
- 多端登录策略执行

### UserSig 模型

```text
// Phase 0 / S1 最小兼容格式（v1）
UserSig_v1 = base64url(expire_at) + "." + hex(HMAC_SHA256(secret, "sdk_app_id:user_id:expire_at"))

// 生产扩展格式（v2，支持吊销时间线与密钥轮换）
UserSig_v2 = base64url("v2:" + kid + ":" + issued_at + ":" + expire_at)
             + "." + hex(HMAC_SHA256(secret[kid], "v2:sdk_app_id:user_id:kid:issued_at:expire_at"))
```

- 由**业务 App 后台**签发，IM 仅持有校验密钥；校验必须使用常量时间比对（`hmac.Equal`），先验签再判断过期。
- `expire_at` 建议 1 天～7 天可配；UserSig 为无状态短期票据，在有效期内允许同账号按多端策略登录，**不单独宣称「单次防重放」**，而通过 **TLS + 短期过期 + 吊销时间线** 控制风险。
- **账号失效与封禁吊销**：调用 `POST /v1/admin/accounts/invalidate` 或封禁账号时，除踢掉全部在线连接外，需在 Redis 写入 `auth:invalid_before:{app}:{user} = now_unix`（TTL ≥ 最大 UserSig 有效期）。登录校验时拒绝 `issued_at < invalid_before` 的旧票据，确保旧票据失效且不影响失效后新签发的合法票据（v1 格式未携带 `issued_at` 时，可按 `expire_at - max_ttl` 估算或要求切换至 v2）。
- **密钥平滑轮换（`secret.rotate`）**：每个 `sdk_app_id` 支持同时配置多版本密钥（`kid -> secret`，含当前活跃密钥与旧密钥宽限期）；轮换时新增 `kid` 签发，校验阶段按票据中 `kid` 匹配对应密钥，宽限期结束后再下线旧 `kid`，避免全量用户掉线风暴。
- 网关若缓存校验结果，必须绑定 `invalid_before` 版本或极短 TTL（如 ≤ 30s），防止吊销延迟生效。

### 多端策略（可配）

| 策略 | 行为 |
| --- | --- |
| `kick_same_platform` | 同平台新登录踢旧 |
| `allow_multi` | 多端共存，未读与会话多端同步 |
| `kick_all` | 新登录踢全部旧端 |

---

## 4. Profile / Relation

### Profile

- 标准字段：昵称、头像、性别、签名、生日等
- 自定义字段：按 `sdk_app_id` 声明 key、类型、权限（自己可写 / 好友可见）
- 变更可触发回调与好友侧资料刷新通知

### Relation

- 好友申请、同意 / 拒绝、删除
- 好友备注、分组（可选）
- 黑名单：加入后双方 C2C 发送失败；群内可另配是否拦截 @ 或私信

校验顺序（发单聊时）：接收方账号存在且 active → 黑名单 →（可选）非好友禁言策略 → 审核 → 落库。

---

## 5. C2C Chat（单聊）

### 职责

- 发送 / 拉取 / 撤回 / 已读
- 消息持久化与漫游
- 富媒体：经 Media Proxy 拿预签名 URL 后上传 OSS，消息体存 URL / 元数据

### 消息生命周期

```text
client_msg_id 去重（Redis + MySQL 唯一索引）→ 业务校验（接收方账号 / 黑名单 / 关系链）
→ 同步审核（可选）→ BeforeSendMsg 回调（可选）
→ 分配会话 msg_seq（Redis seq:c2c + MySQL 回源初始化）
→ 写入 c2c_messages（带 conv_key 与 expire_at）→ 更新双方会话与未读
→ MQ(push/audit/callback) → ack(msg_id, msg_seq)
→ 接收方在线推 / 离线通知 + 发送方其他在线端回显同步
```

### 能力清单

| 能力 | 说明 |
| --- | --- |
| 消息类型 | text / image / sound / video / file / location / face / custom |
| 序列号防回退 | Redis `seq:c2c:{app}:{conv_key}` 原子递增，键缺失时从 MySQL 回查最大 seq 初始化；MySQL `uniq(sdk_app_id, conv_key, msg_seq)` 防止主从切换极端场景下重复 seq（冲突时重试递增） |
| 撤回 | 发送后 N 分钟内；更新消息 `status=revoked` 并下行 `push.c2c.revoke`；若撤回的为会话 `last_msg`，同步刷新会话摘要为撤回提示；对未读消息撤回可配置是否递减对方未读数 |
| 已读回执 | 上报 `c2c.read(peer, read_seq)` 更新双方已读游标，联动清理对应会话未读并下行 `push.c2c.read` |
| 漫游 | `c2c.roam(peer, last_seq, count, direction)` 按 `conv_key + msg_seq` 拉取 |
| 离线与断网增量同步 | 登录后通过 `sync.pull(sync_cursor)` 拉取有更新的会话列表与事件（撤回/已读/系统通知），再按会话本地 `max_seq` 与云端 `last_msg_seq` 差值调用 `c2c.roam` 补齐空洞 |

---

## 6. Group Chat（群聊）

### 群类型行为矩阵

| 类型 | 入群 | 历史 | 成员上限目标 | 消息存储 |
| --- | --- | --- | --- | --- |
| Work | 邀请为主 | 入群后可见 | 千～两万级 | 强持久化 |
| Public | 审批 | 入群后可见 | 同左 | 强持久化 |
| Meeting | 自由进出 | 可看入群前 | 千～万级 | 强持久化 |
| AVChatRoom | 自由进出 | 一般不拉历史 | 无硬上限目标 | 弱 / 不持久 |
| Community | 自由进出 | 话题维度（二期） | 十万～百万级 | 分区持久化 |

### 角色与权限

- Owner / Admin / Member
- 权限点：邀请、踢人、禁言、改资料、转让群主、设管理员、发消息、撤回他人消息

### 幂等、序列号与扇出

- **幂等**：与单聊一致，使用 `client_msg_id` 在 Redis + MySQL `group_messages` 唯一索引做双层去重。
- **序列号**：使用 Redis `seq:group:{app}:{group_id}` 原子分配（缺失时从 `group_messages` 最大 `msg_seq` 回源），避免高频发消息直接 `UPDATE groups SET msg_seq = msg_seq + 1` 造成单行热点行锁争抢；`groups.msg_seq` 仅作异步快照或冷启动参考。
- **小群**：写群时间线 + MQ 推在线成员（含发送方其他在线端回显）；离线成员重连后通过 `sync.pull` + `group.roam` 拉齐。
- **直播群**：不维护全量成员收件箱；Conn 侧房间订阅频道广播。
- **超大社群**：快慢通道与两级合并推送（Phase 2/3）。

---

## 7. Conversation / Unread

### 会话模型

- 会话 ID：`c2c:{min}:{max}`（其中 `{min}:{max}` 即 `conv_key`）或 `group:{group_id}`；所有参与拼接的 ID 严禁包含 `:`。
- 字段：`last_msg`、`last_msg_seq`、`last_time`、`self_read_seq`、`peer_read_seq`（单聊）、`unread`、`pinned`、`muted`、`updated_at`（草稿可仅本地）。

### 未读与已读联动

- Redis：`unread:{app}:{user}:{conv}` 与用户总未读 `unread_total:{app}:{user}`。
- 联动规则：单聊调用 `c2c.read(peer, read_seq)` 时，服务端原子更新 `self_read_seq`、通知对端更新 `peer_read_seq` 并清零/重算对应会话未读；`conv.read(conv_id)` 用于通用会话未读清零（适用于群聊或显式标已读）。
- 多端同步：已读与未读变更通过 `push.conv.update` 下行至该用户其他在线端。
- 免打扰会话：计入会话未读但不计入桌面角标与离线推送提醒（可配）。

---

## 8. Presence

### 存储职责收敛（与 `online:*` 解耦）

为避免连接心跳双写导致状态漂移，拆分两类数据职责：

- **连接路由与在线态**（`online:{app}:{user}`）：由 Conn 维护（见第 2 节），实时决定用户是否在线、多端设备列表与连接所在 `node_id`。
- **自定义状态与隐私属性**（`presence:{app}:{user}`）：仅在用户显式调用 `presence.set` 时写入，保存 `custom_status`（如 `busy` / `invisible` / `custom`）、`custom_text`、`updated_at`，无需随每次心跳双写。
- 对外查询时，Presence 服务合并 `online:{app}:{user}`（过滤过期/失活节点）与 `presence:{app}:{user}` 计算最终展示状态。

### 能力

- 查询单个 / 批量在线状态
- 好友或订阅列表状态变更推送（可选延迟离线防抖，避免闪断风暴）
- 自定义状态（开会中、隐身等）

隐身：对普通用户显示离线，管理端与特殊权限仍可见真实状态（可配）。

---

## 9. Push

### 在线推送（实时加速通道）

1. 消费 MQ `im.msg.push`（包含接收方及开启 `allow_multi` 时的发送方其他端）。
2. 查 `online:{app}:{user}` 并过滤过期与失活节点。
3. 按 `node_id` 经内部 gRPC 调用目标 Conn 节点 `RoutePush`。
4. 若目标接收方无有效在线连接、或全部在线投递均失败，且对应会话未开启免打扰，则触发离线推送。

### 离线推送（通知触达）

- 维护设备 Token（APNs、华为、小米、OPPO、vivo、FCM 等）；同一物理设备切换登录账号时，按 `(sdk_app_id, token)` 唯一绑定并自动解绑旧账号，严禁隐私串推。
- 模板：标题 / 内容 / 透传 data，支持按应用或用户配置「隐藏消息正文」脱敏展示。
- 通话信令通知：与聊天模板分离，走高优先级 VoIP / PushKit / 厂商强提醒通道，并携带短 TTL（对齐呼叫 `timeout_sec`），避免超时后出现过期来电振铃。
- 记录推送回执，供到达率统计；消息正文可靠性仍由上线后增量同步保证，不依赖厂商推送承载完整消息流。

### 运营推送（S16）

- 全员推送、标签推送（独立 topic `im.push.campaign` 与消费组 `cg-campaign`，与聊天推送队列物理隔离，避免头堵）
- Admin：用户标签 `PUT/GET /users/{id}/tags`；任务 `POST/GET /push/campaigns`
- 下行 `push.campaign`（默认 `online_only`，不计未读/漫游）；定时推送留后续

---

## 10. AV Signaling

见 [06-av-signaling.md](./06-av-signaling.md)。模块上独立服务，复用 Conn 下行与 Auth；不处理 RTP/RTCP。

---

## 11. Content Moderation

见 [07-moderation.md](./07-moderation.md)。以 MQ 驱动异步审核；同步路径仅做本地词库与轻量规则。

---

## 12. Desk（智能客服）

见 [11-desk.md](./11-desk.md)。作为 IM 之上的业务子系统：

- **Bot Service**：FAQ、流程机器人、RAG + LLM 生成回复
- **Routing Service**：技能组、排队、分配、超时升级
- **Ticket Service**：工单创建 / 流转 / 闭环
- **Agent Gateway**：坐席工作台 HTTPS API + 复用 Conn 收消息
- **Desk Admin**：机器人策略、知识库、排班、质检与报表

客服消息复用 C2C 通道与审核 / 推送能力，Desk 只持久化客服域状态。

---

## 13. Admin REST 与 Callback

### Admin REST

- 面向 App 后台：导入账号、单发 / 批量发消息、禁言、解散群、查记录
- 鉴权：管理员签名（`admin_sig`）或 mTLS，与终端 UserSig 分离

### Callback Worker

- 消费业务事件，HTTP POST 到客户配置的 URL
- 重试：指数退避；死信入 DLQ
- 发前回调可返回拒绝，阻断消息

事件示例：`BeforeSendMsg`、`AfterSendMsg`、`AfterGroupJoined`、`AfterProfileChanged`、`AfterModerationHit`、`Desk.SessionStarted`、`Desk.TransferredToAgent`、`Desk.SessionClosed`。
