import SwiftUI

// 通讯录页：添加好友、好友申请处理、好友列表（发消息 / 删除）。
struct ContactView: View {
    @EnvironmentObject var store: IMStore
    @State private var toUserID = ""
    @State private var message = ""
    @State private var path: [String] = []

    var body: some View {
        NavigationStack(path: $path) {
            List {
                Section("添加好友") {
                    TextField("对方 UserID，如 u_b", text: $toUserID)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    TextField("验证信息（可选）", text: $message)
                    Button("发送申请") {
                        let to = toUserID.trimmingCharacters(in: .whitespaces)
                        guard !to.isEmpty else { return }
                        store.addFriend(toUserID: to, message: message.trimmingCharacters(in: .whitespaces))
                        toUserID = ""
                        message = ""
                    }
                    .disabled(toUserID.trimmingCharacters(in: .whitespaces).isEmpty)
                }

                if !store.applications.isEmpty {
                    Section("好友申请（\(store.applications.count)）") {
                        ForEach(store.applications) { app in
                            HStack(spacing: 10) {
                                AvatarView(initial: ConversationView.initialOf(app.fromID), size: 36)
                                VStack(alignment: .leading) {
                                    Text(app.fromID)
                                    Text(app.message.isEmpty ? "请求加你为好友" : app.message)
                                        .font(.caption)
                                        .foregroundStyle(.secondary)
                                }
                                Spacer()
                                Button("同意") { store.respondFriend(requestID: app.id, action: "accept") }
                                    .buttonStyle(.borderedProminent)
                                    .controlSize(.small)
                                Button("拒绝") { store.respondFriend(requestID: app.id, action: "reject") }
                                    .buttonStyle(.bordered)
                                    .controlSize(.small)
                            }
                        }
                    }
                }

                Section("好友列表（\(store.friends.count)）") {
                    if store.friends.isEmpty {
                        Text("暂无好友")
                            .foregroundStyle(.secondary)
                    }
                    ForEach(store.friends) { f in
                        HStack(spacing: 10) {
                            AvatarView(initial: ConversationView.initialOf(f.peerID), size: 36)
                            Text(f.peerID)
                            Spacer()
                            Button("发消息") { path.append(f.peerID) }
                                .buttonStyle(.bordered)
                                .controlSize(.small)
                        }
                        .swipeActions {
                            Button("删除", role: .destructive) {
                                store.removeFriend(peerID: f.peerID)
                            }
                        }
                    }
                }
            }
            .navigationTitle("通讯录")
            .navigationDestination(for: String.self) { peer in
                ChatView(peer: peer)
            }
        }
    }
}
