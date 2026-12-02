# MySQL 表设计规范

本文档定义自建即时通信 IM 后端项目的 MySQL 表结构设计标准，配合 [编程规范](./coding-standards.md)、[注释规范](./comment-standards.md) 与 [05-data-model.md](../architecture/05-data-model.md) 共同执行。

所有表结构变更必须以 `migrations/` 下的 goose SQL 脚本提交，禁止在业务 `store.go` 中硬编码 DDL。查询与写入语句（DML）的编写标准见 [SQL 查询规范](./sql-query-standards.md)。

---

## 1. 适用范围与基本原则

- **适用范围**：`migrations/*.sql` 中的建表、改表、索引与数据字典类变更。
- **引擎与字符集**：统一 `ENGINE=InnoDB`，`DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`。
- **多租户隔离**：业务表必须以 `sdk_app_id` 作为第一隔离维度；业务索引原则上以 `sdk_app_id` 为前缀字段。
- **时间统一 UTC**：时间列统一 `DATETIME(6)`，写入与对外返回均使用 UTC，禁止依赖宿主机本地时区。
- **可读性优先**：表、列、索引命名语义清晰；**表与字段必须具备中文 COMMENT**，便于运维与评审。

---

## 2. 命名规范

### 2.1 表名

- **强制统一前缀 `im_`**：所有业务表物理表名必须以 `im_` 开头（如 `im_c2c_messages`、`im_group_members`、`im_groups`、`im_conversations`）。
- `im_` 之后使用全小写 `snake_case`，业务含义清晰的**复数**名词。
- 禁止无业务前缀的泛化名（如 `data`、`info`、`record`），也禁止省略 `im_` 的裸业务名（如禁止再建 `c2c_messages`）。
- 中间表 / 关联表使用双方实体名组合并加前缀（如 `im_group_members`），避免仅用 `rel`、`map`。
- goose 迁移元表（`goose_db_version`、`goose_lock`）为工具表，**不**加 `im_` 前缀。
- 文档与代码注释中提及物理表时，一律写带前缀的全名，避免与逻辑模型简称混淆。

### 2.2 字段名

- 统一 `snake_case`，与协议 JSON 字段风格一致。
- 主键统一命名为 `id`；业务侧对外 ID 使用具名列（如 `msg_id`、`user_id`、`group_id`），禁止单独使用含义不明的 `uid` / `mid`。
- 布尔语义优先用明确状态枚举字符串或 `TINYINT`，命名避免双重否定（如不用 `is_not_deleted`）。
- 时间字段统一后缀：`_at`（时刻）、`_until`（截止时刻）；禁止混用 `time` / `date` / `timestamp` 后缀表达同一语义。

### 2.3 索引名

| 类型 | 前缀 | 示例 |
| --- | --- | --- |
| 主键 | `PRIMARY`（默认） | `PRIMARY KEY (id)` |
| 唯一索引 | `uniq_` | `uniq_client_msg`、`uniq_conv_seq` |
| 普通索引 | `idx_` | `idx_expire_at` |
| 外键（若使用） | `fk_` | `fk_group_members_group` |

- 索引名应体现核心列意图，避免 `uniq_1`、`idx_a_b_c` 这类无语义编号。
- 同一表内索引名必须唯一。

---

## 3. 字段类型约定

| 场景 | 推荐类型 | 说明 |
| --- | --- | --- |
| 聚簇主键 | `BIGINT UNSIGNED NOT NULL AUTO_INCREMENT` | 所有业务表默认使用自增 `id` |
| 租户 / 用户 / 设备等业务 ID | `VARCHAR(64)`（按需调整上限） | 严禁包含 `:` 分隔符 |
| 客户端消息 ID | `VARCHAR(128)` | 幂等键组成部分 |
| 会话归一化键 | `VARCHAR(130)` | 如 `conv_key = min:max` |
| 枚举状态 | `VARCHAR(16)` 或更短定长 | 取值写入 COMMENT；高频极简枚举可用 `TINYINT` |
| 消息类型等小整数枚举 | `SMALLINT` / `TINYINT` | 与协议常量对齐 |
| 半结构化内容 | `JSON NOT NULL` | 如 `content`、`custom`、`extra` |
| 时刻 | `DATETIME(6)` | UTC；可空列显式 `NULL DEFAULT NULL` |
| 计数 / 序列号 | `BIGINT` / `BIGINT UNSIGNED` | 如 `msg_seq` |

补充约束：

- 禁止使用 `TEXT`/`BLOB` 承载本可用 `JSON` 或定长 `VARCHAR` 表达的结构化数据（附件二进制走 OSS）。
- 金额、精确小数等场景若后续出现，使用 `DECIMAL`，禁止用浮点类型。
- 字符列必须评估长度上限，避免无脑 `VARCHAR(255)`；索引前缀长度需满足 InnoDB 限制。

---

## 4. 表结构必备要素

每张业务表至少包含：

1. **`id`**：`BIGINT UNSIGNED` 自增主键。
2. **`sdk_app_id`**：多租户隔离字段（系统级元表除外，须在评审中注明）。
3. **审计时间**：至少 `created_at`；有更新语义的表增加 `updated_at`。
4. **表级 COMMENT** 与 **列级 COMMENT**（见第 5 节）。
5. **明确的唯一约束**：支撑幂等、业务定位的唯一键必须落在 MySQL，不能只靠应用层去重。

