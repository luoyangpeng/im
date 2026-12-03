# AGENTS.md

本文件为本仓库（自建即时通信 IM 后端，`module im`）的 AI 编程助手协作指南。进行任何设计、编码、数据库变更或评审前，请先遵循本文件约定，并在需要细节时查阅 `docs/` 下的权威文档。

---

## 1. 项目概览与架构边界

- **语言与依赖**：Go（最低兼容 Go 1.22+，当前以 `go.mod` 为准）、MySQL 8.0、Redis 7。
 - **演进模式**：按 [docs/architecture/12-implementation-slices.md](docs/architecture/12-implementation-slices.md) 垂直切片逐刀推进。当前已完成 S0–S16（含 S9 Presence / Token / MQ Worker / Conn 拆分 RoutePush·Kick，S11 内容审核，S12 音视频通话信令，S13 管理后台企业级一期 Vue3+Element Plus，S14 Desk 人工 MVP，S15 Desk Bot FAQ，S16 运营推送与多接入发现）。S0–S7 采用 `cmd/im` 单进程多 package 装配；S9 起可按 `cmd/conn`、`cmd/worker` 拆分进程。
- **核心目录与依赖方向**：
 - `cmd/im/`：单体装配入口（Composition Root，委托 `internal/app`），仅负责初始化依赖、装配业务域与优雅停机，**不包含核心业务逻辑**。
 - `cmd/conn/`：接入层进程（WebSocket + 对内 gRPC `RoutePush`/`Kick`，须配置 `server.grpc_addr`）。
 - `cmd/worker/`：MQ 消费者（`im.msg.push` / `im.callback` / `im.msg.audit` / `im.desk.bot` / `im.push.campaign`，经服务发现跨节点 RoutePush）。
 - `cmd/migrate/`：基于 `pressly/goose` 的独立数据库迁移 CLI。
  - `internal/config/`：配置默认值、YAML 加载、环境变量覆盖（`IM_*`）与启动校验。
  - `internal/pkg/`：跨领域无状态基础能力（`errcode`、`log`、`metrics`、`migrate` 等）。
  - `internal/<domain>/`：业务领域包（如 `gateway`、`auth`、`c2c` 等）；典型文件组织为 `service.go`、`store.go`、`*_test.go`。
  - `migrations/`：版本化 MySQL SQL 迁移脚本（通过 `embed.FS` 打包进二进制）。
  - `configs/`：YAML 配置示例；`deploy/`：Docker Compose 与 systemd 清单；`scripts/`：`usersig` 签发工具与 `e2e` 验收脚本。
  - `web/admin/`：S13 管理后台 SPA（构建后可由 `admin.ui_dir` 托管到 `/admin/`）。
- **解耦规则**：
  - 跨业务域调用必须通过**调用方定义的最小接口**解耦（如 `c2c.Pusher` 由 `gateway.Server` 实现并在 `cmd/im` 注入），严禁循环依赖。
  - 禁止创建泛化大杂烩包（如 `util`、`common`、`helper`、`base`）。

---

## 2. 常用命令与提交前检查

### 构建与运行

```bash
# 启动本地中间件（MySQL / Redis）
docker compose -f deploy/compose/docker-compose.yml up -d mysql redis

# 编译二进制
go build -o bin/im ./cmd/im
go build -o bin/conn ./cmd/conn
go build -o bin/worker ./cmd/worker
go build -o bin/migrate ./cmd/migrate
go build -o bin/usersig ./scripts/usersig

# 启动服务
./bin/im -config configs/config.yaml

# 数据库迁移（生产环境关闭 auto_migrate，发布前独立执行）
./bin/migrate -config configs/config.yaml status
./bin/migrate -config configs/config.yaml up
./bin/migrate -config configs/config.yaml version
./bin/migrate -config configs/config.yaml down

# 签发测试 UserSig 与端到端联调（需先启动 MySQL / Redis 及 IM 服务）
./bin/usersig -user u_a
go run ./scripts/e2e
```

### 提交前质量门禁（必跑）

每次代码修改完成后，至少执行以下检查并确保全部通过：

```bash
gofmt -w .
go vet ./...
go test -race ./...
```

---

## 3. 编码与工程红线

以下为核心约束摘要，完整细则见 `docs/standards/` 下对应文档。

### 3.1 Go 编码风格与注释

