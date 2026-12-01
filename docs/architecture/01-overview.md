# 01 业务能力映射

本文档将腾讯云即时通信 IM 的产品能力映射到自建模块，便于按公有云能力清单做替换与验收。

参考：

- [开发指引](https://cloud.tencent.com/document/product/269/105570)
- [产品概述](https://cloud.tencent.com/document/product/269/1498)

## 1. 客户端集成形态对照

| 腾讯云形态 | 自建对应 | 说明 |
| --- | --- | --- |
| TUIKit（含 UI） | 自研 / 开源 UI + 自建 IM SDK | UI 与协议解耦；SDK 对接 Conn Gateway |
| 无 UI IM SDK | 自建 Client SDK（Android / iOS / Web / 小程序等） | 初始化、登录、收发消息、会话、群、关系链 |
| TUICallKit | AV Signaling SDK + 外部媒体 SDK | IM 通道传信令；媒体走 WebRTC / 第三方 |
| TUIRoomKit | Room Signaling + 外部会议媒体 | 会议室状态与成员信令走 IM；媒体外置 |
| TIMPush | Push SDK + 厂商通道适配层 | 注册 Token、点击回执、到达统计 |
| Desk（智能客服） | Desk 子系统 + 用户端 UIKit / 坐席台 / 管理端 | 复用 IM 消息通道；机器人 + 人工路由 |

## 2. 核心业务能力映射

### 2.1 接入与账号

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| 全球接入 / 长连接 | Conn Gateway | TLS、心跳、重连、多地址探测、多端互踢 |
| UserID + UserSig | Auth | HMAC-SHA256 签发与校验、过期、App 账号映射 |
| 多端登录策略 | Auth + Presence | 同平台互踢 / 多端共存可配置 |

### 2.2 消息与会话

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| 单聊（文字 / 表情 / 位置 / 图 / 语音 / 短视频 / 自定义） | C2C Chat | 类型枚举完整；自定义 body 透传 |
| 消息撤回 / 已读回执 | C2C / Group | 时限撤回；单聊已读；群已读可选 |
| 离线消息 / 漫游 | C2C / Group + Storage | 按 seq / 时间拉取；可配置保留时长 |
| 会话列表 / 置顶 / 免打扰 | Conversation | 会话序、未读聚合、本地与云端同步 |
| 未读计数 | Unread | 用户维度未读；多端一致 |

### 2.3 群组

| 腾讯云群类型 | 自建 GroupType | 行为摘要 |
| --- | --- | --- |
| 好友工作群 Work | `Work` | 邀请入群，被邀请方可免同意（可配） |
| 陌生人社交群 Public | `Public` | 申请入群，群主 / 管理员审批 |
| 临时会议群 Meeting | `Meeting` | 自由进出；可看入群前历史 |
| 直播群 AVChatRoom | `AVChatRoom` | 无人数上限目标；弱 / 不持久化历史 |
| 社群 Community | `Community` | 超大群；话题 / 分组可二期扩展 |

群共性能力：角色（群主 / 管理员 / 成员）、禁言、自定义字段、群公告、成员列表分页。

### 2.4 资料与关系链

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| 用户资料（昵称 / 头像 / 自定义字段） | Profile | 标准字段 + 自定义 KV |
| 好友列表 / 申请 / 验证 | Relation | 单向 / 双向好友策略可配 |
| 黑名单 | Relation | 黑名单双方消息拦截 |

### 2.5 状态与推送

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| 在线状态 / 自定义状态 | Presence | 在线 / 离线 / 忙碌等；订阅变更 |
| 在线消息推送 | Push + Conn | 按 UserID → Conn 节点路由下发 |
| 离线推送（厂商 / APNs / FCM） | Push Offline | Token 管理、静默 / 通知、到达率统计 |
| 全员 / 标签推送 | Push Campaign（Phase 3） | 运营推送与聊天推送隔离 |

### 2.6 管理与扩展

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| REST API | Admin REST | 发消息、账号导入、群管理、查询 |
| 第三方回调 | Callback | 发消息前 / 后、进群、资料变更等 |
| 控制台 | Admin Console | 配置、运维、统计、审核策略 |
| 云端审核 | Content Moderation | 文本同步拦 + 多媒体异步审 |
| 对象存储代理 | Media Proxy | 预签名上传 / 下载，兼容 S3 |

### 2.7 音视频协同（信令侧）

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| 1v1 / 多人通话信令 | AV Signaling | invite / accept / reject / cancel / hangup / timeout |
| 会议房间信令 | Room Signaling | create / join / leave / kick / mute 状态同步 |
| 与 IM 鉴权打通 | Auth | 同一 UserSig / Token 体系 |
| 媒体传输 | 外部 WebRTC / 第三方 RTC | IM 不承载媒体流 |

### 2.8 智能客服 Desk

| 腾讯云能力 | 自建模块 | 验收要点 |
| --- | --- | --- |
| 用户端（含 UI / 少量开发） | Desk User Client + IM SDK | 发起咨询、机器人对话、转人工、评价 |
| 坐席工作台 | Desk Agent Console | 接待队列、会话接管、快捷回复、内部备注 |
| 管理端 | Desk Admin | 技能组、排班、知识库、机器人策略、质检报表 |
| 智能机器人 | Desk Bot + LLM Adapter | FAQ / RAG / 多轮；可转人工 |
| 人工客服 | Desk Routing + Ticket | 技能组路由、排队、超时升级、工单 |
| 四类角色 | RBAC | 用户、员工（坐席）、管理员、超级管理员 |

详见 [11-desk.md](./11-desk.md)。

## 3. 模块总览图

```mermaid
flowchart LR
  subgraph sdk [Client_SDK]
    ChatUI[Chat_UI]
    CallUI[Call_UI]
    DeskUI[Desk_User_UI]
  end

  subgraph im [SelfHosted_IM]
    Conn[Conn_Gateway]
    Auth[Auth]
    C2C[C2C]
    Group[Group]
    Profile[Profile_Relation]
    Conv[Conversation_Unread]
    Presence[Presence]
    Push[Push]
    Signal[AV_Signaling]
    Audit[Moderation]
    Admin[Admin_REST]
    Desk[Desk_Services]
  end

  ChatUI --> Conn
  CallUI --> Conn
  DeskUI --> Conn
  Conn --> Auth
  Conn --> C2C
  Conn --> Group
  Conn --> Profile
  Conn --> Conv
  Conn --> Presence
  Conn --> Signal
  Conn --> Desk
  C2C --> Push
  Group --> Push
  C2C --> Audit
  Desk --> C2C
  Desk --> Conv
  Admin --> C2C
  Admin --> Group
  Admin --> Desk
```

## 4. 与腾讯云私有化模块对齐

腾讯云私有化将公有云近百模块收敛为约 7 类。自建方案在此基础上补充审核、信令、客服与管理面：

| 私有化七大模块 | 自建落点 |
| --- | --- |
| 接入层 | Conn Gateway |
| 单聊 | C2C Chat |
| 群聊 | Group Chat |
| 账号关系链 | Auth + Profile / Relation |
| 状态服务 | Presence |
| 未读 | Conversation / Unread |
| 推送 | Push Online / Offline |
| （扩展） | AV Signaling、Content Moderation、Admin、Desk |

## 5. 替换公有云时的兼容策略

1. **协议兼容优先**：Client SDK 接口风格对齐腾讯云 IM SDK 常用 API（login、sendMessage、getConversationList 等），降低迁移成本。
2. **UserSig 同模型**：业务后台继续用密钥签发短期票据，无需改账号体系。
3. **REST / 回调命令表**：命名与腾讯云常用命令接近（如 `C2C.CallbackBeforeSendMsg`），便于业务后台平滑切换。
4. **媒体与推送可插拔**：对象存储与离线推送通道通过适配器接入现有企业基础设施。
5. **Desk 叠加而非替换**：客服会话复用 C2C / 会话未读与推送，业务状态（工单、技能组、机器人）落在 Desk 域，避免污染通用 IM 模型。
