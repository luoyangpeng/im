import SwiftUI

// 主界面：会话 / 通讯录双 Tab，角标展示总未读与待处理好友申请数。
struct MainView: View {
    @EnvironmentObject var store: IMStore

    var body: some View {
        TabView {
            ConversationView()
                .tabItem { Label("会话", systemImage: "bubble.left.and.bubble.right") }
                .badge(store.unreadTotal)

            ContactView()
                .tabItem { Label("通讯录", systemImage: "person.2") }
                .badge(store.applications.count)
        }
    }
}
