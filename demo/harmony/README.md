# 自建 IM HarmonyOS Demo

对标[腾讯云 IM 体验 Demo](https://cloud.tencent.com/document/product/269/36852) / TUIKit 经典移动端 UI 的 HarmonyOS 工程（ArkTS + ArkUI，API 12）。主色 `#1C66E5`，己方气泡 `#95EC69`：登录 → 会话 → 聊天 → 通讯录 → 音视频信令。

## 跑通步骤

1. 启动服务端（详见 [demo/README.md](../README.md)）：MySQL / Redis / migrate / `bin/im`。
2. 用 DevEco Studio 5.0+ 打开 `demo/harmony` 目录，等待 ohpm 依赖同步完成。
   - 工程以本地 HAR 源码模块方式引用 [sdks/harmony](../../sdks/harmony)：`build-profile.json5` 中 `modules` 通过 `srcPath: ../../sdks/harmony` 引入，`entry/oh-package.json5` 以 `file:../../../sdks/harmony` 声明依赖，无需发布 SDK。
   - 首次打开时 hvigor 配置与 `oh_modules` 由 DevEco 自动生成。
3. 连接 HarmonyOS NEXT（API 12+）真机或模拟器运行 `entry`。
4. 登录页默认值开箱即用（`10001` / `dev_secret_change_me`）：
   - 模拟器/真机均无法直接用 `127.0.0.1` 访问宿主机，请把 WS 地址改为电脑局域网 IP，如 `ws://192.168.x.x:8080/ws`。
5. 用 `u_a` 登录，另一台设备（或 Web Demo / 小程序 / Android / iOS）登 `u_b` 即可互聊。

> 当前使用 HTTP/WS 明文联调地址；如系统网络安全策略拦截明文流量，请在 `entry/src/main/resources/base/profile/network_config.json` 配置 `cleartextTraffic: true` 并在 `module.json5` 增加 `"networkSecurityConfig": "$profile:network_config"`，生产环境改用 `wss://`。

## 目录说明

- `viewmodel/IMStore.ets`：全局状态层，含发送 ack 本端补气泡与 `av.*` 通话状态机。
- `components/ImUi.ets`：TUIKit 色板、头像与通用样式。
- `pages/LoginPage.ets`：品牌区 + 表单 + `GenerateTestUserSig`（仅调试）。
- `pages/MainPage.ets`：底部 Tab（会话/通讯录）+ 搜索发起 + 好友申请。
- `pages/ChatPage.ets`：气泡聊天、工具栏图片/通话、撤回与已读。
- `pages/CallPage.ets`：深色全屏通话 UI。
- `entryability/EntryAbility.ets`：主入口，`onForeground` 时调用 `client.onAppForeground()`。