建表示例（节选）：

```sql
CREATE TABLE IF NOT EXISTS im_c2c_messages (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键 ID',
    sdk_app_id    VARCHAR(64)     NOT NULL COMMENT '租户应用 ID',
    msg_id        VARCHAR(64)     NOT NULL COMMENT '服务端消息 ID',
    -- ...
    created_at    DATETIME(6)     NOT NULL COMMENT '创建时间（UTC）',
    PRIMARY KEY (id),
    UNIQUE KEY uniq_msg_id (sdk_app_id, msg_id),
    KEY idx_expire_at (expire_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
  COMMENT='单聊消息持久化表';
```

---

## 5. 备注（COMMENT）规范（强制）

> **红线**：新建表、新增字段时，**表 COMMENT 与字段 COMMENT 缺一不可**。存量缺失必须通过后续迁移补齐，不得长期空缺。

### 5.1 表备注

- 使用中文简述表职责与边界（一句话，可含关键约束提示）。
- 写在 `CREATE TABLE` 末尾：`COMMENT='...'`。
- 示例：`COMMENT='单聊消息持久化表'`、`COMMENT='群成员关系表'`、`COMMENT='入群申请记录表'`。
- **禁止**在表/字段 COMMENT 中写入开发切片、迭代批次或需求编号（如 `S6`、`S10 Public 审批流`）；切片归属写在架构文档或迁移文件名/提交说明中，不落库。

### 5.2 字段备注

- 每个字段使用 `COMMENT '...'`，说明业务含义；枚举/状态字段须列出主要取值。
- 带单位或时区语义的字段须在备注中写明（如「UTC」「秒」「字节」）。
- 可空字段说明「为空表示…」的业务语义（如「为空表示未撤回」）。
- 与表备注相同：**禁止**写入切片/迭代编号。

推荐写法：

```sql
status     VARCHAR(16) NOT NULL DEFAULT 'normal' COMMENT '消息状态：normal / pending / revoked / rejected',
expire_at  DATETIME(6) NULL DEFAULT NULL COMMENT '过期时间（UTC）；为空表示未设置过期',
revoked_at DATETIME(6) NULL DEFAULT NULL COMMENT '撤回时间（UTC）；为空表示未撤回',
```

### 5.3 变更时同步备注

- `ADD COLUMN` 必须带 `COMMENT`。
- 修改字段语义时，使用 `MODIFY COLUMN` / `CHANGE COLUMN` **同步更新 COMMENT**，禁止只改类型不改备注。
- 仅补备注的迁移也应提供可逆的 `-- +goose Down`（可恢复为空或保留注释，但需在脚本中显式处理）。

### 5.4 评审检查项

提交含 DDL 的变更时，Code Review 至少核对：

- [ ] 表是否有中文 `COMMENT`？
- [ ] 每个字段是否有中文 `COMMENT`？
- [ ] COMMENT 是否未夹带切片/迭代编号（如 `S10`）？
- [ ] 枚举/状态取值是否写进字段备注？
- [ ] 时间字段是否标明 UTC？
- [ ] 文档 [05-data-model.md](../architecture/05-data-model.md) 是否已同步？

---

## 6. 索引与约束设计

- **唯一索引**用于幂等与精确定位（如 `client_msg_id`、`msg_id`、`(conv_key, msg_seq)`）。
- **普通索引**服务于高频查询与后台清理（如 `expire_at`）；避免重复、冗余的低选择性索引。
- 联合索引遵循最左前缀原则，多租户场景优先 `sdk_app_id` 打头。
- `pending` 等可空序列号场景可利用「唯一索引允许多个 NULL」特性，但须在备注与数据模型文档中写明。
- 当前阶段**不强制物理外键**；关联完整性由应用事务与唯一约束保证。若引入外键，必须评估写入热点与级联策略。
- 索引为查询服务：新增索引前先按 [SQL 查询规范 §4](./sql-query-standards.md) 确认查询写法与 `EXPLAIN` 结果，避免用加索引弥补写法问题。

---

## 7. 迁移脚本规范

- 文件命名：`NNNNN_snake_case_description.sql`（如 `00001_init_c2c_messages.sql`），版本号递增且不复用。
- 每个脚本同时提供 `-- +goose Up` 与 `-- +goose Down`。
- 多语句使用 `-- +goose StatementBegin` / `-- +goose StatementEnd` 包裹。
- **禁止修改已在共享/生产环境执行过的历史迁移内容来“改历史”**；结构演进（含补 COMMENT）一律新增版本。
- **仅纯本地开发、且可全体重建库时**，允许改写尚未合入共享环境的早期迁移（例如统一 `im_` 表前缀），改写后需丢弃本地库并重新 `migrate up`，禁止依赖 RENAME 叠床架屋。
- 本地开发可开 `mysql.auto_migrate`；生产关闭自动迁移，发布前用 `cmd/migrate` 执行。

---

## 8. 与数据模型文档的关系

- 逻辑模型与索引意图以 [05-data-model.md](../architecture/05-data-model.md) 为准。
- 物理 DDL（含 COMMENT、引擎、字符集、默认值）以 `migrations/` 为准。
- 新增或变更表时：**先更新数据模型文档，再提交迁移脚本**，两者字段名、唯一键、状态枚举保持一致。
