# 注释规范

本文档定义自建即时通信 IM 后端项目（`module im`）的源码与配置文件注释标准，配合 [编程规范](./coding-standards.md)、[MySQL 表设计规范](./mysql-table-design.md) 共同执行。

---

## 1. 核心原则

1. **统一使用中文**：所有注释统一使用**中文**编写；专有名词、技术术语、协议字段名与代码标识符可保留英文原文（如 `UserSig`、`sdk_app_id`、`client_msg_id`、`HMAC-SHA256`、`TTL`、`Goroutine`）。
2. **解释“为什么”，而非复述“做什么”**：代码本身已经表达了执行步骤，注释应聚焦于业务背景、设计动机、边界条件、协议约束、并发不变量及潜在陷阱。
3. **注释与代码同步演进**：修改业务逻辑或签名时，必须同步更新或删除对应注释；过时、误导性的注释比缺少注释危害更大。
4. **排版清晰统一**：
   - 统一使用 `// ` 单行注释格式（`//` 后保留一个半角空格），多行注释也每行使用 `// `；除极少数特殊构建标签或大段示例外，不推荐使用 `/* ... */`。
   - 中文与英文/数字之间建议保留一个半角空格（如 `按 sdk_app_id 维度隔离`）。
   - 完整句子末尾使用中文句号（`。”`），短语或行尾标签注释可省略句号，同一文件内保持风格一致。

---

## 2. GoDoc 导出符号注释规范

遵循 Go 官方 `go doc` 工具约定：**所有包级导出符号（类型、函数、方法、常量组、变量）的文档注释，必须以该符号的精确名称开头**，确保 `go doc` 与 IDE 悬停提示可读。

### 2.1 包注释（Package Comment）

每个业务域包及基础包应在主文件（或独立 `doc.go`）的 `package <name>` 语句上方编写包注释，以 `// Package <name>` 开头，简明说明包的职责与边界：

```go
// Package c2c 实现单聊（C2C）消息发送、幂等去重、持久化及在线推送编排。
package c2c
```

- `package main`（如 `cmd/im/main.go`、`scripts/usersig/main.go`）应在顶部简要说明该可执行程序的用途与启动方式。

### 2.2 导出函数与方法

导出函数和方法注释应包含：
1. 核心职责（一句话概括）。
2. 关键参数约定、格式要求或边界约束（如时间必须为 UTC、ID 不可为空）。
3. 返回值语义：返回 `error` 时说明典型哨兵错误；返回业务错误码（`errcode`）时说明返回码含义。
4. 并发或副作用提示（如是否线程安全、是否可能阻塞）。

```go
// Sign 生成基于 HMAC-SHA256 的 UserSig。
// 载荷明文格式为 "sdk_app_id:user_id:expire_at"，返回格式为 "base64url(expire_at).hex(hmac)"。
func Sign(secret, sdkAppID, userID string, expireAt int64) string
```

```go
// Send 处理单聊消息发送请求：执行参数校验、client_msg_id 幂等去重、分配会话 seq、
// 持久化至 MySQL 并触发在线推送。
// 返回响应体及 internal/pkg/errcode 中定义的业务错误码；重复发送返回 errcode.OK 并标记 Duplicate。
func (s *Service) Send(ctx context.Context, sdkAppID, fromID string, body json.RawMessage) (any, int)
```

### 2.3 导出接口（Interface）

接口注释应说明抽象边界以及实现方必须遵守的契约（返回值含义、是否允许阻塞、错误策略）：

```go
// Pusher 定义业务层向在线用户下行推送的最小抽象，由接入层（gateway）实现。
type Pusher interface {
	// PushToUser 向指定租户下目标用户的在线连接投递下行帧，返回成功入队的连接数。
	// 实现方必须保证非阻塞，遇到慢连接时直接丢弃。
	PushToUser(sdkAppID, userID, cmd, pushID string, body any) int
}
```

### 2.4 结构体与字段注释

- 结构体上方说明其业务角色、对应 MySQL 表或协议对象。
- 并非所有字段都需要注释；以下几类字段**必须**注释：
  - 有特定格式或编码规则的字段（如 `ConvKey`、`UserSig`）。
  - 有明确枚举取值的字段（如 `Status`、`Platform`、`MultiLoginPolicy`）。
  - 带单位的数值字段（如秒、毫秒、纳秒）。
  - 受特定锁或原子操作保护的并发字段。

