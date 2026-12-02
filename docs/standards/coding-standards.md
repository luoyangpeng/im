# 编程规范

本文档定义自建即时通信 IM 后端项目（`module im`）的 Go 工程编码标准，旨在保证代码在多切片演进（参见 [12-implementation-slices.md](../architecture/12-implementation-slices.md)）过程中的可读性、一致性、并发安全与可维护性。

> 配套规范：[注释规范](./comment-standards.md)、[MySQL 表设计规范](./mysql-table-design.md)、[SQL 查询规范](./sql-query-standards.md)。

---

## 1. 适用范围与基本原则

- **适用范围**：本仓库内所有 Go 源码（`cmd/`、`internal/`、`scripts/`）及相关配置约定。
- **Go 版本**：最低兼容 Go 1.22+，以 `go.mod` 声明版本为准。
- **核心原则**：
  1. **清晰优先于技巧**：优先编写直白、可读、易排查的代码，避免过度抽象。
  2. **显式优于隐式**：依赖注入、超时控制、错误处理、多租户上下文均须显式传递。
  3. **多租户默认隔离**：任何业务数据与状态均以 `sdk_app_id` 为第一隔离维度。
  4. **面向垂直切片演进**：保持模块边界清晰，便于从当前单进程（`cmd/im`）平滑拆分为独立微服务。

---

## 2. 目录结构与包设计

### 2.1 仓库目录约定

遵循标准 Go 项目布局与架构切片规划：

```text
cmd/
  im/                 # 单体装配入口（后期可保留为 all-in-one）
  migrate/            # 独立数据库 Schema 迁移 CLI（基于 pressly/goose）
  <service>/          # 拆分后的独立服务入口（如 conn / c2c / group / worker）
internal/
  config/             # 配置加载、默认值、环境变量覆盖与启动校验
  pkg/                # 跨领域无状态基础能力（errcode / log / metrics / migrate 等）
  <domain>/           # 业务领域包（gateway / auth / c2c / group / conversation / ...）
migrations/           # 版本化 MySQL SQL 迁移脚本（go:embed 打包进二进制）
configs/              # 示例与环境配置文件（YAML）
deploy/               # 容器化与进程托管部署清单（compose / systemd / k8s）
scripts/              # 本地辅助工具与端到端验收脚本（usersig / e2e）
api/                  # 协议定义（JSON Schema / Protobuf / OpenAPI）
docs/                 # 架构文档与工程规范文档
```

### 2.2 依赖方向与解耦规则

- **单向依赖原则**：
  - `cmd/*` 作为组合根（Composition Root），负责初始化中间件客户端、装配各业务域并管理进程生命周期，**不包含核心业务逻辑**。
  - `internal/<domain>` 可依赖 `internal/config` 与 `internal/pkg/*`。
  - **跨业务域调用必须通过接口解耦**：由调用方定义最小接口，由实现方满足该接口（例如 `internal/c2c` 定义 `Pusher` 接口，由 `internal/gateway.Server` 实现并通过 `cmd/im` 注入），严禁形成循环依赖。
- **包命名规范**：
  - 使用简短、全小写、不含下划线或驼峰的单个名词（如 `auth`、`c2c`、`gateway`、`errcode`）。
  - 禁止创建泛化大杂烩包（如 `util`、`common`、`helper`、`base`）。
- **领域包内文件组织建议**：
  - `service.go`：核心业务流程编排与参数校验。
  - `store.go`：MySQL / Redis 读写与键构造（不包含建表 DDL）。
  - `model.go` / `types.go`：领域实体与请求/响应 DTO（文件较小时可与 `service.go`/`store.go` 合并）。
  - `*_test.go`：对应单元测试。
  - 当单文件过大需要拆分时，按**业务子能力**拆分（如 `join_request.go`、`mute.go`、`avchatroom.go`），不得按开发切片或迭代批次拆分。

---

## 3. 代码格式与导入规范

### 3.1 格式化

- 所有 Go 文件在提交前**必须**通过 `gofmt`（或 `goimports`）格式化。
- 使用 Tab 缩进；删除行尾多余空格；文件末尾保留单个换行符。
- 单行逻辑尽量控制在 120 字符以内，过长的函数签名或结构体字面量应合理换行。
- 统一使用现代 Go 写法：使用 `any` 替代 `interface{}`（逐步清理历史存量中的 `interface{}`）。

### 3.2 `import` 分组

`import` 严格按三段分组，组间空一行，组内按字典序排列：

