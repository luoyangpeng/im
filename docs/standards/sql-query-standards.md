# SQL 查询规范

本文档定义自建即时通信 IM 后端项目中 MySQL 查询与写入语句（DML：`SELECT` / `INSERT` / `UPDATE` / `DELETE`）的编写标准，配合 [编程规范](./coding-standards.md)、[注释规范](./comment-standards.md) 与 [MySQL 表设计规范](./mysql-table-design.md) 共同执行。

表结构、索引命名与迁移脚本（DDL）以 [MySQL 表设计规范](./mysql-table-design.md) 为准；本文档只约束「怎么查、怎么写」。

---

## 1. 适用范围与基本原则

- **适用范围**：`internal/<domain>/store.go` 中的全部 SQL、后台清理任务，以及 `migrations/` 中的数据订正语句。
- **技术栈**：`database/sql` + `go-sql-driver/mysql`，MySQL 8.0 InnoDB。引入 ORM 或查询构建器前必须先评审。
- **核心原则**：
  1. **性能优先**：写下每条语句时就要能说出它命中哪个索引；没有索引支撑的查询不允许上线。
  2. **结果有界**：返回行数、返回列、执行时间都必须有上限，任何查询都不能随数据量增长而无限变慢。
  3. **租户隔离**：业务表的每条语句都以 `sdk_app_id` 等值条件开头。
  4. **参数化**：外部输入只能通过占位符 `?` 进入 SQL，不得进入 SQL 文本。
  5. **SQL 只出现在 `store.go`**：`service.go` 及其他层不得出现 SQL 文本，也不得感知驱动错误。

---

## 2. 书写风格

- SQL 关键字与函数名大写，表名、列名保持小写 `snake_case`。
- 使用反引号原始字符串，多行语句按子句换行（`SELECT` / `FROM` / `WHERE` / `ORDER BY` / `LIMIT` 各占一行）。
- **禁止 `SELECT *`**：必须显式列出列名，且顺序与 `Scan` 参数一一对应。`SELECT *` 会在加列后导致 `Scan` 列数不匹配、多取大字段，并使覆盖索引失效。
- `INSERT` 必须显式列出列名，禁止依赖表的列顺序。
- 同一实体被多个查询返回时，将列清单提取为包级常量、扫描逻辑提取为私有函数（如 `scanMessage`），避免各处列顺序不一致。拼接包内编译期常量不属于动态拼接。
- 单表查询不使用表别名；`JOIN` 时所有列必须带表别名限定。
- 状态、类型等枚举值通过占位符传入具名常量，禁止在 SQL 文本中写魔法值。
- 不使用存储过程、触发器、视图、自定义函数承载业务逻辑。

```go
// 推荐
err := s.db.QueryRowContext(ctx, `
SELECT msg_id, msg_seq, status, created_at
FROM im_c2c_messages
WHERE sdk_app_id = ? AND msg_id = ?`,
	sdkAppID, msgID,
).Scan(&msg.MsgID, &msg.MsgSeq, &msg.Status, &createdAt)

// 不推荐：SELECT *、单行堆叠、状态魔法值写死在 SQL 中
row := s.db.QueryRowContext(ctx, "select * from im_c2c_messages where msg_id = ? and status = 'normal'", msgID)
```

---

## 3. 安全与多租户

### 3.1 参数化（红线）

- 所有外部输入（客户端字段、REST 参数、回调内容）只能作为占位符参数传入。
- **严禁**使用 `fmt.Sprintf`、字符串相加等方式把变量拼进 SQL 文本。

### 3.2 无法参数化的动态片段

排序列、排序方向、表名等不能使用占位符的片段，必须通过**白名单映射**得到，禁止直接使用外部传入的字符串：

```go
// sortColumns 是允许客户端指定的排序列白名单，键为协议字段，值为实际列名。
var sortColumns = map[string]string{
	"created_at": "created_at",
	"updated_at": "updated_at",
}

col, ok := sortColumns[req.SortBy]
if !ok {
	return nil, ErrInvalidSort
}
```

### 3.3 `IN` 列表

- 占位符按元素个数生成（`?, ?, ?`），元素值仍作为参数传入。
- 空列表必须在 Go 侧提前返回，禁止生成 `IN ()`。
- 单批元素数约定不超过 100 个，超出则分批查询。列表过长会放大解析与优化开销，且等值范围数达到 `eq_range_index_dive_limit`（默认 200）后，优化器由 index dive 改为索引统计估算，执行计划可能劣化。

