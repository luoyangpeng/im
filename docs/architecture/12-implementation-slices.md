# 12 实现切片清单

按垂直切片逐个实现、逐个验收。每刀结束必须有可演示路径；未做能力用功能开关关闭。

总原则与阶段对应见 [10-roadmap.md](./10-roadmap.md)；协议见 [04-protocol-api.md](./04-protocol-api.md)；模型见 [05-data-model.md](./05-data-model.md)。

## 0. 用法

```text
开切片 → 定接口 → 落模型/存储 → 写服务 → 联调 → 勾验收 → 合并 → 下一刀
```

- **后端语言**：全部 Go  
- **部署**：Docker 与单独部署（二进制）均可；切片不依赖必须上 K8s  
- **进程策略**：S0–S7 默认**单进程多 package**（`cmd/im`）；S8 之后按需拆 `cmd/conn`、`cmd/c2c` 等  
- **客户端**：可用临时 Web/CLI 调试工具；正式 SDK 可并行，但不阻塞服务端切片

## 1. 建议仓库目录（随切片生长）

```text
cmd/
  im/                 # S0–S7 单体入口（后期可保留为 all-in-one）
  conn/               # 拆分后可选
  c2c/
  group/
  admin/
  desk/
  worker/             # 审核 / 推送 / Desk bot 等消费者
internal/
  config/
  pkg/                # 日志、错误码、鉴权工具
  gateway/            # Conn WebSocket
  auth/
  c2c/
  group/
  conversation/
  profile/
  presence/
  push/
  media/
  moderation/
  avsignal/
  desk/
  admin/
api/
  proto/              # 或先 JSON schema，后 Protobuf
  openapi/
deploy/
  compose/
  systemd/
  k8s/
scripts/
  usersig/            # 签发测试 UserSig
  e2e/                # 切片验收脚本
docs/architecture/
```

---

## 2. 切片一览

| ID | 名称 | 约对应阶段 | 依赖 |
| --- | --- | --- | --- |
| S0 | 工程骨架 | Phase 0 | — |
| S1 | 接入 + 登录 | Phase 0 | S0 |
| S2 | 单聊文本 | Phase 0 | S1 |
| S3 | 漫游 / 撤回 / 已读 | Phase 0 | S2 |
| S4 | 会话 + 未读 | Phase 0/1 | S2 |
| S5 | 富媒体 | Phase 1 | S2 |
| S6 | 基础群 Work | Phase 0/1 | S2 |
| S7 | Admin REST + 回调基础 | Phase 0/1 | S2 |
| S8 | 关系链 | Phase 1 | S2 |
| S9 | 服务拆分 + Presence + 推送与回调 Worker | Phase 1 | S2、S4、S7 |
| S10 | 群类型扩展 | Phase 2 | S6 |
| S11 | 内容审核 | Phase 2 | S2 |
| S12 | 音视频信令 | Phase 2 | S1 |
| S13 | 管理后台 UI | Phase 2 | S7、S11 |
| S14 | Desk 人工 MVP | Phase 3（可提前） | S2、S4、S7 |
| S15 | Desk Bot | Phase 3 | S14 |
| S16 | 多机房 / 运营推送 | Phase 3 | S9 |
| S17 | 管理后台二期（Nebula UI 1:1 + 运维数据面） | Phase 3 | S7、S11、S12、S14、S16 |
| S18 | 五端快速跑通 Demo | Phase 3 | S1–S8、S12、五端 SDK |

可并行：S5 ∥ S6 ∥ S7（均依赖 S2）；S11 ∥ S12（依赖稳定消息通道）；S13 与 S14 可分人；S17 ∥ S18。

---

## 3. 切片详情

### S0 工程骨架

| 项 | 内容 |
| --- | --- |
| 目录 | `cmd/im`、`internal/config`、`internal/pkg`、`deploy/compose`、`deploy/systemd` |
| 实现 | 配置加载、日志、MySQL/Redis 连接、HTTP `/healthz`、优雅退出；Compose 与二进制两种启动说明 |
| 接口 | `GET /healthz` |
| 验收 | 进程启动成功；健康检查 200；停进程无残留脏写 |