```go
import (
	// 1. Go 标准库
	"context"
	"encoding/json"
	"log/slog"
	"time"

	// 2. 第三方依赖
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	// 3. 本项目内部包
	"im/internal/config"
	"im/internal/pkg/errcode"
	applog "im/internal/pkg/log"
)
```

- 仅在包名冲突或语义易混淆时使用导入别名，且全仓库保持统一（例如 `applog "im/internal/pkg/log"` 避免与标准库 `log` 冲突）。
- 禁止使用点导入（`import . "..."`）；除驱动注册等明确场景外避免空导入（`_`）。

---

## 4. 命名规范

### 4.1 文件命名

- 使用全小写字母，多词用下划线分隔（如 `usersig.go`、`usersig_test.go`、`rate_limit.go`）。
- **按业务职责与领域能力命名**：文件名必须直观反映代码承载的功能语义（如 `join_request.go`、`mute.go`、`roam.go`），**严禁使用切片编号、迭代版本、需求/工单号或日期命名**（如 `s10.go`、`slice10.go`、`v2.go`、`phase2.go`、`20261202.go`）。
- **避免重复包名**：同一领域包内直接以职责命名（如 `group` 包内使用 `join_request.go` 而非 `group_join_request.go`），仅在存在歧义时补充限定词。
- 测试文件以 `_test.go` 结尾，与被测文件放在同一目录。

### 4.2 标识符命名

- 遵循 Go 惯例：导出标识符使用 `PascalCase`，包内私有使用 `camelCase`，不使用下划线（常量与测试函数名中的分组场景除外）。
- **常见缩略词保持统一大小写**：导出时全大写，私有首词全小写。

| 推荐 | 避免 |
| --- | --- |
| `SDKAppID` / `sdkAppID` | `SdkAppId` / `sdkAppId` |
| `UserID` / `userID` | `UserId` / `userId` |
| `ClientMsgID` / `clientMsgID` | `ClientMsgId` |
| `HTTPAddr` / `WSPath` | `HttpAddr` / `WsPath` |
| `IdemTTL` / `URL` / `JSON` / `UTC` | `IdemTtl` / `Url` / `Json` / `Utc` |

- **避免包名重复**：如在 `c2c` 包中应命名为 `Service`、`Store`、`Message`，而不是 `C2CService`、`C2CStore`、`C2CMessage`。
- **构造函数**：
  - 包内主类型使用 `New(...)`（如 `auth.New`、`c2c.New`）。
  - 包内存在多个可构造类型时使用 `New<Type>(...)`（如 `gateway.NewServer`、`gateway.NewHub`、`c2c.NewStore`）。
- **接口命名**：单方法接口以 `-er` 结尾（如 `Pusher`），力求精简。
- **方法接收者（Receiver）**：
  - 使用 1～2 个字母的有意义简称（如 `s *Service`、`c *Conn`、`h *Hub`），**禁止**使用 `this`、`self`、`me`。
  - 同一类型的所有方法必须统一接收者名称，且指针/值接收者保持一致（包含锁、可变状态或较大结构体时一律使用指针接收者）。

---

## 5. 协议、多租户与存储规范

### 5.1 多租户强制约定

- 所有业务服务接口、MySQL 表/索引、Redis 键、MQ 消息体、结构化日志必须显式包含 `sdk_app_id`。
- 禁止在未校验 `sdk_app_id` 的情况下读写或推送任何业务数据。

### 5.2 序列化与协议约定

- 长连接 JSON 帧字段、HTTP REST 请求/响应字段、MySQL 列名**统一使用 `snake_case`**（参见 [04-protocol-api.md](../architecture/04-protocol-api.md)）：

```go
type SendReq struct {
	To          string         `json:"to"`
	Type        int            `json:"type"`
	Content     map[string]any `json:"content"`
	ClientMsgID string         `json:"client_msg_id"`
}
```

- 长连接命令名格式为 `<domain>.<action>`（如 `auth.login`、`c2c.send`）；服务端主动下行统一使用 `push.` 或 `notify.` 前缀（如 `push.c2c.msg`）。
- 协议可选返回字段使用 `omitempty`；消息类型等枚举值在对应包或公共协议包中定义为具名常量（如 `MsgText = 1`），禁止直接写魔法数字。
- **时间统一 UTC**：所有写入数据库和对外返回的时间对象统一使用 `time.Now().UTC()`，避免依赖宿主机本地时区。

### 5.3 MySQL 规范