### 3.4 `LIKE`

- 用户输入用于 `LIKE` 时必须转义 `%`、`_`、`\`。
- 禁止前导通配（`LIKE '%xx'`、`LIKE '%xx%'`），见 4.2。

### 3.5 多租户隔离（红线）

- 业务表的 `SELECT` / `UPDATE` / `DELETE` 必须在 `WHERE` 中包含 `sdk_app_id = ?` 等值条件，即使另一个条件（如 `msg_id`）本身已足够唯一。
- `JOIN` 时每张表都必须带 `sdk_app_id` 条件，并在关联条件中对齐。
- 跨租户的系统级任务（如按 `expire_at` 清理过期消息）属于例外，必须在方法 GoDoc 中注明「跨租户」及原因。

---

## 4. 索引与性能

### 4.1 上线前必须 `EXPLAIN`

新增或修改的每条查询，都要在接近生产数据量的环境执行 `EXPLAIN`（需要实际耗时可用 `EXPLAIN ANALYZE`，MySQL 8.0.18+），并满足：

| 字段 | 要求 |
| --- | --- |
| `type` | 在线路径应为 `const` / `eq_ref` / `ref` / `range`。`ALL`（全表扫描）禁止上线；`index`（全索引扫描）仅允许用于小表并经评审 |
| `key` | 非 `NULL`，且是预期的索引 |
| `rows` | 预估扫描行数与实际返回行数处于同一数量级；相差悬殊说明索引选择性不足 |
| `Extra` | 结果集无法保证小而有界时，不得出现 `Using filesort`、`Using temporary`；出现 `Using index`（覆盖索引）为佳 |

- 优化器选错索引时，先检查统计信息（`ANALYZE TABLE`）和索引设计；`FORCE INDEX` 等索引提示须经评审并在注释中说明原因。
- 需要新增索引时，按 [MySQL 表设计规范](./mysql-table-design.md) 走迁移脚本，并先更新 [05-data-model.md](../architecture/05-data-model.md)。

### 4.2 让索引生效的写法

| 问题 | 不推荐 | 推荐 |
| --- | --- | --- |
| 隐式类型转换 | `sdk_app_id = 10001`（列为 `VARCHAR`，Go 侧传了整数） | Go 参数类型与列类型一致，传字符串 `"10001"` |
| 在索引列上使用函数 | `DATE(created_at) = ?` | `created_at >= ? AND created_at < ?` |
| 在索引列上做运算 | `msg_seq + 1 > ?` | `msg_seq > ?`（在 Go 侧算好） |
| 前导通配 | `nick LIKE '%王%'` | 前缀匹配 `LIKE '王%'`，或交给搜索组件 |
| 违反最左前缀 | `WHERE conv_key = ?` | `WHERE sdk_app_id = ? AND conv_key = ?` |
| 范围条件在前 | 联合索引中范围列排在等值列之前 | 等值列在前、范围列在后，范围列之后的索引列无法再用于定位 |
| 跨列 `OR` | `from_id = ? OR to_id = ?` | 拆成两条走各自索引的查询，用 `UNION ALL` 合并 |
| 负向条件 | `status != ?`、`NOT IN`、`NOT LIKE` 作为主过滤条件 | 改为正向枚举 `status IN (?, ?)`，或仅作为索引过滤后的附加条件 |
| 关联列不一致 | `JOIN` 两侧列的类型、字符集或排序规则不同 | 保持类型、长度、字符集、排序规则一致 |

其中隐式类型转换最容易被忽略：本项目的 `sdk_app_id`、`user_id`、`group_id` 等业务 ID 都是 `VARCHAR`，字符串列与数字比较时 MySQL 会把**列值**转成数字再比较，索引随即失效，退化为全表扫描。

### 4.3 只取需要的列和行

- **覆盖索引**：只需要索引内的列时（判断存在、取 `msg_seq`、取 `id`），只查这些列，避免回表。
- **存在性判断**使用 `SELECT 1 ... LIMIT 1`，禁止用 `COUNT(*) > 0`。
- **`COUNT`**：在线路径禁止对无上界的范围做 `COUNT(*)`。未读数、成员数等计数使用 Redis 或冗余计数列，MySQL 只作为重建源。
- **`MAX` / `MIN`** 必须能直接从索引端点读取，例如按 `uniq_conv_seq (sdk_app_id, conv_key, msg_seq)` 取会话最大 `msg_seq`：

```sql
SELECT COALESCE(MAX(msg_seq), 0)
FROM im_c2c_messages
WHERE sdk_app_id = ? AND conv_key = ?
```

- **大字段按需读取**：`content`、`custom`、`extra` 等 `JSON` 列只在确实需要时查询，仅取摘要或状态的场景不带出。

### 4.4 分页

- **在线接口禁止 `OFFSET` 深分页**。`LIMIT 100000, 20` 需要扫描并丢弃前 100000 行，耗时随页码线性增长。统一使用游标（seek）分页，以上一页最后一行的排序键作为下一页的起点：

```sql
-- 单聊漫游：沿 uniq_conv_seq 逆序扫描，耗时与翻到第几页无关
SELECT msg_id, from_id, to_id, msg_seq, msg_type, content, status, created_at, revoked_at
FROM im_c2c_messages
WHERE sdk_app_id = ? AND conv_key = ? AND msg_seq < ?
ORDER BY msg_seq DESC
LIMIT ?
```

- **必须带 `LIMIT`**：返回多行的查询一律带 `LIMIT`，且由服务端夹紧上限（定义为具名常量），不能直接使用客户端传入的值。
- **是否还有下一页**：多取一条（`LIMIT n+1`）来判断，禁止为此额外执行 `COUNT(*)`。
- **`ORDER BY` 必须走索引且结果确定**：排序列与索引顺序一致；排序键不唯一时追加唯一列（如 `id`）作为决胜列，否则翻页会重复或漏行。
- **多列游标展开书写**：MySQL 对行构造器范围比较（`(a, b) < (?, ?)`）的索引利用不充分，应展开为等价形式：

```sql
WHERE sdk_app_id = ? AND user_id = ?
  AND (last_time < ? OR (last_time = ? AND id < ?))
