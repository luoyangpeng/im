# 自建 IM 五端快速跑通 Demo

对标[腾讯云 IM Demo](https://cloud.tencent.com/document/product/269/36838) 的五端快速体验工程，共用同一套页面结构与默认开发配置，开箱即可互发消息：

| 页面 | 能力 |
| --- | --- |
| 登录页 | 连接信息表单（内置 dev 默认值），各端本地签发测试 UserSig（`GenerateTestUserSig` 风格，仅调试） |
| 会话列表页 | `conv.list` + `push.conv.update` 实时刷新、未读角标、发起新会话（Web 另支持置顶/免打扰/删除） |
| 聊天页 | `c2c.roam` 漫游加载、文本消息、图片消息（`media.prepare → 直传 → media.finish → c2c.send`）、撤回、已读回执 |
| 通讯录页 | 按 UserID 添加好友、申请列表同意/拒绝、好友列表发起单聊（`friend.*` + `push.friend.*`） |
| 音视频通话页 | 呼出/来电/接听/拒绝/取消/挂断/超时/忙线全流程信令 UI（`av.*` + `push.av.*`），媒体为服务端 mock Token 占位 |

## 五端入口

| 端 | 目录 | 技术栈 | 跑通说明 |
| --- | --- | --- | --- |
| Web | [demo/web](./web) | Vue 3 + Element Plus + Vite，Vite alias 直引 `sdks/ts-core` / `sdks/web` 源码 | 见下文「Web 跑通」 |
| 微信小程序 | [demo/miniprogram](./miniprogram) | 原生小程序（TS），`sync:sdk` 脚本编译 SDK 到 `vendor/` | [demo/miniprogram/README.md](./miniprogram/README.md) |
| Android | [demo/android](./android) | Kotlin + Jetpack Compose，Gradle 源码模块引用 `sdks/android` | [demo/android/README.md](./android/README.md) |
| iOS | [demo/ios](./ios) | SwiftUI，Xcode 工程本地 Swift Package 引用 `sdks/ios` | [demo/ios/README.md](./ios/README.md) |
| HarmonyOS | [demo/harmony](./harmony) | ArkTS + ArkUI，DevEco 工程本地 HAR 源码模块引用 `sdks/harmony` | [demo/harmony/README.md](./harmony/README.md) |

## 第一步：启动服务端

```bash
# 1. 启动 MySQL / Redis
docker compose -f deploy/compose/docker-compose.yml up -d mysql redis

# 2. 编译并执行数据库迁移
go build -o bin/migrate ./cmd/migrate
./bin/migrate -config configs/config.yaml up

# 3. 启动 IM 服务（默认 HTTP :8080，WebSocket 路径 /ws）
go build -o bin/im ./cmd/im
./bin/im -config configs/config.yaml
```

默认开发配置（`configs/config.yaml`）：`sdk_app_id = 10001`，租户密钥 `dev_secret_change_me`——四端 Demo 登录页均已内置这两个默认值，直接点击登录即可。

> UserSig 本地签发仅供联调：密钥内置在客户端等同于公开，生产环境必须由业务服务端签发（参考 `scripts/usersig` 与服务端 `internal/auth`）。

## 第二步：Web 跑通（最快验证路径）

```bash
cd demo/web
pnpm install
pnpm dev        # 默认 5174 端口
```

打开 `http://localhost:5174`，用 `u_a` 登录；再开一个浏览器窗口（或隐身窗口）用 `u_b` 登录，即可体验：

1. 会话页输入对方 UserID 发起会话，互发文本与图片；
2. 通讯录页互相添加好友（`u_a` 申请 → `u_b` 同意）；
3. 聊天页右上角发起语音/视频呼叫，对端全屏来电页接听/拒绝，走完信令全流程。

小程序 / Android / iOS 的跑通方式见各自目录 README，登录信息保持默认即可与 Web 端互通。

## 音视频通话说明

当前通话页为**信令演示**：`av.invite/accept/reject/cancel/hangup` 与 `push.av.*` 均为真实服务端交互（S12），但媒体房 Token 由 `MediaAdapter` mock 生成，未接真实 RTC。接入真实 RTC 后，用返回的 `room_id` / `token` 进房即可，UI 状态机无需改动。

## 与腾讯云 IM Demo 的能力对照

| 能力 | 腾讯云 TUIKit Demo | 本 Demo |
| --- | --- | --- |
| 登录 | UserID + 内置密钥签发 UserSig | 一致（各端 `GenerateTestUserSig`） |
| 会话列表 | 未读角标 / 置顶 / 免打扰 / 删除 | 一致（小程序/Android/iOS 精简为列表+未读） |
| 单聊 | 文本 / 图片 / 漫游 / 撤回 / 已读 | 一致 |
| 通讯录 | 好友申请 / 列表 | 一致 |
| 群聊 | 有 | 本 Demo 未覆盖（SDK 已支持 `group.*` 服务端能力，留后续） |
| 音视频通话 | TRTC 真实媒体 | 信令全流程 + mock Token 占位 |
