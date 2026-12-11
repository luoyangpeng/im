# 自建 IM 微信小程序 Demo

对标腾讯云 IM Demo 的最小可跑通小程序：登录 → 会话列表（未读角标）→ 聊天（文本/图片/漫游/撤回/已读）→ 通讯录（好友）→ 音视频通话（信令 UI）。

## 跑通步骤

1. 启动服务端（详见 [demo/README.md](../README.md)）：MySQL / Redis / migrate / `bin/im`。
2. 编译 SDK 到 `vendor/`（小程序开发者工具的 TS 编译不覆盖工程目录外引用）：

   ```bash
   cd demo/miniprogram
   npm install
   npm run sync:sdk   # 将 sdks/ts-core + sdks/miniprogram 编译为 CommonJS vendor/
   ```

3. 用微信开发者工具导入本目录（`demo/miniprogram`），AppID 选「测试号」。
4. 开发阶段在「详情 → 本地设置」勾选**不校验合法域名**（`ws://` 本地联调）；上线前需在微信公众平台配置：
   - `socket` 合法域名：自建 IM 网关 `wss://im.example.com`
   - `request` / `downloadFile` 合法域名：对象存储上传与下载域名
5. 登录页保持默认值（`ws://127.0.0.1:8080/ws` / `10001` / `dev_secret_change_me`），输入 UserID（如 `u_a`）登录；模拟器或另一台手机再登 `u_b` 即可互聊。

> 注意：开发者工具内访问宿主机 `127.0.0.1` 可用；真机调试需把 WS 地址改为电脑局域网 IP（如 `ws://192.168.x.x:8080/ws`）。

## 目录说明

- `pages/login`：连接信息表单 + 本地签发 UserSig 登录（仅调试）。
- `pages/conversation`：会话列表（`conv.list` + `push.conv.update` 实时刷新 + 未读角标）。
- `pages/chat`：漫游加载、文本/图片发送（`uploadAndSendMedia`）、长按撤回、已读标签、音视频呼叫入口。
- `pages/contact`：好友申请（同意/拒绝）、好友列表、按 UserID 添加好友。
- `pages/call`：通话状态机 UI（呼出/来电/通话中计时/挂断），信令走 `av.*`，媒体为 mock Token 占位。
- `utils/im.ts`：SDK 单例、事件总线、登录持久化、`av.*` 通话状态机。
- `scripts/sync-sdk.mjs`：SDK vendor 编译脚本。
