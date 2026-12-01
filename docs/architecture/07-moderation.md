# 07 内容审核

对齐腾讯云 IM「云端审核」能力：覆盖文本、图片、音频、视频等消息类型，支持发送前拦截与发送后处置，并与第三方回调、管理后台联动。

## 1. 目标与原则

- **安全默认**：可配置「失败开放 / 失败关闭」；涉政涉黄等高风险场景建议失败关闭
- **同步轻、异步重**：同步路径只做本地敏感词与规则；多媒体与模型识别走异步
- **可追溯**：命中记录、处置动作、操作者（系统 / 人工）可审计
- **可插拔**：本地引擎与第三方云审核通过 `ModerationAdapter` 接入

## 2. 总体链路

```mermaid
flowchart TB
  Send[消息发送请求] --> Sync{同步检查}
  Sync -->|命中拒绝| Reject[返回 5xxx]
  Sync -->|pass 先发后审| PersistNormal[分配 seq 落库 normal + 推送]
  Sync -->|pending 先审后发| PersistPending[落库 pending 暂不分配 seq 不推送]
  PersistNormal --> Ack[返回 ack]
  PersistPending --> Ack
  PersistNormal --> MQ[MQ im.msg.audit]
  PersistPending --> MQ
  MQ --> Async[异步审核 Worker]
  Async --> Engine[本地引擎_或_第三方]
  Engine -->|通过 normal| PassNormal[标记审核通过]
  Engine -->|通过 pending| Release[分配 seq 转 normal + 更新会话未读 + 补推 + AfterSendMsg]
  Engine -->|违规| Action[处置: 撤回或拒绝_禁言_封号_通知]
  Action --> CB[回调 AfterModerationHit]
  Action --> Push[下行通知相关端]
```

## 3. 策略模型

按 `sdk_app_id` 配置：

```json
{
  "sdk_app_id": "10001",
  "sync": {
    "text_keyword": true,
    "regex_rules": true,
    "max_text_len": 5000
  },
  "async": {
    "image": true,
    "audio": true,
    "video": true,
    "text_model": false
  },
  "actions": {
    "on_block": ["revoke", "notify_sender"],
    "on_severe": ["revoke", "mute_user", "callback"]
  },
  "fail_mode": "closed",
  "scenes": ["c2c", "group", "profile_avatar", "group_name"]
}
```

### 场景

| scene | 说明 |
| --- | --- |
| `c2c` / `group` | 聊天消息 |
| `profile_avatar` / `profile_nick` | 资料 |
| `group_name` / `group_notification` | 群资料 |
| `custom_card` | 自定义消息可抽取字段送审 |

## 4. 同步审核

### 4.1 敏感词库

- 存储：Redis Set / Trie 热加载 + MySQL 底表
- 支持：精确、模糊（变形字、繁简）、分级标签
- 管理后台可增删改，秒级生效（发布版本号）

### 4.2 结果

| 结果 | 行为 |
| --- | --- |
| `pass` | 正常分配 `msg_seq`、落库 `normal`、更新会话并推送（先发后审） |
| `block` | 直接拒绝，不落库，返回 `5xxx` 错误码 |
| `replace` | 替换为 `*` 或自定义模板后按 `pass` 流程发送（需业务允许） |
| `pending` | 先审后发：仅落库为 `status=pending`（**暂不分配 `msg_seq`**、不更新会话摘要与未读、不对接收方推送，避免 `seq` 空洞与乱序）；等异步审核通过后再分配 `msg_seq`、转 `normal`、更新会话未读、投递 `im.msg.push` 并触发 `AfterSendMsg` 回调；若审核拒绝则标记 `rejected` 并仅通知发送方 |

首期建议：文本命中走 `block`；富媒体默认采用 `pass`（先发后审 + 违规撤回），仅高合规租户显式开启 `pending`（先审后发）。

## 5. 异步审核

### 5.1 Worker 流程

1. 消费 `im.msg.audit`
2. 按 `msg_type` 下载 OSS 对象或取文本
3. 调用 `ModerationAdapter.Check(content)`
4. 写 `moderation_hits`
5. 执行处置与回调

### 5.2 Adapter 接口

```text
interface ModerationAdapter {
  CheckText(ctx, text, policy) -> Decision
  CheckImage(ctx, url, policy) -> Decision
  CheckAudio(ctx, url, policy) -> Decision
  CheckVideo(ctx, url, policy) -> Decision
}

Decision { pass|review|block; labels[]; score; raw }
```

`review`：入人工审队列（管理后台），超时策略可配自动通过或拒绝。

## 6. 处置动作

| 动作 | 实现 |
| --- | --- |
| `revoke` | 调 C2C/Group 撤回；下行 `push.*.revoke` |
| `hide` | 标记消息不可见，不发撤回提示（可配） |
| `mute_user` | 用户维或群内禁言一段时间 |
| `kick_group` | 移出群 |
| `disable_account` | 账号冻结并踢全端 |
| `notify_admins` | 管理后台告警 / 飞书通知等 |
| `callback` | `AfterModerationHit` |

处置需幂等：同一 `msg_id` 重复消费不重复加重处罚。

## 7. 与发前回调的顺序

推荐顺序：

```text
业务校验 → 同步审核 → BeforeSendMsg 回调 → 落库 → 异步审核
```

说明：若客户回调已做审核，可通过策略关闭 IM 同步词库，避免双重误杀；异步审核仍建议保留底线。

## 8. 管理与运营

- 词库版本管理、灰度发布
- 命中检索：按用户、群、标签、时间
- 误杀申诉：人工标记白名单样本，反哺词库
- 统计：拦截量、标签分布、处置耗时、引擎错误率

## 9. 性能与容量

- 同步词库检查 P99 < 5ms（本地内存）
- 异步队列积压告警；可按 `sdk_app_id` 限流
- 大视频：抽帧送审，避免全量上传到审核引擎
- 直播群高扇出场景：抽检或仅审发送者频率异常流量

## 10. 合规注意

- 审核日志含用户内容，访问需 RBAC 与脱敏展示
- 跨境部署时审核引擎与数据需同区域
- 保留期限见 [05-data-model.md](./05-data-model.md)
