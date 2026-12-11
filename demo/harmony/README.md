# 自建 IM HarmonyOS Demo

对标腾讯云 IM Demo 的 HarmonyOS 端快速跑通工程（ArkTS + ArkUI，stage 模型，API 12 / HarmonyOS 5.0.0）：登录 → 会话列表（未读角标）→ 聊天（文本/图片/漫游/撤回/已读）→ 通讯录（好友）→ 音视频通话（信令 UI）。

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

- `entry/src/main/ets/viewmodel/IMStore.ets`：全局状态层（`@Observed` 单例），SDK 事件桥接 ArkUI 可观测状态，含 `av.*` 通话状态机。
- `entry/src/main/ets/pages/LoginPage.ets`：连接信息表单 + `GenerateTestUserSig` 本地签发登录（仅调试）。
- `entry/src/main/ets/pages/MainPage.ets`：底部 Tabs（会话 / 通讯录，未读与申请角标）+ 会话列表 + 通讯录页 + 通用头像 Builder。
- `entry/src/main/ets/pages/ChatPage.ets`：漫游加载、文本/图片发送（`PhotoViewPicker` 选图 + `uploadAndSendMedia`）、长按撤回、已读回执、音视频呼叫入口。
- `entry/src/main/ets/pages/CallPage.ets`：通话状态机 UI（呼出/来电/通话中计时/结束），媒体为 mock Token 占位。
- `entry/src/main/ets/entryability/EntryAbility.ets`：主入口，`onForeground` 时调用 `client.onAppForeground()`。
