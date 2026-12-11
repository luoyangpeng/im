# 自建 IM 五端轻量 SDK 与最小化改动接入指南

本目录提供与自建 IM 协议（`docs/architecture/04-protocol-api.md`）对齐的五端轻量级客户端 SDK，及业务统一 IM 管理层 `SelfHostedIMProvider` 适配模板，确保**聊天 UI 与业务调用方零改动**平滑替换腾讯云 IM。

## 目录结构

- `sdks/ts-core/`：Web 与微信小程序共享的纯 TypeScript 协议内核（心跳、指数退避重连、`sync.pull` 增量同步、富媒体预签名上传、全量单聊/会话/资料关系链命令与 `SelfHostedIMProvider`）。
- `sdks/web/`：浏览器原生 `WebSocket` + `fetch` 适配器，自动监听页面 `visibilitychange` 触发前台快速探测。
- `sdks/miniprogram/`：微信小程序 `wx.connectSocket`（`SocketTask`）与 `wx.request` PUT 适配器。
- `sdks/android/`：原生 Android Kotlin 客户端（仅复用项目已有的 OkHttp，无额外重型依赖）与 `SelfHostedIMProvider`。
- `sdks/ios/`：原生 iOS Swift 客户端（基于系统原生 `URLSessionWebSocketTask`，零第三方依赖）与 `SelfHostedIMProvider`。
- `sdks/harmony/`：HarmonyOS（ArkTS）客户端 HAR 模块（基于 `@kit.NetworkKit` WebSocket/Http + `@kit.CryptoFrameworkKit` HMAC，零第三方依赖），API 与 Android/iOS SDK 同构。

> 五端开箱即用的体验工程见 [demo/](../demo)（Web / 微信小程序 / Android / iOS / HarmonyOS，对标腾讯云 IM Demo）。

## 业务登录动态路由约定（唯一业务对接点）

业务后端登录/获取 IM 凭据接口扩展返回以下字段（按灰度比例与客户端最低支持版本判定）：

```json
{
  "im_provider": "self",
  "sdk_app_id": "10001",
  "ws_url": "wss://im.example.com/ws",
  "user_id": "u_1001",
  "user_sig": "..."
}
```

- 当 `im_provider == "tencent"` 时，各端统一 IM 管理层继续实例化原有 `TencentIMProvider`；
- 当 `im_provider == "self"` 时，实例化 `SelfHostedIMProvider`，调用 `login(user_id, user_sig)` 即可完成切换；
- 任意异常时业务后端将 `im_provider` 切回 `"tencent"` 并调用 `/v1/admin/accounts/invalidate` 踢下线，即可实现**免发版秒级回滚**。

## 微信小程序上线前域名核对

1. 在微信公众平台「开发管理 → 开发设置 → 服务器域名」中：
   - `socket` 合法域名：配置自建 IM 网关 `wss://im.example.com`
   - `request` / `downloadFile` 合法域名：配置自有对象存储（S3/COS/OSS）上传与下载域名
2. 在小程序 `App.onShow` 中调用 `client.onAppForeground()`，切回前台自动探测心跳并执行 `sync.pull` 补齐后台遗漏消息。

## 音视频通话信令（av.\*）

五端 SDK 均已内置服务端 S12 的 1v1 音视频通话信令命令与事件分发：

- 请求命令：`av.invite`（发起呼叫）/ `av.accept` / `av.reject` / `av.cancel` / `av.hangup`；
- 下行事件：`push.av.invite / accepted / rejected / canceled / hangup / timeout / busy / accepted_by_other`，SDK 统一透传载荷给业务层（TS 为 `avEvent`，Android 为 `onAVSignal`，iOS 为 `didReceiveAVSignal`，HarmonyOS 为 `onAVSignal`）。

| 端 | API 入口 |
| --- | --- |
| TS（Web / 小程序） | `client.avInvite(callees, mediaType, timeoutSec, extra)`、`client.avAccept(callId)` 等；监听 `im.on('avEvent', ...)` |
| Android | `client.avInvite(callees, mediaType, timeoutSec, extra)` 等；`IMEventListener.onAVSignal(event: JSONObject)` |
| iOS | `client.avInvite(callees:mediaType:timeoutSec:extra:)` 等；`SelfHostedIMDelegate.didReceiveAVSignal(event:)` |
| HarmonyOS | `client.avInvite(callees, mediaType, timeoutSec, extra, callback)` 等；`IMEventListener.onAVSignal(event: JsonObject)` |

呼叫流程：主叫 `avInvite` → 被叫收到 `push.av.invite` 振铃 → 被叫 `avAccept`/`avReject` → 主叫收到 `push.av.accepted`（载荷含服务端下发的 `room_id` / `token` / `expire_at`）进房；通话中任一端 `avHangup`，主叫在被叫应答前可 `avCancel`。媒体通道（`MediaAdapter`）默认 mock，接入真实 RTC 时按服务端 `MediaSign` 说明替换 Token 生成即可。

## 本地测试签发 UserSig（仅调试）

为便于免后端快速联调，四端 SDK 各内置一个 `GenerateTestUserSig` 风格工具，输出与腾讯云 `genTestUserSig` 相同的 `base64url(expire_at).hex(hmac_sha256(secret, "sdk_app_id:user_id:expire_at"))` 格式：

- TS：`genTestUserSig(secret, sdkAppID, userID, ttlSec)`（`sdks/ts-core/src/gen-test-user-sig.ts`，纯 TS SHA-256/HMAC，无 Node crypto 依赖，Web 与小程序通用）；
- Android：`GenerateTestUserSig.sign(secret, sdkAppID, userID, ttlSec)`（`javax.crypto.Mac`）；
- iOS：`GenerateTestUserSig.sign(secret:sdkAppID:userID:ttlSec:)`（CryptoKit）；
- HarmonyOS：`await GenerateTestUserSig.sign(secret, sdkAppID, userID, ttlSec)`（`@kit.CryptoFrameworkKit` HMAC）。

> **安全警示**：把租户密钥内置在客户端等同于公开密钥，**严禁用于生产**。生产环境必须由业务服务端签发 UserSig（参考 `scripts/usersig` 与服务端 `internal/auth`）。
