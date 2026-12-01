# 11 智能客服 Desk

对齐腾讯云 [即时通信 IM 开发指引](https://cloud.tencent.com/document/product/269/105570) 中的 **Desk 智能客服**：基于生成式 AI 的一站式在线客服，提供三端（用户端、坐席工作台、管理端）、四类角色（用户、员工、管理员、超级管理员）、两大能力（智能机器人、人工客服）。

自建原则：**复用 IM 消息 / 会话 / 推送 / 审核**，Desk 域只承载客服业务状态；**不自研大模型训练**，通过 LLM Adapter 对接外部模型。

## 1. 能力范围

| 能力 | 说明 |
| --- | --- |
| 用户端 | App / Web / 小程序等；发起咨询、机器人对话、转人工、评价；可提供含 UI 组件 |
| 坐席工作台 | 排队列表、会话接待、快捷回复、内部备注、转接、置忙置闲 |
| 管理端 | 技能组、排班、坐席、机器人策略、知识库、工单字段、质检与报表 |
| 智能机器人 | 欢迎语、FAQ、多轮流程、RAG + LLM；可配置转人工规则 |
| 人工客服 | 技能组路由、排队、超时升级、溢出、工单闭环 |
| 接入方式 | 「配置即用」管理端开箱；或用户端 UIKit 少量开发嵌入业务 App |

## 2. 逻辑架构

```mermaid
flowchart TB
  subgraph clients [Clients]
    User[Desk_User_Client]
    Agent[Agent_Workbench]
    Admin[Desk_Admin]
  end

  subgraph im [IM_Core]
    Conn[Conn_Gateway]
    C2C[C2C_Chat]
    Conv[Conversation]
    Push[Push]
    Audit[Moderation]
  end

  subgraph desk [Desk_Domain]
    Session[Session_Service]
    Bot[Bot_Service]
    Route[Routing_Service]
    Ticket[Ticket_Service]
    KB[Knowledge_Indexer]
  end

  subgraph external [External]
    LLM[LLM_API]
    Vec[(Vector_Store)]
  end

  User --> Conn
  Agent --> Session
  Admin --> Session
  Admin --> Bot
  Admin --> KB
  Conn --> Session
  Session --> C2C
  Session --> Bot
  Session --> Route
  Bot --> LLM
  Bot --> Vec
  KB --> Vec
  C2C --> Push
  C2C --> Audit
  Route --> Ticket
```

## 3. 角色模型

| 角色 | 端 | 典型权限 |
| --- | --- | --- |
| 用户 | 用户端 | 发起 / 结束会话、评价；不能看内部备注 |
| 员工（坐席） | 工作台 | 接待分配给自己的会话、转接、建工单 |
| 管理员 | 管理端 | 技能组、知识库、机器人、质检、报表 |
| 超级管理员 | 管理端 | 跨应用、成员与密钥级配置 |

员工账号与 IM `user_id` 绑定；为避免机器人转人工或坐席转接时在用户端裂变出多个聊天会话及丢失上下文，用户侧始终面对**稳定的虚拟客服服务号**（如按应用或技能组固定的 `im_peer_id = desk_svc_support`）。机器人回复与坐席回复均由 Desk 服务端以该服务号身份代发 C2C，并在消息扩展字段中标记 `session_id` 与真实 `agent_id` / `bot_id`；新接管坐席可直接拉取该会话完整历史记录。

## 4. 会话状态机

```text
created → bot_serving → queuing → agent_serving → closed
                ↘ closed（用户取消 / 超时）
                         ↘ closed
```

| 状态 | 行为 |
| --- | --- |
| `bot_serving` | 用户消息进 Bot；回复经 C2C 以机器人身份下发 |
| `queuing` | 进入技能组队列；周期性 `push.desk.session` 通知位次 |
| `agent_serving` | 坐席收发；可转接其他技能组 / 坐席 |
| `closed` | 触发评价；可自动或手动生成工单摘要 |

## 5. 关键时序

### 5.1 机器人优先，再转人工

```mermaid
sequenceDiagram
  participant U as User
  participant D as Desk_Session
  participant B as Bot
  participant C as C2C
  participant R as Routing
  participant A as Agent

  U->>D: desk.session.start
  D->>C: 绑定客服会话与固定虚拟客服号 im_peer
  D-->>U: session_id, im_peer_id
  U->>C: 用户消息（to = im_peer_id）
  C->>D: 通过通用 MQ 事件流消费客服消息
  D->>B: 生成回复
  B-->>D: answer / transfer_hint
  D->>C: 以 im_peer 身份代发机器人回复（extra.bot_id）
  U->>D: desk.transfer.human
  D->>R: enqueue(skill_group)
  R-->>U: push 排队中
  R->>A: 分配坐席（不切换 im_peer_id）
  A->>D: 坐席工作台回复
  D->>C: 以同一 im_peer 身份代发（extra.agent_id）
  C-->>U: 下行消息（保持单会话上下文连贯）
```

### 5.2 消息路径约定

1. **传输**：所有可见聊天气泡走 C2C（用户 ↔ 固定虚拟客服服务号 `im_peer_id`），享受漫游、未读、推送、审核；转人工与坐席转接不切换 `im_peer_id`，避免用户端会话裂变，接管坐席可通过服务号会话历史查看完整上下文。
2. **控制面**：`desk.*` 命令只改 Session / Routing 状态，必要时再发 `MSG_DESK_TIPS`（如「已转接客服小王为您服务」）。
3. **事件解耦**：严禁在核心 C2C 发送路径中硬编码耦合 Desk 业务逻辑；Desk 通过订阅通用 MQ 事件（或 `AfterSendMsg` 内部事件总线）过滤目标为虚拟客服号的消息，以异步驱动 Bot 回复、排队激活与质检。

## 6. 机器人设计

### 6.1 分层策略（成本与效果）

| 层级 | 适用 | 说明 |
| --- | --- | --- |
| L1 欢迎语 / 菜单 | 必选 | 低成本引导 |
| L2 FAQ / 关键词 | 必选 | 精确匹配优先 |
| L3 流程机器人 | 可选 | 表单收集（订单号、手机号） |
| L4 RAG + LLM | 可选 | 知识库检索后生成；标注引用来源 |
| 转人工 | 必选 | 意图识别失败、用户点击、敏感投诉、坐席工作时间外留言 |

### 6.2 LLM Adapter

```text
interface LLMAdapter {
  Chat(ctx, messages, tools) -> (reply, usage, err)
}

interface Retriever {
  Search(ctx, appId, botId, query, topK) -> []Chunk
}
```

- 超时（如 8s）降级为「正在转人工」或固定话术
- Token 用量按 `sdk_app_id` 计量与限流
- 提示词与系统人设在管理端配置，版本化发布

## 7. 路由与排队

| 策略 | 说明 |
| --- | --- |
| 技能组 | 按业务线（售后、物流）分流 |
| 最少会话 | 优先分配给当前并发最低的就绪坐席 |
| 熟悉度 | 可选：同一用户优先上次坐席 |
| 超时升级 | 排队超过 N 秒通知管理员或扩容组 |
| 非工作时间 | 留言入库，工作时间回拨 / 会话唤醒 |
| 溢出 | 组满后溢出到默认组或机器人继续安抚 |

坐席状态：`ready` / `busy` / `offline`；达到 `max_concurrent` 不再分配。

## 8. 工单与质检

- 会话结束可自动生成工单草稿（主题、摘要可由 LLM 辅助，需坐席确认）
- 工单状态：`open` → `pending` → `resolved` → `closed`
- 质检：抽检会话、审核命中关联、评分表；结果仅管理端可见
- 内部备注：不下发用户端，存 `desk_session_notes`

## 9. 三端交付形态

| 端 | 形态 | 依赖 |
| --- | --- | --- |
| 用户端 | 含 UI 组件（类 Desk UIKit）或无 UI SDK 命令 | IM SDK 登录 |
| 坐席工作台 | Web SPA | Desk REST + IM 登录收推送 |
| 管理端 | 可并入 [08-admin-console.md](./08-admin-console.md) 的 Desk 菜单 | Admin / Desk Admin API |

「免开发」路径：管理端生成 H5 访客链接 / 嵌入脚本，访客匿名换临时 UserSig 后进入 Desk。

## 10. 与核心 IM 的边界

| 属于 IM | 属于 Desk |
| --- | --- |
| 长连接、C2C 存储、未读、推送、审核 | 会话状态机、技能组、排队、Bot、工单、质检、知识库 |
| 通用 Admin 发消息 | 客服 KPI、排班、机器人策略 |

禁止将技能组、工单字段塞进通用 `groups` / `profiles` 模型；通过 `sdk_app_id` + Desk 独立表隔离。

## 11. 安全与合规

1. 坐席不可导出超量历史；操作进审计日志
2. 访客临时账号短 TTL；结束后可匿名化
3. LLM 出站内容可走审核；工单中的个人信息脱敏展示
4. 知识库文档权限按应用隔离，防止跨租户检索

## 12. 指标与验收

| 指标 | 目标含义 |
| --- | --- |
| 机器人解决率 | 未转人工且用户结束的占比 |
| 转人工率 / 排队 P95 | 运力是否不足 |
| 人工首响时长 | 坐席体验 |
| CSAT | 满意度 |
| Bot 延迟 P95 | LLM / RAG 体验 |

**阶段验收建议**（挂在 Phase 3，可提前 MVP）：

1. 用户完成「进线 → 机器人回答 FAQ → 转人工 → 评价」
2. 坐席工作台可见排队并成功接待
3. 管理端可配置技能组、导入知识文档并生效
4. Desk 回调 `SessionStarted` / `TransferredToAgent` / `SessionClosed` 可达业务后台
5. 客服消息同样经过内容审核策略

## 13. 实施顺序建议

1. **MVP**：仅人工客服（会话 + 路由 + 工作台），消息复用 C2C
2. **Bot L1/L2**：欢迎语 + FAQ
3. **知识库 RAG + LLM**
4. **工单 / 质检 / 报表 / 访客免开发入口**

对应总路线见 [10-roadmap.md](./10-roadmap.md) Phase 3。
