import PhotosUI
import SwiftUI

// 聊天页：漫游加载、文本/图片发送、长按撤回、已读回执、音视频呼叫入口。
struct ChatView: View {
    let peer: String

    @EnvironmentObject var store: IMStore
    @State private var draft = ""
    @State private var pickedItem: PhotosPickerItem?

    private var list: [ChatMsg] {
        store.messages[peer] ?? []
    }

    private var lastSelfMsg: ChatMsg? {
        list.last { $0.fromID == store.userID && $0.status != "revoked" }
    }

    var body: some View {
        VStack(spacing: 0) {
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(spacing: 12) {
                        if store.roamDone[peer] != true {
                            Button("加载更多历史消息") {
                                store.loadRoam(peer: peer, lastSeq: list.first?.seq ?? 0)
                            }
                            .font(.caption)
                        }
                        ForEach(list) { msg in
                            MessageRow(
                                msg: msg,
                                isSelf: msg.fromID == store.userID,
                                readLabel: readLabel(for: msg),
                                onRevoke: { store.revoke(msgID: msg.id) }
                            )
                            .id(msg.id)
                        }
                    }
                    .padding()
                }
                .onChange(of: list.count) { _ in
                    if let last = list.last {
                        withAnimation { proxy.scrollTo(last.id, anchor: .bottom) }
                    }
                    store.markRead(peer: peer)
                }
            }

            HStack(spacing: 10) {
                PhotosPicker(selection: $pickedItem, matching: .images) {
                    Image(systemName: "photo")
                        .font(.title2)
                }
                TextField("输入消息", text: $draft, axis: .vertical)
                    .textFieldStyle(.roundedBorder)
                    .lineLimit(1...4)
                Button("发送") {
                    let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
                    guard !text.isEmpty else { return }
                    store.sendText(peer: peer, text: text)
                    draft = ""
                }
                .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                .buttonStyle(.borderedProminent)
            }
            .padding()
            .background(Color(.systemBackground))
        }
        .navigationTitle(peer)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItemGroup(placement: .navigationBarTrailing) {
                Button {
                    store.startCall(peer: peer, mediaType: "audio")
                } label: {
                    Image(systemName: "phone")
                }
                Button {
                    store.startCall(peer: peer, mediaType: "video")
                } label: {
                    Image(systemName: "video")
                }
            }
        }
        .onAppear {
            store.activePeer = peer
            if list.isEmpty {
                store.loadRoam(peer: peer)
            }
            store.markRead(peer: peer)
        }
        .onDisappear {
            store.activePeer = ""
        }
        .onChange(of: pickedItem) { item in
            guard let item = item else { return }
            Task {
                if let data = try? await item.loadTransferable(type: Data.self) {
                    store.sendImage(peer: peer, data: data, mime: "image/jpeg")
                }
                pickedItem = nil
            }
        }
    }

    // readLabel 仅最后一条己方消息展示已读/未读回执。
    private func readLabel(for msg: ChatMsg) -> String {
        guard let last = lastSelfMsg, last.id == msg.id else { return "" }
        return msg.seq <= (store.peerReadSeq[peer] ?? 0) ? "已读" : "未读"
    }
}

// MessageRow 为单条消息气泡（文本 / 图片 / 撤回占位）。
struct MessageRow: View {
    let msg: ChatMsg
    let isSelf: Bool
    let readLabel: String
    let onRevoke: () -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            if isSelf { Spacer() }
            if !isSelf {
                AvatarView(initial: ConversationView.initialOf(msg.fromID), size: 34)
            }
            VStack(alignment: isSelf ? .trailing : .leading, spacing: 4) {
                bubble
                    .contextMenu {
                        if isSelf && msg.status != "revoked" {
                            Button("撤回", role: .destructive, action: onRevoke)
                        }
                    }
                HStack(spacing: 6) {
                    Text(ConversationView.formatTime(msg.createdAt))
                    if !readLabel.isEmpty {
                        Text(readLabel)
                    }
                }
                .font(.caption2)
                .foregroundStyle(.secondary)
            }
            if isSelf {
                AvatarView(initial: ConversationView.initialOf(msg.fromID), size: 34)
            }
            if !isSelf { Spacer() }
        }
    }

    @ViewBuilder
    private var bubble: some View {
        if msg.status == "revoked" {
            Text("消息已撤回")
                .font(.caption)
                .foregroundStyle(.secondary)
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(Color(.systemGray5), in: RoundedRectangle(cornerRadius: 8))
        } else if msg.type == 2, let urlStr = msg.content["url"] as? String, let url = URL(string: urlStr) {
            AsyncImage(url: url) { phase in
                switch phase {
                case .success(let image):
                    image
                        .resizable()
                        .scaledToFit()
                        .frame(maxWidth: 220)
                        .clipShape(RoundedRectangle(cornerRadius: 8))
                default:
                    ProgressView()
                        .frame(width: 80, height: 80)
                }
            }
        } else {
            Text(msg.content["text"] as? String ?? "")
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(isSelf ? Color(red: 0x95 / 255, green: 0xEC / 255, blue: 0x69 / 255) : Color(.systemBackground), in: RoundedRectangle(cornerRadius: 8))
        }
    }
}