- **语言**：回复、分析、文档与代码注释均使用**中文**（技术术语、标识符、协议字段名保留英文）。
- **格式化与导入**：必须通过 `gofmt`；`import` 严格分三组（Go 标准库 / 第三方依赖 / 本项目 `im/...`），组间空行；使用 `any` 替代 `interface{}`；避免点导入与不必要别名（日志包统一用 `applog "im/internal/pkg/log"`）。
- **命名**：文件全小写下划线且按业务职责命名（严禁用切片号/版本号/日期，如 `s10.go`、`v2.go`，避免重复包名）；缩略词统一大小写（`SDKAppID`/`sdkAppID`、`UserID`/`userID`、`ClientMsgID`、`HTTPAddr`、`WSPath`、`IdemTTL`、`UTC`）；避免包名重复（`c2c.Service` 而非 `c2c.C2CService`）；接收者用 1–2 字母简称，禁止 `this`/`self`/`me`。
- **GoDoc 注释**：每个包与所有导出符号（类型、函数、方法、接口、常量组、哨兵错误）必须具备以符号名开头的中文 GoDoc 注释；并发受保护字段、带单位字段、枚举字段需加注释；注释解释“为什么”而非复述代码；特殊标记统一格式 `// TODO(S9): ...`、`// FIXME(S1): ...`，禁止裸 `TODO`。

### 3.2 多租户、协议与时间

- **多租户强制隔离**：所有业务接口、MySQL 表/索引、Redis 键、MQ 消息体、结构化日志必须显式携带并校验 `sdk_app_id`。
- **协议命名**：JSON 帧、HTTP REST、MySQL 列名统一 `snake_case`；长连接命令为 `<domain>.<action>`，服务端主动下行使用 `push.` 或 `notify.` 前缀；消息类型等枚举定义为具名常量，禁止魔法数字。
- **统一 UTC**：所有入库和对外返回时间统一使用 `time.Now().UTC()` 与 MySQL `DATETIME(6)`，禁止依赖本地时区。

### 3.3 MySQL 与迁移（强制规范）

- **禁止在 `store.go` 中硬编码 DDL**；所有表结构与索引变更必须新增 `migrations/NNNNN_snake_case_desc.sql`，同时提供 `-- +goose Up` 与 `-- +goose Down`，严禁修改已在共享环境执行过的历史迁移脚本。
- **中文 COMMENT 红线**：新建表、新增字段、修改字段时，**表 COMMENT 与每个字段 COMMENT 缺一不可**；枚举取值、时间单位/UTC 语义、可空业务含义必须写进 COMMENT；**禁止**在 COMMENT 中写入切片/迭代编号（如 `S10 Public 审批流`）。
- **表与索引约定**：业务表名统一 `im_` 前缀 + 复数 `snake_case`（如 `im_c2c_messages`、`im_groups`），统一 `ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`；主键 `id BIGINT UNSIGNED AUTO_INCREMENT`；唯一索引 `uniq_`、普通索引 `idx_`，业务索引优先以 `sdk_app_id` 为前缀。
- **错误隔离**：`sql.ErrNoRows`、唯一键冲突（MySQL `1062`）等底层驱动错误必须在 `store.go` 转换为领域语义或包级哨兵错误（如 `ErrDuplicateKey`），禁止在 `service.go` 耦合驱动错误或向客户端泄露原始 SQL 错误。
- **SQL 查询（性能优先）**：SQL 只写在 `store.go`，一律占位符参数化，禁止拼接外部输入；禁止 `SELECT *`；业务表语句必须带 `sdk_app_id` 等值条件并命中索引（新增/修改查询须 `EXPLAIN`，不得全表扫描）；Go 参数类型与列类型一致，禁止在索引列上使用函数或产生隐式类型转换；多行查询必须带服务端夹紧的 `LIMIT`，在线接口使用游标分页而非 `OFFSET`；禁止循环内逐条查询（N+1）与跨业务域 `JOIN`；`UPDATE`/`DELETE` 必须带命中索引的 `WHERE`，大批量变更分批执行；禁止 `INSERT IGNORE`、`REPLACE INTO` 与 SQL 内 `NOW()`；事务保持短小、全部经 `*sql.Tx` 执行且事务内不做 Redis/HTTP/MQ 调用；统一使用 `*Context` 方法，结果集必须 `Close` 并检查 `rows.Err()`。

### 3.4 Redis 与幂等

- Redis 键格式常量集中定义在对应文件顶部，遵循冒号分层并包含 `sdk_app_id`（如 `online:{sdk_app_id}:{user_id}`、`sess:...`、`seq:c2c:...`、`idem:...`）。
- 缓存、会话、路由、限流、幂等类键**必须设置 TTL**；区分 `errors.Is(err, redis.Nil)` 与底层异常。
- 写消息等操作通过 `client_msg_id` 实现幂等，采用「Redis 快路径 + MySQL 唯一索引兜底」双层机制。

