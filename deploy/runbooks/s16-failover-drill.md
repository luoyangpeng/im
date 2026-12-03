# S16 多机房接入切换演练 Runbook

本 runbook 用于验证客户端就近接入与单机房故障切换。数据层跨机房热备实操（MySQL 主从切换 / Redis 哨兵）按基础设施文档另行执行。

## 1. 前置

- 至少两个区域接入点写入 `configs/config.yaml` → `access.endpoints`（`region_id` / `ws_url` / `http_base` / `priority`）。
- 各区域 `cmd/im` 或 `cmd/conn` 已启动，且 `server.region_id` 与 endpoints 一致。
- 客户端/验收脚本可调用公开接口 `GET /v1/access/endpoints`。

## 2. 演练步骤

1. 拉取接入列表，确认返回多个 `region_id`，并按 `priority` 排序择优。
2. 客户端连接高优先级区域 WebSocket，完成 `auth.login` 与一条 C2C 收发。
3. 模拟主区域故障：停止该区域 Conn/IM 进程，或切断网络。
4. 客户端探测失败后切换至次优 `ws_url` 重连；`sync.pull` 补齐断线期间消息。
5. 记录切换耗时（目标：接入切换 < 约定 RTO；消息 RPO 由 MySQL/Redis 复制决定）。

## 3. 运营推送隔离抽检

1. 调用 `POST /v1/admin/push/campaigns` 发起全员或标签推送。
2. 观察 `/metrics`：`campaign_*` 增长的同时，点对点 `c2c` 发送延迟无明显抬升（独立 topic `im.push.campaign` / 消费组 `cg-campaign`）。
3. 任务完成后 `GET /v1/admin/push/campaigns/{campaign_id}` 状态为 `done`。

## 4. 回滚

- 恢复故障区域进程与网络。
- 客户端可按 priority 切回主区域（可选）。
- 若误发运营推送，记录 `campaign_id` 并停止 Worker 对该 topic 的消费后排查（撤回能力后续增强）。
