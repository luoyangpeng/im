import SwiftUI

// 根视图：按登录态切换登录页 / 主界面；通话状态非空闲时全屏弹出通话页。
struct RootView: View {
    @EnvironmentObject var store: IMStore

    private var callPresented: Binding<Bool> {
        Binding(
            get: { store.call.phase != .idle },
            set: { presented in
                if !presented { store.dismissCall() }
            }
        )
    }

    private var toastPresented: Binding<Bool> {
        Binding(
            get: { store.toast != nil },
            set: { presented in
                if !presented { store.toast = nil }
            }
        )
    }

    var body: some View {
        Group {
            if store.state == .loggedIn {
                MainView()
            } else {
                LoginView()
            }
        }
        .tint(IMTheme.primary)
        .fullScreenCover(isPresented: callPresented) {
            CallView()
                .environmentObject(store)
        }
        .alert("提示", isPresented: toastPresented) {
            Button("确定", role: .cancel) {}
        } message: {
            Text(store.toast ?? "")
        }
    }
}
