import SwiftUI

// 会话列表页：搜索、发起会话、未读角标与空态（对标 TUIKit 会话列表）。
struct ConversationView: View {
    @EnvironmentObject var store: IMStore
    @State private var keyword = ""
    @State private var createOpen = false
    @State private var newPeer = ""
    @State private var path: [String] = []

    private var filtered: [ConvItem] {
        let kw = keyword.trimmingCharacters(in: .whitespaces).lowercased()
        guard !kw.isEmpty else { return store.conversations }
        return store.conversations.filter {
            $0.peerID.lowercased().contains(kw) || $0.preview.lowercased().contains(kw)
        }
    }

    var body: some View {
        NavigationStack(path: $path) {
            VStack(spacing: 0) {
                searchHeader
                if filtered.isEmpty {
                    emptyState
                } else {
                    convList
                }
            }
            .background(Color.white)
            .navigationTitle("消息")
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(Color.white, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .principal) {
                    Text("消息")
                        .font(.system(size: 17, weight: .semibold))
                }
                ToolbarItem(placement: .navigationBarTrailing) {
                    Menu {
                        Text("当前：\(store.userID)")
                        Button("退出登录", role: .destructive) { store.logout() }
                    } label: {
                        IMAvatarView(userID: store.userID, size: 30, cornerRadius: 5)
                    }
                }
            }
            .navigationDestination(for: String.self) { peer in
                ChatView(peer: peer)
            }
            .sheet(isPresented: $createOpen) { createSheet }
        }
    }

    private var searchHeader: some View {
        HStack(spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass")
                    .foregroundStyle(IMTheme.textTertiary)
                    .font(.system(size: 15))
                TextField("搜索", text: $keyword)
                    .font(.system(size: 15))
                if !keyword.isEmpty {
                    Button { keyword = "" } label: {
                        Image(systemName: "xmark.circle.fill")
                            .foregroundStyle(IMTheme.textTertiary)
                    }
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(IMTheme.bgFunction, in: RoundedRectangle(cornerRadius: 8))

            IMIconCircleButton(systemName: "plus") { createOpen = true }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
    }

    private var convList: some View {
        ScrollView {
            LazyVStack(spacing: 0) {
                ForEach(filtered) { conv in
                    Button {
                        path.append(conv.peerID)
                    } label: {
                        convRow(conv)
                    }
                    .buttonStyle(.plain)
                    IMDivider()
                }
            }
        }
    }

    private func convRow(_ conv: ConvItem) -> some View {
        HStack(alignment: .center, spacing: 12) {
            IMAvatarView(userID: conv.peerID, size: 48)
            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    Text(conv.peerID)
                        .font(.system(size: 16, weight: .medium))
                        .foregroundStyle(IMTheme.textPrimary)
                        .lineLimit(1)
                    Spacer(minLength: 8)
                    Text(IMFormat.formatConvTime(conv.timeText))
                        .font(.system(size: 12))
                        .foregroundStyle(IMTheme.textTertiary)
                }
                HStack(alignment: .center, spacing: 8) {
                    Text((conv.pinned ? "[置顶] " : "") + conv.preview)
                        .font(.system(size: 14))
                        .foregroundStyle(IMTheme.textSecondary)
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    IMUnreadBadge(count: conv.unread)
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .background(conv.pinned ? IMTheme.primarySoft : Color.white)
    }

    private var emptyState: some View {
        VStack(spacing: 8) {
            Spacer()
            Image(systemName: "bubble.left.and.bubble.right")
                .font(.system(size: 48))
                .foregroundStyle(IMTheme.textTertiary)
            Text("暂无会话")
                .font(.system(size: 16, weight: .medium))
                .foregroundStyle(IMTheme.textSecondary)
            Text("点击右上角 + 发起第一个会话")
                .font(.system(size: 13))
                .foregroundStyle(IMTheme.textTertiary)
            Spacer()
        }
        .frame(maxWidth: .infinity)
        .background(Color.white)
    }

    private var createSheet: some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: 16) {
                TextField("输入对方 UserID，如 u_b", text: $newPeer)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .padding(12)
                    .background(IMTheme.bgFunction, in: RoundedRectangle(cornerRadius: 8))

                if !store.friends.isEmpty {
                    Text("从好友中选择")
                        .font(.system(size: 13))
                        .foregroundStyle(IMTheme.textSecondary)
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 12) {
                            ForEach(store.friends) { f in
                                Button {
                                    newPeer = f.peerID
                                } label: {
                                    VStack(spacing: 6) {
                                        IMAvatarView(userID: f.peerID, size: 44)
                                        Text(f.peerID)
                                            .font(.caption)
                                            .foregroundStyle(IMTheme.textSecondary)
                                    }
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                }
                Spacer()
            }
            .padding(20)
            .navigationTitle("发起会话")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") {
                        createOpen = false
                        newPeer = ""
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("开始聊天") { confirmCreate() }
                        .fontWeight(.semibold)
                        .disabled(newPeer.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
        }
        .presentationDetents([.medium])
    }

    private func confirmCreate() {
        let peer = newPeer.trimmingCharacters(in: .whitespaces)
        guard !peer.isEmpty, peer != store.userID else { return }
        createOpen = false
        newPeer = ""
        path.append(peer)
    }
}