### 3.5 错误码、日志、指标与安全

- **错误处理**：底层返回 `error` 并使用 `fmt.Errorf("<action>: %w", err)` 包装，用 `errors.Is` / `errors.As` 判定；服务边界统一返回 `internal/pkg/errcode` 业务错误码。新增错误码必须按分段注册在 `internal/pkg/errcode/errcode.go` 并更新 `errcode.Message(code)`。
- **禁止静默吞错与请求内 `panic`**：仅明确可安全忽略的清理路径可忽略错误并加注释说明；请求处理路径严禁 `panic`。
- **日志与脱敏**：统一使用 `internal/pkg/log` 创建的 `*slog.Logger`（JSON），事件名简短固定，动态字段全用 `snake_case`。**严禁**在 `Info` 及以上级别打印用户消息正文；**严禁**在任何级别打印密钥、完整 `UserSig`/`AdminSig`、数据库密码。
- **指标与配置**：关键路径必须更新 `internal/pkg/metrics` 计数器；业务包禁止直接调用 `os.Getenv`，统一通过 `internal/config` 注入。
- **安全**：签名校验必须使用 `hmac.Equal` 常量时间比对；所有外部入参做完整校验；严禁提交真实生产密钥。

### 3.6 并发与连接生命周期

- `ctx context.Context` 必须作为首参且不得存入结构体；所有外部 I/O 派生带超时子 context，循环内显式 `cancel()`，禁止在 `for` 循环中 `defer cancel()`。
- 共享并发字段必须读写对称加锁或使用原子类型；严禁持锁执行网络/数据库 I/O（遍历共享容器先拷贝快照再解锁处理）。
- WebSocket 遵循单写协程（`writeLoop`）+ 有界通道（`sendCh`）非阻塞背压；连接关闭必须幂等；后台协程必须响应 `ctx.Done()` 以支持优雅停机。

---

## 4. 切片开发流程与文档同步

开展新切片或变更现有接口/模型时，遵循以下流程：

1. 阅读 [12-implementation-slices.md](docs/architecture/12-implementation-slices.md) 及相关架构章，确认接口、错误码分段、表/键模型与依赖。
2. **先同步设计文档再写实现/迁移**：
   - 变更协议命令、字段或错误码 → 同步 [docs/architecture/04-protocol-api.md](docs/architecture/04-protocol-api.md)。
   - 新增或变更表结构/Redis 键 → 先更新 [docs/architecture/05-data-model.md](docs/architecture/05-data-model.md)，再新增 `migrations/` 脚本。
3. 编写单元测试（优先表驱动测试 + `t.Run`）；新增切片能力时在 `scripts/e2e` 补充验收用例。
4. 跑通 `gofmt`、`go vet ./...`、`go test -race ./...`，并在切片完成后更新 `12-implementation-slices.md` 验收勾选状态。

---

## 5. Git 提交规范

提交信息使用 Conventional Commits 风格：`<类型>: <中文简短动宾短语>`（如 `feat: 支持单聊消息漫游与撤回`、`fix: 修复并发登录时 Conn 状态数据竞争`）。
常用类型：`feat`、`fix`、`refactor`、`docs`、`test`、`style`、`chore`。禁止使用 `update code`、`提交修改` 等泛化描述。

---

## 6. 权威文档索引

| 文档 | 说明 |
| --- | --- |
| [docs/standards/coding-standards.md](docs/standards/coding-standards.md) | Go 编程规范、并发、日志、错误码与质量门禁 |
| [docs/standards/comment-standards.md](docs/standards/comment-standards.md) | 中文注释、GoDoc 与特殊标记规范 |
| [docs/standards/mysql-table-design.md](docs/standards/mysql-table-design.md) | MySQL 表结构、索引、迁移脚本与 COMMENT 强制规范 |
| [docs/standards/sql-query-standards.md](docs/standards/sql-query-standards.md) | SQL 查询与写入语句、索引命中、分页、事务与 `database/sql` 使用规范 |
| [docs/architecture/README.md](docs/architecture/README.md) | 架构方案总览与分章阅读顺序 |
| [docs/architecture/04-protocol-api.md](docs/architecture/04-protocol-api.md) | 长连接协议、REST、回调与错误码分段 |
| [docs/architecture/05-data-model.md](docs/architecture/05-data-model.md) | 核心数据模型与 MySQL / Redis 存储设计 |
| [docs/architecture/12-implementation-slices.md](docs/architecture/12-implementation-slices.md) | S0–S16 垂直切片清单与完成定义（DoD） |
