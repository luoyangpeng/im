import SwiftUI

// 主界面：会话 / 通讯录双 Tab，角标展示总未读与待处理好友申请数。
struct MainView: View {
    @EnvironmentObject var store: IMStore
    @State private var tab = 0

    var body: some View {
        TabView(selection: $tab) {
            ConversationView()
                .tabItem {
                    Label("会话", systemImage: tab == 0 ? "message.fill" : "message")
                }
                .tag(0)
                .badge(store.unreadTotal > 0 ? store.unreadTotal : 0)

            ContactView()
                .tabItem {
                    Label("通讯录", systemImage: tab == 1 ? "person.2.fill" : "person.2")
                }
                .tag(1)
                .badge(store.applications.count > 0 ? store.applications.count : 0)
        }
        .tint(IMTheme.primary)
    }
}