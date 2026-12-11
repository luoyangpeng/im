# 自建 IM iOS Demo

对标腾讯云 IM Demo 的最小可跑通 iOS App（SwiftUI）：登录 → 会话列表（未读角标）→ 聊天（文本/图片/漫游/撤回/已读）→ 通讯录（好友）→ 音视频通话（信令 UI）。

## 跑通步骤

1. 启动服务端（详见 [demo/README.md](../README.md)）：MySQL / Redis / migrate / `bin/im`。
2. 用 Xcode 15+ 打开 `demo/ios/IMDemo.xcodeproj`。
   - 工程通过本地 Swift Package 引用 [sdks/ios](../../sdks/ios)（`Package.swift` 已内置），无需额外配置。
3. 选择 iPhone 模拟器（iOS 16+）直接运行；真机运行需在 Signing 里选择自己的 Team，并把 WS 地址改为电脑局域网 IP。
4. 登录页保持默认值（`10001` / `dev_secret_change_me`），模拟器连 `ws://127.0.0.1:8080/ws`；输入 UserID（如 `u_a`）登录，另一台设备/模拟器登 `u_b` 即可互聊。

> 工程已开启 `NSAllowsArbitraryLoads`（仅用于本地 `ws://` 联调）；生产环境请使用 `wss://` 并移除该配置。

## 目录说明

- `IMDemo/IMDemoApp.swift`：App 入口，前台恢复时调用 `client.onAppForeground()`。
- `IMDemo/IMStore.swift`：全局状态层（`ObservableObject`），桥接 SDK delegate 到 SwiftUI，含 `av.*` 通话状态机。
- `IMDemo/Views/`：登录 / 会话 / 聊天 / 通讯录 / 通话五屏（对标腾讯云 Demo）。