```go
// Conn 表示网关层维护的单条 WebSocket 长连接及其登录会话状态。
type Conn struct {
	ID string // 连接全局唯一标识（UUID）

	// 以下会话字段受 mu 保护，读写均须持锁。
	mu       sync.Mutex
	SDKAppID string
	UserID   string
	Platform string // 客户端平台，如 web / ios / android
	DeviceID string
	LoggedIn bool

	ws       *websocket.Conn
	sendCh   chan []byte  // 有界下行队列，仅允许 writeLoop 消费
	lastPong atomic.Int64 // 最近一次活跃时间戳（UnixNano）
	closed   atomic.Bool  // 保证 Close 幂等关闭
}
```

### 2.5 常量、错误码与哨兵变量

- 分组常量应在块首说明分组意图及取值区间（尤其错误码与消息类型枚举）。
- Redis 键格式常量须标注各占位符对应的业务字段。
- 哨兵错误（`ErrXxx`）应说明触发场景。

```go
const (
	onlineKeyFmt = "online:%s:%s"    // 在线路由键：online:{sdk_app_id}:{user_id}
	sessKeyFmt   = "sess:%s:%s:%s"   // 登录会话键：sess:{sdk_app_id}:{user_id}:{device_id}
)
```

```go
var (
	// ErrExpired 表示 UserSig 的 expire_at 早于当前时间，客户端需重新签发。
	ErrExpired = errors.New("usersig expired")
	// ErrInvalidSig 表示 UserSig 格式异常或 HMAC 签名校验未通过。
	ErrInvalidSig = errors.New("invalid usersig")
)
```

---

## 3. 函数内部（实现）注释规范

### 3.1 必须添加行内注释的场景

1. **非显而易见的业务规则或协议约定**：
   ```go
   // 延迟 200ms 关闭旧连接，确保 auth.kick 帧先经 writeLoop 刷写到客户端。
   go func() {
   	time.Sleep(200 * time.Millisecond)
   	c.Close()
   }()
   ```
2. **并发竞态与兜底路径**：
   ```go
   // 高并发重复发送时可能同时穿透 Redis 幂等检查，依赖 MySQL 唯一索引拦截并回查返回。
   if exist, e2 := s.store.FindByClientMsgID(ctx, sdkAppID, fromID, req.To, req.ClientMsgID); e2 == nil && exist != nil {
   	...
   }
   ```
3. **并发不变量、锁策略或时序约束**：
   ```go
   // 先释放读锁返回快照，避免调用方在遍历连接执行 Close/Send 时与 Hub 写锁产生死锁。
   ```
4. **刻意忽略错误的原因**：
   ```go
   // 幂等缓存回填失败不影响消息主流程，后续重复请求仍可由 MySQL 唯一索引兜底。
   _ = s.store.SetIdem(ctx, sdkAppID, fromID, req.To, req.ClientMsgID, IdemResult{
   	MsgID:     msg.MsgID,
   	MsgSeq:    msg.MsgSeq,
   	CreatedAt: msg.CreatedAt,
   }, s.cfg.C2C.IdemTTL)
   ```
5. **复杂算法或关键分支的分段引导**：长流程中可用简短分段注释分隔步骤（如校验 → 去重 → 落库 → 推送），但若函数过长应优先拆分子函数而非靠注释堆砌。

### 3.2 禁止编写的无效注释

- **复述代码字面意思**：
  ```go
  // 错误示例
  i++ // i 加 1
  if err != nil { // 如果出错就返回错误
  	return err
  }
  ```
- **大段注释掉的废弃代码**：历史实现由 Git 版本库保存，提交前必须删除无用的被注释代码块。
- **情绪化或无意义注释**：禁止出现牢骚、模糊吐槽或与工程无关的文字。
- **修改记录日志式注释**：不要在文件头维护“2026-xx-xx 张三修改了 xxx”的变更履历，此类信息属于 Git Commit History。

---

## 4. 特殊标记注释规范

项目统一约定以下 4 种标记，格式为 `// <TAG>(<关联切片或责任人>): <具体说明>`：

| 标记 | 含义 | 示例 |
| --- | --- | --- |
| `TODO` | 计划在后续切片或迭代补齐的功能/优化 | `// TODO(S9): 跨节点推送需改为投递 MQ im.msg.push，当前仅推本机 Hub。` |
| `FIXME` | 已知缺陷、边界问题或并发隐患，需优先修复 | `// FIXME(S1): ClearOnlineIfConn 读改删非原子操作，高并发重连可能误删新连接路由。` |
| `NOTE` | 关键设计背景、易踩坑约束提醒 | `// NOTE: conv_key 必须经 ConvKey 规范化排序，确保双方查询命中同一索引。` |
| `DEPRECATED` | 已废弃符号，必须注明替代接口 | `// DEPRECATED: 请改用 PushFrame，本方法将在下一协议版本移除。` |

