# 06 音视频信令与媒体面对接

对齐腾讯云 TUICallKit / TUIRoomKit：**IM 负责信令与用户状态，媒体面外置**（WebRTC 自建 SFU 或第三方 RTC）。本方案不部署完整媒体集群，只定义信令协议与对接接口。

## 1. 职责边界

```mermaid
flowchart LR
  subgraph im [IM_Plane]
    Conn[Conn_Gateway]
    Signal[AV_Signaling]
    Auth[Auth]
  end

  subgraph media [Media_Plane]
    Token[RTC_Token_Service]
    RTC[WebRTC_SFU_or_ThirdParty]
  end

  Client -->|信令帧| Conn
  Conn --> Signal
  Signal --> Auth
  Signal -->|申请 room / token| Token
  Client -->|音视频流| RTC
  Token --> RTC
```

| 平面 | 负责 | 不负责 |
| --- | --- | --- |
| IM 信令面 | 呼叫状态机、房间成员状态、权限、超时、忙线、多端抢答 | RTP/RTCP、编码、录制混流 |
| 媒体面 | 传输、订阅、质量、房间内音视频 | 好友关系、IM 漫游 |

## 2. 1v1 / 多人通话信令（Call）

### 2.1 状态机（通话级与参与者级分离）

为正确支撑多人通话（避免单被叫拒绝误判整场通话失败），状态机拆分为两层：

- **通话整体状态（Call State）**：
  ```text
  idle → calling → active → ended
                  ↘ canceled（主叫在无人接通前取消）
                  ↘ failed（全部被叫均为 rejected / busy / timeout）
  ```
- **单被叫参与者状态（Participant State，按 `user_id` 维护）**：
  ```text
  invited → ringing → accepted → joined → left
                     ↘ rejected
                     ↘ busy
                     ↘ timeout
                     ↘ canceled
  ```
- 规则：任一被叫进入 `accepted` 即推动整场通话进入 `active`；仅当全部被叫均进入终态且无人接听时，整场通话转入 `failed` 并触发媒体房间清理；通话中最后一名在线参与者离开或主叫/房主挂断时，整场通话转入 `ended`。

### 2.2 时序（成功接通）

```mermaid
sequenceDiagram
  participant A as Caller
  participant IM as AV_Signaling
  participant RTC as Media_Token
  participant B as Callee

  A->>IM: av.invite(callees, media_type)
  IM->>RTC: create_room / mint_token(A)
  RTC-->>IM: room_id, token_a
  IM-->>A: invite_ack(call_id, room_id, token_a)
  IM->>B: push.av.invite
  B->>IM: av.accept
  IM->>RTC: mint_token(B)
  RTC-->>IM: token_b
  IM-->>B: accept_ack(room_id, token_b)
  IM->>A: push.av.accepted
  A->>RTC: join(room_id, token_a)
  B->>RTC: join(room_id, token_b)
  Note over A,B: 媒体面已连通；挂断仍走 IM 信令
  A->>IM: av.hangup
  IM->>B: push.av.hangup
  IM->>RTC: close_room
```

### 2.3 关键信令字段

```json
{
  "call_id": "call_xxx",
  "sdk_app_id": "10001",
  "media_type": "audio|video",
  "caller": "u1",
  "callees": ["u2"],
  "room_id": "rtc_room_xxx",
  "timeout_sec": 60,
  "extra": {}
}
```

### 2.4 异常、资源回收与分布式超时策略

| 场景 | 行为 |
| --- | --- |
| 被叫离线 | 信令存短时状态 + 离线高优先级推送（VoIP / PushKit / 厂商强提醒通道，TTL 对齐 `timeout_sec` 防止过期振铃） |
| 被叫忙线 | 标记该参与者 `busy`；1v1 或全员忙线时立即调用 `MediaAdapter.CloseRoom` 回收媒体房间并清理 Redis 进行态 |
| 主叫取消 / 全员拒绝 | 推送 `push.av.canceled` / `push.av.rejected`，立即调用 `MediaAdapter.CloseRoom` 释放 RTC 资源，避免孤儿房间与计费泄漏 |
| 超时未接（分布式定时） | **严禁仅用单机内存定时器**；发起呼叫时将 `(call_id, participant_id, deadline_ts)` 写入 Redis 延迟 ZSet（或 MQ 延迟消息），由分布式超时 Worker 扫描推进 `timeout` 状态，防止节点重启导致通话永久卡在 `ringing` / 忙线 |
| 多端登录 | 一端接听则其他端收 `accepted_by_other` 并停止振铃 |
| 权限 | 可复用关系链：仅好友可呼叫（可配） |

## 3. 会议房间信令（Room）

适用于企微会议、在线教育等；对齐 TUIRoomKit 的「房间状态 + 成员状态」模型。

### 3.1 房间模型

```text
Room {
  room_id, owner_id, title,
  mode: free_speech | speak_after_apply,
  max_members,
  media_room_id,
  members: [{ user_id, role, audio, video, hand_up }]
}
```

角色：`owner` / `admin` / `speaker` / `audience`（可裁剪）。

### 3.2 命令

| cmd | 说明 |
| --- | --- |
| `room.create` | 创建逻辑房间并申请媒体 room |
| `room.join` | 校验密码 / 白名单后发 token |
| `room.leave` | 离开；最后一人可自动解散（可配） |
| `room.kick` | 房主 / 管理员踢人并作废 token |
| `room.mute` | 远端静音 / 关摄像头状态同步 |
| `room.state` | 拉取房间快照 |
| `push.room.member_update` | 成员进出与设备状态广播 |

IM 保存的是**控制状态**；实际强制静音由媒体面 API 执行，信令与媒体操作应同事务顺序：先媒体成功再广播，或先广播后补偿。

## 4. 媒体面对接接口（抽象）

实现方可替换为 LiveKit、自建 SFU、腾讯云 TRTC、Agora 等。

```text
interface MediaAdapter {
  CreateRoom(ctx, appId, roomMeta) -> (mediaRoomId, err)
  MintToken(ctx, mediaRoomId, userId, role, ttl) -> (token, err)
  RevokeToken(ctx, mediaRoomId, userId) -> err
  CloseRoom(ctx, mediaRoomId) -> err
  SetMute(ctx, mediaRoomId, userId, track, muted) -> err  // 可选
}
```

配置项：`media.provider`、`media.app_key`、`media.app_secret`、回调地址（房间空闲销毁）。

## 5. 与 IM 消息的关系

| 模式 | 用法 |
| --- | --- |
| 纯信令 cmd | 推荐；不进入会话漫游 |
| 自定义消息 | 可在会话中留「通话记录」卡片（时长、未接） |
| 群内发起通话 | 先发 group tips，再走 call/room 信令 |

通话结束后由 AV Signaling 写一条 `MSG_CUSTOM` 通话总结到 C2C / Group（可选开关）。

## 6. 安全

1. 媒体 Token 短时有效，绑定 `room_id + user_id + role`
2. 信令必须已 IM 登录；禁止匿名创建房间（管理演示模式除外）
3. 房间密码 / 邀请链接带随机 nonce，防遍历
4. 管理后台可强制解散房间并吊销 Token

## 7. 监控指标

- 呼叫成功率、接听时延、振铃取消率
- 信令 RTT、Token 签发失败率
- 房间并发数、异常挂断原因分布
- 与媒体面联合：入会成功率（需媒体回调或客户端上报）
