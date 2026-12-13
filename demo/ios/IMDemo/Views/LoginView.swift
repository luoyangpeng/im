import SwiftUI

// 登录页：品牌区 + 表单，默认值对齐 configs/config.yaml，本地签发 UserSig（仅调试）。
struct LoginView: View {
    @EnvironmentObject var store: IMStore
    @State private var wsURL = "ws://127.0.0.1:8080/ws"
    @State private var sdkAppID = "10001"
    @State private var userID = "u_a"
    @State private var secret = "dev_secret_change_me"

    var body: some View {
        ScrollView {
            VStack(spacing: 0) {
                hero
                formCard
            }
        }
        .background(loginBackground)
        .ignoresSafeArea(edges: .top)
    }

    private var loginBackground: some View {
        LinearGradient(
            colors: [Color(red: 0xF7 / 255, green: 0xF9 / 255, blue: 0xFC / 255), IMTheme.bgApp],
            startPoint: .top,
            endPoint: .bottom
        )
    }

    private var hero: some View {
        ZStack(alignment: .bottomLeading) {
            LinearGradient(
                colors: [IMTheme.primary, Color(red: 0x0D / 255, green: 0x3F / 255, blue: 0x9C / 255)],
                startPoint: .topLeading,
                endPoint: .bottomTrailing
            )
            VStack(alignment: .leading, spacing: 10) {
                Text("自建 IM")
                    .font(.system(size: 32, weight: .bold))
                Text("对标腾讯云 IM 经典移动端体验：会话、单聊、联系人与音视频信令。")
                    .font(.system(size: 14))
                    .lineSpacing(4)
                    .opacity(0.9)
                VStack(alignment: .leading, spacing: 8) {
                    stepRow(1, "用 u_a、u_b 双端登录互发消息")
                    stepRow(2, "会话列表 + 发起单聊，体验撤回 / 已读")
                    stepRow(3, "通讯录加好友，工具栏发起通话")
                }
                .padding(.top, 8)
            }
            .foregroundStyle(.white)
            .padding(.horizontal, 24)
            .padding(.top, 60)
            .padding(.bottom, 28)
        }
        .frame(maxWidth: .infinity)
    }

    private func stepRow(_ num: Int, _ text: String) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Text("\(num)")
                .font(.system(size: 12, weight: .semibold))
                .frame(width: 22, height: 22)
                .background(Color.white.opacity(0.2), in: Circle())
            Text(text)
                .font(.system(size: 13))
                .opacity(0.92)
        }
    }

    private var formCard: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text("登录")
                .font(.system(size: 22, weight: .semibold))
                .foregroundStyle(IMTheme.textPrimary)
            Text("本地签发测试 UserSig，仅用于联调（生产须由业务服务端签发）")
                .font(.system(size: 13))
                .foregroundStyle(IMTheme.textSecondary)
                .fixedSize(horizontal: false, vertical: true)

            HStack(spacing: 6) {
                Text("快捷账号")
                    .font(.system(size: 12))
                    .foregroundStyle(IMTheme.textSecondary)
                ForEach(["u_a", "u_b", "u_c"], id: \.self) { id in
                    Button(id) { userID = id }
                        .font(.system(size: 13, weight: .medium))
                        .foregroundStyle(IMTheme.primary)
                }
            }

            IMFormField(label: "WS 地址", text: $wsURL, keyboard: .URL)
            IMFormField(label: "SDKAppID", text: $sdkAppID)
            IMFormField(label: "UserID", text: $userID)
            IMFormField(label: "测试密钥", text: $secret, isSecure: true)

            IMPrimaryCapsuleButton(
                title: store.state == .connecting ? "登录中…" : "登录",
                loading: store.state == .connecting,
                action: {
                    store.login(
                        wsURL: wsURL.trimmingCharacters(in: .whitespaces),
                        sdkAppID: sdkAppID.trimmingCharacters(in: .whitespaces),
                        userID: userID.trimmingCharacters(in: .whitespaces),
                        secret: secret.trimmingCharacters(in: .whitespaces)
                    )
                }
            )

            Text("模拟器连 127.0.0.1；真机请改为电脑局域网 IP（如 ws://192.168.x.x:8080/ws）")
                .font(.system(size: 11))
                .foregroundStyle(IMTheme.textTertiary)
        }
        .padding(24)
        .background(Color.white)
        .clipShape(RoundedRectangle(cornerRadius: 16))
        .shadow(color: IMTheme.primary.opacity(0.08), radius: 24, y: 8)
        .padding(.horizontal, 16)
        .padding(.top, -12)
        .padding(.bottom, 32)
    }
}