完整表结构设计、字段类型、索引命名与 **COMMENT 强制要求** 见 [MySQL 表设计规范](./mysql-table-design.md)；查询与写入语句（参数化、索引命中、分页、事务、`database/sql` 用法）见 [SQL 查询规范](./sql-query-standards.md)。本节仅列与编码强相关的约束：

- 业务表名统一 `im_` 前缀 + 复数 `snake_case`（如 `im_c2c_messages`、`im_group_members`、`im_desk_sessions`），统一使用 InnoDB 引擎、`utf8mb4` 字符集与 `DATETIME(6)`（UTC）时间列，与 [05-data-model.md](../architecture/05-data-model.md) 及 [MySQL 表设计规范](./mysql-table-design.md) 保持一致。
- **表与字段备注强制**：`CREATE TABLE` / `ADD COLUMN` 必须为表和每个字段编写中文 `COMMENT`；枚举取值、UTC 语义、可空含义写进备注。存量缺失通过新增迁移补齐，禁止长期空 COMMENT。
- **版本化 SQL 迁移**：禁止在业务 `store.go` 中硬编码 `CREATE TABLE` / `ALTER TABLE`；所有表结构与索引演进必须以递增编号的 `goose` SQL 脚本提交到 `migrations/` 目录（同时提供 `-- +goose Up` 与 `-- +goose Down`），并通过 `embed.FS` 打包。生产环境应关闭 `mysql.auto_migrate`，在发布前由独立工具 `cmd/migrate`（配合 MySQL 表锁）执行升级；本地开发可在 `configs/config.yaml` 中开启 `auto_migrate: true`。
  - 唯一索引命名以 `uniq_` 开头（如 `uniq_client_msg`、`uniq_conv_seq`）。
  - 普通索引命名以 `idx_` 开头（如 `idx_expire_at`）。
  - 所有业务索引原则上以 `sdk_app_id` 作为前缀字段。
- **空结果与驱动错误隔离**：查询未命中时（`errors.Is(err, sql.ErrNoRows)`）应按业务语义返回 `(nil, nil)` 或自定义领域错误；唯一键冲突（MySQL 错误码 `1062`）应在 `store.go` 转换为包级哨兵错误（如 `ErrDuplicateKey`），禁止在 `service.go` 直接耦合底层数据库驱动或将原始 SQL 错误暴露到客户端响应。

### 5.4 Redis 规范

- 键名遵循冒号分层规范，格式常量集中在对应文件顶部声明，且必须包含 `sdk_app_id`：
  - 在线路由：`online:{sdk_app_id}:{user_id}`
  - 登录会话：`sess:{sdk_app_id}:{user_id}:{device_id}`
  - 会话序列号：`seq:c2c:{sdk_app_id}:{conv_key}`
  - 幂等键：`idem:{sdk_app_id}:{from_id}:{to_id}:{client_msg_id}`
- 缓存、会话、路由、限流、幂等类键**必须设置 TTL**，严禁产生无过期时间的孤儿键。
- 关联多步操作（如 `HSet` + `Expire`）应使用 `Pipeline`；涉及「读-改-写」强原子场景（如按 `conn_id` 条件删除在线路由）应演进为 Lua 脚本，避免并发竞态。
- 明确区分 `errors.Is(err, redis.Nil)`（键不存在）与底层连接/超时错误。

### 5.5 幂等性规范

- 消息发送等写操作必须以 `client_msg_id` 实现幂等，遵循「Redis 快路径查询 + MySQL 唯一索引冲突兜底」两层机制；重复请求应返回稳定一致的 `msg_id` 与 `msg_seq`。

---

## 6. 错误处理与错误码规范

### 6.1 分层错误策略

- **基础设施 / 存储 / 工具层**（如 `store.go`、`usersig.go`、`config.go`）：
  - 返回标准 `error`。
  - 向上传递错误时使用 `fmt.Errorf("<action>: %w", err)` 补充上下文（首字母小写、末尾无标点）。
  - 哨兵错误统一命名为 `ErrXxx`（如 `ErrExpired`、`ErrInvalidSig`），调用方统一使用 `errors.Is` / `errors.As` 判断，避免直接用 `==` 比较。
- **服务边界 / 协议响应层**（如 `gateway`、`c2c.Service`、`auth.Service`）：
  - 统一返回 `internal/pkg/errcode` 中定义的业务错误码，禁止在协议响应中直接返回内部栈信息或原始数据库错误字符串。

### 6.2 错误码分段约束