### S1 接入 + 登录

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/gateway`、`internal/auth`、`scripts/usersig` |
| 实现 | WebSocket 升级、帧编解码（先 JSON）、心跳、UserSig HMAC 校验、多端踢（先 `kick_same_platform`）、在线路由写入 Redis |
| 接口 | `auth.login`、`auth.logout`、`auth.kick_ack`；ping/pong |
| 数据 | Redis `online:*`、`sess:*` |
| 验收 | 两客户端 login 成功；同平台二次登录踢旧；断线心跳超时清理路由 |

### S2 单聊文本

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/c2c` |
| 实现 | 发送校验 → 分配 seq → 落 MySQL → 在线 push；`client_msg_id` 去重 |
| 接口 | `c2c.send`、`push.c2c.msg` |
| 数据 | `im_c2c_messages`；Redis `idem:*` |
| 验收 | A↔B 互发文本；重复 `client_msg_id` 不双插；接收方在线必达 |

### S3 漫游 / 撤回 / 已读

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/c2c`（扩展） |
| 实现 | 按 `conv_key + msg_seq` 拉取；时限撤回；已读 seq 回执 |
| 接口 | `c2c.roam`、`c2c.revoke`、`c2c.read`、`push.c2c.revoke`、`push.c2c.read` |
| 验收 | 重启后漫游一致；撤回后双方可见；已读回执可达对端 |

### S4 会话 + 未读

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/conversation` |
| 实现 | 发消息更新会话序；未读 +1 / 已读清零；会话列表分页 |
| 接口 | `conv.list`、`conv.read`、`conv.pin`、`conv.mute`、`conv.delete`、`push.conv.update` |
| 数据 | Redis `unread:*`；可选 MySQL `im_conversations` |
| 验收 | 列表顺序正确；未读与清零正确；多端登录时未读通知（有则测） |

### S5 富媒体

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/media` |
| 实现 | 预签名上传、finish 校验、消息类型 image/sound/video/file |
| 接口 | `media.prepare`、`media.finish`；`c2c.send` 扩展类型 |
| 数据 | S3/MinIO 对象；消息 content 元数据 |
| 验收 | 上传图片并发送；对端可打开 URL |

### S6 基础群 Work

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/group` |
| 实现 | 创建/邀请/退群；群消息；成员与禁言基础校验；小群写扩散推送 |
| 接口 | `group.create`、`group.invite`、`group.quit`、`group.send`、`group.member.list`、`push.group.*` |
| 数据 | `im_groups`、`im_group_members`、`im_group_messages` |
| 验收 | 三人建群互通；非成员发送失败 |

### S7 Admin REST + 回调基础

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/admin`、`internal/callback`、`api/openapi` |
| 实现 | AdminSig（含 Method/Path/Body 摘要、时间戳与 Nonce 防重放）；导入账号与失效吊销（`auth:invalid_before`）；代发 C2C；查历史；`BeforeSendMsg` 同步回调钩子 |
| 接口 | `POST /v1/admin/accounts/import`、`POST /v1/admin/accounts/invalidate`、`POST /v1/admin/messages/c2c`、`GET /v1/admin/messages/c2c`、`PUT /v1/admin/apps/{sdk_app_id}/callback` |
| 验收 | 无长连接客户端时，REST 代发成功并被在线用户收到；失效账号后旧 UserSig 无法重连；发前回调可放行/拒绝/替换 |

### S8 关系链

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/profile` |
| 实现 | 资料读写；好友申请（独立 `friend_requests` 表）/同意；双向好友一致性；黑名单拦截 C2C |
| 接口 | `profile.*`、`friend.*`、`blacklist.*` |
| 数据 | `im_profiles`、`im_relations`、`im_friend_requests` |
| 验收 | 黑名单双方发消息失败；被拒后可重新发起好友申请；好友列表正确 |

