import SwiftUI

// 登录页：默认值对齐 configs/config.yaml 开发配置，本地签发 UserSig（仅调试）。
struct LoginView: View {
    @EnvironmentObject var store: IMStore
    @State private var wsURL = "ws://127.0.0.1:8080/ws"
    @State private var sdkAppID = "10001"
    @State private var userID = "u_a"
    @State private var secret = "dev_secret_change_me"

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Text("自建 IM iOS Demo")
                        .font(.title2.bold())
                    Text("快速跑通单聊 / 会话 / 好友 / 音视频信令")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }

                Section("连接信息") {
                    TextField("WS 地址", text: $wsURL)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    TextField("SDKAppID", text: $sdkAppID)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    TextField("UserID", text: $userID)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    SecureField("测试密钥", text: $secret)
                }

                Section {
                    HStack {
                        Text("快捷账号")
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                        ForEach(["u_a", "u_b", "u_c"], id: \.self) { id in
                            Button(id) { userID = id }
                                .buttonStyle(.borderless)
                        }
                    }
                    Text("测试密钥仅用于本地调试签发 UserSig，生产环境必须由业务服务端签发")
                        .font(.caption)
                        .foregroundStyle(.orange)
                }

                Section {
                    Button {
                        store.login(
                            wsURL: wsURL.trimmingCharacters(in: .whitespaces),
                            sdkAppID: sdkAppID.trimmingCharacters(in: .whitespaces),
                            userID: userID.trimmingCharacters(in: .whitespaces),
                            secret: secret.trimmingCharacters(in: .whitespaces)
                        )
                    } label: {
                        HStack {
                            Spacer()
                            Text(store.state == .connecting ? "登录中…" : "登录")
                                .bold()
                            Spacer()
                        }
                    }
                    .disabled(store.state == .connecting)
                }

                Section {
                    Text("模拟器可直接连 127.0.0.1；真机请改为电脑局域网 IP（如 ws://192.168.x.x:8080/ws）")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
            }
            .navigationTitle("登录")
        }
    }
}
