import SwiftUI

// 会话列表页：顶部输入 UserID 发起会话，列表实时刷新未读角标，右上角退出登录。
struct ConversationView: View {
    @EnvironmentObject var store: IMStore
    @State private var newPeer = ""
    @State private var path: [String] = []

    var body: some View {
        NavigationStack(path: $path) {
            List {
                Section {
                    HStack {
                        TextField("输入对方 UserID 发起会话，如 u_b", text: $newPeer)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                        Button("发起") {
                            let peer = newPeer.trimmingCharacters(in: .whitespaces)
                            guard !peer.isEmpty, peer != store.userID else { return }
                            newPeer = ""
                            path.append(peer)
                        }
                        .disabled(newPeer.trimmingCharacters(in: .whitespaces).isEmpty)
                    }
                }

                Section {
                    if store.conversations.isEmpty {
                        Text("暂无会话，输入 UserID 发起第一个会话吧")
                            .foregroundStyle(.secondary)
                    }
                    ForEach(store.conversations) { conv in
                        NavigationLink(value: conv.peerID) {
                            HStack(spacing: 12) {
                                AvatarView(initial: Self.initialOf(conv.peerID))
                                VStack(alignment: .leading, spacing: 4) {
                                    HStack {
                                        Text(conv.peerID)
                                            .font(.body)
                                        Spacer()
                                        Text(Self.formatTime(conv.timeText))
                                            .font(.caption)
                                            .foregroundStyle(.secondary)
                                    }
                                    HStack {
                                        Text((conv.pinned ? "[置顶] " : "") + conv.preview)
                                            .font(.caption)
                                            .foregroundStyle(.secondary)
                                            .lineLimit(1)
                                        Spacer()
                                        if conv.unread > 0 {
                                            Text(conv.unread > 99 ? "99+" : "\(conv.unread)")
                                                .font(.caption2)
                                                .foregroundStyle(.white)
                                                .padding(.horizontal, 6)
                                                .padding(.vertical, 2)
                                                .background(Color.red, in: Capsule())
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
            .navigationTitle("会话")
            .navigationDestination(for: String.self) { peer in
                ChatView(peer: peer)
            }
            .toolbar {
                ToolbarItem(placement: .navigationBarTrailing) {
                    Menu {
                        Button("退出登录", role: .destructive) { store.logout() }
                    } label: {
                        Text(store.userID)
                            .font(.caption)
                    }
                }
            }
        }
    }

    static func initialOf(_ id: String) -> String {
        String(id.replacingOccurrences(of: "u_", with: "").prefix(1)).uppercased()
    }

    // formatTime 解析服务端 UTC 时间，按本地时区展示「今天 HH:mm / 昨天 / MM-dd」。
    static func formatTime(_ iso: String) -> String {
        guard !iso.isEmpty else { return "" }
        var s = iso.replacingOccurrences(of: " ", with: "T")
        if !s.hasSuffix("Z") && !s.contains("+") { s += "Z" }
        let fmt = ISO8601DateFormatter()
        fmt.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let date = fmt.date(from: s) ?? {
            fmt.formatOptions = [.withInternetDateTime]
            return fmt.date(from: s)
        }()
        guard let d = date else { return "" }
        let cal = Calendar.current
        if cal.isDateInToday(d) {
            return d.formatted(date: .omitted, time: .shortened)
        }
        if cal.isDateInYesterday(d) {
            return "昨天"
        }
        let sameYear = cal.component(.year, from: d) == cal.component(.year, from: Date())
        return d.formatted(.dateTime.month(.twoDigits).day(.twoDigits).year(sameYear ? .omitted : .defaultDigits))
    }
}

// AvatarView 为用户 ID 首字母头像占位。
struct AvatarView: View {
    let initial: String
    var size: CGFloat = 44

    var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: 8)
                .fill(Color(red: 0x1F / 255, green: 0x6F / 255, blue: 0xEB / 255))
            Text(initial)
                .foregroundStyle(.white)
                .font(.system(size: size * 0.4, weight: .semibold))
        }
        .frame(width: size, height: size)
    }
}
