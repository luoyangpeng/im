import SwiftUI

// 通讯录页：新的好友入口、好友列表、右上角添加好友（对标 TUIKit 联系人）。
struct ContactView: View {
    @EnvironmentObject var store: IMStore
    @State private var addOpen = false
    @State private var toUserID = ""
    @State private var message = ""
    @State private var path: [String] = []
    @State private var showApplications = false

    var body: some View {
        NavigationStack(path: $path) {
            VStack(spacing: 0) {
                newFriendsRow
                sectionLabel
                if store.friends.isEmpty {
                    emptyFriends
                } else {
                    friendList
                }
            }
            .background(Color.white)
            .navigationTitle("通讯录")
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(Color.white, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .principal) {
                    Text("通讯录")
                        .font(.system(size: 17, weight: .semibold))
                }
                ToolbarItem(placement: .navigationBarTrailing) {
                    IMIconCircleButton(systemName: "person.badge.plus") { addOpen = true }
                }
            }
            .navigationDestination(for: String.self) { peer in
                ChatView(peer: peer)
            }
            .sheet(isPresented: $addOpen) { addFriendSheet }
            .sheet(isPresented: $showApplications) { applicationsSheet }
        }
    }

    private var newFriendsRow: some View {
        Button { showApplications = true } label: {
            HStack(spacing: 14) {
                ZStack {
                    RoundedRectangle(cornerRadius: 8)
                        .fill(IMTheme.appsIcon)
                        .frame(width: 44, height: 44)
                    Image(systemName: "person.fill.badge.plus")
                        .font(.system(size: 20))
                        .foregroundStyle(.white)
                }
                Text("新的好友")
                    .font(.system(size: 16))
                    .foregroundStyle(IMTheme.textPrimary)
                Spacer()
                if !store.applications.isEmpty {
                    IMUnreadBadge(count: store.applications.count)
                }
                Image(systemName: "chevron.right")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(IMTheme.textTertiary)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 14)
        }
        .buttonStyle(.plain)
        .background(Color.white)
        IMDivider(leading: 74)
    }

    private var sectionLabel: some View {
        HStack {
            Text("好友 · \(store.friends.count)")
                .font(.system(size: 13))
                .foregroundStyle(IMTheme.textTertiary)
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
            Spacer()
        }
        .background(IMTheme.bgFunction)
    }

    private var friendList: some View {
        ScrollView {
            LazyVStack(spacing: 0) {
                ForEach(store.friends) { f in
                    Button { path.append(f.peerID) } label: {
                        HStack(spacing: 12) {
                            IMAvatarView(userID: f.peerID, size: 44)
                            Text(f.peerID)
                                .font(.system(size: 16))
                                .foregroundStyle(IMTheme.textPrimary)
                            Spacer()
                        }
                        .padding(.horizontal, 16)
                        .padding(.vertical, 12)
                    }
                    .buttonStyle(.plain)
                    .contextMenu {
                        Button("发消息") { path.append(f.peerID) }
                        Button("删除好友", role: .destructive) {
                            store.removeFriend(peerID: f.peerID)
                        }
                    }
                    IMDivider()
                }
            }
        }
    }

    private var emptyFriends: some View {
        VStack {
            Spacer()
            Text("暂无好友，点击右上角添加")
                .font(.system(size: 14))
                .foregroundStyle(IMTheme.textTertiary)
            Spacer()
        }
    }

    private var addFriendSheet: some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: 16) {
                IMFormField(label: "UserID", text: $toUserID)
                IMFormField(label: "验证信息", text: $message)
                IMPrimaryCapsuleButton(title: "发送申请") {
                    let to = toUserID.trimmingCharacters(in: .whitespaces)
                    guard !to.isEmpty else { return }
                    store.addFriend(toUserID: to, message: message.trimmingCharacters(in: .whitespaces))
                    addOpen = false
                    toUserID = ""
                    message = ""
                }
                Spacer()
            }
            .padding(20)
            .navigationTitle("添加好友")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") {
                        addOpen = false
                        toUserID = ""
                        message = ""
                    }
                }
            }
        }
        .presentationDetents([.medium])
    }

    private var applicationsSheet: some View {
        NavigationStack {
            Group {
                if store.applications.isEmpty {
                    VStack(spacing: 8) {
                        Spacer()
                        Text("暂无新的好友申请")
                            .foregroundStyle(IMTheme.textSecondary)
                        Spacer()
                    }
                } else {
                    List {
                        ForEach(store.applications) { app in
                            HStack(spacing: 12) {
                                IMAvatarView(userID: app.fromID, size: 44)
                                VStack(alignment: .leading, spacing: 4) {
                                    Text(app.fromID)
                                        .font(.system(size: 16, weight: .medium))
                                    Text(app.message.isEmpty ? "请求加你为好友" : app.message)
                                        .font(.system(size: 13))
                                        .foregroundStyle(IMTheme.textSecondary)
                                }
                                Spacer()
                                Button("同意") {
                                    store.respondFriend(requestID: app.id, action: "accept")
                                }
                                .font(.system(size: 13, weight: .medium))
                                .foregroundStyle(IMTheme.primary)
                                Button("拒绝") {
                                    store.respondFriend(requestID: app.id, action: "reject")
                                }
                                .font(.system(size: 13))
                                .foregroundStyle(IMTheme.textTertiary)
                            }
                            .listRowSeparator(.visible)
                        }
                    }
                    .listStyle(.plain)
                }
            }
            .navigationTitle("新的好友")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("完成") { showApplications = false }
                }
            }
        }
    }
}