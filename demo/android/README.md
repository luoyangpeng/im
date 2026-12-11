# 自建 IM Android Demo

对标腾讯云 IM Demo 的 Android 端快速跑通工程（Kotlin + Jetpack Compose + Material3）。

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

- `app/src/main/kotlin/com/im/demo/IMViewModel.kt`：全局状态层（`AndroidViewModel`），SDK 回调桥接 `StateFlow`，含 `av.*` 通话状态机。
- `ui/LoginScreen.kt`：连接信息表单 + `GenerateTestUserSig` 本地签发登录（仅调试）。
- `ui/HomeScreen.kt`：底部导航（会话 / 通讯录，未读与申请角标）+ 会话列表 + 通讯录页。
- `ui/ChatScreen.kt`：漫游加载、文本/图片发送（相册选图 + `uploadAndSendMedia`）、长按撤回、已读回执、音视频呼叫入口。
- `ui/CallScreen.kt`：通话状态机 UI（呼出/来电/通话中计时/挂断），媒体为 mock Token 占位。
- `MainActivity.kt`：NavHost 路由（login / home / chat / call）+ 来电自动跳入通话页 + 被踢下线处理。