### S9 服务拆分 + Presence + 推送与回调 Worker

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/presence`、`internal/push`、`internal/callback`、`cmd/conn`、`cmd/worker` |
| 实现 | 接入层与业务层内部 gRPC 拆分（服务发现注册 `node_id`、跨节点 `RoutePush` / `Kick`）；自定义状态（`presence:*` 与 `online:*` 职责分离）；MQ 承接 `im.msg.push`（含发送方多端回显与离线厂商通知）与 `im.callback`（`AfterSendMsg` 等异步重试与 DLQ）；断网重连 `sync.pull` 增量同步；客户端 `push.token.register` / `unregister`（按 `(sdk_app_id, vendor, token)` 防串推） |
| 接口 | `presence.set/query`、`sync.pull`、`push.token.register/unregister`；内部 gRPC `RoutePush`/`Kick`；MQ `im.msg.push`、`im.callback` |
| 验收 | 多副本 Conn 跨节点互踢与推送成功；用户假在线/离线后上线可通过 `sync.pull` 补齐消息；配置通道时能收到离线通知；异步回调按指数退避重试并入 DLQ |
| 子进度 | **S9a–S9d 已完成**：Presence / push.token / MQ Worker；`cmd/conn` + Redis 发现 + gRPC `RoutePush`/`Kick` 跨节点推送与互踢；离线推送仍为 stub。S9 整体可勾选 |

### S10 群类型扩展

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/group`（扩展） |
| 实现 | Public 审批；Meeting 可看入群前历史；AVChatRoom 弱持久化 + 订阅广播 |
| 接口 | `group.apply`、`group.approve`；群类型字段 |
| 验收 | 对照 [01-overview.md](./01-overview.md) 群行为矩阵至少 4 类 |

### S11 内容审核

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/moderation`、`cmd/worker` |
| 实现 | 同步敏感词（exact/fuzzy、block/replace）；异步多媒体（LocalAdapter Mock + MQ `im.msg.audit`）；违规强制撤回；Admin 策略/词库/命中 API |
| 接口 | 发送路径嵌入（C2C/Group）；`POST /v1/admin/moderation/strategies`、`POST /v1/admin/moderation/words`、`GET /v1/admin/moderation/hits`；MQ `im.msg.audit` |
| 验收 | 命中词发送失败（`5001`）；富媒体 URL 含 `__audit_block__` 时异步撤回并下行 `push.*.revoke`；词库变更后同步拦截生效 |
| 子进度 | **S11 已完成**：`internal/moderation` + 迁移 `00009` + Worker audit 消费；先审后发 `pending` 完整态留后续增强 |

### S12 音视频信令

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/avsignal` |
| 实现 | 通话状态机；MediaAdapter mock 或对接一路第三方 RTC |
| 接口 | `av.invite/accept/reject/cancel/hangup`、`push.av.*`；可选 `room.*` |
| 验收 | 两端信令走完；能用外部 Token 进媒体房（或 mock 通过） |
| 子进度 | **S12 已完成**：`internal/avsignal` + 迁移 `00010`；`av.invite/accept/reject/cancel/hangup` + Redis 超时 ZSet；`MediaAdapter` mock；会议 `room.*` 留后续 |

### S13 管理后台 UI

| 项 | 内容 |
| --- | --- |
| 目录 | `web/admin`（Vue 3 + Element Plus + Vue Router + Pinia）；服务端可选托管 `admin.ui_dir` → `/admin/` |
| 实现 | 企业级壳：应用配置/回调、账号、C2C+群消息运维、群组运维、审核、运营推送；AdminSig 直连 |
| 依赖 | S6/S7、S10、S11、S16 API；群组 Admin REST + `im_app_configs` |
| 验收 | 运营可完成代发、撤回、封禁、改词库；可建群/解散/加减员；可读写应用功能配置 |
| 子进度 | **S13 企业级一期**：Element Plus 控制台 + 群组 Admin API + 应用配置 API；RBAC/BFF/统计/Desk UI 留后续 |

