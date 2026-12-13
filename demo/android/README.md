# 自建 IM Android Demo

对标[腾讯云 IM 体验 Demo](https://cloud.tencent.com/document/product/269/36852) / TUIKit 经典移动端 UI 的 Android 快速跑通工程（Kotlin + Jetpack Compose + Material3）。主色 `#1C66E5`，己方气泡 `#95EC69`。

## 跑通步骤

1. 启动服务端（详见 [demo/README.md](../README.md)）：MySQL / Redis / migrate / `bin/im`。
2. 用 Android Studio（2022.3.1+，JDK 17）打开 `demo/android` 目录，等待 Gradle Sync 完成。
   - 工程以源码模块方式引用 [sdks/android](../../sdks/android)（`settings.gradle.kts` 中 `project(":sdk").projectDir`），无需发布 SDK。
3. 连接 Android 6.0+ 设备或启动模拟器，运行 `app`。
4. 登录页默认值开箱即用：
   - **模拟器**：`ws://10.0.2.2:8080/ws`（`10.0.2.2` 为模拟器访问宿主机回环的别名）；
   - **真机**：改为电脑局域网 IP，如 `ws://192.168.x.x:8080/ws`。
5. 用 `u_a` 登录，另一台设备（或 Web Demo / 小程序）登 `u_b` 即可互聊。

> Manifest 已开启 `usesCleartextTraffic`（仅用于本地 `ws://` 联调）；生产环境请使用 `wss://` 并移除该配置。

## 目录说明

- `IMViewModel.kt`：全局状态层，含发送 ack 本端补气泡与 `av.*` 通话状态机。
- `ui/theme/ImTheme.kt` / `ui/components/*`：TUIKit 色板、头像与通用组件。
- `ui/LoginScreen.kt`：品牌区 + 表单 + `GenerateTestUserSig`（仅调试）。
- `ui/HomeScreen.kt`：底部 Tab（会话/通讯录）+ 搜索发起 + 好友申请。
- `ui/ChatScreen.kt`：气泡聊天、工具栏图片/通话、撤回与已读。
- `ui/CallScreen.kt`：深色全屏通话 UI。
- `MainActivity.kt`：NavHost + 来电跳转 + 被踢处理。
