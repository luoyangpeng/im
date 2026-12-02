# 腾讯云 IM 灰度双轨切换与下线退订 Runbook

本手册用于指导业务从腾讯云 IM 平滑、零中断切换至自建 IM（覆盖原生 Android、原生 iOS、微信小程序、Web 四端），直至最终停服退订腾讯云 IM。

## 1. 上线前准备清单

1. **数据库独立迁移（生产关闭 `auto_migrate`）**
   ```bash
   IM_MYSQL_AUTO_MIGRATE=false ./bin/migrate -config configs/config.yaml up
   ./bin/migrate -config configs/config.yaml status
   ```
   确认 `00001`–`00005` 全部为 Applied 状态。
2. **对象存储与小程序域名**
   - 配置 `configs/config.yaml` 中 `media.*` 指向业务现有 S3/COS/OSS 存储桶，并为 `media/` 前缀配置 HTTPS 下载域名。
   - 在微信公众平台配置自建 `wss://` 域名与对象存储上传/下载域名为合法域名。
3. **压测基线**
   - 在预发环境按现有峰值在线连接数与单聊 QPS 的 **3 倍**执行压测，验证 `cmd/im` 内存、MySQL 连接池、Redis 延迟与 `/metrics` 计数器正常。
4. **开启双轨桥接**
   - 在 `configs/config.yaml`（或环境变量）中配置 `bridge.enabled: true` 及腾讯云凭据。
   - 在腾讯云 IM 控制台开启第三方回调，指向 `https://{im-host}/v1/bridge/tencent/callback?token={callback_token}`，勾选：
     - 单聊发消息之后回调（`C2C.CallbackAfterSendMsg`）
     - 单聊撤回消息之后回调（`C2C.CallbackAfterMsgWithDraw`）

## 2. 历史数据迁移执行（可幂等重跑）

```bash
# 1. 演练模式（仅统计转换，不落库）
./bin/txmigrate -config configs/config.yaml -sdk-app-id 10001 \
  -users-file users.txt -days 30 -mode all -dry-run

# 2. 正式执行全量初始化（建议开启 -rehost-media 转存历史媒体至自有 OSS 防裂图）
./bin/txmigrate -config configs/config.yaml -sdk-app-id 10001 \
  -users-file users.txt -days 30 -mode all -rehost-media

# 3. 正式放量前按最近 1 天再追平一次（全流程基于 tx_{MsgKey} 幂等去重，Redis seq 只升不降）
./bin/txmigrate -config configs/config.yaml -sdk-app-id 10001 \
  -users-file users.txt -days 1 -mode messages -rehost-media
```

## 3. 四阶段灰度放量节奏

- **阶段 A：内测验证（0% → 1%）**
  - 先发布 Web 与微信小程序（免应用商店审核）。
  - 调用 `PUT /v1/admin/bridge/routes` 将内部测试账号写入 `add` 列表，业务后端对同一批账号下发 `im_provider: "self"`。
  - 验证项：文本/图片/语音/视频/文件/自定义消息收发、撤回、已读、漫游、`sync.pull`、资料修改、好友申请与黑名单拦截、以及新版自建端 ↔ 旧版原生腾讯端双向互通。
- **阶段 B：原生发版与逐步放量（5% → 20% → 50%）**
  - 原生 Android / iOS 携带双 Provider 发版。
  - 按新版本用户比例逐步调用 `PUT /v1/admin/bridge/routes` 扩大自建路由集合，并同步调整业务后端灰度规则。
  - 重点观测 `/metrics`：
    - `login_fail / (login_ok + login_fail)` < 0.5%
    - `c2c_send_fail / (c2c_send_ok + c2c_send_fail)` < 0.1%
    - `bridge_tx_to_self_fail` 与 `bridge_self_to_tx_fail` 持续为 0 或可解释偶发重试
- **阶段 C：新版本全量 100% 与长尾收敛**
  - 所有支持自建 Provider 的四端版本 100% 切入自建。
  - 通过应用内升级提示或低版本强更策略，收敛停留在旧版腾讯 SDK 的长尾原生包。
- **阶段 D：关闭桥接与退订腾讯云 IM**
  - 观测腾讯云控制台在线连接数与日单聊消息量持续 7 天接近 0。
  - 在腾讯云控制台停用回调；将自建配置 `bridge.enabled` 置为 `false` 重启。
  - 四端发版移除 `TencentIMProvider` 及腾讯云 SDK 依赖（同步缩减原生包体积）。
  - 正式退订腾讯云 IM 套餐，完成降本。

## 4. 秒级应急回滚预案（免发版）

如灰度期间任意核心指标异常：
1. 业务后端将灰度比例立即调回 `0%`（所有用户下发 `im_provider: "tencent"`）；
2. 调用 `PUT /v1/admin/bridge/routes` 将异常批次账号移出 `self` 路由集合（写入 `remove`）；
3. 视需要调用 `POST /v1/admin/accounts/invalidate` 主动踢下线异常批次的自建连接，客户端重连登录业务后自动切回 `TencentIMProvider`，全过程无需客户端发版。
