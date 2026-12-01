# 02 总体架构

## 1. 逻辑架构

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

## 2. 部署拓扑

### 2.0 部署模式（双模）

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

### 2.1 Phase 0：单机验证

单主机联调：可用 **Docker Compose** 一键拉起，或 **单独部署** 本机二进制 + 本机/远程中间件。

```text
[Client] --WS/HTTPS--> [Conn + AdminAPI]
                            |
              Redis / MySQL / MQ / MinIO
```

### 2.2 Phase 1+：单机房集群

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

#### 服务间内部通信与 Conn 反向路由

- **同步 RPC 契约**：接入层（Conn / HTTP Gateway）到业务服务、以及业务服务之间的同步调用，默认采用 **gRPC + Protobuf**，通过 metadata 透传 `sdk_app_id`、`trace_id`、`req_id` 与调用超时（Deadline）；地址解析依赖服务发现（Consul / Nacos / K8s DNS）。
- **Conn 反向寻址（Push / Kick → Conn）**：每个 Conn 节点启动时向服务发现注册 `node_id -> internal_grpc_addr`（带租约心跳，失活自动摘除）。Push 与 Auth 查 `online:{app}:{user}` 拿到目标 `node_id` 与 `conn_id` 后，通过内部 gRPC 连接池定向调用该节点的 `RoutePush` / `Kick`（超大规模下亦可切换为按 `node_id` 路由的轻量定向通道）；若目标 `node_id` 不在存活列表，直接跳过并异步清理僵尸路由。

### 2.3 Phase 3：多机房热备

- **部署形态**：采用 **单机房主写 + 跨机房热备（Active-Standby）**，严禁跨机房双写同一会话，避免 `msg_seq` 冲突与 `client_msg_id` 唯一索引分叉（与 [10-roadmap.md](./10-roadmap.md) 保持一致）。
- **接入层**：SDK 配置多接入地址，并行探测，按 RTT / 可用性择优建连；故障静默重连。备机房 Conn 接入的上行写请求经内网专线回源主机房业务集群，就近下行推送由主机房经跨机房路由转发至目标 Conn 节点。
- **数据层**：Redis / MySQL 跨机房采用主从半同步 / 异步复制热备；仅主机房承载写入。主机房整体故障时按预案执行流量切换与备库提升（Promote），并记录 RPO / RTO 演练基线。
- **路由**：`online:{app}:{user}` 记录 `region_id` 与 `node_id`；跨机房推送按 `region_id + node_id` 经专线 RPC 或路由网关转发。

## 3. 关键数据流

### 3.1 单聊发送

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

### 3.2 群聊发送（中小群写扩散）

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

### 3.3 登录与在线状态

1. Client 持 UserSig 连接 Conn，提交 `user_id`、`sdk_app_id`、设备信息。
2. Auth 校验票据（含密钥版本 `kid` 与账号失效时间线）与多端策略；若存在冲突旧连接，查询 `online:{app}:{user}` 获取目标 `node_id` / `conn_id`，本地或经内部 RPC 调用对应 Conn 节点执行 `Kick` 踢下线并清理旧路由。
3. Conn 将连接路由写入 Redis `online:{app}:{user}`（field=`conn_id`，值含 `node_id`、`device_id`、`platform`、`last_hb`、`expire_at`）。
4. 活跃心跳（应用层 `ping` 与 WS 控制帧 Pong 均触发）按节流周期续期连接路由与设备会话；读取路由时结合条目级 `expire_at` 与服务发现存活节点列表过滤僵尸连接，防止多端共存时单节点宕机导致僵尸路由永不过期。
5. 心跳超时或正常断连通过原子脚本按 `conn_id` 清理路由；可选延迟离线（防抖）后再广播下线状态。

### 3.4 内容审核（摘要）

发消息路径：同步敏感词 → 落库（或 pending）→ MQ 异步送审 → 违规则撤回 / 禁言 / 回调。详见 [07-moderation.md](./07-moderation.md)。

### 3.5 音视频信令（摘要）

信令消息走 IM 通道（可作为特殊消息类型或独立信令帧）；媒体面由客户端直连外部 RTC。详见 [06-av-signaling.md](./06-av-signaling.md)。

### 3.6 智能客服 Desk（摘要）

1. 用户发起咨询 → Desk 创建客服会话（绑定 IM C2C 或专用客服会话）
2. 先走 Bot（FAQ / RAG / LLM）自动回复；命中转人工规则或用户点击转人工
3. Routing 按技能组 / 忙碌度分配坐席；坐席通过工作台收发，消息仍走 C2C + Push
4. 结束后可评价、沉淀工单与质检记录

详见 [11-desk.md](./11-desk.md)。

## 4. 横切能力

| 能力 | 实现要点 |
| --- | --- |
| 限流 | 接入层按 IP / User / App 令牌桶；业务层按接口配额 |
| 幂等 | 客户端 `client_msg_id`；Redis 快路径 + MySQL 唯一索引双层去重 |
| 安全与防重放 | 传输强制 TLS；UserSig 支持 `kid` 密钥轮换与 `issued_at` 吊销时间线；AdminSig 与第三方回调覆盖请求体摘要、时间戳与 Nonce 防重放；敏感配置存 KMS / 环境变量 |
| 多租户与键边界 | 以 `sdk_app_id` 隔离数据与配额；所有租户/业务 ID（`sdk_app_id`、`user_id`、`device_id`、`group_id`、`client_msg_id`）严禁包含 `:` 分隔符 |
| 配置 | 功能开关、按应用消息保留天数、审核策略、推送证书 |

## 5. 信任边界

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