ORDER BY last_time DESC, id DESC
LIMIT ?
```

- 管理后台确需跳页时可使用 `OFFSET`，但必须限制最大偏移量，超出后引导使用筛选条件或游标。

### 4.5 `JOIN` 与子查询

- 在线路径的 `JOIN` 不超过 3 张表，关联列必须有索引，且以结果集小的表作为驱动表。
- **禁止跨业务域 `JOIN`**（如 `im_c2c_messages` 关联 `im_profiles`）：不同域的表在后续切片会拆到不同服务或库，应在 `service.go` 通过接口分别查询后组装。
- 优先使用 `JOIN` 或分步查询替代相关子查询；`IN (子查询)` 须确认执行计划未退化。
- 默认使用 `UNION ALL`；`UNION` 会为去重产生临时表，仅在确实需要去重时使用。

### 4.6 禁止 N+1 查询

- 禁止在循环内逐条执行 SQL。需要按一批 ID 取数据时，使用一次 `IN` 批量查询后在内存中组装，批大小遵循 3.3。

```go
// 不推荐：每个成员一次查询
for _, id := range userIDs {
	p, err := s.FindProfile(ctx, sdkAppID, id)
	// ...
}

// 推荐：一次批量查询，返回 map 供调用方按 ID 取用
profiles, err := s.FindProfiles(ctx, sdkAppID, userIDs)
```

### 4.7 `JSON` 列

- `JSON` 列不得出现在 `WHERE`、`ORDER BY`、`GROUP BY`、`JOIN` 条件中，这类表达式无法使用普通索引。
- 确需按 `JSON` 内某字段过滤时，通过迁移将其提升为独立列或「生成列 + 索引」，并同步数据模型文档。

### 4.8 排序与聚合

- 禁止 `ORDER BY RAND()`。
- 在线路径禁止对大范围数据做 `GROUP BY`、`DISTINCT` 与多表聚合；统计报表类需求走异步任务或离线汇总表。

---

## 5. 写入规范

### 5.1 `INSERT`

- 显式列名，时间列由应用传入（见 5.5）。
- 批量写入使用多行 `VALUES`，单批不超过 500 行，同时保证语句体积远小于 `max_allowed_packet`、占位符总数不超过 65535。
- 批量写入失败是整条语句失败，调用方必须能够整批重试（依赖唯一索引保证幂等）。

### 5.2 `UPDATE` / `DELETE`

- **必须带 `WHERE`，且条件命中索引**。未命中索引的更新会扫描并锁住大量无关的行。
- 优先按唯一键定位单行；按状态流转更新时把前置状态写进条件，用 `RowsAffected` 判断是否成功，避免「先查后改」的竞态：

```sql
UPDATE im_c2c_messages
SET status = ?, revoked_at = ?
WHERE sdk_app_id = ? AND msg_id = ? AND status = ?
```

- `RowsAffected` 返回的是**实际发生变化**的行数（DSN 未启用 `clientFoundRows`）。结果为 0 可能是记录不存在，也可能是状态已变更，需要区分时再按唯一键回查，不能直接判定为「不存在」。
- 只更新发生变化的列，禁止整行覆盖写。
- 禁止更新唯一键列与分片键列（`sdk_app_id`、`conv_key`、`group_id`、`user_id` 等）。

### 5.3 幂等与 Upsert

- 幂等写入遵循「直接 `INSERT` + 唯一索引冲突兜底」：捕获 MySQL `1062` 并在 `store.go` 转换为 `ErrDuplicateKey`，再由 `service.go` 回查返回首次结果。不要用「先 `SELECT` 再 `INSERT`」代替唯一索引。
- **禁止 `INSERT IGNORE`**：它会把数据截断、非空约束等其他错误一并降级为警告。
- **禁止 `REPLACE INTO`**：其实际行为是「删除 + 插入」，会改变主键 `id` 并丢失未指定的列。
- `INSERT ... ON DUPLICATE KEY UPDATE` 仅用于**只有一个唯一索引**的表（如 `im_conversations` 按会话更新镜像）。存在多个唯一索引的表（如 `im_c2c_messages`）禁止使用，因为命中哪个索引、更新哪一行是不确定的；这类表的覆盖写在事务内按各唯一键显式处理。引用待插入值时使用行别名（MySQL 8.0.19+），不使用已弃用的 `VALUES()` 函数：

```sql
INSERT INTO im_conversations (sdk_app_id, user_id, conv_id, last_msg_seq, updated_at)
VALUES (?, ?, ?, ?, ?) AS new
ON DUPLICATE KEY UPDATE
	last_msg_seq = GREATEST(im_conversations.last_msg_seq, new.last_msg_seq),
	updated_at   = new.updated_at