新增错误码必须注册在 `internal/pkg/errcode/errcode.go`，同步补充 `errcode.Message(code)`，并严格遵守 [04-protocol-api.md](../architecture/04-protocol-api.md) 分段规划：

| 分段 | 归属域 |
| --- | --- |
| `0` | 成功（`OK`） |
| `1000–1099` | 鉴权 / 登录 |
| `1100–1199` | 限流 / 过载 |
| `2000–2099` | 单聊（C2C） |
| `2100–2199` | 群聊（Group） |
| `2200–2299` | 关系链 / 资料 |
| `2300–2399` | 会话 / 未读 |
| `3000–3099` | 推送 / 设备 |
| `4000–4099` | 音视频信令 |
| `5000–5099` | 内容审核 |
| `6000–6099` | 智能客服 Desk |
| `9000–9099` | 内部错误 |

### 6.3 禁止静默吞错与滥用 `panic`

- 关键路径（写库、路由变更、帧编解码、鉴权）的错误必须处理或记录日志，不得随意使用 `_ = fn()` 丢弃。
- 仅在明确可安全忽略的场景（如关闭连接 `c.ws.Close()`、非关键缓存回填）允许忽略错误，且应在必要时加注释说明原因。
- **禁止在请求处理逻辑中调用 `panic`**；仅允许在 `cmd/` 启动初始化失败或独立测试脚本（如 `scripts/e2e`）中使用。

---

## 7. 并发、Context 与连接生命周期

### 7.1 `context.Context` 规范

- `ctx context.Context` 必须作为函数第一个参数，**严禁**将 `context.Context` 保存为结构体字段。
- 所有外部 I/O 调用（MySQL、Redis、HTTP、MQ）必须派生带超时的子 context：

```go
ctx, cancel := context.WithTimeout(parentCtx, 3*time.Second)
defer cancel()
```

- 在循环内部创建的超时 context 必须在当次迭代末尾显式调用 `cancel()`，禁止在 `for` 循环内使用 `defer cancel()` 造成资源堆积。

### 7.2 并发安全与锁使用

- 任何会被多 goroutine 并发读写的字段（例如 `gateway.Conn` 的登录状态字段 `LoggedIn`、`UserID` 等，以及 `Hub` 的连接表）必须通过互斥锁（`sync.Mutex` / `sync.RWMutex`）或原子类型（`sync/atomic`）保护。
- **读写对称原则**：只要存在并发写，所有读取路径也必须加锁或使用原子读，杜绝“写加锁、读不加锁”的数据竞争（Data Race）。
- **最小化持锁区间**：严禁在持有锁期间执行网络 I/O、数据库访问或可能阻塞的操作；遍历共享容器时先在锁内拷贝切片快照，解锁后再逐个处理（参考 `Hub.All()`）。
- 明确锁顺序：需要获取多把锁时，全包必须遵循固定加锁顺序以防死锁。

### 7.3 长连接背压与优雅退出

- 单连接必须遵守 **单写协程（`writeLoop`）+ 有界发送通道（`sendCh`）** 模式，禁止多个 goroutine 直接并发调用 `websocket.Conn.WriteMessage`。
- 向 `sendCh` 投递数据使用非阻塞 `select { case c.sendCh <- data: ... default: ... }` 实现背压，防止慢客户端阻塞业务线程；注意避免向已关闭 channel 发送数据导致的 panic（必要时以锁或状态同步保护发送与关闭）。
- 资源关闭方法（如 `Conn.Close()`）必须具备幂等性（如使用 `sync.Once` 或 `atomic.Bool.Swap(true)`）。
- 后台常驻 goroutine（如 `WatchHeartbeat`）必须监听 `ctx.Done()` 确保优雅退出，禁止产生无法回收的野 goroutine。
- 进程收到 `SIGINT` / `SIGTERM` 后，按顺序执行：取消后台任务 → 关闭客户端连接 → `http.Server.Shutdown` → 关闭 MySQL / Redis 连接。

---

## 8. 配置、可观测性与安全规范

### 8.1 配置规范

- 配置统一收敛在 `internal/config`，支持「默认值（`Default()`）← YAML 文件 ← 环境变量（`IM_*`）」三级覆盖，并在启动阶段通过 `Validate()` 快速失败。
- 业务包只接收 `*config.Config`（或子配置结构体），**禁止**在 `internal/<domain>` 中直接调用 `os.Getenv`。

### 8.2 结构化日志规范