### S14 Desk 人工 MVP

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/desk`、`cmd/desk`（可选）、坐席 Web |
| 实现 | 会话状态机（跳过 Bot 或 Bot 直接转人工）；技能组排队；坐席回复走 C2C |
| 接口 | `desk.session.start/close`、`desk.transfer.human`、`desk.rate`、`push.desk.session`；`/v1/desk/*`（技能组/坐席/排队/分配/回复） |
| 数据 | `im_desk_sessions`、`im_desk_agents`、`im_desk_skill_groups`（迁移 `00011`）；Redis `desk:queue:*` / `desk:agent:*` / `desk:session:*` |
| 验收 | 用户进线 → 排队 → 坐席接待 → 结束评价 |
| 子进度 | **S14 已完成（服务端）**：人工会话状态机 + 技能组最少并发分配 + 坐席 REST 工作台；Bot/工单/坐席 Web UI 留 S15/后续 |

### S15 Desk Bot

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/desk`（bot）、知识库索引任务 |
| 实现 | 欢迎语 + FAQ；再接 RAG/LLM Adapter；转人工规则 |
| 接口 | Bot 配置 REST；MQ `im.desk.bot` |
| 验收 | FAQ 能答；失败或点击可转人工（回到 S14 路径） |
| 子进度 | **S15 已完成（L1/L2）**：`im_desk_bots`/`im_desk_knowledge_docs`（迁移 `00012`）；进线欢迎语；`AfterSend`→`im.desk.bot` FAQ/知识库关键词答复；转人工词与 FAQ 未命中阈值；`/v1/desk/bots`/`/knowledge`；RAG/LLM Adapter 留后续 |

### S16 多机房 / 运营推送

| 项 | 内容 |
| --- | --- |
| 目录 | `deploy/`、`internal/push` campaign |
| 实现 | 多接入地址发现 `GET /v1/access/endpoints`；全员/标签推送（`im_user_tags` / `im_push_campaigns`）；独立 topic `im.push.campaign` + `cg-campaign`；热备切换演练 runbook |
| 接口 | `PUT/GET /v1/admin/users/{id}/tags`、`POST/GET /v1/admin/push/campaigns`；下行 `push.campaign`；公开 `GET /v1/access/endpoints` |
| 数据 | 迁移 `00013`；MQ `im.push.campaign` |
| 验收 | 打标后标签推送达目标用户；全员任务分批完成；运营消费与 `im.msg.push` 隔离；客户端可拉取多区域接入地址 |
| 子进度 | **S16 服务端 MVP 已完成**：标签/任务表 + Admin API + Worker 分批扇出 + 接入地址发现 + 演练 runbook；跨机房数据热备实操与厂商离线通道留后续 |

### S17 管理后台二期（Nebula UI 1:1 + 运维数据面）

| 项 | 内容 |
| --- | --- |
| 目录 | `web/admin`（Vue3 + TS + Vite，移除 Element Plus，移植 Nebula 设计系统）；`internal/admin`（运维读接口 + 审计）；`migrations/00015` |
| 实现 | ① 设计系统（base/components/pages CSS、SVG 图标、SVG 图表、抽屉/弹窗/Toast）1:1 移植为 Vue 组件；② 10 页控制台：数据概览/用户/消息/群组/内容审核/音视频通话/客服中心/推送运营/应用配置/系统管理；③ 后端补口：账号列表、批量在线、审计日志（写操作异步落库）、仪表盘 summary/trend/platforms/events、通话记录与统计、审核策略与词库回读、Campaign 列表、标签统计、灰度路由列表、节点自上报、密钥脱敏列表 |
| 接口 | 见 [04-protocol-api.md](./04-protocol-api.md) 4.7 节（`GET /v1/admin/accounts`、`/presence`、`/audit-logs`、`/dashboard/*`、`/calls*`、`/moderation/strategies|words`、`/push/campaigns`、`/push/tags/stats`、`/bridge/routes`、`/nodes`、`/keys`） |
| 数据 | `im_admin_audit_logs`（迁移 `00015`）；Redis `online:pf:*`、`node:*` |
| 验收 | 控制台 10 页全部打开且使用真实接口数据（无后端能力的局部区块占位）；写操作落审计可查询；概览统计与通话记录与库内数据一致；`gofmt`/`go vet`/`go test -race` 通过 |
| 子进度 | **S17 已完成**：Nebula UI 设计系统与 10 页控制台 1:1 移植并全部接入真实接口（无后端能力的局部区块静态占位）；运维读接口 + 写操作审计落库 + 节点自上报上线；`pnpm build`、`gofmt`/`go vet`/`go test` 全绿 |

### S18 五端快速跑通 Demo

| 项 | 内容 |
| --- | --- |
| 目录 | `demo/web`、`demo/miniprogram`、`demo/android`、`demo/ios`、`demo/harmony`、`sdks/` |
| 实现 | 对标腾讯云 IM Demo 的五端体验 App（登录/会话未读/单聊文本+图片+漫游+撤回+已读/通讯录好友/音视频通话信令 UI）；SDK 补齐 `av.*` 五个方法与 `push.av.*` 事件分发；五端内置 `GenerateTestUserSig` 本地测试签发；`sdks/android/build.gradle.kts`、`sdks/ios/Package.swift` 与 `sdks/harmony` HAR 模块构建描述 |
| 接口 | 复用既有协议，不新增服务端接口 |
| 验收 | Web 双窗口互发文本/图片/好友申请/音视频信令全流程；小程序/模拟器/Android/iOS/HarmonyOS 工程可编译打开并按各自 README 跑通登录与单聊 |
| 子进度 | **S18 已完成**：五端 Demo + SDK `av.*` / `GenerateTestUserSig`；群聊 UI / 真实 RTC 媒体留后续 |

---

## 4. 每刀完成定义（DoD）

1. 代码可编译；Docker 与二进制至少一种可启动  
2. 本切片接口有最小联调方式（脚本或测试客户端）  
3. 验收表全部勾选  
4. 关键路径有日志 / metrics（至少计数器）  
5. [04](./04-protocol-api.md) / [05](./05-data-model.md) 若有变更已同步  
6. 功能开关默认不影响未完成模块

## 5. 当前建议起点

**当前已完成腾讯云 IM 最小化迁移路线主路径：S5 富媒体 → S6 Work 群 → S7 Admin REST 与回调 → S8 资料与关系链 → 断网增量同步 `sync.pull` → 迁移工具 `cmd/txmigrate` → 双轨桥接 `internal/bridge` → 四端轻量 SDK → S10 多群类型 → S9（Presence / Token / MQ Worker / Conn 拆分 RoutePush·Kick）→ S11 内容审核 → S12 音视频通话信令 → S13 管理后台企业级一期（Vue3+Element Plus + 群组/应用配置 Admin）→ S14 Desk 人工 MVP → S15 Desk Bot（欢迎语/FAQ/转人工）→ S16 运营推送与多接入发现 → S17 管理后台二期（Nebula UI 1:1 + 运维数据面）→ S18 五端快速跑通 Demo（Web/小程序/Android/iOS/HarmonyOS + SDK `av.*` 与 `GenerateTestUserSig`）。下一优先可增强 Desk 坐席 Web、S16 跨机房热备实操与离线厂商通道，或补齐 S17 静态占位能力。**

完成后即可具备单聊全媒体/自定义消息、Work/Public/Meeting/AVChatRoom 群、资料关系链、同步敏感词拦截与异步多媒体违规撤回、1v1/多人通话信令（mock RTC Token）、企业级管理后台（Nebula 十页控制台 + 审计/仪表盘/通话记录等运维数据面）、智能客服 Bot+人工进线/排队/坐席代发、全员/标签运营推送（独立 topic）、多区域接入地址发现、多副本跨节点推送/互踢、五端快速跑通 Demo、服务端管理与回调以及灰度双轨平滑切换能力。

## 6. 验收总表（可复制到 Issue）

```text
[x] S0 骨架 /healthz
[x] S1 登录 / 踢下线
[x] S2 单聊文本
[x] S3 漫游撤回已读
[x] S4 会话未读
[x] S5 富媒体与自定义消息
[x] S6 Work 群
[x] S7 Admin REST + 回调基础
[x] S8 关系链与资料
[x] S9 服务拆分 / Presence / 推送与回调 Worker（含 sync.pull、S9a–S9d：Presence / Token / MQ Worker / cmd/conn RoutePush·Kick）
[x] S10 多群类型（Public 审批 / Meeting 入群前历史 / AVChatRoom 弱持久广播 / role.set / transfer）
[x] S11 审核（同步敏感词 / 异步多媒体撤回 / Admin 词库与命中）
[x] S12 音视频信令（av.* 通话状态机 / MediaAdapter mock / 分布式超时；room.* 后续）
[x] S13 管理后台 UI（Vue3+Element Plus：账号/消息/群组/应用配置/审核/推送；RBAC/BFF/统计后续）
[x] S14 Desk 人工（会话状态机 / 技能组排队 / 坐席 REST 回复走 C2C；Bot/工单后续）
[x] S15 Desk Bot（欢迎语 / FAQ / 知识库关键词 / 转人工规则 / im.desk.bot；RAG/LLM 后续）
[x] S16 多机房 / 运营推送（标签与全员 Campaign + im.push.campaign + 接入地址发现；跨机房热备实操后续）
[x] S17 管理后台二期（Nebula UI 1:1 十页控制台 + 审计/仪表盘/通话记录等运维数据面）
[x] S18 五端快速跑通 Demo（demo/ 五端五页对标腾讯云 Demo；SDK av.* + GenerateTestUserSig；群聊 UI/真实 RTC 媒体后续）
```