```

### 5.4 批量变更与清理任务

- 大批量 `UPDATE` / `DELETE` 必须分批，单批不超过 1000 行，批与批之间短暂让出，避免长事务、大量行锁与主从延迟。
- 推荐「先按索引取一批主键，再按主键删除」，锁范围最小：

```sql
-- 第一步：沿 idx_expire_at 取一批主键
SELECT id FROM im_c2c_messages WHERE expire_at < ? ORDER BY expire_at LIMIT ?

-- 第二步：按主键删除这一批
DELETE FROM im_c2c_messages WHERE id IN (?, ?, ...)
```

- 后台任务的每一批都使用独立的带超时 context，并响应 `ctx.Done()` 及时退出。
- 线上数据订正必须以迁移脚本或经评审的脚本执行：先用同条件 `SELECT` 确认影响行数，再分批执行。

### 5.5 时间

- 时间值一律由应用以 `time.Now().UTC()` 生成并作为参数传入，写入前截断至微秒（`Truncate(time.Microsecond)`），与 `DATETIME(6)` 精度一致。
- **禁止在 SQL 中使用 `NOW()`、`CURRENT_TIMESTAMP`、`SYSDATE()`**：它们取决于数据库会话时区，且无法在测试中控制。
- 时间范围统一使用左闭右开区间（`>= ? AND < ?`），不使用 `BETWEEN`。

---

## 6. 事务与锁

- **能用单条语句完成的操作不开事务**；单条语句本身就是原子的。
- **事务必须短**：事务内禁止任何 Redis、HTTP、MQ 调用与耗时计算。先在事务外准备好数据，提交成功后再写缓存、发推送。
- **事务内所有语句必须通过 `*sql.Tx` 执行**，禁止混用 `s.db`。混用的语句会从连接池取另一条连接，既不在事务内，又可能与本事务互相等锁。
- `BeginTx` 成功后立即 `defer` 回滚，保证任何提前返回都能释放连接与锁：

```go
tx, err := s.db.BeginTx(ctx, nil)
if err != nil {
	return fmt.Errorf("begin tx: %w", err)
}
// Commit 成功后 Rollback 返回 sql.ErrTxDone，可安全忽略。
defer func() { _ = tx.Rollback() }()

// ... 通过 tx.ExecContext / tx.QueryRowContext 执行语句

