# 自建 IM 微信小程序 Demo

对标[腾讯云 IM 体验 Demo](https://cloud.tencent.com/document/product/269/36852) 移动端经典版 UI：登录 → 会话（搜索/发起/未读）→ 聊天（气泡/工具栏/通话）→ 通讯录 → 音视频信令。主色 `#1C66E5`，己方气泡 `#95EC69`。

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

- `pages/login`：品牌 Hero + 连接信息表单 + 本地签发 UserSig（仅调试）。
- `pages/conversation`：搜索栏、`+` 发起弹层、会话列表与未读角标。
- `pages/chat`：自定义顶栏、时间分隔、表情/图片/通话工具栏、发送 ack 本端补气泡、长按撤回。
- `pages/contact`：「新的好友」、好友列表、添加好友弹层。
- `pages/call`：深色全屏通话状态机（信令 `av.*`，媒体 mock Token）。
- `utils/im.ts`：SDK 单例、事件总线、登录持久化、`av.*` 通话状态机。
- `scripts/sync-sdk.mjs`：SDK vendor 编译脚本。