- 统一使用 `internal/pkg/log` 创建的 `*slog.Logger`（JSON 输出），禁止使用 `fmt.Println` 或标准 `log.Printf` 输出服务日志（CLI 工具脚本除外）。
- 日志消息保持简短固定事件名（如 `"c2c.send"`、`"login ok"`、`"ws disconnected"`），动态信息全部通过 `snake_case` 键值对传递：

```go
s.log.Info("c2c.send",
	"sdk_app_id", sdkAppID,
	"from", fromID,
	"to", req.To,
	"msg_id", msg.MsgID,
	"seq", msg.MsgSeq,
	"pushed", pushedCount,
)
```

- **日志级别约定**：
  - `Debug`：排障细节，生产默认关闭。
  - `Info`：关键状态流转（启停、建连/断连、登录、踢下线、消息主路径）。
  - `Warn`：可自愈异常、参数非法、触发限流、非关键降级。
  - `Error`：依赖不可用、持久化失败、内部逻辑异常等需告警排查的问题。
- **敏感信息脱敏（红线）**：
  - 禁止在 `Info` 及以上日志中打印消息正文（`content.text` 等用户隐私内容）。
  - 严禁在任何级别日志中打印 App Secret、完整 `UserSig`、`AdminSig`、数据库密码或推送证书密钥。

### 8.3 指标打点规范

- 遵循切片 DoD「关键路径至少有计数器」要求：所有核心业务入口的成功、失败、降级、超时均应更新 `internal/pkg/metrics`（后续演进为 Prometheus 指标，命名对齐 [09-ops-observability.md](../architecture/09-ops-observability.md)）。
- 指标字段名统一 `snake_case`。

### 8.4 安全编码红线

- 签名校验必须使用常量时间比对（`hmac.Equal`），防止时序攻击。
- 所有来自客户端或外部 HTTP 的入参必须做完整性校验（空值、长度、枚举范围、防自发自收等）。
- 生产环境配置不得使用默认开发密钥（`dev_secret_change_me`）；WebSocket `CheckOrigin` 生产环境需按白名单校验而非无条件放行。

---

## 9. 测试、质量门禁与提交流程

### 9.1 测试规范

- 核心算法、鉴权、协议编解码、状态机、关键服务逻辑必须编写单元测试（`*_test.go`）。
- 多场景校验优先使用 **表驱动测试（Table-Driven Tests）** + `t.Run` 子测试，覆盖正常路径、边界值与错误分支。
- 涉及中间件（MySQL / Redis）的集成或端到端验收统一维护在 `scripts/e2e`，每次新增垂直切片须补充对应验收用例。

### 9.2 提交前本地检查清单

每次提交代码前，至少执行以下命令并全部通过：

```bash
gofmt -w .
go vet ./...
go test -race ./...
```

如修改了协议字段、错误码或表/键结构，必须同步更新：
- [04-protocol-api.md](../architecture/04-protocol-api.md)
- [05-data-model.md](../architecture/05-data-model.md)
- [mysql-table-design.md](./mysql-table-design.md)（DDL / COMMENT 是否符合强制约定）
- [sql-query-standards.md](./sql-query-standards.md)（新增或修改的 SQL 是否通过 §11 评审检查项）
- [12-implementation-slices.md](../architecture/12-implementation-slices.md)（勾选对应验收项）

### 9.3 Git 提交信息规范

采用 Conventional Commits 风格，格式为 `<类型>: <中文简短动宾短语>`：

| 类型 | 适用场景 | 示例 |
| --- | --- | --- |
| `feat` | 新功能、新协议命令、新接口、新业务切片 | `feat: 支持单聊消息漫游与撤回` |
| `fix` | 修复缺陷、竞态条件、兼容问题 | `fix: 修复并发登录时 Conn 状态数据竞争` |
| `refactor` | 不改变外部行为的代码重构 | `refactor: 抽取网关路由清理为原子脚本` |
| `docs` | 架构文档、规范文档、README 变更 | `docs: 新增编程规范与注释规范文档` |
| `test` | 补充单元测试或 e2e 验收脚本 | `test: 补充 UserSig 过期与篡改单测` |
| `style` | 代码格式化、排版调整（不影响语义） | `style: 统一导入分组与代码格式` |
| `chore` | 依赖升级、构建脚本、部署与忽略配置 | `chore: 更新 MySQL 驱动依赖版本` |

避免使用无意义的泛化描述（如 `update code`、`修改bug`、`提交代码`）。
