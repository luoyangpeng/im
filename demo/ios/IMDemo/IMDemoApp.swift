import SwiftUI

// IMDemoApp 为自建 IM iOS 快速跑通 Demo 入口（对标腾讯云 IM Demo 页面结构）。
@main
struct IMDemoApp: App {
    @StateObject private var store = IMStore()

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(store)
                .onReceive(NotificationCenter.default.publisher(for: UIApplication.willEnterForegroundNotification)) { _ in
                    store.client?.onAppForeground()
                }
        }
    }
}