if err := tx.Commit(); err != nil {
	return fmt.Errorf("commit tx: %w", err)
}
```

- **固定加锁顺序**：一个事务要修改多行时，按确定的顺序访问（如双向好友关系按用户 ID 字典序），全包保持一致，避免死锁。
- **锁定读要精确**：`SELECT ... FOR UPDATE` 只能通过唯一索引等值命中已存在的行。范围条件或未命中的锁定读会产生间隙锁，放大锁范围并引发死锁。能用 5.2 的条件更新解决时，不使用锁定读。
- **隔离级别**使用 MySQL 默认的 `REPEATABLE READ`，代码中不单独修改；确需调整须评审。
- **死锁与锁等待超时**：
  - `1213`（死锁）：整个事务已被 MySQL 回滚，可整体重试，次数不超过 3 次并带退避。
  - `1205`（锁等待超时）：默认只回滚当前语句，事务仍然存活，必须显式 `Rollback` 后再决定是否重试。
  - 重试的前提是事务体本身幂等。

---

## 7. Go `database/sql` 使用规范

### 7.1 Context 与超时

- 一律使用带 `Context` 的方法（`QueryContext`、`QueryRowContext`、`ExecContext`、`BeginTx`），禁止使用不带 context 的版本。
- `store.go` 的方法只接收并透传上游 `ctx`，不得自行使用 `context.Background()`；超时由调用链上游按 [编程规范 §7.1](./coding-standards.md) 派生。
- context 超时只会让客户端放弃等待并断开连接，服务端语句不保证立即终止。耗时不确定的只读查询（管理后台、统计类）应同时加执行时间上限提示：

```sql
SELECT /*+ MAX_EXECUTION_TIME(1000) */ msg_id, created_at
FROM im_c2c_messages
WHERE sdk_app_id = ? AND created_at >= ? AND created_at < ?
LIMIT ?
```

### 7.2 语句与结果集

- 取单行用 `QueryRowContext`，取多行用 `QueryContext`，不返回行的语句用 `ExecContext`。对不返回行的语句使用 `QueryContext` 会一直占用连接直到结果集被关闭。
- `QueryContext` 成功后必须立即 `defer rows.Close()`，遍历结束后必须检查 `rows.Err()`。未关闭的结果集会长期占用连接，最终耗尽连接池。
- 按 `LIMIT` 预分配切片容量；禁止把无上界的结果集整体读入内存。

```go
rows, err := s.db.QueryContext(ctx, query, sdkAppID, convKey, beforeSeq, limit+1)
if err != nil {
	return nil, fmt.Errorf("list c2c messages: %w", err)
}
defer rows.Close()

