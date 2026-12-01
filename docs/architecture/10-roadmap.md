# 10 分阶段实施与技术选型

本路线按「先打通、再拆分、再增强、最后多活」演进，不绑定具体 DAU。每一阶段均有可验收交付物。

## 1. 技术选型（默认方案）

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
| 可观测 | Prometheus / Grafana / EFK / OTel | — | 见 09 文档 |
| 媒体 | 第三方 RTC 或 LiveKit | 自建 SFU（后期） | 仅 Adapter 对接 |
| 审核 | 本地词库 + 第三方云审核 | 自研模型 | Adapter 可插拔 |
| Desk LLM | 外部大模型 API | 私有化推理服务 | LLM Adapter |
| Desk 知识库 | pgvector / Milvus | 云厂商向量库 | RAG 检索 |

## 2. Phase 0：单机打通（约 2–4 周）

### 目标

在一台机器上跑通最小闭环，验证协议与数据模型。

### 范围

- Conn Gateway + Auth（UserSig）
- C2C 发送 / 漫游 / 撤回
- 一种基础群（Work）发送与成员管理
- 简单会话列表与未读（可先 MySQL）
- Admin REST：导入账号、单发消息、查历史
- 部署：Docker Compose，或本机 Go 二进制 + systemd/脚本；MySQL + Redis +（可选 MQ 进程内替代）

### 非目标

- 离线推送、审核、音视频、大群、Desk、多机房

### 验收

1. 两客户端互相收发文本与图片（预签名上传可用 MinIO）
2. 杀进程重启后漫游仍在
3. Admin REST 可代发消息
4. 基础监控：连接数、发送 QPS 面板

## 3. Phase 1：服务拆分与生产雏形（约 4–8 周）

### 目标

模块化部署，具备私有化小流量试运行能力。

### 范围

- 拆分：Conn、Auth、C2C、Group、Profile/Relation、Conversation/Unread、Presence、Push、Admin
- Redis 集群化未读与在线路由
- MQ 承接推送与回调
- 关系链：好友申请、黑名单拦截
- 离线推送对接至少 1 个移动端通道（如 APNs 或 FCM）+ 1 个国内厂商（可按市场选）
- 对象存储代理完善
- 回调：Before/AfterSendMsg

### 验收

1. 多副本 Conn 滚动升级不断连（允许短闪断）
2. 用户离线后上线能拉齐消息；离线通知可达
3. 黑名单生效；好友流程完整
4. 回调超时与重试符合约定
5. 压测报告：单机房目标 QPS 与连接水位

## 4. Phase 2：增强能力（约 6–10 周）

### 目标

对齐方案承诺的「审核 + 音视频信令 + 管理后台 UI + 多群类型」。

### 范围

- 群类型补齐：Public / Meeting / AVChatRoom；Community 可先做简化版
- 大群扇出优化与直播群广播频道
- 内容审核全链路（同步词库 + 异步多媒体 + 人审）
- AV Signaling + MediaAdapter（接通 1v1 视频与基础房间）
- 管理后台 Web：应用配置、用户/群/消息、审核台、统计首期
- 已读回执、会话置顶/免打扰、自定义消息
- 可观测完善：全链路 trace、告警规则、排障手册

### 验收

1. 五类群中至少 4 类行为符合 [01-overview.md](./01-overview.md) 矩阵
2. 违规文本被同步拦截；违规图片发送后被撤回
3. 两端完成视频呼叫（媒体走外部），断网超时正确结束
4. 运营人员可在管理后台完成发消息、撤回、封禁、改审核词库
5. Grafana 可定位「发送→推送」慢在哪一跳

## 5. Phase 3：多机房、Desk 与运营级能力（持续）

### 目标

通用可扩展架构的多活/热备、运营推送，以及对齐腾讯云 Desk 的智能客服。

### 范围

- 接入多地址就近探测与故障切换
- 数据层跨机房热备与切换演练
- 全员 / 标签推送（独立 topic 与限流）
- Community 话题 / 分组（若业务需要）
- 快慢通道与超大群两级合并推送
- **Desk 智能客服**：用户端 UIKit、坐席工作台、管理端；Bot（FAQ → RAG/LLM）；技能组路由；工单与评价；客服 KPI
- 容量基线自动化、定期混沌演练
- SDK 多端（Android / iOS / Web / 小程序）API 稳定与兼容策略

Desk 可在 Phase 2 末预研（会话模型 + 人工接待 MVP），Phase 3 交付机器人与完整三端。详见 [11-desk.md](./11-desk.md)。

### 验收

1. 单机房宕机演练：接入切换 < 约定时间，数据 RPO/RTO 达标
2. 运营推送不影响点对点聊天延迟
3. 文档化的容量模型与扩容 runbook
4. 用户可完成「机器人咨询 → 转人工 → 评价」；坐席可在工作台接待；管理端可配置技能组与知识库
5. 与腾讯云能力映射表逐项打勾（完整媒体 SFU 自建除外）

## 6. 团队与里程碑依赖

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

## 7. 风险与缓解

| 风险 | 缓解 |
| --- | --- |
| 过早追求协议 100% 兼容腾讯云 | Phase 0/1 锁定核心 API；兼容层后置 |
| 大群扇出拖垮 MQ | 群类型分流；直播群读扩散；限流 |
| 审核误杀 | 分级标签、人审、白名单、失败策略可配 |
| 媒体与信令状态不一致 | MediaAdapter 超时补偿；以 IM 状态机为准结束通话 |
| 多机房数据冲突 | 先热备不双写；切换演练成熟后再考虑多活 |
| Desk 与 IM 模型耦合过深 | 客服状态独立域；消息复用 C2C，不改通用消息表语义 |
| LLM 成本与幻觉 | FAQ 优先；RAG 限定语料；敏感意图强制转人工；预算限流 |

## 8. 文档维护

- 架构变更同步更新 `docs/architecture/`
- 接口变更更新 [04-protocol-api.md](./04-protocol-api.md) 并升 `ver`
- 每阶段结束更新能力映射验收表（基于 [01-overview.md](./01-overview.md)）

## 9. 下一步（工程落地时）

架构方案完成后，工程仓库建议目录：

```text
cmd/                 # 各服务入口
internal/            # 领域实现
api/                 # protobuf / OpenAPI
deploy/compose/      # Docker Compose（联调 / 小流量）
deploy/k8s/          # Kubernetes 清单（可选）
deploy/systemd/      # 单独部署：unit 示例、安装脚本
docs/architecture/   # 本文档集
```

具体编码实现按垂直切片推进，详见 [12-implementation-slices.md](./12-implementation-slices.md)（S0–S16）。建议从 S0 → S1 → S2 开始。
