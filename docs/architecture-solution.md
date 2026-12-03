# 自建即时通信 IM 架构方案

> 本文档由 `docs/architecture/` 下 13 篇分章架构文档整合生成，便于整体评审、存档与导出。分模块维护源文件仍保留在 `docs/architecture/` 目录中。

对照 [腾讯云即时通信 IM 开发指引](https://cloud.tencent.com/document/product/269/105570) 与产品能力，设计一套可私有化部署、可渐进扩展的自建 IM 系统架构。本文档为架构方案，不包含业务代码实现。

## 目录

- [0. 方案总览](#0-方案总览)
- [1. 业务能力映射](#1-业务能力映射)
- [2. 总体架构](#2-总体架构)
- [3. 核心业务模块设计](#3-核心业务模块设计)
- [4. 协议与 API 约定](#4-协议与-api-约定)
- [5. 数据模型与存储选型](#5-数据模型与存储选型)
- [6. 音视频信令与媒体面对接](#6-音视频信令与媒体面对接)
- [7. 内容审核](#7-内容审核)
- [8. 管理后台](#8-管理后台)
- [9. 可观测性与运维](#9-可观测性与运维)
- [10. 分阶段实施与技术选型](#10-分阶段实施与技术选型)
- [11. 智能客服 Desk](#11-智能客服-desk)
- [12. 实现切片清单](#12-实现切片清单)

---

## 0. 方案总览

### 0.1 范围

#### 包含

| 能力域 | 说明 |
| --- | --- |
| 接入与鉴权 | 长连接接入、UserID + UserSig（HMAC-SHA256） |
| 单聊 / 群聊 | 富媒体消息、撤回、已读、漫游；五类群模型 |
| 资料关系链 | 资料字段、好友、黑名单 |
| 会话与未读 | 会话列表、未读计数、置顶 / 免打扰 |
| REST / 回调 | App 后台管理接口与第三方事件回调 |
| 推送 | 在线推送 + 离线推送（APNs / 厂商 / FCM） |
| 音视频信令 | 对齐 TUICallKit / TUIRoomKit 的信令侧；媒体面对接 WebRTC 或第三方 |
| 内容审核 | 同步敏感词 + 异步多媒体审核与处置 |
| 管理后台 | 应用配置、用户 / 群 / 消息运维、审核策略、统计 |
| 智能客服 Desk | 用户端 / 坐席工作台 / 管理端；智能机器人 + 人工客服；工单与会话路由 |

#### 不包含（非目标）

- 自建完整媒体 SFU / MCU 集群（仅定义信令与媒体面抽象接口）
- 全球 BGP 专线级自建接入加速网络
- 自研大模型训练（Desk 通过 LLM Adapter 对接外部模型 / API）

### 0.2 规模假设

采用**通用可扩展架构**，不绑定具体 DAU。演进路径：

1. 单机验证（Docker Compose 或本机二进制）
2. 单机房服务拆分与中间件集群
3. 多机房热备与就近接入

**部署方式**：同时支持 **Docker**（Compose / Kubernetes）与 **单独部署**（Go 二进制 + systemd / Supervisor 等进程托管）。同一套产物，配置与端口约定保持一致。详见 [2. 总体架构](#2-总体架构)、[10. 分阶段实施与技术选型](#10-分阶段实施与技术选型)。

### 0.3 能力映射摘要

```text
腾讯云 IM                  自建模块
─────────────────         ──────────────────────────
接入服务                   Conn Gateway
账号鉴权 UserSig           Auth / Account
资料关系链                 Profile / Relation
单聊                       C2C Chat
群聊（五类群）              Group Chat
会话 / 未读                Conversation / Unread
在线状态                   Presence
推送 Push                  Push（在线 + 离线）
TUICallKit / TUIRoomKit    AV Signaling（媒体外置）
云端审核                   Content Moderation
控制台 + REST API          Admin Console + Admin REST
第三方回调                 Callback Worker
Desk 智能客服              Desk（Bot + Agent + Routing）
```

### 0.4 默认技术栈

| 层级 | 选型 |
| --- | --- |
| 后端语言 | Go（全部服务：网关、业务、Admin REST、Desk、Worker） |
| 持久化 | MySQL 8.0 |
| 缓存 / 状态 / 未读 | Redis |
| 异步扇出 | RocketMQ 或 Kafka |
| 富媒体 | S3 兼容对象存储 |
| 可观测 | Prometheus + Grafana、EFK/ELK、OpenTelemetry/Jaeger |
| 部署 | Docker（Compose / K8s）与单独部署（二进制 + systemd/Supervisor）双模；Consul 或 Nacos |
| Desk LLM & 知识库 | 外部大模型 API（可插拔 Adapter）；知识库可用向量库（如 Milvus / pgvector） |

### 0.5 阶段路线一览

| 阶段 | 目标 |
| --- | --- |
| Phase 0 | 单机打通登录、单聊、基础群、漫游、管理 REST |
| Phase 1 | 服务拆分 + Redis / MySQL / MQ 集群；关系链、离线推送、OSS |
| Phase 2 | 大群优化、审核全链路、音视频信令、管理后台 UI |
| Phase 3 | 多机房热备、就近接入、全员 / 标签推送、Desk 智能客服、压测基线 |

---

## 1. 业务能力映射

本章将腾讯云即时通信 IM 的产品能力映射到自建模块，便于按公有云能力清单做替换与验收。

参考：

- [开发指引](https://cloud.tencent.com/document/product/269/105570)
- [产品概述](https://cloud.tencent.com/document/product/269/1498)

### 1.1 客户端集成形态对照

| 腾讯云形态 | 自建对应 | 说明 |
| --- | --- | --- |
| TUIKit（含 UI） | 自研 / 开源 UI + 自建 IM SDK | UI 与协议解耦；SDK 对接 Conn Gateway |
| 无 UI IM SDK | 自建 Client SDK（Android / iOS / Web / 小程序等） | 初始化、登录、收发消息、会话、群、关系链 |
| TUICallKit | AV Signaling SDK + 外部媒体 SDK | IM 通道传信令；媒体走 WebRTC / 第三方 |
| TUIRoomKit | Room Signaling + 外部会议媒体 | 会议室状态与成员信令走 IM；媒体外置 |
| TIMPush | Push SDK + 厂商通道适配层 | 注册 Token、点击回执、到达统计 |
| Desk（智能客服） | Desk 子系统 + 用户端 UIKit / 坐席台 / 管理端 | 复用 IM 消息通道；机器人 + 人工路由 |

### 1.2 核心业务能力映射

#### 1.2.1 接入与账号

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| 全球接入 / 长连接 | Conn Gateway | TLS、心跳、重连、多地址探测、多端互踢 |
| UserID + UserSig | Auth | HMAC-SHA256 签发与校验、过期、App 账号映射 |
| 多端登录策略 | Auth + Presence | 同平台互踢 / 多端共存可配置 |

#### 1.2.2 消息与会话

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| 单聊（文字 / 表情 / 位置 / 图 / 语音 / 短视频 / 自定义） | C2C Chat | 类型枚举完整；自定义 body 透传 |
| 消息撤回 / 已读回执 | C2C / Group | 时限撤回；单聊已读；群已读可选 |
| 离线消息 / 漫游 | C2C / Group + Storage | 按 seq / 时间拉取；可配置保留时长 |
| 会话列表 / 置顶 / 免打扰 | Conversation | 会话序、未读聚合、本地与云端同步 |
| 未读计数 | Unread | 用户维度未读；多端一致 |

#### 1.2.3 群组

| 腾讯云群类型 | 自建 GroupType | 行为摘要 |
| --- | --- | --- |
| 好友工作群 Work | `Work` | 邀请入群，被邀请方可免同意（可配） |
| 陌生人社交群 Public | `Public` | 申请入群，群主 / 管理员审批 |
| 临时会议群 Meeting | `Meeting` | 自由进出；可看入群前历史 |
| 直播群 AVChatRoom | `AVChatRoom` | 无人数上限目标；弱 / 不持久化历史 |
| 社群 Community | `Community` | 超大群；话题 / 分组可二期扩展 |

群共性能力：角色（群主 / 管理员 / 成员）、禁言、自定义字段、群公告、成员列表分页。

#### 1.2.4 资料与关系链

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| 用户资料（昵称 / 头像 / 自定义字段） | Profile | 标准字段 + 自定义 KV |
| 好友列表 / 申请 / 验证 | Relation | 单向 / 双向好友策略可配 |
| 黑名单 | Relation | 黑名单双方消息拦截 |

#### 1.2.5 状态与推送

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| 在线状态 / 自定义状态 | Presence | 在线 / 离线 / 忙碌等；订阅变更 |
| 在线消息推送 | Push + Conn | 按 UserID → Conn 节点路由下发 |
| 离线推送（厂商 / APNs / FCM） | Push Offline | Token 管理、静默 / 通知、到达率统计 |
| 全员 / 标签推送 | Push Campaign（Phase 3） | 运营推送与聊天推送隔离 |

#### 1.2.6 管理与扩展

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| REST API | Admin REST | 发消息、账号导入、群管理、查询 |
| 第三方回调 | Callback | 发消息前 / 后、进群、资料变更等 |
| 控制台 | Admin Console | 配置、运维、统计、审核策略 |
| 云端审核 | Content Moderation | 文本同步拦 + 多媒体异步审 |
| 对象存储代理 | Media Proxy | 预签名上传 / 下载，兼容 S3 |

#### 1.2.7 音视频协同（信令侧）

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| 1v1 / 多人通话信令 | AV Signaling | invite / accept / reject / cancel / hangup / timeout |
| 会议房间信令 | Room Signaling | create / join / leave / kick / mute 状态同步 |
| 与 IM 鉴权打通 | Auth | 同一 UserSig / Token 体系 |
| 媒体传输 | 外部 WebRTC / 第三方 RTC | IM 不承载媒体流 |

#### 1.2.8 智能客服 Desk

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| 用户端（含 UI / 少量开发） | Desk User Client + IM SDK | 发起咨询、机器人对话、转人工、评价 |
| 坐席工作台 | Desk Agent Console | 接待队列、会话接管、快捷回复、内部备注 |
| 管理端 | Desk Admin | 技能组、排班、知识库、机器人策略、质检报表 |
| 智能机器人 | Desk Bot + LLM Adapter | FAQ / RAG / 多轮；可转人工 |
| 人工客服 | Desk Routing + Ticket | 技能组路由、排队、超时升级、工单 |
| 四类角色 | RBAC | 用户、员工（坐席）、管理员、超级管理员 |

详见 [11. 智能客服 Desk](#11-智能客服-desk)。

### 1.3 模块总览图

```mermaid
flowchart LR
  subgraph sdk [Client_SDK]
    ChatUI[Chat_UI]
    CallUI[Call_UI]
    DeskUI[Desk_User_UI]
  end

  subgraph im [SelfHosted_IM]
    Conn[Conn_Gateway]
    Auth[Auth]
    C2C[C2C]
    Group[Group]
    Profile[Profile_Relation]
    Conv[Conversation_Unread]
    Presence[Presence]
    Push[Push]
    Signal[AV_Signaling]
    Audit[Moderation]
    Admin[Admin_REST]
    Desk[Desk_Services]
  end

  ChatUI --> Conn
  CallUI --> Conn
  DeskUI --> Conn
  Conn --> Auth
  Conn --> C2C
  Conn --> Group
  Conn --> Profile
  Conn --> Conv
  Conn --> Presence
  Conn --> Signal
  Conn --> Desk
  C2C --> Push
  Group --> Push
  C2C --> Audit
  Desk --> C2C
  Desk --> Conv
  Admin --> C2C
  Admin --> Group
  Admin --> Desk
```

### 1.4 与腾讯云私有化模块对齐

腾讯云私有化将公有云近百模块收敛为约 7 类。自建方案在此基础上补充审核、信令、客服与管理面：

| 私有化七大模块 | 自建落点 |
| --- | --- |
| 接入层 | Conn Gateway |
| 单聊 | C2C Chat |
| 群聊 | Group Chat |
| 账号关系链 | Auth + Profile / Relation |
| 状态服务 | Presence |
| 未读 | Conversation / Unread |
| 推送 | Push Online / Offline |
| （扩展） | AV Signaling、Content Moderation、Admin、Desk |

### 1.5 替换公有云时的兼容策略

1. **协议兼容优先**：Client SDK 接口风格对齐腾讯云 IM SDK 常用 API（login、sendMessage、getConversationList 等），降低迁移成本。
2. **UserSig 同模型**：业务后台继续用密钥签发短期票据，无需改账号体系。
3. **REST / 回调命令表**：命名与腾讯云常用命令接近（如 `C2C.CallbackBeforeSendMsg`），便于业务后台平滑切换。
4. **媒体与推送可插拔**：对象存储与离线推送通道通过适配器接入现有企业基础设施。
5. **Desk 叠加而非替换**：客服会话复用 C2C / 会话未读与推送，业务状态（工单、技能组、机器人）落在 Desk 域，避免污染通用 IM 模型。

---

## 2. 总体架构

### 2.1 逻辑架构

系统分为接入层、业务层、异步层、数据层与管理面。客户端通过 TLS 长连接访问 Conn Gateway；App 后台与管理控制台通过 HTTPS 访问 Admin REST。

```mermaid
flowchart TB
  subgraph clients [Clients]
    AppSDK[App_SDK]
    WebSDK[Web_SDK]
    DeskUser[Desk_User_Client]
    DeskAgent[Desk_Agent_Console]
    AdminUI[Admin_Console]
  end

  subgraph gateway [Access_Layer]
    LB[LB_TLS]
    Conn[Conn_Gateway]
    HTTP[HTTP_API_Gateway]
  end

  subgraph biz [Business_Services]
    Auth[Auth_Account]
    Profile[Profile_Relation]
    C2C[C2C_Chat]
    Group[Group_Chat]
    Conv[Conversation_Unread]
    Presence[Presence_Status]
    Push[Push_Online_Offline]
    Signal[AV_Signaling]
    Audit[Content_Moderation]
    Desk[Desk_Bot_Routing_Ticket]
    AdminAPI[Admin_REST]
    Callback[Callback_Worker]
  end

  subgraph media [Media_Plane_External]
    WebRTC[WebRTC_or_ThirdParty]
  end

  subgraph ai [AI_External]
    LLM[LLM_API]
    Vec[(Vector_Store)]
  end

  subgraph data [Data_Plane]
    Redis[(Redis)]
    MySQL[(MySQL)]
    MQ[(RocketMQ_or_Kafka)]
    OSS[(S3_Compatible_OSS)]
  end

  AppSDK --> LB
  WebSDK --> LB
  DeskUser --> LB
  DeskAgent --> HTTP
  AdminUI --> HTTP
  LB --> Conn
  LB --> HTTP
  Conn --> Auth
  Conn --> C2C
  Conn --> Group
  Conn --> Profile
  Conn --> Conv
  Conn --> Presence
  Conn --> Signal
  Conn --> Desk
  HTTP --> AdminAPI
  HTTP --> Desk
  C2C --> MQ
  Group --> MQ
  Desk --> C2C
  Desk --> MQ
  Desk --> LLM
  Desk --> Vec
  MQ --> Push
  MQ --> Audit
  MQ --> Callback
  Signal --> WebRTC
  Auth --> Redis
  Presence --> Redis
  Conv --> Redis
  Push --> Redis
  Desk --> Redis
  C2C --> MySQL
  Group --> MySQL
  Profile --> MySQL
  Desk --> MySQL
  C2C --> OSS
  Group --> OSS
```

### 2.2 部署拓扑

#### 2.2.0 部署模式（双模）

所有 Go 服务以**同一套二进制 / 镜像**交付，仅启动方式不同；配置文件、环境变量、端口、健康检查约定一致，避免两套行为分叉。

| 模式 | 适用 | 做法 |
| --- | --- | --- |
| Docker | 快速交付、弹性扩缩、K8s 运维 | 单服务一镜像；`docker compose` 联调；生产可用 Kubernetes |
| 单独部署 | 内网管控严、无容器、传统机房 | 编译 Linux/Windows 二进制；`systemd` / Supervisor / Windows 服务托管；中间件可同机或独立安装 |

约束：

1. 每个微服务可独立启停、独立扩缩（Conn、C2C、Admin 等不强制同进程）。
2. 配置外置（文件 / 环境变量 / 配置中心），镜像与二进制不写死机房地址。
3. 健康检查统一提供 HTTP `/healthz`（或等价），供 LB、K8s probe、脚本探活共用。
4. 日志打 stdout 或滚动文件均可；容器场景优先 stdout，单独部署可用文件 + Filebeat。

#### 2.2.1 Phase 0：单机验证

单主机联调：可用 **Docker Compose** 一键拉起，或 **单独部署** 本机二进制 + 本机/远程中间件。

```text
[Client] --WS/HTTPS--> [Conn + AdminAPI]
                            |
              Redis / MySQL / MQ / MinIO
```

#### 2.2.2 Phase 1+：单机房集群

```text
                 ┌──────── Ingress / LB ────────┐
                 │                              │
           Conn Gateway x N              HTTP Gateway x N
                 │                              │
     ┌───────────┼───────────┬──────────────────┤
     Auth  C2C  Group  Profile  Conv  Presence  Push  Signal  Audit  Admin  Desk
                 │
     Redis Cluster / Sentinel   MySQL Master-Slave/MGR   MQ Cluster   OSS
```

容器与裸机混部允许：例如 Conn 跑 K8s，部分 Worker 跑物理机，只要服务发现与配置一致。

##### 服务间内部通信与 Conn 反向路由

- **同步 RPC 契约**：接入层（Conn / HTTP Gateway）到业务服务、以及业务服务之间的同步调用，默认采用 **gRPC + Protobuf**，通过 metadata 透传 `sdk_app_id`、`trace_id`、`req_id` 与调用超时（Deadline）；地址解析依赖服务发现（Consul / Nacos / K8s DNS）。
- **Conn 反向寻址（Push / Kick → Conn）**：每个 Conn 节点启动时向服务发现注册 `node_id -> internal_grpc_addr`（带租约心跳，失活自动摘除）。Push 与 Auth 查 `online:{app}:{user}` 拿到目标 `node_id` 与 `conn_id` 后，通过内部 gRPC 连接池定向调用该节点的 `RoutePush` / `Kick`（超大规模下亦可切换为按 `node_id` 路由的轻量定向通道）；若目标 `node_id` 不在存活列表，直接跳过并异步清理僵尸路由。

#### 2.2.3 Phase 3：多机房热备

- **部署形态**：采用 **单机房主写 + 跨机房热备（Active-Standby）**，严禁跨机房双写同一会话，避免 `msg_seq` 冲突与 `client_msg_id` 唯一索引分叉（与 [10. 分阶段实施与技术选型](#10-分阶段实施与技术选型) 保持一致）。
- **接入层**：SDK 配置多接入地址，并行探测，按 RTT / 可用性择优建连；故障静默重连。备机房 Conn 接入的上行写请求经内网专线回源主机房业务集群，就近下行推送由主机房经跨机房路由转发至目标 Conn 节点。
- **数据层**：Redis / MySQL 跨机房采用主从半同步 / 异步复制热备；仅主机房承载写入。主机房整体故障时按预案执行流量切换与备库提升（Promote），并记录 RPO / RTO 演练基线。
- **路由**：`online:{app}:{user}` 记录 `region_id` 与 `node_id`；跨机房推送按 `region_id + node_id` 经专线 RPC 或路由网关转发。

### 2.3 关键数据流

#### 2.3.1 单聊发送

```mermaid
sequenceDiagram
  participant C as Client_A
  participant G as Conn_Gateway
  participant Chat as C2C_Service
  participant DB as MySQL
  participant Q as MQ
  participant P as Push
  participant B as Client_B

  C->>G: send_c2c_msg
  G->>Chat: 鉴权与业务校验
  Chat->>Chat: 黑名单 / 敏感词同步检查
  Chat->>DB: 持久化消息与会话序
  Chat->>Q: 投递 push / audit / callback
  Chat-->>G: ack(msg_id, seq)
  G-->>C: send_ack
  Q->>P: 在线路由或离线推送
  P->>B: 下行消息或离线通知
```

要点：

1. **先落库再 ack**：保证发送方收到的 `(msg_id, msg_seq)` 与漫游完全一致。
2. **发送方多端回显同步（Sender Multi-Device Sync）**：当开启 `allow_multi` 时，向发送方除当前设备外的其他在线连接同步下行 `push.c2c.msg`，保证多端消息视图一致。
3. **Push 为加速通道，增量同步兜底可靠性**：在线下行可能受假在线窗口（断网尚未心跳超时）或慢连接背压丢弃影响，因此**不依赖 Push 作为唯一送达保障**，也不单独维护易丢状态的分叉「离线消息队列」；所有持久化消息统一落主库，由客户端 **seq 连续性检测 + 断网重连增量同步（`sync.pull` / `c2c.roam`）** 保证最终必达；接收方离线或在线推全部失败时再触发厂商离线通知推送。
4. **会话与未读一致性**：会话未读与摘要优先在写入路径更新 Redis（同步递增）并异步落 MySQL 镜像；若经 MQ 异步更新未读，需向业务声明最终一致窗口并支持基于已读游标重算。

#### 2.3.2 群聊发送（中小群写扩散）

```mermaid
sequenceDiagram
  participant C as Client
  participant G as Conn
  participant Grp as Group_Service
  participant DB as MySQL
  participant Q as MQ
  participant P as Push

  C->>G: send_group_msg
  G->>Grp: 成员身份 / 禁言校验
  Grp->>DB: 写群消息时间线
  Grp->>Q: 扇出任务
  Grp-->>C: ack
  Q->>P: 按在线成员批量下行
  Note over Grp,DB: 超大群 / 直播群改为读扩散或分区扇出
```

扇出策略：

| 群类型 | 推荐策略 |
| --- | --- |
| Work / Public（小群） | 写扩散到成员收件箱或在线推送列表 |
| Meeting | 写扩散 + 允许拉入群前历史 |
| AVChatRoom | 读扩散 / 实时广播，弱持久化 |
| Community | 分区扇出 + 快慢通道（二期） |

#### 2.3.3 登录与在线状态

1. Client 持 UserSig 连接 Conn，提交 `user_id`、`sdk_app_id`、设备信息。
2. Auth 校验票据（含密钥版本 `kid` 与账号失效时间线）与多端策略；若存在冲突旧连接，查询 `online:{app}:{user}` 获取目标 `node_id` / `conn_id`，本地或经内部 RPC 调用对应 Conn 节点执行 `Kick` 踢下线并清理旧路由。
3. Conn 将连接路由写入 Redis `online:{app}:{user}`（field=`conn_id`，值含 `node_id`、`device_id`、`platform`、`last_hb`、`expire_at`）。
4. 活跃心跳（应用层 `ping` 与 WS 控制帧 Pong 均触发）按节流周期续期连接路由与设备会话；读取路由时结合条目级 `expire_at` 与服务发现存活节点列表过滤僵尸连接，防止多端共存时单节点宕机导致僵尸路由永不过期。
5. 心跳超时或正常断连通过原子脚本按 `conn_id` 清理路由；可选延迟离线（防抖）后再广播下线状态。

#### 2.3.4 内容审核（摘要）

发消息路径：同步敏感词 → 落库（或 pending）→ MQ 异步送审 → 违规则撤回 / 禁言 / 回调。详见 [7. 内容审核](#7-内容审核)。

#### 2.3.5 音视频信令（摘要）

信令消息走 IM 通道（可作为特殊消息类型或独立信令帧）；媒体面由客户端直连外部 RTC。详见 [6. 音视频信令与媒体面对接](#6-音视频信令与媒体面对接)。

#### 2.3.6 智能客服 Desk（摘要）

1. 用户发起咨询 → Desk 创建客服会话（绑定 IM C2C 或专用客服会话）
2. 先走 Bot（FAQ / RAG / LLM）自动回复；命中转人工规则或用户点击转人工
3. Routing 按技能组 / 忙碌度分配坐席；坐席通过工作台收发，消息仍走 C2C + Push
4. 结束后可评价、沉淀工单与质检记录

详见 [11. 智能客服 Desk](#11-智能客服-desk)。

### 2.4 横切能力

| 能力 | 实现要点 |
| --- | --- |
| 限流 | 接入层按 IP / User / App 令牌桶；业务层按接口配额 |
| 幂等 | 客户端 `client_msg_id`；Redis 快路径 + MySQL 唯一索引双层去重 |
| 安全与防重放 | 传输强制 TLS；UserSig 支持 `kid` 密钥轮换与 `issued_at` 吊销时间线；AdminSig 与第三方回调覆盖请求体摘要、时间戳与 Nonce 防重放；敏感配置存 KMS / 环境变量 |
| 多租户与键边界 | 以 `sdk_app_id` 隔离数据与配额；所有租户/业务 ID（`sdk_app_id`、`user_id`、`device_id`、`group_id`、`client_msg_id`）严禁包含 `:` 分隔符 |
| 配置 | 功能开关、按应用消息保留天数、审核策略、推送证书 |

### 2.5 信任边界

```text
[公网客户端] --TLS--> [接入 / API 网关]
                          |
                    [业务服务内网]
                          |
              [Redis / MySQL / MQ / OSS]
                          |
              [回调出网到客户业务后台]
```

- 客户业务后台回调需验签与超时熔断。
- Admin Console 走独立鉴权（RBAC），与终端 UserSig 分离。
- 媒体服务器（WebRTC/第三方）不进入 IM 数据面，仅共享身份令牌。

---

## 3. 核心业务模块设计

### 3.1 模块一览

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

### 3.2 Conn Gateway（接入层）

#### 职责

- 维持客户端 WebSocket（或 TCP 私有协议）长连接
- 帧编解码、心跳、压缩、多路复用
- 将上行请求路由到对应业务服务
- 承接 Push 的在线下行

#### 设计要点

1. **无状态优先**：连接句柄存本机内存；用户路由写入 Redis Hash `online:{app}:{user}`（`field = conn_id`，`value = {region_id, node_id, conn_id, device_id, platform, last_hb, expire_at}`）。
2. **防止多端僵尸路由**：整键 TTL 仅作兜底；多端共存时某节点异常宕机不会清理旧 field，因此读取路由时必须校验条目内 `expire_at` 及 `node_id` 在服务发现中的存活状态，命中僵尸条目自动过滤并异步 `HDEL`。心跳续期同时覆盖应用层 `ping` 帧与 WebSocket 控制帧 Pong。
3. **多地址探测**：SDK 配置多个接入点，并行探测后择优；节点摘除后一分钟内静默重连。
4. **背压**：单连接发送队列有界；过载丢弃或返回流控错误码，由客户端增量同步补偿丢帧。
5. **安全**：强制 TLS；握手阶段完成 UserSig 校验后再接受业务帧；生产环境按白名单校验 WebSocket `Origin`。

#### 关键接口（对内 gRPC）

Conn 节点向服务发现注册 `node_id -> internal_grpc_addr`，对外暴露内部接口：

- `RoutePush(sdk_app_id, user_id, conn_id, payload)`：按目标 `conn_id` 投递下行帧到具体连接（`conn_id` 为空时投递该用户在本机的全部连接）
- `Kick(sdk_app_id, user_id, conn_id, reason)`：向指定连接下发 `push.auth.kick` 并延迟优雅关闭，供跨节点互踢与管理端强制下线调用

### 3.3 Auth / Account

#### 职责

- 校验 UserSig（推荐 HMAC-SHA256）
- 账号导入 / 失效（REST）
- 多端登录策略执行

#### UserSig 模型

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

#### 多端策略（可配）

| 策略 | 行为 |
| --- | --- |
| `kick_same_platform` | 同平台新登录踢旧 |
| `allow_multi` | 多端共存，未读与会话多端同步 |
| `kick_all` | 新登录踢全部旧端 |

### 3.4 Profile / Relation

#### Profile

- 标准字段：昵称、头像、性别、签名、生日等
- 自定义字段：按 `sdk_app_id` 声明 key、类型、权限（自己可写 / 好友可见）
- 变更可触发回调与好友侧资料刷新通知

#### Relation

- 好友申请、同意 / 拒绝、删除
- 好友备注、分组（可选）
- 黑名单：加入后双方 C2C 发送失败；群内可另配是否拦截 @ 或私信

校验顺序（发单聊时）：黑名单 →（可选）非好友禁言策略 → 审核 → 落库。

### 3.5 C2C Chat（单聊）

#### 职责

- 发送 / 拉取 / 撤回 / 已读
- 消息持久化与漫游
- 富媒体：经 Media Proxy 拿预签名 URL 后上传 OSS，消息体存 URL / 元数据

#### 消息生命周期

```text
client_msg_id 去重（Redis + MySQL 唯一索引）→ 业务校验（黑名单/关系链）
→ 同步审核（可选）→ BeforeSendMsg 回调（可选）
→ 分配会话 msg_seq（Redis seq:c2c + MySQL 回源初始化）
→ 写入 c2c_messages（带 conv_key 与 expire_at）→ 更新双方会话与未读
→ MQ(push/audit/callback) → ack(msg_id, msg_seq)
→ 接收方在线推 / 离线通知 + 发送方其他在线端回显同步
```

#### 能力清单

| 能力 | 说明 |
| --- | --- |
| 消息类型 | text / image / sound / video / file / location / face / custom |
| 序列号防回退 | Redis `seq:c2c:{app}:{conv_key}` 原子递增，键缺失时从 MySQL 回查最大 seq 初始化；MySQL `uniq(sdk_app_id, conv_key, msg_seq)` 防止主从切换极端场景下重复 seq（冲突时重试递增） |
| 撤回 | 发送后 N 分钟内；更新消息 `status=revoked` 并下行 `push.c2c.revoke`；若撤回的为会话 `last_msg`，同步刷新会话摘要为撤回提示；对未读消息撤回可配置是否递减对方未读数 |
| 已读回执 | 上报 `c2c.read(peer, read_seq)` 更新双方已读游标，联动清理对应会话未读并下行 `push.c2c.read` |
| 漫游 | `c2c.roam(peer, last_seq, count, direction)` 按 `conv_key + msg_seq` 拉取 |
| 离线与断网增量同步 | 登录后通过 `sync.pull(sync_cursor)` 拉取有更新的会话列表与事件（撤回/已读/系统通知），再按会话本地 `max_seq` 与云端 `last_msg_seq` 差值调用 `c2c.roam` 补齐空洞 |

### 3.6 Group Chat（群聊）

#### 群类型行为矩阵

| 类型 | 入群 | 历史 | 成员上限目标 | 消息存储 |
| --- | --- | --- | --- | --- |
| Work | 邀请为主 | 入群后可见 | 千～两万级 | 强持久化 |
| Public | 审批 | 入群后可见 | 同左 | 强持久化 |
| Meeting | 自由进出 | 可看入群前 | 千～万级 | 强持久化 |
| AVChatRoom | 自由进出 | 一般不拉历史 | 无硬上限目标 | 弱 / 不持久 |
| Community | 自由进出 | 话题维度（二期） | 十万～百万级 | 分区持久化 |

#### 角色与权限

- Owner / Admin / Member
- 权限点：邀请、踢人、禁言、改资料、转让群主、设管理员、发消息、撤回他人消息

#### 幂等、序列号与扇出

- **幂等**：与单聊一致，使用 `client_msg_id` 在 Redis + MySQL `group_messages` 唯一索引做双层去重。
- **序列号**：使用 Redis `seq:group:{app}:{group_id}` 原子分配（缺失时从 `group_messages` 最大 `msg_seq` 回源），避免高频发消息直接 `UPDATE groups SET msg_seq = msg_seq + 1` 造成单行热点行锁争抢；`groups.msg_seq` 仅作异步快照或冷启动参考。
- **小群**：写群时间线 + MQ 推在线成员（含发送方其他在线端回显）；离线成员重连后通过 `sync.pull` + `group.roam` 拉齐。
- **直播群**：不维护全量成员收件箱；Conn 侧房间订阅频道广播。
- **超大社群**：快慢通道与两级合并推送（Phase 2/3）。

### 3.7 Conversation / Unread

#### 会话模型

- 会话 ID：`c2c:{min}:{max}`（其中 `{min}:{max}` 即 `conv_key`）或 `group:{group_id}`；所有参与拼接的 ID 严禁包含 `:`。
- 字段：`last_msg`、`last_msg_seq`、`last_time`、`self_read_seq`、`peer_read_seq`（单聊）、`unread`、`pinned`、`muted`、`updated_at`（草稿可仅本地）。

#### 未读与已读联动

- Redis：`unread:{app}:{user}:{conv}` 与用户总未读 `unread_total:{app}:{user}`。
- 联动规则：单聊调用 `c2c.read(peer, read_seq)` 时，服务端原子更新 `self_read_seq`、通知对端更新 `peer_read_seq` 并清零/重算对应会话未读；`conv.read(conv_id)` 用于通用会话未读清零（适用于群聊或显式标已读）。
- 多端同步：已读与未读变更通过 `push.conv.update` 下行至该用户其他在线端。
- 免打扰会话：计入会话未读但不计入桌面角标与离线推送提醒（可配）。

### 3.8 Presence

#### 存储职责收敛（与 `online:*` 解耦）

为避免连接心跳双写导致状态漂移，拆分两类数据职责：

- **连接路由与在线态**（`online:{app}:{user}`）：由 Conn 维护（见 [3.2 Conn Gateway（接入层）](#32-conn-gateway接入层)），实时决定用户是否在线、多端设备列表与连接所在 `node_id`。
- **自定义状态与隐私属性**（`presence:{app}:{user}`）：仅在用户显式调用 `presence.set` 时写入，保存 `custom_status`（如 `busy` / `invisible` / `custom`）、`custom_text`、`updated_at`，无需随每次心跳双写。
- 对外查询时，Presence 服务合并 `online:{app}:{user}`（过滤过期/失活节点）与 `presence:{app}:{user}` 计算最终展示状态。

#### 能力

- 查询单个 / 批量在线状态
- 好友或订阅列表状态变更推送（可选延迟离线防抖，避免闪断风暴）
- 自定义状态（开会中、隐身等）

隐身：对普通用户显示离线，管理端与特殊权限仍可见真实状态（可配）。

### 3.9 Push

#### 在线推送（实时加速通道）

1. 消费 MQ `im.msg.push`（包含接收方及开启 `allow_multi` 时的发送方其他端）。
2. 查 `online:{app}:{user}` 并过滤过期与失活节点。
3. 按 `node_id` 经内部 gRPC 调用目标 Conn 节点 `RoutePush`。
4. 若目标接收方无有效在线连接、或全部在线投递均失败，且对应会话未开启免打扰，则触发离线推送。

#### 离线推送（通知触达）

- 维护设备 Token（APNs、华为、小米、OPPO、vivo、FCM 等）；同一物理设备切换登录账号时，按 `(sdk_app_id, token)` 唯一绑定并自动解绑旧账号，严禁隐私串推。
- 模板：标题 / 内容 / 透传 data，支持按应用或用户配置「隐藏消息正文」脱敏展示。
- 通话信令通知：与聊天模板分离，走高优先级 VoIP / PushKit / 厂商强提醒通道，并携带短 TTL（对齐呼叫 `timeout_sec`），避免超时后出现过期来电振铃。
- 记录推送回执，供到达率统计；消息正文可靠性仍由上线后增量同步保证，不依赖厂商推送承载完整消息流。

#### 二期

- 全员推送、标签推送、定时推送（独立 topic `im.push.campaign` 与消费池，与聊天推送队列物理隔离，避免头堵）

### 3.10 AV Signaling

见 [6. 音视频信令与媒体面对接](#6-音视频信令与媒体面对接)。模块上独立服务，复用 Conn 下行与 Auth；不处理 RTP/RTCP。

### 3.11 Content Moderation

见 [7. 内容审核](#7-内容审核)。以 MQ 驱动异步审核；同步路径仅做本地词库与轻量规则。

### 3.12 Desk（智能客服）

见 [11. 智能客服 Desk](#11-智能客服-desk)。作为 IM 之上的业务子系统：

- **Bot Service**：FAQ、流程机器人、RAG + LLM 生成回复
- **Routing Service**：技能组、排队、分配、超时升级
- **Ticket Service**：工单创建 / 流转 / 闭环
- **Agent Gateway**：坐席工作台 HTTPS API + 复用 Conn 收消息
- **Desk Admin**：机器人策略、知识库、排班、质检与报表

客服消息复用 C2C 通道与审核 / 推送能力，Desk 只持久化客服域状态。

### 3.13 Admin REST 与 Callback

#### Admin REST

- 面向 App 后台：导入账号、单发 / 批量发消息、禁言、解散群、查记录
- 鉴权：管理员签名（`admin_sig`）或 mTLS，与终端 UserSig 分离

#### Callback Worker

- 消费业务事件，HTTP POST 到客户配置的 URL
- 重试：指数退避；死信入 DLQ
- 发前回调可返回拒绝，阻断消息

事件示例：`BeforeSendMsg`、`AfterSendMsg`、`AfterGroupJoined`、`AfterProfileChanged`、`AfterModerationHit`、`Desk.SessionStarted`、`Desk.TransferredToAgent`、`Desk.SessionClosed`。

---

## 4. 协议与 API 约定

### 4.1 传输与帧格式

#### 4.1.1 长连接

- 默认 **WebSocket + TLS**（`wss://`）；原生端可增补 TCP 私有协议，语义与帧一致
- 心跳：客户端 30s 发心跳，服务端超时 90s 断连（可配）；同时支持应用层 JSON 帧（`cmd: "ping"`）与 WebSocket 控制帧 Ping/Pong，服务端对两类心跳均须刷新内存活跃时间及节流续期 Redis 在线路由
- 压缩：大包可选 per-message deflate 或业务层压缩

#### 4.1.2 应用层帧（JSON 示例，生产可换 Protobuf）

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

#### 4.1.3 错误码分段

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

### 4.2 客户端核心命令清单

#### 4.2.1 连接、账号与设备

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

#### 4.2.2 单聊

| cmd | 说明 |
| --- | --- |
| `c2c.send` | 发送；body 含 `to`, `type`, `content`, `client_msg_id` |
| `c2c.revoke` | 撤回（含刷新会话摘要与可选未读回退） |
| `c2c.read` | 上报已读至某 `msg_seq`；服务端同步更新已读游标、清理该会话未读并下行 `push.c2c.read` |
| `c2c.roam` | 漫游拉取（`peer`, `last_seq`, `count`, `direction`） |
| `push.c2c.msg` | 下行新消息（接收方及多端登录时发送方其他端） |
| `push.c2c.revoke` | 下行撤回 |
| `push.c2c.read` | 下行已读回执 |

#### 4.2.3 群聊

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

#### 4.2.4 关系链与资料

| cmd | 说明 |
| --- | --- |
| `profile.get` / `profile.set` | 资料查询（支持 `user_ids` 批量查询）与更新 |
| `friend.add` / `friend.delete` / `friend.list` | 好友申请、删除与好友列表 |
| `friend.application.list` | 查询待处理及历史好友申请列表 |
| `friend.response` | 同意 / 拒绝好友申请 |
| `blacklist.add` / `blacklist.remove` / `blacklist.list` | 黑名单 |

#### 4.2.5 会话与增量同步

| cmd | 说明 |
| --- | --- |
| `sync.pull` | 登录后或断网重连增量同步（按 `sync_cursor` 拉取有变更的会话摘要、撤回/已读等系统事件，客户端再按会话 `last_msg_seq` 差值调用 `c2c.roam`/`group.roam` 补齐空洞） |
| `conv.list` | 会话列表（全量分页） |
| `conv.pin` / `conv.mute` / `conv.delete` | 置顶 / 免打扰 / 删除 |
| `conv.read` | 通用会话清未读（适用于群聊或显式标记会话已读；单聊优先使用 `c2c.read` 同步已读游标） |
| `push.conv.update` | 会话序、摘要或未读变更（同步用户多端） |

#### 4.2.6 音视频信令

| cmd | 说明 |
| --- | --- |
| `av.invite` / `av.accept` / `av.reject` / `av.cancel` / `av.hangup` | 通话 |
| `av.timeout` / `av.busy` | 超时 / 忙线（服务端或对端） |
| `room.create` / `room.join` / `room.leave` | 会议房间 |
| `room.kick` / `room.mute` / `room.state` | 房间控制与状态同步 |
| `push.av.*` / `push.room.*` | 信令下行 |

#### 4.2.7 媒体上传辅助

| cmd | 说明 |
| --- | --- |
| `media.prepare` | 申请预签名上传 URL、object_key |
| `media.finish` | 确认上传完成，返回可下载 URL |

#### 4.2.8 智能客服 Desk（用户端）

| cmd | 说明 |
| --- | --- |
| `desk.session.start` | 发起咨询；指定渠道 / 技能组 / 附加业务字段 |
| `desk.session.close` | 用户结束会话 |
| `desk.transfer.human` | 请求转人工 |
| `desk.rate` | 满意度评价 |
| `push.desk.session` | 下行：排队位次、已分配坐席、机器人提示等系统通知 |

坐席侧主要走 HTTPS（工作台），实时消息仍通过 IM 登录后的 `push.c2c.msg` 接收。详见 [11. 智能客服 Desk](#11-智能客服-desk)。

### 4.3 消息类型枚举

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

### 4.4 Admin REST API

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

#### 4.4.1 账号

| Method | Path | 说明 |
| --- | --- | --- |
| POST | `/accounts/import` | 批量导入 UserID |
| POST | `/accounts/invalidate` | 失效登录态 |
| GET | `/accounts/{user_id}` | 查询账号状态 |

#### 4.4.2 消息

| Method | Path | 说明 |
| --- | --- | --- |
| POST | `/messages/c2c` | 管理员单发 |
| POST | `/messages/batch` | 批量单发 |
| POST | `/messages/group` | 群发 |
| POST | `/messages/revoke` | 强制撤回 |
| GET | `/messages/c2c` | 查询单聊历史（Query：`from_id`+`to_id` 或 `conv_key`，`start_seq`、`limit`） |
| GET | `/messages/group/{group_id}` | 查询群历史（Query：`start_seq`、`limit`） |

#### 4.4.3 群与资料

| Method | Path | 说明 |
| --- | --- | --- |
| POST | `/groups` | 创建群 |
| DELETE | `/groups/{group_id}` | 解散 |
| POST | `/groups/{group_id}/members` | 加减员 |
| PUT | `/profiles/{user_id}` | 改资料 |

#### 4.4.4 推送与审核

| Method | Path | 说明 |
| --- | --- | --- |
| GET | `/push/devices` | 查询设备 Token（Query：`user_id`） |
| DELETE | `/push/devices/{device_id}` | 解绑指定设备 Token |
| POST | `/moderation/strategies` | 配置审核策略 |
| POST | `/moderation/words` | 维护敏感词库 |
| GET | `/moderation/hits` | 审核命中记录 |

#### 4.4.5 应用配置

| Method | Path | 说明 |
| --- | --- | --- |
| GET/PUT | `/apps/{sdk_app_id}/config` | 功能开关、保留天数、密钥轮换等（非超管强制校验与 `X-SDK-App-Id` 一致） |
| PUT | `/apps/{sdk_app_id}/callback` | 回调 URL、密钥版本与事件订阅 |

#### 4.4.6 Desk 管理与坐席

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

### 4.5 第三方回调约定

#### 4.5.1 请求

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

#### 4.5.2 响应（发前回调）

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

#### 4.5.3 事件清单（首期）

- `BeforeSendMsg` / `AfterSendMsg`
- `BeforeCreateGroup` / `AfterGroupMemberChanged`
- `AfterProfileChanged`
- `AfterFriendAdd`
- `AfterModerationHit`
- `AfterUserOnline` / `AfterUserOffline`（可选，注意风暴）
- `Desk.SessionStarted` / `Desk.TransferredToAgent` / `Desk.SessionClosed` / `Desk.TicketUpdated`

### 4.6 SDK 对外 API 风格（建议对齐腾讯云习惯）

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

## 5. 数据模型与存储选型

### 5.1 存储职责划分

| 存储 | 职责 | 典型数据 |
| --- | --- | --- |
| MySQL 8.0 | 持久化主存 | 账号映射、资料、好友、群元数据、消息、审核记录 |
| Redis | 热数据与路由 | 在线状态、连接路由、未读、限流、UserSig 校验缓存 |
| MQ | 异步解耦 | 推送、扇出、审核、回调、运营推送 |
| S3 兼容 OSS | 二进制对象 | 图片、语音、视频、文件、头像 |

默认不引入强依赖的自研分布式存储，便于私有化交付与运维（对齐腾讯云私有化「开源组件替代」思路）。

### 5.2 多租户键设计与分库分表策略

- 所有业务表、索引、Redis 键、MQ 消息体均必须包含 `sdk_app_id` 作为第一隔离维度。
- **表基础约定**：统一使用 InnoDB 存储引擎、`utf8mb4` / `utf8mb4_unicode_ci` 字符集；时间字段统一 `DATETIME(6)`（UTC 存储）；半结构化动态字段（如 `content`、`custom`、`extra`、`last_msg_summary`）使用 MySQL 8.0 原生 `JSON` 类型；所有业务表使用 `BIGINT UNSIGNED AUTO_INCREMENT` 作为聚簇主键 `id`，保证顺序追加写避免页分裂。
- **ID 分隔符约束**：`sdk_app_id`、`user_id`、`device_id`、`group_id`、`client_msg_id` 均**严禁包含 `:` 分隔符**，避免破坏签名载荷、`conv_key` 归一化及 Redis 键边界。
- **分库分表与分区设计原则**（面向会话查询局部性，避免按 `msg_id` 随机路由导致漫游跨分片广播）：
  - `c2c_messages`：单表阶段直接靠复合索引支撑；大数据量阶段按 `(sdk_app_id, conv_key)` 哈希分表或叠加按月时间分区（方便整分区归档/淘汰）
  - `group_messages`：按 `(sdk_app_id, group_id)` 哈希分表或叠加按月时间分区
  - 用户维表（`accounts` / `profiles` / `relations` / `conversations`）：按 `(sdk_app_id, user_id)` 哈希分片

### 5.3 MySQL 表设计

#### 5.3.1 accounts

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

#### 5.3.2 profiles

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

#### 5.3.3 relations（好友 / 黑名单）与 friend_requests（好友申请）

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

#### 5.3.4 groups

```json
{
  "sdk_app_id": "10001",
  "group_id": "g_2001",
  "type": "Public",
  "name": "产品交流",
  "owner_id": "u_1001",
  "notification": "群公告",
  "face_url": "",
  "max_member": 2000,
  "apply_mode": "need_approve",
  "invite_mode": "admin_only",
  "custom": {},
  "msg_seq": 12086,
  "created_at": "ISODate"
}
```

索引：`unique(sdk_app_id, group_id)`；`msg_seq` 仅作为异步快照，高频分配由 Redis `seq:group:{app}:{group_id}` 承担（避免打爆单行写锁）。

#### 5.3.5 group_members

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

索引：`unique(sdk_app_id, group_id, user_id)`；`{sdk_app_id, user_id}` 用于「我的群」。

#### 5.3.6 c2c_messages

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

#### 5.3.7 group_messages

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

AVChatRoom 可写入短期表或不落库，仅走实时通道。

#### 5.3.8 conversations（云端会话镜像与已读游标）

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
  "updated_at": "ISODate"
}
```

索引：

- `unique(sdk_app_id, user_id, conv_id)`
- `{sdk_app_id, user_id, pinned: -1, last_time: -1}`（会话列表分页排序）
- `{sdk_app_id, user_id, updated_at: 1}`（断网重连 `sync.pull` 增量同步游标）

规范：`conv_id` 统一为 `c2c:{min}:{max}` 或 `group:{group_id}`；热路径未读以 Redis 为准，MySQL 持久化已读游标并作冷启动与重建源。

#### 5.3.9 devices（推送 Token）

```json
{
  "sdk_app_id": "10001",
  "user_id": "u_1001",
  "device_id": "d_...",
  "platform": "ios",
  "vendor": "apns",
  "token": "...",
  "updated_at": "ISODate"
}
```

索引：`unique(sdk_app_id, user_id, device_id)`；`unique(sdk_app_id, vendor, token)`（同一物理设备切换账号登录时，upsert 自动覆盖绑定到新账号，防止向旧账号串推隐私消息）。

#### 5.3.10 moderation_hits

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

#### 5.3.11 av_calls / rooms（信令元数据）

```json
{
  "sdk_app_id": "10001",
  "call_id": "call_...",
  "type": "video",
  "caller": "u_1001",
  "participants": [
    { "user_id": "u_1002", "state": "ringing|accepted|joined|left|rejected|busy|timeout|canceled", "updated_at": "ISODate" }
  ],
  "state": "calling|active|ended|canceled|failed",
  "media_room_id": "rtc_...",
  "timeout_at": "ISODate",
  "created_at": "ISODate",
  "ended_at": null
}
```

索引：`unique(sdk_app_id, call_id)`；`{sdk_app_id, state, created_at: -1}`。

#### 5.3.12 desk_sessions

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
  "extra": {},
  "created_at": "ISODate"
}
```

说明：`im_peer_id` 为稳定的虚拟客服服务号（按应用或技能组固定），转人工与坐席转接时不切换 `im_peer_id`，保持用户端单会话上下文连贯；真实处理坐席通过消息扩展字段 `extra.agent_id` 与本表 `agent_id` 追踪。  
索引：`unique(sdk_app_id, session_id)`；`{sdk_app_id, user_id, created_at: -1}`；`{sdk_app_id, agent_id, state}`；`{sdk_app_id, state, queue_joined_at}`。

#### 5.3.13 desk_agents / desk_skill_groups

`desk_agents`：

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

索引：`unique(sdk_app_id, agent_id)`；`unique(sdk_app_id, user_id)`。

`desk_skill_groups`：存储技能组名称、绑定的虚拟客服号 `im_peer_id`、工作时间排班、溢出策略与排队超时阈值；索引 `unique(sdk_app_id, skill_group_id)`。

#### 5.3.14 desk_tickets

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

#### 5.3.15 desk_knowledge_docs / desk_bots / desk_session_notes

- `desk_knowledge_docs`：

```json
{
  "sdk_app_id": "10001",
  "doc_id": "kd_...",
  "bot_id": "bot_default",
  "title": "退货政策",
  "source": "upload|url",
  "status": "indexed|failed",
  "updated_at": "ISODate"
}
```

向量片段存外部向量库，MySQL 仅存元数据与同步状态；索引 `unique(sdk_app_id, doc_id)`、`{sdk_app_id, bot_id, status}`。

- `desk_bots`：存储机器人欢迎语、FAQ 规则、转人工规则、提示词版本与 LLM 配额；索引 `unique(sdk_app_id, bot_id)`。
- `desk_session_notes`：存储坐席内部备注（不下发给终端用户），字段含 `sdk_app_id`、`session_id`、`agent_id`、`content`、`created_at`；索引 `{sdk_app_id, session_id, created_at}`。

#### 5.3.16 app_configs（应用配置与多版本密钥）

```json
{
  "sdk_app_id": "10001",
  "secrets": [
    { "kid": "k_2026_01", "secret_enc": "...", "status": "active|grace|revoked", "expire_at": null }
  ],
  "multi_login_policy": "kick_same_platform",
  "retention_days": 180,
  "feature_flags": { "read_receipt": true, "moderation": true, "desk": false },
  "callback": { "url": "https://...", "events": ["BeforeSendMsg"], "timeout_ms": 2000, "fail_mode": "open", "secret_kid": "cb_2026_01" },
  "updated_at": "ISODate"
}
```

索引：`unique(sdk_app_id)`。密钥密文由 KMS 加密后存储。

#### 5.3.17 moderation_strategies / moderation_words

- `moderation_strategies`：按 `sdk_app_id` 存储同步/异步审核策略、处置动作与 `fail_mode`（见 [7. 内容审核](#7-内容审核)）；索引 `unique(sdk_app_id)`。
- `moderation_words`：敏感词底表，含 `sdk_app_id`、`word`、`match_mode`（exact/fuzzy）、`label`、`action`、`version`、`enabled`；索引 `unique(sdk_app_id, word)`、`{sdk_app_id, version}`。

#### 5.3.18 audit_logs（管理操作审计日志）

```json
{
  "sdk_app_id": "10001",
  "operator": "admin@corp.com",
  "action": "message.revoke",
  "target": { "msg_id": "m_..." },
  "ip": "x.x.x.x",
  "result": "ok|failed",
  "created_at": "ISODate"
}
```

索引：`{sdk_app_id, created_at: -1}`、`{sdk_app_id, operator, created_at: -1}`；禁止管理端删除。

### 5.4 Redis 键设计

| 键模式 | 类型 | 用途 | TTL |
| --- | --- | --- | --- |
| `online:{app}:{user}` | Hash | 在线连接路由（`field=conn_id`，`val={region_id,node_id,conn_id,device_id,platform,last_hb,expire_at}`） | 整键兜底 TTL + 条目 `expire_at` 校验 |
| `presence:{app}:{user}` | Hash | 用户自定义状态与隐身标记（按需写入，不随心跳双写） | 长期或按业务配置 |
| `sess:{app}:{user}:{device}` | String | 设备级登录会话（`val=conn_id`） | 心跳刷新（`2 * ServerTimeout`） |
| `auth:invalid_before:{app}:{user}` | String(Int) | 账号失效/封禁吊销时间线（Unix 秒） | ≥ 最大 UserSig TTL |
| `admin:nonce:{app}:{nonce}` | String | Admin REST 请求防重放 | 300s |
| `seq:c2c:{app}:{conv_key}` | String(Int) | 单聊会话递增序列号（缺失时从 `c2c_messages` 回源初始化） | 长期（热键常驻） |
| `seq:group:{app}:{group_id}` | String(Int) | 群聊递增序列号（缺失时从 `group_messages` 回源初始化） | 长期（热键常驻） |
| `unread:{app}:{user}:{conv}` | String/Int | 会话未读 | 长期 |
| `unread_total:{app}:{user}` | String/Int | 总未读 | 长期 |
| `idem:{app}:{from}:{to}:{client_msg_id}` | String(JSON) | 单聊发送去重（含 `msg_id`/`msg_seq`/`created_at`） | 24h |
| `idem:group:{app}:{group}:{from}:{client_msg_id}` | String(JSON) | 群聊发送去重 | 24h |
| `rl:{app}:{user}:{api}` | String | 限流计数 | 窗口 |
| `group_online:{app}:{group}` | Set | 直播群在线订阅（可选） | 会话级 |
| `call:{app}:{call_id}` | Hash | 通话进行态与参与者状态 | 通话结束清理 |
| `av:timeout:{app}` | ZSet | 分布式呼叫超时延迟队列（`score=deadline_ts`） | 触发后移除 |
| `desk:queue:{app}:{sg}` | List/ZSet | 技能组排队 | 会话结束清理 |
| `desk:agent:{app}:{agent}` | Hash | 坐席并发与状态 | 心跳刷新 |
| `desk:session:{app}:{sid}` | Hash | 会话热状态 | 结束短 TTL |

### 5.5 MQ Topic 规划

| Topic | 生产者 | 消费者 | 说明 |
| --- | --- | --- | --- |
| `im.msg.push` | C2C / Group | Push | 在线 / 离线推送 |
| `im.msg.audit` | C2C / Group | Moderation | 异步审核 |
| `im.callback` | 多模块 | Callback Worker | 第三方回调 |
| `im.group.fanout` | Group | Fanout Worker | 大群扇出 |
| `im.av.signal` | AV Signaling | Push | 信令下行补偿 |
| `im.push.campaign` | Admin | Campaign Push | 运营推送（后期） |
| `im.desk.bot` | Desk | Bot Worker | 机器人异步回复 / RAG |
| `im.desk.route` | Desk | Routing Worker | 分配、超时升级 |
| `im.*.dlq` | 各消费者 | 运维 | 死信 |

消息体需包含 `sdk_app_id`、`trace_id`、`retry`。

### 5.6 对象存储路径约定

```text
s3://{bucket}/tmp/{sdk_app_id}/{yyyy}/{mm}/{dd}/{object_id}.{ext}      // 未确认临时上传路径
s3://{bucket}/media/{sdk_app_id}/{yyyy}/{mm}/{dd}/{object_id}.{ext}    // media.finish 确认后的正式路径
```

- 上传：Client → `media.prepare`（校验 MIME 白名单、后缀与文件大小上限）→ 预签名 PUT 至 `tmp/` → `media.finish`（校验对象存在与大小后转存/标记正式对象）
- 孤儿对象治理：在对象存储桶对 `tmp/` 前缀配置 Lifecycle 规则（如 24h 自动删除），防止客户端上传后未发送造成存储泄漏
- 缩略图 / 视频首帧：由客户端随消息体上传或异步媒体处理 Worker 生成，严禁在 `media.finish` 同步转码阻塞长连接
- 下载：鉴权 URL 或短时签名
- IM 消息仅存元数据（`object_key`、`url`、`size`、`width`、`height`、`duration`、`sha256`）

### 5.7 数据保留与合规

| 数据类型 | 建议默认保留 | 说明 |
| --- | --- | --- |
| 单聊 / 群聊消息 | 180 天可配 | 写入时按租户 `retention_days` 计算 `expire_at`，由后台清理任务按 `expire_at` 小批量删除或结合按月分区归档淘汰；变更天数默认仅影响新消息 |
| 直播群消息 | 0～7 天 | 或仅实时 |
| 审核命中 | 180 天+ | 审计需要 |
| 通话信令元数据 | 90 天 | 不含媒体录像 |
| Desk 会话 / 工单 | 180 天～1 年可配 | 质检与合规 |
| 操作审计日志 | 180 天+ | 管理后台 |

删除账号时执行：资料匿名化、关系解除、消息按法规策略删除或保留审计摘要。

### 5.8 备份与一致性

- MySQL：主从半同步复制或 MGR 高可用；binlog + 定时全量/增量备份到对象存储
- Redis：AOF + 副本；未读允许短暂不一致，以 MySQL 会话镜像可重建
- 跨机房：先单机房强一致，多机房采用主写 + 备读 / 故障切换（见路线图 Phase 3）

---

## 6. 音视频信令与媒体面对接

对齐腾讯云 TUICallKit / TUIRoomKit：**IM 负责信令与用户状态，媒体面外置**（WebRTC 自建 SFU 或第三方 RTC）。本方案不部署完整媒体集群，只定义信令协议与对接接口。

### 6.1 职责边界

```mermaid
flowchart LR
  subgraph im [IM_Plane]
    Conn[Conn_Gateway]
    Signal[AV_Signaling]
    Auth[Auth]
  end

  subgraph media [Media_Plane]
    Token[RTC_Token_Service]
    RTC[WebRTC_SFU_or_ThirdParty]
  end

  Client -->|信令帧| Conn
  Conn --> Signal
  Signal --> Auth
  Signal -->|申请 room / token| Token
  Client -->|音视频流| RTC
  Token --> RTC
```

| 平面 | 负责 | 不负责 |
| --- | --- | --- |
| IM 信令面 | 呼叫状态机、房间成员状态、权限、超时、忙线、多端抢答 | RTP/RTCP、编码、录制混流 |
| 媒体面 | 传输、订阅、质量、房间内音视频 | 好友关系、IM 漫游 |

### 6.2 1v1 / 多人通话信令（Call）

#### 6.2.1 状态机（通话级与参与者级分离）

为正确支撑多人通话（避免单被叫拒绝误判整场通话失败），状态机拆分为两层：

- **通话整体状态（Call State）**：
  ```text
  idle → calling → active → ended
                  ↘ canceled（主叫在无人接通前取消）
                  ↘ failed（全部被叫均为 rejected / busy / timeout）
  ```
- **单被叫参与者状态（Participant State，按 `user_id` 维护）**：
  ```text
  invited → ringing → accepted → joined → left
                     ↘ rejected
                     ↘ busy
                     ↘ timeout
                     ↘ canceled
  ```
- 规则：任一被叫进入 `accepted` 即推动整场通话进入 `active`；仅当全部被叫均进入终态且无人接听时，整场通话转入 `failed` 并触发媒体房间清理；通话中最后一名在线参与者离开或主叫/房主挂断时，整场通话转入 `ended`。

#### 6.2.2 时序（成功接通）

```mermaid
sequenceDiagram
  participant A as Caller
  participant IM as AV_Signaling
  participant RTC as Media_Token
  participant B as Callee

  A->>IM: av.invite(callees, media_type)
  IM->>RTC: create_room / mint_token(A)
  RTC-->>IM: room_id, token_a
  IM-->>A: invite_ack(call_id, room_id, token_a)
  IM->>B: push.av.invite
  B->>IM: av.accept
  IM->>RTC: mint_token(B)
  RTC-->>IM: token_b
  IM-->>B: accept_ack(room_id, token_b)
  IM->>A: push.av.accepted
  A->>RTC: join(room_id, token_a)
  B->>RTC: join(room_id, token_b)
  Note over A,B: 媒体面已连通；挂断仍走 IM 信令
  A->>IM: av.hangup
  IM->>B: push.av.hangup
  IM->>RTC: close_room
```

#### 6.2.3 关键信令字段

```json
{
  "call_id": "call_xxx",
  "sdk_app_id": "10001",
  "media_type": "audio|video",
  "caller": "u1",
  "callees": ["u2"],
  "room_id": "rtc_room_xxx",
  "timeout_sec": 60,
  "extra": {}
}
```

#### 6.2.4 异常、资源回收与分布式超时策略

| 场景 | 行为 |
| --- | --- |
| 被叫离线 | 信令存短时状态 + 离线高优先级推送（VoIP / PushKit / 厂商强提醒通道，TTL 对齐 `timeout_sec` 防止过期振铃） |
| 被叫忙线 | 标记该参与者 `busy`；1v1 或全员忙线时立即调用 `MediaAdapter.CloseRoom` 回收媒体房间并清理 Redis 进行态 |
| 主叫取消 / 全员拒绝 | 推送 `push.av.canceled` / `push.av.rejected`，立即调用 `MediaAdapter.CloseRoom` 释放 RTC 资源，避免孤儿房间与计费泄漏 |
| 超时未接（分布式定时） | **严禁仅用单机内存定时器**；发起呼叫时将 `(call_id, participant_id, deadline_ts)` 写入 Redis 延迟 ZSet（或 MQ 延迟消息），由分布式超时 Worker 扫描推进 `timeout` 状态，防止节点重启导致通话永久卡在 `ringing` / 忙线 |
| 多端登录 | 一端接听则其他端收 `accepted_by_other` 并停止振铃 |
| 权限 | 可复用关系链：仅好友可呼叫（可配） |

### 6.3 会议房间信令（Room）

适用于企微会议、在线教育等；对齐 TUIRoomKit 的「房间状态 + 成员状态」模型。

#### 6.3.1 房间模型

```text
Room {
  room_id, owner_id, title,
  mode: free_speech | speak_after_apply,
  max_members,
  media_room_id,
  members: [{ user_id, role, audio, video, hand_up }]
}
```

角色：`owner` / `admin` / `speaker` / `audience`（可裁剪）。

#### 6.3.2 命令

| cmd | 说明 |
| --- | --- |
| `room.create` | 创建逻辑房间并申请媒体 room |
| `room.join` | 校验密码 / 白名单后发 token |
| `room.leave` | 离开；最后一人可自动解散（可配） |
| `room.kick` | 房主 / 管理员踢人并作废 token |
| `room.mute` | 远端静音 / 关摄像头状态同步 |
| `room.state` | 拉取房间快照 |
| `push.room.member_update` | 成员进出与设备状态广播 |

IM 保存的是**控制状态**；实际强制静音由媒体面 API 执行，信令与媒体操作应同事务顺序：先媒体成功再广播，或先广播后补偿。

### 6.4 媒体面对接接口（抽象）

实现方可替换为 LiveKit、自建 SFU、腾讯云 TRTC、Agora 等。

```text
interface MediaAdapter {
  CreateRoom(ctx, appId, roomMeta) -> (mediaRoomId, err)
  MintToken(ctx, mediaRoomId, userId, role, ttl) -> (token, err)
  RevokeToken(ctx, mediaRoomId, userId) -> err
  CloseRoom(ctx, mediaRoomId) -> err
  SetMute(ctx, mediaRoomId, userId, track, muted) -> err  // 可选
}
```

配置项：`media.provider`、`media.app_key`、`media.app_secret`、回调地址（房间空闲销毁）。

### 6.5 与 IM 消息的关系

| 模式 | 用法 |
| --- | --- |
| 纯信令 cmd | 推荐；不进入会话漫游 |
| 自定义消息 | 可在会话中留「通话记录」卡片（时长、未接） |
| 群内发起通话 | 先发 group tips，再走 call/room 信令 |

通话结束后由 AV Signaling 写一条 `MSG_CUSTOM` 通话总结到 C2C / Group（可选开关）。

### 6.6 安全

1. 媒体 Token 短时有效，绑定 `room_id + user_id + role`
2. 信令必须已 IM 登录；禁止匿名创建房间（管理演示模式除外）
3. 房间密码 / 邀请链接带随机 nonce，防遍历
4. 管理后台可强制解散房间并吊销 Token

### 6.7 监控指标

- 呼叫成功率、接听时延、振铃取消率
- 信令 RTT、Token 签发失败率
- 房间并发数、异常挂断原因分布
- 与媒体面联合：入会成功率（需媒体回调或客户端上报）

---

## 7. 内容审核

对齐腾讯云 IM「云端审核」能力：覆盖文本、图片、音频、视频等消息类型，支持发送前拦截与发送后处置，并与第三方回调、管理后台联动。

### 7.1 目标与原则

- **安全默认**：可配置「失败开放 / 失败关闭」；涉政涉黄等高风险场景建议失败关闭
- **同步轻、异步重**：同步路径只做本地敏感词与规则；多媒体与模型识别走异步
- **可追溯**：命中记录、处置动作、操作者（系统 / 人工）可审计
- **可插拔**：本地引擎与第三方云审核通过 `ModerationAdapter` 接入

### 7.2 总体链路

```mermaid
flowchart TB
  Send[消息发送请求] --> Sync{同步检查}
  Sync -->|命中拒绝| Reject[返回 5xxx]
  Sync -->|pass 先发后审| PersistNormal[分配 seq 落库 normal + 推送]
  Sync -->|pending 先审后发| PersistPending[落库 pending 暂不分配 seq 不推送]
  PersistNormal --> Ack[返回 ack]
  PersistPending --> Ack
  PersistNormal --> MQ[MQ im.msg.audit]
  PersistPending --> MQ
  MQ --> Async[异步审核 Worker]
  Async --> Engine[本地引擎_或_第三方]
  Engine -->|通过 normal| PassNormal[标记审核通过]
  Engine -->|通过 pending| Release[分配 seq 转 normal + 更新会话未读 + 补推 + AfterSendMsg]
  Engine -->|违规| Action[处置: 撤回或拒绝_禁言_封号_通知]
  Action --> CB[回调 AfterModerationHit]
  Action --> Push[下行通知相关端]
```

### 7.3 策略模型

按 `sdk_app_id` 配置：

```json
{
  "sdk_app_id": "10001",
  "sync": {
    "text_keyword": true,
    "regex_rules": true,
    "max_text_len": 5000
  },
  "async": {
    "image": true,
    "audio": true,
    "video": true,
    "text_model": false
  },
  "actions": {
    "on_block": ["revoke", "notify_sender"],
    "on_severe": ["revoke", "mute_user", "callback"]
  },
  "fail_mode": "closed",
  "scenes": ["c2c", "group", "profile_avatar", "group_name"]
}
```

#### 场景

| scene | 说明 |
| --- | --- |
| `c2c` / `group` | 聊天消息 |
| `profile_avatar` / `profile_nick` | 资料 |
| `group_name` / `group_notification` | 群资料 |
| `custom_card` | 自定义消息可抽取字段送审 |

### 7.4 同步审核

#### 7.4.1 敏感词库

- 存储：Redis Set / Trie 热加载 + MySQL 底表
- 支持：精确、模糊（变形字、繁简）、分级标签
- 管理后台可增删改，秒级生效（发布版本号）

#### 7.4.2 结果

| 结果 | 行为 |
| --- | --- |
| `pass` | 正常分配 `msg_seq`、落库 `normal`、更新会话并推送（先发后审） |
| `block` | 直接拒绝，不落库，返回 `5xxx` 错误码 |
| `replace` | 替换为 `*` 或自定义模板后按 `pass` 流程发送（需业务允许） |
| `pending` | 先审后发：仅落库为 `status=pending`（**暂不分配 `msg_seq`**、不更新会话摘要与未读、不对接收方推送，避免 `seq` 空洞与乱序）；等异步审核通过后再分配 `msg_seq`、转 `normal`、更新会话未读、投递 `im.msg.push` 并触发 `AfterSendMsg` 回调；若审核拒绝则标记 `rejected` 并仅通知发送方 |

首期建议：文本命中走 `block`；富媒体默认采用 `pass`（先发后审 + 违规撤回），仅高合规租户显式开启 `pending`（先审后发）。

### 7.5 异步审核

#### 7.5.1 Worker 流程

1. 消费 `im.msg.audit`
2. 按 `msg_type` 下载 OSS 对象或取文本
3. 调用 `ModerationAdapter.Check(content)`
4. 写 `moderation_hits`
5. 执行处置与回调

#### 7.5.2 Adapter 接口

```text
interface ModerationAdapter {
  CheckText(ctx, text, policy) -> Decision
  CheckImage(ctx, url, policy) -> Decision
  CheckAudio(ctx, url, policy) -> Decision
  CheckVideo(ctx, url, policy) -> Decision
}

Decision { pass|review|block; labels[]; score; raw }
```

`review`：入人工审队列（管理后台），超时策略可配自动通过或拒绝。

### 7.6 处置动作

| 动作 | 实现 |
| --- | --- |
| `revoke` | 调 C2C/Group 撤回；下行 `push.*.revoke` |
| `hide` | 标记消息不可见，不发撤回提示（可配） |
| `mute_user` | 用户维或群内禁言一段时间 |
| `kick_group` | 移出群 |
| `disable_account` | 账号冻结并踢全端 |
| `notify_admins` | 管理后台告警 / 飞书通知等 |
| `callback` | `AfterModerationHit` |

处置需幂等：同一 `msg_id` 重复消费不重复加重处罚。

### 7.7 与发前回调的顺序

推荐顺序：

```text
业务校验 → 同步审核 → BeforeSendMsg 回调 → 落库 → 异步审核
```

说明：若客户回调已做审核，可通过策略关闭 IM 同步词库，避免双重误杀；异步审核仍建议保留底线。

### 7.8 管理与运营

- 词库版本管理、灰度发布
- 命中检索：按用户、群、标签、时间
- 误杀申诉：人工标记白名单样本，反哺词库
- 统计：拦截量、标签分布、处置耗时、引擎错误率

### 7.9 性能与容量

- 同步词库检查 P99 < 5ms（本地内存）
- 异步队列积压告警；可按 `sdk_app_id` 限流
- 大视频：抽帧送审，避免全量上传到审核引擎
- 直播群高扇出场景：抽检或仅审发送者频率异常流量

### 7.10 合规注意

- 审核日志含用户内容，访问需 RBAC 与脱敏展示
- 跨境部署时审核引擎与数据需同区域
- 保留期限见 [5. 数据模型与存储选型](#5-数据模型与存储选型)

---

## 8. 管理后台

对齐腾讯云 IM 控制台、REST 管理能力与 Desk 管理端，提供 Web 管理端 + Admin REST，覆盖应用配置、用户 / 群 / 消息运维、推送与审核、智能客服、数据统计。

### 8.1 角色与权限（RBAC）

| 角色 | 权限摘要 |
| --- | --- |
| 超级管理员 | 全部应用、成员与密钥 |
| 应用管理员 | 单 `sdk_app_id` 内全部运维（含 Desk 配置） |
| 运营 | 发系统消息、推送、查看统计（无密钥） |
| 审核员 | 审核队列、词库、命中记录 |
| Desk 管理员 | 技能组、机器人、知识库、质检、客服报表 |
| Desk 坐席（员工） | 工作台接待；无应用级密钥与全局配置 |
| 只读 | 查询配置与统计 |

权限点示例：`app.config.write`、`message.send`、`message.revoke`、`user.ban`、`group.dismiss`、`moderation.manage`、`secret.rotate`、`audit.log.read`、`desk.config`、`desk.agent.work`、`desk.ticket.manage`、`desk.qa.read`。

认证：企业 SSO / 账号密码 + MFA（建议）；API 使用 `AdminSig`，与终端 UserSig 分离。坐席工作台使用员工账号 Token，权限低于应用管理员。

### 8.2 功能信息架构

```text
管理后台
├── 应用管理（创建应用、密钥、回调、功能开关）
├── 用户与关系（查询资料、封禁、强制下线、好友/黑名单只读）
├── 消息运维（单发/群发、历史查询、强制撤回）
├── 群组运维（查询、转让、解散、禁言、成员管理）
├── 推送管理（证书/厂商配置、测试推送、到达统计）
├── 内容审核（策略、词库、人审队列、命中检索）
├── 音视频（进行中房间、强制解散、通话记录）
├── 智能客服 Desk（技能组、坐席、机器人、知识库、工单、质检）
├── 数据统计（DAU、消息量、群数、推送、审核、客服 KPI）
└── 系统（成员角色、操作审计、告警订阅）
```

坐席日常接待使用独立「坐席工作台」入口，与运维型管理后台分离（可同域不同路由）。详见 [11. 智能客服 Desk](#11-智能客服-desk)。

### 8.3 应用管理

| 配置项 | 说明 |
| --- | --- |
| SDKAppID / Secret | 密钥展示脱敏；支持轮换 |
| 消息保留天数 | 写入存储 TTL 策略 |
| 多端登录策略 | 见 Auth 模块 |
| 回调 URL 与事件订阅 | 验签密钥、超时、失败策略 |
| 功能开关 | 好友验证、已读回执、漫游、通话、审核、Desk |
| 接入地址列表 | 下发给客户端的多 VIP / 域名 |

### 8.4 用户与消息运维

#### 用户

- 按 UserID / 昵称查询
- 导入账号、失效登录、封禁 / 解封
- 查看在线设备与强制踢下线
- 查看最近会话摘要（需权限，内容脱敏可配）

#### 消息

- 管理员单发 / 批量发（对接 Admin REST）
- 按会话查询历史、导出（审计）
- 强制撤回（超普通撤回时限）
- 系统通知消息模板

### 8.5 群组运维

- 群资料与成员分页
- 转让群主、设置管理员
- 全员禁言、单人禁言
- 解散群、批量拉人 / 踢人
- 直播群在线人数只读监控

### 8.6 推送与音视频

#### 推送

- 上传 APNs 证书 / 各厂商密钥
- 设备 Token 查询与解绑
- 发送测试推送
- 到达率、点击率报表（依赖回执）

#### 音视频

- 进行中 call / room 列表
- 强制 hangup / close room
- 通话详单（信令侧，无媒体内容）

### 8.7 内容审核工作台

- 策略编辑与发布
- 词库导入导出、版本对比
- 人审队列：通过 / 拒绝 / 加白
- 命中详情与关联消息跳转
- 误杀统计

### 8.8 智能客服 Desk 管理

| 能力 | 说明 |
| --- | --- |
| 技能组与排班 | 组内坐席、服务时间、溢出策略 |
| 坐席账号 | 绑定员工 UserID、并发上限、状态监控 |
| 机器人 | 欢迎语、FAQ、转人工规则、LLM / RAG 开关 |
| 知识库 | 文档导入、索引状态、效果抽检 |
| 工单 | 字段模板、流转、SLA |
| 质检 | 会话抽检、敏感词命中复盘、评分 |
| 监控大盘 | 排队数、平均首响、满意度、机器人解决率 |

### 8.9 数据统计（首期指标）

| 类别 | 指标 |
| --- | --- |
| 活跃 | DAU / MAU、登录成功率 |
| 消息 | 发送量（C2C/Group）、峰值 QPS、失败率 |
| 群 | 建群数、活跃群、直播群在线峰值 |
| 推送 | 在线投递成功、离线到达、失败原因 |
| 审核 | 拦截量、标签分布、人审时效 |
| 通话 | 呼叫量、接通率、平均振铃时长 |
| 客服 | 进线量、机器人解决率、转人工率、排队时长、首响、CSAT |

展示：今日实时 + 近 7 / 30 天趋势。底层可从 Prometheus 指标与 MySQL 统计汇总任务出数。

### 8.10 操作审计

所有写操作记审计日志：

```json
{
  "operator": "admin@corp.com",
  "sdk_app_id": "10001",
  "action": "message.revoke",
  "target": { "msg_id": "m_..." },
  "ip": "x.x.x.x",
  "at": "ISODate",
  "result": "ok"
}
```

保留期与导出满足内审要求；禁止审计员删除审计日志。

### 8.11 与 Admin REST 关系

```mermaid
flowchart LR
  UI[Admin_Console_UI] --> BFF[Admin_BFF]
  BFF --> REST[Admin_REST]
  AppBackend[客户业务后台] --> REST
  REST --> Biz[IM_业务服务]
```

- 控制台不直连数据库，统一走 Admin REST，保证权限与审计一致
- 客户业务后台同样调用 Admin REST，行为与控制台等价（能力受密钥权限约束）

### 8.12 非功能要求

- 管理端 HTTPS，生产关闭默认口令
- 敏感字段（密钥、Token、消息正文）按角色脱敏
- 危险操作二次确认（解散群、封号、密钥轮换）
- 支持多环境（dev / staging / prod）切换，防止误操作生产

---

## 9. 可观测性与运维

参考腾讯云 IM 私有化常见运维栈：Prometheus 监控、EFK/ELK 日志、Jaeger/OpenTelemetry 链路追踪，保证自建 IM 可交付、可排障、可扩容。

### 9.1 可观测三大支柱

```mermaid
flowchart TB
  Svcs[Conn_Biz_Workers] --> Metrics[Prometheus]
  Svcs --> Logs[Filebeat_or_FluentBit]
  Svcs --> Traces[OTel_SDK]
  Metrics --> Grafana
  Logs --> ES[Elasticsearch]
  ES --> Kibana
  Traces --> Jaeger_or_Tempo
```

| 支柱 | 选型 | 用途 |
| --- | --- | --- |
| Metrics | Prometheus + Grafana | QPS、延迟、错误、饱和度 |
| Logs | ELK / EFK | 排障、审计、关键词检索 |
| Traces | OpenTelemetry + Jaeger/Tempo | 跨 Conn → 业务 → MQ → Push 全链路 |

每个请求携带 `trace_id` / `req_id`，日志与指标 exemplars 可互跳。

### 9.2 核心黄金指标（黄金信号）

#### 9.2.1 接入层 Conn

- `im_conn_online`：在线连接数（按 node）
- `im_conn_login_success_total` / `fail_total`
- `im_conn_heartbeat_timeout_total`
- `im_conn_inbound_qps` / `outbound_qps`
- `im_conn_send_queue_length`

#### 9.2.2 消息路径

- `im_c2c_send_total{result}`
- `im_group_send_total{group_type,result}`
- `im_msg_send_latency_ms`（P50/P95/P99）
- `im_msg_persist_fail_total`
- `im_idempotent_hit_total`

#### 9.2.3 推送

- `im_push_online_success_total`
- `im_push_offline_total{vendor,result}`
- `im_push_route_miss_total`（找不到在线路由）

#### 9.2.4 审核 / 回调 / 信令

- `im_moderation_sync_block_total`
- `im_moderation_async_lag_seconds`
- `im_callback_latency_ms` / `im_callback_fail_total`
- `im_av_invite_total{result}` / `im_av_answer_latency_ms`

#### 9.2.5 Desk 智能客服

- `im_desk_session_total{state}`
- `im_desk_queue_length{skill_group}`
- `im_desk_first_response_ms`
- `im_desk_bot_latency_ms` / `im_desk_bot_fail_total`
- `im_desk_transfer_total` / `im_desk_csat_score`

#### 9.2.6 基础设施

- Redis / MySQL / MQ 连接池、复制延迟、磁盘、消费堆积
- 对象存储上传失败率

### 9.3 告警建议

| 级别 | 条件示例 | 动作 |
| --- | --- | --- |
| P0 | 登录成功率 < 95% 持续 3m；消息发送 P99 > 2s；MQ 堆积超阈值 | 值班电话 |
| P1 | 离线推送失败率升高；审核 Worker 停滞；某机房 Conn 全挂；Desk 排队超时大面积 | 即时响应 |
| P2 | 单节点连接数不均；回调失败率 > 5%；Bot / LLM 错误率升高 | 工单 |
| P3 | 磁盘将满；证书即将过期 | 计划处理 |

告警需带 `sdk_app_id` / 机房 / 服务名标签，避免噪音。

### 9.4 日志规范

```json
{
  "ts": "2026-11-30T08:00:00Z",
  "level": "info",
  "service": "c2c",
  "trace_id": "...",
  "sdk_app_id": "10001",
  "user_id": "u_1001",
  "cmd": "c2c.send",
  "code": 0,
  "latency_ms": 12,
  "msg": "send ok"
}
```

- 禁止打全量消息正文到 info；调试需采样与脱敏
- 接入层记录建连 / 断连 / 踢下线原因
- 管理操作走独立 audit 索引

### 9.5 容量规划方法（不绑具体 DAU）

以「连接数、消息 QPS、存储增长」三维估算：

```text
在线连接 ≈ DAU × 平均在线时长占比 × 多端系数
消息 QPS 峰值 ≈ DAU × 人均日消息 × 峰值系数 / 86400
存储日增 ≈ 日消息量 × 平均消息体积（含索引放大）
```

#### 经验拆分

| 组件 | 扩容触发 |
| --- | --- |
| Conn Gateway | 单机连接数或 CPU > 阈值（如 5万连接 / 70% CPU） |
| C2C / Group | 发送 P99 与 CPU；Group 扇出滞后 |
| Redis | 内存使用与热点 key；未读大 key 需拆分 |
| MySQL | 磁盘与 IOPS；按 `sdk_app_id + 会话/群` 分库分表或按月分区 |
| MQ | 消费滞后；按 topic 扩 consumer |

压测基线项：登录风暴、单聊洪水、万人群消息、直播群弹幕、审核堆积、断网重连风暴。

### 9.6 发布与配置

- 配置中心（Nacos/Consul）：功能开关、审核策略版本、接入地址
- 发布：滚动更新；Conn 先摘流量再停心跳（Docker/K8s 与单独部署同一流程）
- 单独部署：二进制替换 + systemd/Supervisor reload；保留上一版本可回滚
- 兼容：协议 `ver` 字段支持双版本共存
- 回滚：镜像或二进制版本 + 配置版本一并回滚

### 9.7 高可用与容灾

| 级别 | 措施 |
| --- | --- |
| 进程 | 多副本、健康检查、自动拉起 |
| 机房内 | Redis 哨兵/集群、MySQL 主从/MGR 高可用、MQ 多 Broker |
| 跨机房 | 接入多地址；数据 active-standby；故障切换演练 |
| 依赖降级 | 回调超时跳过（可配）；审核异步化；离线推送失败入重试队列 |

定期演练：杀 Conn 节点、主库切换、MQ 断连、对象存储不可用。

### 9.8 安全运维

- 密钥与推送证书存密钥管理，定期轮换
- 网络分区：业务内网、可观测、出网回调分安全组
- 漏洞与依赖扫描纳入 CI
- License / 配额（若商业化）与超限熔断

### 9.9 排障手册（摘要）

| 现象 | 排查路径 |
| --- | --- |
| 收不到消息 | Presence 路由 → Push 日志 → 对方未读 → 是否被审核撤回 |
| 登录失败 | UserSig 过期 / 时钟差 → 多端踢逻辑 → 接入 TLS |
| 群消息慢 | 扇出堆积 → 群人数 → 消费者扩容 |
| 通话无振铃 | 信令 push 是否到达 → 离线推送权限 → 媒体 Token 是否成功 |
| 回调风暴 | 事件订阅是否过宽 → 失败重试放大 → 熔断 |
| 客服排队不分配 | 坐席 presence → 技能组配置 → route 消费者堆积 → 并发上限 |
| 机器人不回复 | `im.desk.bot` 堆积 → LLM Adapter 超时 → 知识库索引状态 |

---

## 10. 分阶段实施与技术选型

本路线按「先打通、再拆分、再增强、最后多活」演进，不绑定具体 DAU。每一阶段均有可验收交付物。

### 10.1 技术选型（默认方案）

| 领域 | 默认选型 | 备选 | 说明 |
| --- | --- | --- | --- |
| 语言 | Go | — | 全部后端服务统一 Go（Conn、业务、Admin、Desk、Worker） |
| 长连接 | WebSocket / TLS | TCP 私有协议 | 移动端可双通道 |
| 编码 | JSON（联调）→ Protobuf | — | 生产建议 Protobuf |
| 持久化 | MySQL 8.0 主从 / MGR | TiDB / PostgreSQL / MongoDB | 关系事务与 JSON 列兼顾消息与元数据 |
| 缓存 | Redis Cluster / Sentinel | — | 路由、未读、限流 |
| MQ | RocketMQ | Kafka | 私有化运维友好可选 RocketMQ |
| OSS | MinIO / 云厂商 S3 | 企业已有 S3 | Media Proxy 适配 |
| 服务发现 | Consul / Nacos | K8s DNS | 与配置中心合一更佳 |
| 部署 | Docker（Compose / K8s）与单独部署双模 | 混部 | 同一套 Go 产物；Compose 联调，二进制+systemd 亦可；生产可选 K8s 或裸机集群 |
| 可观测 | Prometheus / Grafana / EFK / OTel | — | 见 [9. 可观测性与运维](#9-可观测性与运维) |
| 媒体 | 第三方 RTC 或 LiveKit | 自建 SFU（后期） | 仅 Adapter 对接 |
| 审核 | 本地词库 + 第三方云审核 | 自研模型 | Adapter 可插拔 |
| Desk LLM | 外部大模型 API | 私有化推理服务 | LLM Adapter |
| Desk 知识库 | pgvector / Milvus | 云厂商向量库 | RAG 检索 |

### 10.2 Phase 0：单机打通（约 2–4 周）

#### 目标

在一台机器上跑通最小闭环，验证协议与数据模型。

#### 范围

- Conn Gateway + Auth（UserSig）
- C2C 发送 / 漫游 / 撤回
- 一种基础群（Work）发送与成员管理
- 简单会话列表与未读（可先 MySQL）
- Admin REST：导入账号、单发消息、查历史
- 部署：Docker Compose，或本机 Go 二进制 + systemd/脚本；MySQL + Redis +（可选 MQ 进程内替代）

#### 非目标

- 离线推送、审核、音视频、大群、Desk、多机房

#### 验收

1. 两客户端互相收发文本与图片（预签名上传可用 MinIO）
2. 杀进程重启后漫游仍在
3. Admin REST 可代发消息
4. 基础监控：连接数、发送 QPS 面板

### 10.3 Phase 1：服务拆分与生产雏形（约 4–8 周）

#### 目标

模块化部署，具备私有化小流量试运行能力。

#### 范围

- 拆分：Conn、Auth、C2C、Group、Profile/Relation、Conversation/Unread、Presence、Push、Admin
- Redis 集群化未读与在线路由
- MQ 承接推送与回调
- 关系链：好友申请、黑名单拦截
- 离线推送对接至少 1 个移动端通道（如 APNs 或 FCM）+ 1 个国内厂商（可按市场选）
- 对象存储代理完善
- 回调：Before/AfterSendMsg

#### 验收

1. 多副本 Conn 滚动升级不断连（允许短闪断）
2. 用户离线后上线能拉齐消息；离线通知可达
3. 黑名单生效；好友流程完整
4. 回调超时与重试符合约定
5. 压测报告：单机房目标 QPS 与连接水位

### 10.4 Phase 2：增强能力（约 6–10 周）

#### 目标

对齐方案承诺的「审核 + 音视频信令 + 管理后台 UI + 多群类型」。

#### 范围

- 群类型补齐：Public / Meeting / AVChatRoom；Community 可先做简化版
- 大群扇出优化与直播群广播频道
- 内容审核全链路（同步词库 + 异步多媒体 + 人审）
- AV Signaling + MediaAdapter（接通 1v1 视频与基础房间）
- 管理后台 Web：应用配置、用户/群/消息、审核台、统计首期
- 已读回执、会话置顶/免打扰、自定义消息
- 可观测完善：全链路 trace、告警规则、排障手册

#### 验收

1. 五类群中至少 4 类行为符合 [1. 业务能力映射](#1-业务能力映射) 矩阵
2. 违规文本被同步拦截；违规图片发送后被撤回
3. 两端完成视频呼叫（媒体走外部），断网超时正确结束
4. 运营人员可在管理后台完成发消息、撤回、封禁、改审核词库
5. Grafana 可定位「发送→推送」慢在哪一跳

### 10.5 Phase 3：多机房、Desk 与运营级能力（持续）

#### 目标

通用可扩展架构的多活/热备、运营推送，以及对齐腾讯云 Desk 的智能客服。

#### 范围

- 接入多地址就近探测与故障切换
- 数据层跨机房热备与切换演练
- 全员 / 标签推送（独立 topic 与限流）
- Community 话题 / 分组（若业务需要）
- 快慢通道与超大群两级合并推送
- **Desk 智能客服**：用户端 UIKit、坐席工作台、管理端；Bot（FAQ → RAG/LLM）；技能组路由；工单与评价；客服 KPI
- 容量基线自动化、定期混沌演练
- SDK 多端（Android / iOS / Web / 小程序）API 稳定与兼容策略

Desk 可在 Phase 2 末预研（会话模型 + 人工接待 MVP），Phase 3 交付机器人与完整三端。详见 [11. 智能客服 Desk](#11-智能客服-desk)。

#### 验收

1. 单机房宕机演练：接入切换 < 约定时间，数据 RPO/RTO 达标
2. 运营推送不影响点对点聊天延迟
3. 文档化的容量模型与扩容 runbook
4. 用户可完成「机器人咨询 → 转人工 → 评价」；坐席可在工作台接待；管理端可配置技能组与知识库
5. 与腾讯云能力映射表逐项打勾（完整媒体 SFU 自建除外）

### 10.6 团队与里程碑依赖

```mermaid
flowchart LR
  P0[Phase0_协议与单聊] --> P1[Phase1_拆分与推送]
  P1 --> P2A[Phase2_审核与后台]
  P1 --> P2B[Phase2_音视频信令]
  P1 --> P2C[Phase2_大群]
  P2A --> P3A[Phase3_多机房]
  P2B --> P3A
  P2C --> P3A
  P2A --> P3B[Phase3_Desk客服]
  P1 --> P3B
```

建议角色：接入 / 消息、群与关系链、推送、音视频信令、审核、Desk（机器人 + 路由 + 工作台）、前端管理台、运维各至少有明确 Owner。

### 10.7 风险与缓解

| 风险 | 缓解 |
| --- | --- |
| 过早追求协议 100% 兼容腾讯云 | Phase 0/1 锁定核心 API；兼容层后置 |
| 大群扇出拖垮 MQ | 群类型分流；直播群读扩散；限流 |
| 审核误杀 | 分级标签、人审、白名单、失败策略可配 |
| 媒体与信令状态不一致 | MediaAdapter 超时补偿；以 IM 状态机为准结束通话 |
| 多机房数据冲突 | 先热备不双写；切换演练成熟后再考虑多活 |
| Desk 与 IM 模型耦合过深 | 客服状态独立域；消息复用 C2C，不改通用消息表语义 |
| LLM 成本与幻觉 | FAQ 优先；RAG 限定语料；敏感意图强制转人工；预算限流 |

### 10.8 文档维护

- 架构变更同步更新 `docs/architecture/` 及本整合文档
- 接口变更更新 [4. 协议与 API 约定](#4-协议与-api-约定) 并升 `ver`
- 每阶段结束更新能力映射验收表（基于 [1. 业务能力映射](#1-业务能力映射)）

### 10.9 下一步（工程落地时）

架构方案完成后，工程仓库建议目录：

```text
cmd/                 # 各服务入口
internal/            # 领域实现
api/                 # protobuf / OpenAPI
deploy/compose/      # Docker Compose（联调 / 小流量）
deploy/k8s/          # Kubernetes 清单（可选）
deploy/systemd/      # 单独部署：unit 示例、安装脚本
docs/architecture/   # 分章架构文档集
```

具体编码实现按垂直切片推进，详见 [12. 实现切片清单](#12-实现切片清单)（S0–S16）。建议从 S0 → S1 → S2 开始。

---

## 11. 智能客服 Desk

对齐腾讯云 [即时通信 IM 开发指引](https://cloud.tencent.com/document/product/269/105570) 中的 **Desk 智能客服**：基于生成式 AI 的一站式在线客服，提供三端（用户端、坐席工作台、管理端）、四类角色（用户、员工、管理员、超级管理员）、两大能力（智能机器人、人工客服）。

自建原则：**复用 IM 消息 / 会话 / 推送 / 审核**，Desk 域只承载客服业务状态；**不自研大模型训练**，通过 LLM Adapter 对接外部模型。

### 11.1 能力范围

| 能力 | 说明 |
| --- | --- |
| 用户端 | App / Web / 小程序等；发起咨询、机器人对话、转人工、评价；可提供含 UI 组件 |
| 坐席工作台 | 排队列表、会话接待、快捷回复、内部备注、转接、置忙置闲 |
| 管理端 | 技能组、排班、坐席、机器人策略、知识库、工单字段、质检与报表 |
| 智能机器人 | 欢迎语、FAQ、多轮流程、RAG + LLM；可配置转人工规则 |
| 人工客服 | 技能组路由、排队、超时升级、溢出、工单闭环 |
| 接入方式 | 「配置即用」管理端开箱；或用户端 UIKit 少量开发嵌入业务 App |

### 11.2 逻辑架构

```mermaid
flowchart TB
  subgraph clients [Clients]
    User[Desk_User_Client]
    Agent[Agent_Workbench]
    Admin[Desk_Admin]
  end

  subgraph im [IM_Core]
    Conn[Conn_Gateway]
    C2C[C2C_Chat]
    Conv[Conversation]
    Push[Push]
    Audit[Moderation]
  end

  subgraph desk [Desk_Domain]
    Session[Session_Service]
    Bot[Bot_Service]
    Route[Routing_Service]
    Ticket[Ticket_Service]
    KB[Knowledge_Indexer]
  end

  subgraph external [External]
    LLM[LLM_API]
    Vec[(Vector_Store)]
  end

  User --> Conn
  Agent --> Session
  Admin --> Session
  Admin --> Bot
  Admin --> KB
  Conn --> Session
  Session --> C2C
  Session --> Bot
  Session --> Route
  Bot --> LLM
  Bot --> Vec
  KB --> Vec
  C2C --> Push
  C2C --> Audit
  Route --> Ticket
```

### 11.3 角色模型

| 角色 | 端 | 典型权限 |
| --- | --- | --- |
| 用户 | 用户端 | 发起 / 结束会话、评价；不能看内部备注 |
| 员工（坐席） | 工作台 | 接待分配给自己的会话、转接、建工单 |
| 管理员 | 管理端 | 技能组、知识库、机器人、质检、报表 |
| 超级管理员 | 管理端 | 跨应用、成员与密钥级配置 |

员工账号与 IM `user_id` 绑定；为避免机器人转人工或坐席转接时在用户端裂变出多个聊天会话及丢失上下文，用户侧始终面对**稳定的虚拟客服服务号**（如按应用或技能组固定的 `im_peer_id = desk_svc_support`）。机器人回复与坐席回复均由 Desk 服务端以该服务号身份代发 C2C，并在消息扩展字段中标记 `session_id` 与真实 `agent_id` / `bot_id`；新接管坐席可直接拉取该会话完整历史记录。

### 11.4 会话状态机

```text
created → bot_serving → queuing → agent_serving → closed
                ↘ closed（用户取消 / 超时）
                         ↘ closed
```

| 状态 | 行为 |
| --- | --- |
| `bot_serving` | 用户消息进 Bot；回复经 C2C 以机器人身份下发 |
| `queuing` | 进入技能组队列；周期性 `push.desk.session` 通知位次 |
| `agent_serving` | 坐席收发；可转接其他技能组 / 坐席 |
| `closed` | 触发评价；可自动或手动生成工单摘要 |

### 11.5 关键时序

#### 11.5.1 机器人优先，再转人工

```mermaid
sequenceDiagram
  participant U as User
  participant D as Desk_Session
  participant B as Bot
  participant C as C2C
  participant R as Routing
  participant A as Agent

  U->>D: desk.session.start
  D->>C: 绑定客服会话与固定虚拟客服号 im_peer
  D-->>U: session_id, im_peer_id
  U->>C: 用户消息（to = im_peer_id）
  C->>D: 通过通用 MQ 事件流消费客服消息
  D->>B: 生成回复
  B-->>D: answer / transfer_hint
  D->>C: 以 im_peer 身份代发机器人回复（extra.bot_id）
  U->>D: desk.transfer.human
  D->>R: enqueue(skill_group)
  R-->>U: push 排队中
  R->>A: 分配坐席（不切换 im_peer_id）
  A->>D: 坐席工作台回复
  D->>C: 以同一 im_peer 身份代发（extra.agent_id）
  C-->>U: 下行消息（保持单会话上下文连贯）
```

#### 11.5.2 消息路径约定

1. **传输**：所有可见聊天气泡走 C2C（用户 ↔ 固定虚拟客服服务号 `im_peer_id`），享受漫游、未读、推送、审核；转人工与坐席转接不切换 `im_peer_id`，避免用户端会话裂变，接管坐席可通过服务号会话历史查看完整上下文。
2. **控制面**：`desk.*` 命令只改 Session / Routing 状态，必要时再发 `MSG_DESK_TIPS`（如「已转接客服小王为您服务」）。
3. **事件解耦**：严禁在核心 C2C 发送路径中硬编码耦合 Desk 业务逻辑；Desk 通过订阅通用 MQ 事件（或 `AfterSendMsg` 内部事件总线）过滤目标为虚拟客服号的消息，以异步驱动 Bot 回复、排队激活与质检。

### 11.6 机器人设计

#### 11.6.1 分层策略（成本与效果）

| 层级 | 适用 | 说明 |
| --- | --- | --- |
| L1 欢迎语 / 菜单 | 必选 | 低成本引导 |
| L2 FAQ / 关键词 | 必选 | 精确匹配优先 |
| L3 流程机器人 | 可选 | 表单收集（订单号、手机号） |
| L4 RAG + LLM | 可选 | 知识库检索后生成；标注引用来源 |
| 转人工 | 必选 | 意图识别失败、用户点击、敏感投诉、坐席工作时间外留言 |

#### 11.6.2 LLM Adapter

```text
interface LLMAdapter {
  Chat(ctx, messages, tools) -> (reply, usage, err)
}

interface Retriever {
  Search(ctx, appId, botId, query, topK) -> []Chunk
}
```

- 超时（如 8s）降级为「正在转人工」或固定话术
- Token 用量按 `sdk_app_id` 计量与限流
- 提示词与系统人设在管理端配置，版本化发布

### 11.7 路由与排队

| 策略 | 说明 |
| --- | --- |
| 技能组 | 按业务线（售后、物流）分流 |
| 最少会话 | 优先分配给当前并发最低的就绪坐席 |
| 熟悉度 | 可选：同一用户优先上次坐席 |
| 超时升级 | 排队超过 N 秒通知管理员或扩容组 |
| 非工作时间 | 留言入库，工作时间回拨 / 会话唤醒 |
| 溢出 | 组满后溢出到默认组或机器人继续安抚 |

坐席状态：`ready` / `busy` / `offline`；达到 `max_concurrent` 不再分配。

### 11.8 工单与质检

- 会话结束可自动生成工单草稿（主题、摘要可由 LLM 辅助，需坐席确认）
- 工单状态：`open` → `pending` → `resolved` → `closed`
- 质检：抽检会话、审核命中关联、评分表；结果仅管理端可见
- 内部备注：不下发用户端，存 `desk_session_notes`

### 11.9 三端交付形态

| 端 | 形态 | 依赖 |
| --- | --- | --- |
| 用户端 | 含 UI 组件（类 Desk UIKit）或无 UI SDK 命令 | IM SDK 登录 |
| 坐席工作台 | Web SPA | Desk REST + IM 登录收推送 |
| 管理端 | 可并入 [8. 管理后台](#8-管理后台) 的 Desk 菜单 | Admin / Desk Admin API |

「免开发」路径：管理端生成 H5 访客链接 / 嵌入脚本，访客匿名换临时 UserSig 后进入 Desk。

### 11.10 与核心 IM 的边界

| 属于 IM | 属于 Desk |
| --- | --- |
| 长连接、C2C 存储、未读、推送、审核 | 会话状态机、技能组、排队、Bot、工单、质检、知识库 |
| 通用 Admin 发消息 | 客服 KPI、排班、机器人策略 |

禁止将技能组、工单字段塞进通用 `groups` / `profiles` 模型；通过 `sdk_app_id` + Desk 独立表隔离。

### 11.11 安全与合规

1. 坐席不可导出超量历史；操作进审计日志
2. 访客临时账号短 TTL；结束后可匿名化
3. LLM 出站内容可走审核；工单中的个人信息脱敏展示
4. 知识库文档权限按应用隔离，防止跨租户检索

### 11.12 指标与验收

| 指标 | 目标含义 |
| --- | --- |
| 机器人解决率 | 未转人工且用户结束的占比 |
| 转人工率 / 排队 P95 | 运力是否不足 |
| 人工首响时长 | 坐席体验 |
| CSAT | 满意度 |
| Bot 延迟 P95 | LLM / RAG 体验 |

**阶段验收建议**（挂在 Phase 3，可提前 MVP）：

1. 用户完成「进线 → 机器人回答 FAQ → 转人工 → 评价」
2. 坐席工作台可见排队并成功接待
3. 管理端可配置技能组、导入知识文档并生效
4. Desk 回调 `SessionStarted` / `TransferredToAgent` / `SessionClosed` 可达业务后台
5. 客服消息同样经过内容审核策略

### 11.13 实施顺序建议

1. **MVP**：仅人工客服（会话 + 路由 + 工作台），消息复用 C2C
2. **Bot L1/L2**：欢迎语 + FAQ
3. **知识库 RAG + LLM**
4. **工单 / 质检 / 报表 / 访客免开发入口**

对应总路线见 [10. 分阶段实施与技术选型](#10-分阶段实施与技术选型) Phase 3。

---

## 12. 实现切片清单

按垂直切片逐个实现、逐个验收。每刀结束必须有可演示路径；未做能力用功能开关关闭。

总原则与阶段对应见 [10. 分阶段实施与技术选型](#10-分阶段实施与技术选型)；协议见 [4. 协议与 API 约定](#4-协议与-api-约定)；模型见 [5. 数据模型与存储选型](#5-数据模型与存储选型)。

### 12.0 用法

```text
开切片 → 定接口 → 落模型/存储 → 写服务 → 联调 → 勾验收 → 合并 → 下一刀
```

- **后端语言**：全部 Go
- **部署**：Docker 与单独部署（二进制）均可；切片不依赖必须上 K8s
- **进程策略**：S0–S7 默认**单进程多 package**（`cmd/im`）；S8 之后按需拆 `cmd/conn`、`cmd/c2c` 等
- **客户端**：可用临时 Web/CLI 调试工具；正式 SDK 可并行，但不阻塞服务端切片

### 12.1 建议仓库目录（随切片生长）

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

### 12.2 切片一览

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

可并行：S5 ∥ S6 ∥ S7（均依赖 S2）；S11 ∥ S12（依赖稳定消息通道）；S13 与 S14 可分人。

### 12.3 切片详情

#### S0 工程骨架

| 项 | 内容 |
| --- | --- |
| 目录 | `cmd/im`、`internal/config`、`internal/pkg`、`deploy/compose`、`deploy/systemd` |
| 实现 | 配置加载、日志、MySQL/Redis 连接、HTTP `/healthz`、优雅退出；Compose 与二进制两种启动说明 |
| 接口 | `GET /healthz` |
| 验收 | 进程启动成功；健康检查 200；停进程无残留脏写 |

#### S1 接入 + 登录

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/gateway`、`internal/auth`、`scripts/usersig` |
| 实现 | WebSocket 升级、帧编解码（先 JSON）、心跳、UserSig HMAC 校验、多端踢（先 `kick_same_platform`）、在线路由写入 Redis |
| 接口 | `auth.login`、`auth.logout`、`auth.kick_ack`；ping/pong |
| 数据 | Redis `online:*`、`sess:*` |
| 验收 | 两客户端 login 成功；同平台二次登录踢旧；断线心跳超时清理路由 |

#### S2 单聊文本

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/c2c` |
| 实现 | 发送校验 → 分配 seq → 落 MySQL → 在线 push；`client_msg_id` 去重 |
| 接口 | `c2c.send`、`push.c2c.msg` |
| 数据 | `c2c_messages`；Redis `idem:*` |
| 验收 | A↔B 互发文本；重复 `client_msg_id` 不双插；接收方在线必达 |

#### S3 漫游 / 撤回 / 已读

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/c2c`（扩展） |
| 实现 | 按 `conv_key + msg_seq` 拉取；时限撤回；已读 seq 回执 |
| 接口 | `c2c.roam`、`c2c.revoke`、`c2c.read`、`push.c2c.revoke`、`push.c2c.read` |
| 验收 | 重启后漫游一致；撤回后双方可见；已读回执可达对端 |

#### S4 会话 + 未读

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/conversation` |
| 实现 | 发消息更新会话序；未读 +1 / 已读清零；会话列表分页 |
| 接口 | `conv.list`、`conv.read`、`conv.pin`、`conv.mute`、`conv.delete`、`push.conv.update` |
| 数据 | Redis `unread:*`；可选 MySQL `conversations` |
| 验收 | 列表顺序正确；未读与清零正确；多端登录时未读通知（有则测） |

#### S5 富媒体

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/media` |
| 实现 | 预签名上传、finish 校验、消息类型 image/sound/video/file |
| 接口 | `media.prepare`、`media.finish`；`c2c.send` 扩展类型 |
| 数据 | S3/MinIO 对象；消息 content 元数据 |
| 验收 | 上传图片并发送；对端可打开 URL |

#### S6 基础群 Work

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/group` |
| 实现 | 创建/邀请/退群；群消息；成员与禁言基础校验；小群写扩散推送 |
| 接口 | `group.create`、`group.invite`、`group.quit`、`group.send`、`group.member.list`、`push.group.*` |
| 数据 | `groups`、`group_members`、`group_messages` |
| 验收 | 三人建群互通；非成员发送失败 |

#### S7 Admin REST + 回调基础

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/admin`、`internal/callback`、`api/openapi` |
| 实现 | AdminSig（含 Method/Path/Body 摘要、时间戳与 Nonce 防重放）；导入账号与失效吊销（`auth:invalid_before`）；代发 C2C；查历史；`BeforeSendMsg` 同步回调钩子 |
| 接口 | `POST /v1/admin/accounts/import`、`POST /v1/admin/accounts/invalidate`、`POST /v1/admin/messages/c2c`、`GET /v1/admin/messages/c2c`、`PUT /v1/admin/apps/{sdk_app_id}/callback` |
| 验收 | 无长连接客户端时，REST 代发成功并被在线用户收到；失效账号后旧 UserSig 无法重连；发前回调可放行/拒绝/替换 |

#### S8 关系链

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/profile` |
| 实现 | 资料读写；好友申请（独立 `friend_requests` 表）/同意；双向好友一致性；黑名单拦截 C2C |
| 接口 | `profile.*`、`friend.*`、`blacklist.*` |
| 数据 | `profiles`、`relations`、`friend_requests` |
| 验收 | 黑名单双方发消息失败；被拒后可重新发起好友申请；好友列表正确 |

#### S9 服务拆分 + Presence + 推送与回调 Worker

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/presence`、`internal/push`、`internal/callback`、`cmd/conn`、`cmd/worker` |
| 实现 | 接入层与业务层内部 gRPC 拆分（服务发现注册 `node_id`、跨节点 `RoutePush` / `Kick`）；自定义状态（`presence:*` 与 `online:*` 职责分离）；MQ 承接 `im.msg.push`（含发送方多端回显与离线厂商通知）与 `im.callback`（`AfterSendMsg` 等异步重试与 DLQ）；断网重连 `sync.pull` 增量同步；客户端 `push.token.register` / `unregister`（按 `(sdk_app_id, vendor, token)` 防串推） |
| 接口 | `presence.set/query`、`sync.pull`、`push.token.register/unregister`；内部 gRPC `RoutePush`/`Kick`；MQ `im.msg.push`、`im.callback` |
| 验收 | 多副本 Conn 跨节点互踢与推送成功；用户假在线/离线后上线可通过 `sync.pull` 补齐消息；配置通道时能收到离线通知；异步回调按指数退避重试并入 DLQ |

#### S10 群类型扩展

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/group`（扩展） |
| 实现 | Public 审批；Meeting 可看入群前历史；AVChatRoom 弱持久化 + 订阅广播 |
| 接口 | `group.apply`、`group.approve`；群类型字段 |
| 验收 | 对照 [1. 业务能力映射](#1-业务能力映射) 群行为矩阵至少 4 类 |

#### S11 内容审核

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/moderation`、`cmd/worker` |
| 实现 | 同步敏感词（exact/fuzzy、block/replace）；异步多媒体（LocalAdapter + MQ `im.msg.audit`）；违规强制撤回；Admin 策略/词库/命中 API |
| 接口 | 发送路径嵌入（C2C/Group）；`POST /v1/admin/moderation/strategies|words`、`GET /v1/admin/moderation/hits`；MQ `im.msg.audit` |
| 验收 | 命中词返回 `5001`；富媒体 URL 含 `__audit_block__` 时异步撤回并下行 `push.*.revoke` |

#### S12 音视频信令

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/avsignal` |
| 实现 | 通话状态机；MediaAdapter mock 或对接一路第三方 RTC |
| 接口 | `av.invite/accept/reject/cancel/hangup`、`push.av.*`；可选 `room.*` |
| 验收 | 两端信令走完；能用外部 Token 进媒体房（或 mock 通过） |

#### S13 管理后台 UI

| 项 | 内容 |
| --- | --- |
| 目录 | 独立前端仓库或 `web/admin`（非 Go 后端） |
| 实现 | 登录、应用配置、用户/消息/群运维、审核台、基础统计 |
| 依赖 | S7、S11 API |
| 验收 | 运营可完成代发、撤回、封禁、改词库 |

#### S14 Desk 人工 MVP

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/desk`、`cmd/desk`（可选）、坐席 Web |
| 实现 | 会话状态机（跳过 Bot 或 Bot 直接转人工）；技能组排队；坐席回复走 C2C |
| 接口 | `desk.session.start/close`、`desk.transfer.human`、`/v1/desk/*` |
| 数据 | `desk_sessions`、`desk_agents`；Redis 排队键 |
| 验收 | 用户进线 → 排队 → 坐席接待 → 结束评价 |

#### S15 Desk Bot

| 项 | 内容 |
| --- | --- |
| 目录 | `internal/desk`（bot）、知识库索引任务 |
| 实现 | 欢迎语 + FAQ；再接 RAG/LLM Adapter；转人工规则 |
| 接口 | Bot 配置 REST；MQ `im.desk.bot` |
| 验收 | FAQ 能答；失败或点击可转人工（回到 S14 路径） |
| 子进度 | **S15 已完成（L1/L2）**：欢迎语 + FAQ/知识库关键词 + 转人工规则 + `im.desk.bot`；RAG/LLM 后续 |

#### S16 多机房 / 运营推送

| 项 | 内容 |
| --- | --- |
| 目录 | `deploy/`、`internal/push` campaign |
| 实现 | 多接入地址；数据热备切换演练；全员/标签推送独立 topic |
| 验收 | 机房演练达标；运营推送不影响点对点延迟基线 |

### 12.4 每刀完成定义（DoD）

1. 代码可编译；Docker 与二进制至少一种可启动
2. 本切片接口有最小联调方式（脚本或测试客户端）
3. 验收表全部勾选
4. 关键路径有日志 / metrics（至少计数器）
5. [4. 协议与 API 约定](#4-协议与-api-约定) / [5. 数据模型与存储选型](#5-数据模型与存储选型) 若有变更已同步
6. 功能开关默认不影响未完成模块

### 12.5 当前建议起点

**立即开做：S0 → S1 → S2。**

完成 S2 后即具备「可聊天」的最小 IM，再按人力在 S3–S7 中串行或并行推进。

### 12.6 验收总表（可复制到 Issue）

```text
[x] S0 骨架 /healthz
[x] S1 登录 / 踢下线
[x] S2 单聊文本
[ ] S3 漫游撤回已读
[ ] S4 会话未读
[ ] S5 富媒体
[ ] S6 Work 群
[ ] S7 Admin REST + 回调基础
[ ] S8 关系链
[x] S9 服务拆分 / Presence / 推送与回调 Worker
[ ] S10 多群类型
[x] S11 审核（同步敏感词 / 异步多媒体撤回 / Admin 词库与命中）
[ ] S12 音视频信令
[ ] S13 管理后台 UI
[ ] S14 Desk 人工
[x] S15 Desk Bot
[x] S16 多机房 / 运营推送（标签与全员 Campaign + im.push.campaign + 接入地址发现；跨机房热备实操后续）
```
