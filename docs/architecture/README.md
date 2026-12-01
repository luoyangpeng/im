# 自建即时通信 IM 架构方案

对照 [腾讯云即时通信 IM 开发指引](https://cloud.tencent.com/document/product/269/105570) 与产品能力，设计一套可私有化部署、可渐进扩展的自建 IM 系统架构。本文档为架构方案，不包含业务代码实现。

> 如需单文件完整版（便于整体评审或导出 PDF/Word），请参阅 [../architecture-solution.md](../architecture-solution.md)。

## 范围

### 包含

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

### 不包含（非目标）

- 自建完整媒体 SFU / MCU 集群（仅定义信令与媒体面抽象接口）
- 全球 BGP 专线级自建接入加速网络
- 自研大模型训练（Desk 通过 LLM Adapter 对接外部模型 / API）

## 规模假设

采用**通用可扩展架构**，不绑定具体 DAU。演进路径：

1. 单机验证（Docker Compose 或本机二进制）
2. 单机房服务拆分与中间件集群
3. 多机房热备与就近接入

**部署方式**：同时支持 **Docker**（Compose / Kubernetes）与 **单独部署**（Go 二进制 + systemd / Supervisor 等进程托管）。同一套产物，配置与端口约定保持一致。详见 [02-system-architecture.md](./02-system-architecture.md)、[10-roadmap.md](./10-roadmap.md)。

## 文档阅读顺序

| 序号 | 文档 | 内容 |
| --- | --- | --- |
| 1 | [01-overview.md](./01-overview.md) | 腾讯云能力 → 自建模块映射 |
| 2 | [02-system-architecture.md](./02-system-architecture.md) | 总体架构、拓扑、关键数据流 |
| 3 | [03-modules.md](./03-modules.md) | 各业务模块职责与设计要点 |
| 4 | [04-protocol-api.md](./04-protocol-api.md) | 长连接协议、REST、回调约定 |
| 5 | [05-data-model.md](./05-data-model.md) | 核心数据模型与存储选型 |
| 6 | [06-av-signaling.md](./06-av-signaling.md) | 音视频信令与媒体面对接 |
| 7 | [07-moderation.md](./07-moderation.md) | 内容审核链路 |
| 8 | [08-admin-console.md](./08-admin-console.md) | 管理后台能力与权限 |
| 9 | [09-ops-observability.md](./09-ops-observability.md) | 监控、日志、链路追踪、容量 |
| 10 | [10-roadmap.md](./10-roadmap.md) | 分阶段实施与技术选型 |
| 11 | [11-desk.md](./11-desk.md) | 智能客服 Desk（机器人 / 人工 / 三端） |
| 12 | [12-implementation-slices.md](./12-implementation-slices.md) | 垂直切片清单（S0–S16，按刀实现与验收） |

## 能力映射摘要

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

## 默认技术栈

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

## 阶段路线一览

| 阶段 | 目标 |
| --- | --- |
| Phase 0 | 单机打通登录、单聊、基础群、漫游、管理 REST |
| Phase 1 | 服务拆分 + Redis / MySQL / MQ 集群；关系链、离线推送、OSS |
| Phase 2 | 大群优化、审核全链路、音视频信令、管理后台 UI |
| Phase 3 | 多机房热备、就近接入、全员 / 标签推送、Desk 智能客服、压测基线 |
