# 自建 IM（S0–S8 + 腾讯云平滑迁移套件）

按 [docs/architecture/12-implementation-slices.md](docs/architecture/12-implementation-slices.md) 落地，覆盖单聊全媒体/自定义消息、Work 群、漫游/撤回/已读、会话未读与断网增量同步、Admin REST 与业务回调、用户资料与好友/黑名单关系链，并提供腾讯云 IM 历史数据迁移 CLI、灰度双轨桥接层及四端轻量 SDK。

## 能力

| 切片 / 模块 | 能力 |
| --- | --- |
| S0 | 配置、日志、MySQL/Redis、`GET /healthz`、优雅退出 |
| S1 | WebSocket、`auth.login` / `logout` / `kick_ack`、心跳、同平台踢旧 |
| S2 | `c2c.send`、`push.c2c.msg`、`client_msg_id` 去重、发送方多端回显 |
| S3 | `c2c.roam` / `c2c.revoke` / `c2c.read` |
| S4 | `conv.list` / `pin` / `mute` / `delete` / `read`、`sync.pull` 增量同步、未读与 `push.conv.update` |
| S5 | `media.prepare` / `media.finish`（S3/COS/OSS 预签名直传）与图片/语音/视频/文件/位置/表情/自定义消息 |
| S6 | Work 群 `group.create/invite/quit/dismiss/kick/mute/send/roam/revoke/read/list/member.list` 与小群写扩散 |
| S7 | `/v1/admin/*`（AdminSig 防重放、账号导入/失效踢人、代发/批量/强撤/查历史）、`BeforeSendMsg` / `AfterSendMsg` 回调 |
| S8 | `profile.get/set`、`friend.*`、`blacklist.*` 与单聊黑名单拦截 |
| 迁移与双轨 | `cmd/txmigrate` 历史迁移 CLI、`internal/bridge` 灰度双轨双向防环桥接、`sdks/` 四端轻量 SDK |

## 依赖

- Go 1.22+
- MySQL 8.0
- Redis 7

## 快速启动（二进制）

```bash
# 1. 启动 MySQL / Redis（本机或 Compose 仅中间件）
docker compose -f deploy/compose/docker-compose.yml up -d mysql redis

# 2. 安装依赖并编译
go mod tidy
go build -o bin/im ./cmd/im
go build -o bin/migrate ./cmd/migrate
go build -o bin/usersig ./scripts/usersig

# 3. 执行数据库迁移（可选；configs/config.yaml 默认开启 auto_migrate，生产建议关闭并独立执行）
./bin/migrate -config configs/config.yaml up

# 4. 运行
./bin/im -config configs/config.yaml

# 5. 健康检查
curl http://127.0.0.1:8080/healthz
```

常用迁移命令：

```bash
./bin/migrate -config configs/config.yaml status   # 查看各版本迁移状态
./bin/migrate -config configs/config.yaml version  # 查看当前数据库版本
./bin/migrate -config configs/config.yaml down     # 回滚最近一个版本
```

签发测试 UserSig：

```bash
./bin/usersig -user u_a
./bin/usersig -user u_b
```

## Docker Compose（全量）

```bash
docker compose -f deploy/compose/docker-compose.yml up -d --build
```

Compose 内 `im` 服务通过环境变量覆盖 MySQL/Redis 地址。

## 单独部署（systemd）

1. 编译 Linux 二进制放到 `/opt/im/bin/im`
2. 拷贝 `configs/config.yaml` 到 `/opt/im/configs/`
3. 安装 [deploy/systemd/im.service](deploy/systemd/im.service) 后 `systemctl enable --now im`

## WebSocket 协议（摘要）

连接：`ws://127.0.0.1:8080/ws`

登录：

```json
{"ver":1,"cmd":"auth.login","req_id":"1","sdk_app_id":"10001","body":{"user_id":"u_a","user_sig":"...","platform":"web","device_id":"d1"}}
```

发消息（接收方须已通过 Admin `POST /v1/admin/accounts/import` 导入且 `active`，否则返回 `2009`）：

```json
{"ver":1,"cmd":"c2c.send","req_id":"2","sdk_app_id":"10001","body":{"to":"u_b","type":1,"content":{"text":"hi"},"client_msg_id":"c1"}}
```

## 管理后台

```bash
cd web/admin && pnpm install && pnpm dev
```

打开 `http://127.0.0.1:5173/admin/`（Vue 3 + Element Plus）。生产构建：`pnpm build`，由 `admin.ui_dir` 托管到 `/admin/`。详见 [web/admin/README.md](web/admin/README.md)。

## 联调

```bash
go run ./scripts/e2e
```

覆盖：healthz、双端登录、同平台踢旧、A↔B 文本、重复 `client_msg_id`、漫游/撤回/已读、会话列表与未读。

## 配置

见 [configs/config.yaml](configs/config.yaml)。可用环境变量覆盖：

- `IM_HTTP_ADDR`
- `IM_WS_PATH`
- `IM_NODE_ID`
- `IM_MYSQL_DSN`
- `IM_MYSQL_MAX_OPEN_CONNS`
- `IM_MYSQL_MAX_IDLE_CONNS`
- `IM_MYSQL_AUTO_MIGRATE`
- `IM_REDIS_ADDR`
- `IM_REDIS_PASSWORD`
- `IM_REDIS_DB`
- `IM_LOG_LEVEL`

## 文档

- 架构方案（分章版）：[docs/architecture/README.md](docs/architecture/README.md)
- 架构方案（单文件完整版）：[docs/architecture-solution.md](docs/architecture-solution.md)
- 编程规范：[docs/standards/coding-standards.md](docs/standards/coding-standards.md)
- 注释规范：[docs/standards/comment-standards.md](docs/standards/comment-standards.md)
- MySQL 表设计规范：[docs/standards/mysql-table-design.md](docs/standards/mysql-table-design.md)
- SQL 查询规范：[docs/standards/sql-query-standards.md](docs/standards/sql-query-standards.md)