- 禁止编写没有上下文的裸标记（如 `// TODO: 优化一下`）。
- 当对应切片完成或缺陷修复后，必须及时清理已完成的 `TODO` / `FIXME`。

---

## 5. 配置文件与脚本注释规范

### 5.1 YAML 配置文件（`configs/*.yaml`）

- 注释需说明配置项含义、单位、可选枚举值、环境变量覆盖名以及生产环境安全注意事项：

```yaml
auth:
  # 多端登录策略：kick_same_platform（同平台踢旧）| allow_multi（多端共存）| kick_all（踢全部旧端）
  multi_login_policy: "kick_same_platform"
  # 租户签名密钥映射：sdk_app_id -> secret（生产环境必须替换，严禁提交真实密钥）
  secrets:
    "10001": "dev_secret_change_me"
```

### 5.2 SQL 迁移脚本（`migrations/*.sql`）

- 表与字段备注属于**数据字典**，必须使用 MySQL `COMMENT`，规则与示例见 [MySQL 表设计规范 §5](./mysql-table-design.md)。
- 迁移脚本顶部可用简短中文说明本次变更意图（如「为存量表补齐 COMMENT」）；`-- +goose` 指令行保持原样。
- 禁止用大段 SQL 行尾 `--` 注释代替列 `COMMENT`：运维通过 `SHOW FULL COLUMNS` / 信息_schema 只能看到官方 COMMENT。

### 5.3 工具与验收脚本（`scripts/`）

- 在 `main.go` 顶部说明脚本用途、前置依赖服务（如 MySQL / Redis / 本机 IM 服务地址）以及典型运行命令。
- 端到端测试（`scripts/e2e`）的每个验收阶段应有清晰短注释标明对应切片场景（如 `// S1: 同平台二次登录踢旧`、`// S2: 重复 client_msg_id 幂等校验`）。

---

## 6. 正反示例对照

### 示例 1：导出函数注释

```go
// 不推荐：未以函数名开头，未说明规范化规则
// 生成会话key
func ConvKey(a, b string) string { ... }

// 推荐：符合 GoDoc 风格，明确排序规则与用途
// ConvKey 将单聊双方用户 ID 按字典序归一化为 "min:max"，
// 用于确保双方消息落在同一会话索引与序列号键下。
func ConvKey(a, b string) string { ... }
```

### 示例 2：错误码注释

```go
// 不推荐：缺少分段说明，维护者难以判断新错误码该填哪一段
const (
	AuthInvalidSig = 1001
	C2CInvalidParam = 2001
)

// 推荐：按协议文档明确分段范围与语义
const (
	// OK 表示请求处理成功。
	OK = 0

	// 鉴权 / 登录 1000–1099
	AuthInvalidSig   = 1001 // UserSig 签名无效或格式错误
	AuthExpired      = 1002 // UserSig 已过期
	AuthUnauthorized = 1003 // 连接未完成登录即发起业务请求

	// 单聊 2000–2099
	C2CInvalidParam = 2001 // 单聊请求参数缺失或非法
	C2CSendFailed   = 2002 // 单聊消息持久化失败
	C2CNotSupported = 2003 // 不支持的消息类型
)
```

### 示例 3：并发与生命周期说明

```go
// 不推荐：只复述代码，未说明为何使用 Ticker 和超时关闭
// 启动定时器检查连接
func (s *Server) WatchHeartbeat(ctx context.Context) { ... }

// 推荐：说明职责、退出方式及触发动作
// WatchHeartbeat 定期巡检本机所有连接的心跳活跃时间，超时连接将被主动关闭并触发清理；
// 当 ctx 被取消时退出循环，用于服务优雅停机。
func (s *Server) WatchHeartbeat(ctx context.Context) { ... }
```

---

## 7. Code Review 注释检查清单

提交与评审 PR 时，请逐项核对：

- [ ] 新增注释是否统一使用中文（技术术语可保留英文）且表述准确无歧义？
- [ ] 新增的包及导出类型、函数、方法、接口、哨兵错误是否具备以符号名开头的 GoDoc 注释？
- [ ] 结构体中的并发受保护字段、带单位字段、枚举取值字段是否已标注说明？
- [ ] 非显而易见的业务逻辑、并发兜底、刻意忽略错误的地方是否解释了“为什么”？
- [ ] 是否有遗留的无意义注释、过时注释或被大段注释掉的废弃代码？
- [ ] `TODO` / `FIXME` 是否标明了关联切片或责任人及具体待办内容？
- [ ] 新增/变更的 MySQL 表与字段是否具备中文 `COMMENT`（参见 [MySQL 表设计规范](./mysql-table-design.md)）？
