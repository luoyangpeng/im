# 自建 IM 四端轻量 SDK 与最小化改动接入指南

本目录提供与自建 IM 协议（`docs/architecture/04-protocol-api.md`）对齐的四端轻量级客户端 SDK，及业务统一 IM 管理层 `SelfHostedIMProvider` 适配模板，确保**聊天 UI 与业务调用方零改动**平滑替换腾讯云 IM。

## 目录结构

- `sdks/ts-core/`：Web 与微信小程序共享的纯 TypeScript 协议内核（心跳、指数退避重连、`sync.pull` 增量同步、富媒体预签名上传、全量单聊/会话/资料关系链命令与 `SelfHostedIMProvider`）。
- `sdks/web/`：浏览器原生 `WebSocket` + `fetch` 适配器，自动监听页面 `visibilitychange` 触发前台快速探测。
- `sdks/miniprogram/`：微信小程序 `wx.connectSocket`（`SocketTask`）与 `wx.request` PUT 适配器。
- `sdks/android/`：原生 Android Kotlin 客户端（仅复用项目已有的 OkHttp，无额外重型依赖）与 `SelfHostedIMProvider`。
- `sdks/ios/`：原生 iOS Swift 客户端（基于系统原生 `URLSessionWebSocketTask`，零第三方依赖）与 `SelfHostedIMProvider`。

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
