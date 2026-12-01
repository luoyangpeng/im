# 09 可观测性与运维

参考腾讯云 IM 私有化常见运维栈：Prometheus 监控、EFK/ELK 日志、Jaeger/OpenTelemetry 链路追踪，保证自建 IM 可交付、可排障、可扩容。

## 1. 可观测三大支柱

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

## 2. 核心黄金指标（黄金信号）

### 2.1 接入层 Conn

- `im_conn_online`：在线连接数（按 node）
- `im_conn_login_success_total` / `fail_total`
- `im_conn_heartbeat_timeout_total`
- `im_conn_inbound_qps` / `outbound_qps`
- `im_conn_send_queue_length`

### 2.2 消息路径

- `im_c2c_send_total{result}`
- `im_group_send_total{group_type,result}`
- `im_msg_send_latency_ms`（P50/P95/P99）
- `im_msg_persist_fail_total`
- `im_idempotent_hit_total`

### 2.3 推送

- `im_push_online_success_total`
- `im_push_offline_total{vendor,result}`
- `im_push_route_miss_total`（找不到在线路由）

### 2.4 审核 / 回调 / 信令

- `im_moderation_sync_block_total`
- `im_moderation_async_lag_seconds`
- `im_callback_latency_ms` / `im_callback_fail_total`
- `im_av_invite_total{result}` / `im_av_answer_latency_ms`

### 2.5 Desk 智能客服

- `im_desk_session_total{state}`
- `im_desk_queue_length{skill_group}`
- `im_desk_first_response_ms`
- `im_desk_bot_latency_ms` / `im_desk_bot_fail_total`
- `im_desk_transfer_total` / `im_desk_csat_score`

### 2.6 基础设施

- Redis / MySQL / MQ 连接池、复制延迟、磁盘、消费堆积
- 对象存储上传失败率

## 3. 告警建议

| 级别 | 条件示例 | 动作 |
| --- | --- | --- |
| P0 | 登录成功率 < 95% 持续 3m；消息发送 P99 > 2s；MQ 堆积超阈值 | 值班电话 |
| P1 | 离线推送失败率升高；审核 Worker 停滞；某机房 Conn 全挂；Desk 排队超时大面积 | 即时响应 |
| P2 | 单节点连接数不均；回调失败率 > 5%；Bot / LLM 错误率升高 | 工单 |
| P3 | 磁盘将满；证书即将过期 | 计划处理 |

告警需带 `sdk_app_id` / 机房 / 服务名标签，避免噪音。

## 4. 日志规范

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

## 5. 容量规划方法（不绑具体 DAU）

以「连接数、消息 QPS、存储增长」三维估算：

```text
在线连接 ≈ DAU × 平均在线时长占比 × 多端系数
消息 QPS 峰值 ≈ DAU × 人均日消息 × 峰值系数 / 86400
存储日增 ≈ 日消息量 × 平均消息体积（含索引放大）
```

### 经验拆分

| 组件 | 扩容触发 |
| --- | --- |
| Conn Gateway | 单机连接数或 CPU > 阈值（如 5万连接 / 70% CPU） |
| C2C / Group | 发送 P99 与 CPU；Group 扇出滞后 |
| Redis | 内存使用与热点 key；未读大 key 需拆分 |
| MySQL | 磁盘与 IOPS；按 `sdk_app_id + 会话/群` 分库分表或按月分区 |
| MQ | 消费滞后；按 topic 扩 consumer |

压测基线项：登录风暴、单聊洪水、万人群消息、直播群弹幕、审核堆积、断网重连风暴。

## 6. 发布与配置

- 配置中心（Nacos/Consul）：功能开关、审核策略版本、接入地址
- 发布：滚动更新；Conn 先摘流量再停心跳（Docker/K8s 与单独部署同一流程）
- 单独部署：二进制替换 + systemd/Supervisor reload；保留上一版本可回滚
- 兼容：协议 `ver` 字段支持双版本共存
- 回滚：镜像或二进制版本 + 配置版本一并回滚

## 7. 高可用与容灾

| 级别 | 措施 |
| --- | --- |
| 进程 | 多副本、健康检查、自动拉起 |
| 机房内 | Redis 哨兵/集群、MySQL 主从/MGR 高可用、MQ 多 Broker |
| 跨机房 | 接入多地址；数据 active-standby；故障切换演练 |
| 依赖降级 | 回调超时跳过（可配）；审核异步化；离线推送失败入重试队列 |

定期演练：杀 Conn 节点、主库切换、MQ 断连、对象存储不可用。

## 8. 安全运维

- 密钥与推送证书存密钥管理，定期轮换
- 网络分区：业务内网、可观测、出网回调分安全组
- 漏洞与依赖扫描纳入 CI
- License / 配额（若商业化）与超限熔断

## 9. 排障手册（摘要）

| 现象 | 排查路径 |
| --- | --- |
| 收不到消息 | Presence 路由 → Push 日志 → 对方未读 → 是否被审核撤回 |
| 登录失败 | UserSig 过期 / 时钟差 → 多端踢逻辑 → 接入 TLS |
| 群消息慢 | 扇出堆积 → 群人数 → 消费者扩容 |
| 通话无振铃 | 信令 push 是否到达 → 离线推送权限 → 媒体 Token 是否成功 |
| 回调风暴 | 事件订阅是否过宽 → 失败重试放大 → 熔断 |
| 客服排队不分配 | 坐席 presence → 技能组配置 → route 消费者堆积 → 并发上限 |
| 机器人不回复 | `im.desk.bot` 堆积 → LLM Adapter 超时 → 知识库索引状态 |