msgs := make([]*Message, 0, limit+1)
for rows.Next() {
	msg, err := scanMessage(rows)
	if err != nil {
		return nil, fmt.Errorf("scan c2c message: %w", err)
	}
	msgs = append(msgs, msg)
}
if err := rows.Err(); err != nil {
	return nil, fmt.Errorf("iterate c2c messages: %w", err)
}
```

### 7.3 类型映射

- 可空列使用 `sql.Null*` 或指针接收，禁止用零值掩盖 `NULL`。
- Go 参数类型必须与列类型一致（见 4.2 隐式类型转换）。
- 时间列读出后统一 `.UTC()`；DSN 必须包含 `parseTime=true&loc=UTC`。
- `JSON` 列以 `[]byte` 读写，序列化与反序列化在 `store.go` 内完成。

### 7.4 错误转换

驱动层错误必须在 `store.go` 内转换，`service.go` 不得依赖驱动包：

| 底层错误 | 转换方式 |
| --- | --- |
| `sql.ErrNoRows` | 按业务语义返回 `(nil, nil)` 或领域哨兵错误 |
| MySQL `1062` 唯一键冲突 | 包级哨兵错误 `ErrDuplicateKey` |
| MySQL `1213` 死锁、`1205` 锁等待超时 | 在 `store.go` 内按第 6 节处理或转换为哨兵错误 |
| 其他错误 | `fmt.Errorf("<action>: %w", err)` 包装后上抛 |

- 原始 SQL 错误信息不得出现在任何对客户端的响应中，服务边界统一返回 `internal/pkg/errcode` 错误码。

### 7.5 连接与预编译

- 业务包只使用 `cmd/im` 注入的 `*sql.DB`，禁止自行 `sql.Open`；连接池参数统一由 `internal/config` 管理。
- 连接池是有限资源：长事务、未关闭的结果集、慢查询都会挤占连接，进而拖慢所有请求。
- 驱动默认对带参数的语句执行「预编译 → 执行 → 关闭」多次网络交互。若压测确认这是热点路径的瓶颈，可评估在 DSN 启用 `interpolateParams=true`（客户端插值，单次往返，`utf8mb4` 下可用），或在 `Store` 初始化时预编译并复用 `*sql.Stmt`。此类调整须经压测与评审后全局统一实施。

---

## 8. 可观测性与慢查询治理

- 存储错误由 `service.go` 记录结构化日志并更新 `internal/pkg/metrics` 计数器；日志带 `sdk_app_id` 与定位所需的业务 ID。
- 日志中禁止打印含用户消息正文的 SQL 参数，禁止打印 DSN 与数据库密码（对齐 [编程规范 §8.2](./coding-standards.md)）。
- 建议数据库开启慢查询日志（`slow_query_log`），并在测试环境开启 `log_queries_not_using_indexes` 以尽早发现缺索引的语句。
- 出现慢查询的处理顺序：`EXPLAIN` 确认执行计划 → 修正写法（第 4 节）→ 调整或新增索引（走迁移）→ 评估缓存或异步化。不得用单纯调大超时来掩盖问题。

---

## 9. 面向分库分表与读写分离的兼容约定

按 [05-data-model.md §2](../architecture/05-data-model.md) 的演进规划，查询须提前保持兼容：

- **携带分片键**：新增查询优先带上所在表的分片键——`im_c2c_messages` 为 `(sdk_app_id, conv_key)`，`im_group_messages` 为 `(sdk_app_id, group_id)`，用户维表为 `(sdk_app_id, user_id)`。
- 确实只能按非分片键定位的查询（如按 `msg_id`），在方法 GoDoc 中注明，便于分表时集中改造。
- 禁止依赖自增主键 `id` 表达跨会话的全局顺序；会话内顺序以 `msg_seq` 为准。
- 禁止跨业务域 `JOIN`（见 4.5）。
- 当前所有读写均走主库。后续引入只读副本后，幂等回查、`msg_seq` 回源、写后立即读取等强一致场景仍必须读主库。

---

## 10. 禁止项速查

- `SELECT *`、`INSERT` 不写列名。
- 字符串拼接外部输入进 SQL。
- 业务表语句缺少 `sdk_app_id` 条件。
- 不带 `WHERE` 或未命中索引的 `UPDATE` / `DELETE`。
- 返回多行却不带 `LIMIT`；在线接口使用 `OFFSET` 深分页。
- 在索引列上使用函数、运算或产生隐式类型转换。
- 前导通配 `LIKE`、`ORDER BY RAND()`、对 `JSON` 列过滤或排序。
- 循环内逐条查询（N+1）。
- `INSERT IGNORE`、`REPLACE INTO`、在多唯一索引表上使用 `ON DUPLICATE KEY UPDATE`。
- SQL 中使用 `NOW()` / `CURRENT_TIMESTAMP`。
- 事务内调用 Redis / HTTP / MQ；事务内混用 `s.db`。
- 结果集不 `Close`、不检查 `rows.Err()`。
- 跨业务域 `JOIN`；在 `service.go` 中出现 SQL 或驱动错误判断。

---

## 11. 评审检查项

提交含 SQL 的变更时，Code Review 至少核对：

- [ ] 是否显式列出列名，且与 `Scan` 顺序一致？
- [ ] 是否全部使用占位符，动态片段是否来自白名单？
- [ ] `WHERE` 是否包含 `sdk_app_id`，并尽量携带分片键？
- [ ] 是否附上 `EXPLAIN` 结果，`type` / `key` / `Extra` 是否符合 4.1？
- [ ] Go 参数类型是否与列类型一致，有无隐式类型转换？
- [ ] 多行查询是否带 `LIMIT` 且服务端夹紧上限，分页是否为游标方式？
- [ ] 是否存在循环内查询，批量操作是否分批？
- [ ] `UPDATE` / `DELETE` 是否命中索引，是否检查 `RowsAffected`？
- [ ] 事务是否足够短，是否全部通过 `tx` 执行，是否 `defer` 回滚？
- [ ] 是否使用 `*Context` 方法，结果集是否关闭并检查 `rows.Err()`？
- [ ] 驱动错误是否已在 `store.go` 转换为领域语义？
- [ ] 需要新索引时，是否已更新 [05-data-model.md](../architecture/05-data-model.md) 并新增迁移脚本？
