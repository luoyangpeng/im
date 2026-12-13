import PhotosUI
import SwiftUI

// 聊天页：TUIKit 经典气泡、工具栏与导航操作（漫游 / 发送 / 撤回 / 已读 / 通话）。
struct ChatView: View {
    let peer: String

    @EnvironmentObject var store: IMStore
    @State private var draft = ""
    @State private var pickedItem: PhotosPickerItem?
    @State private var moreOpen = false
    @FocusState private var inputFocused: Bool

    private var list: [ChatMsg] {
        store.messages[peer] ?? []
    }

    private var lastSelfMsg: ChatMsg? {
        list.last { $0.fromID == store.userID && $0.status != "revoked" }
    }

    var body: some View {
        VStack(spacing: 0) {
            messageList
            inputBar
        }
        .background(IMTheme.chatBackground)
        .navigationBarBackButtonHidden(false)
        .navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(Color.white, for: .navigationBar)
        .toolbar {
            ToolbarItem(placement: .principal) {
                Text(peer)
                    .font(.system(size: 17, weight: .semibold))
            }
            ToolbarItemGroup(placement: .navigationBarTrailing) {
                Button { store.startCall(peer: peer, mediaType: "audio") } label: {
                    Image(systemName: "phone")
                        .font(.system(size: 17))
                }
                Button { store.startCall(peer: peer, mediaType: "video") } label: {
                    Image(systemName: "video")
                        .font(.system(size: 17))
                }
                Button { moreOpen = true } label: {
                    Image(systemName: "ellipsis")
                        .font(.system(size: 17))
                        .rotationEffect(.degrees(90))
                }
            }
        }
        .tint(IMTheme.primary)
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
        .confirmationDialog("聊天设置", isPresented: $moreOpen, titleVisibility: .visible) {
            Button("查看 UserID：\(peer)") {}
            Button("取消", role: .cancel) {}
        }
    }

    private var messageList: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(spacing: 0) {
                    loadMoreHeader
                    ForEach(Array(list.enumerated()), id: \.element.id) { idx, msg in
                        if IMFormat.showTimeDivider(
                            previous: idx > 0 ? list[idx - 1].createdAt : nil,
                            current: msg.createdAt
                        ) {
                            timeDivider(msg.createdAt)
                        }
                        MessageRow(
                            msg: msg,
                            isSelf: msg.fromID == store.userID,
                            readLabel: readLabel(for: msg),
                            onRevoke: { store.revoke(msgID: msg.id) }
                        )
                        .id(msg.id)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                    }
                }
                .padding(.bottom, 8)
            }
            .onChange(of: list.count) { _ in
                if let last = list.last {
                    withAnimation(.easeOut(duration: 0.2)) {
                        proxy.scrollTo(last.id, anchor: .bottom)
                    }
                }
                store.markRead(peer: peer)
            }
        }
    }

    private var loadMoreHeader: some View {
        Group {
            if store.roamDone[peer] != true {
                Button {
                    store.loadRoam(peer: peer, lastSeq: list.first?.seq ?? 0)
                } label: {
                    Text("加载更多历史消息")
                        .font(.system(size: 13))
                        .foregroundStyle(IMTheme.primary)
                        .padding(.vertical, 10)
                }
            } else if !list.isEmpty {
                Text("—— 已加载全部 ——")
                    .font(.system(size: 12))
                    .foregroundStyle(IMTheme.textTertiary)
                    .padding(.vertical, 10)
            }
        }
        .frame(maxWidth: .infinity)
    }

    private func timeDivider(_ iso: String) -> some View {
        Text(IMFormat.formatConvTime(iso))
            .font(.system(size: 12))
            .foregroundStyle(IMTheme.textTertiary)
            .padding(.horizontal, 10)
            .padding(.vertical, 4)
            .background(Color.black.opacity(0.04), in: Capsule())
            .padding(.vertical, 10)
    }

    private var inputBar: some View {
        VStack(spacing: 0) {
            Rectangle().fill(IMTheme.stroke).frame(height: 0.5)
            HStack(alignment: .bottom, spacing: 8) {
                PhotosPicker(selection: $pickedItem, matching: .images) {
                    toolbarIcon("photo")
                }
                Button { store.startCall(peer: peer, mediaType: "audio") } label: {
                    toolbarIcon("phone")
                }
                Button { store.startCall(peer: peer, mediaType: "video") } label: {
                    toolbarIcon("video")
                }
                TextField("输入消息", text: $draft, axis: .vertical)
                    .focused($inputFocused)
                    .lineLimit(1...4)
                    .font(.system(size: 16))
                    .padding(.horizontal, 10)
                    .padding(.vertical, 8)
                    .background(Color.white, in: RoundedRectangle(cornerRadius: 6))
                    .overlay(RoundedRectangle(cornerRadius: 6).stroke(IMTheme.stroke, lineWidth: 0.5))
                Button {
                    let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
                    guard !text.isEmpty else { return }
                    store.sendText(peer: peer, text: text)
                    draft = ""
                } label: {
                    Text("发送")
                        .font(.system(size: 15, weight: .medium))
                        .foregroundStyle(.white)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .background(
                            draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                                ? IMTheme.primary.opacity(0.4) : IMTheme.primary,
                            in: RoundedRectangle(cornerRadius: 6)
                        )
                }
                .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                .buttonStyle(.plain)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(Color.white)
        }
    }

    private func toolbarIcon(_ name: String) -> some View {
        Image(systemName: name)
            .font(.system(size: 22))
            .foregroundStyle(IMTheme.textPrimary)
            .frame(width: 36, height: 36)
    }

    private func readLabel(for msg: ChatMsg) -> String {
        guard let last = lastSelfMsg, last.id == msg.id else { return "" }
        return msg.seq <= (store.peerReadSeq[peer] ?? 0) ? "已读" : "未读"
    }
}

// MessageRow 单条消息气泡（文本 / 图片 / 撤回）。
struct MessageRow: View {
    let msg: ChatMsg
    let isSelf: Bool
    let readLabel: String
    let onRevoke: () -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            if isSelf { Spacer(minLength: 48) }
            if !isSelf {
                IMAvatarView(userID: msg.fromID, size: 36)
            }
            VStack(alignment: isSelf ? .trailing : .leading, spacing: 4) {
                bubble
                    .contextMenu {
                        if isSelf && msg.status != "revoked" {
                            Button("撤回", role: .destructive, action: onRevoke)
                        }
                    }
                HStack(spacing: 8) {
                    if isSelf && msg.status != "revoked" {
                        Button("撤回", action: onRevoke)
                            .font(.system(size: 11))
                            .foregroundStyle(IMTheme.textTertiary)
                    }
                    if !readLabel.isEmpty {
                        Text(readLabel)
                            .font(.system(size: 11))
                            .foregroundStyle(IMTheme.textTertiary)
                    }
                }
            }
            if isSelf {
                IMAvatarView(userID: msg.fromID, size: 36)
            }
            if !isSelf { Spacer(minLength: 48) }
        }
    }

    @ViewBuilder
    private var bubble: some View {
        if msg.status == "revoked" {
            Text("消息已撤回")
                .font(.system(size: 12))
                .foregroundStyle(IMTheme.textTertiary)
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(Color.black.opacity(0.04), in: RoundedRectangle(cornerRadius: 8))
        } else if msg.type == 2, let urlStr = msg.content["url"] as? String, let url = URL(string: urlStr) {
            AsyncImage(url: url) { phase in
                switch phase {
                case .success(let image):
                    image
                        .resizable()
                        .scaledToFit()
                        .frame(maxWidth: 200)
                        .clipShape(RoundedRectangle(cornerRadius: 8))
                default:
                    ProgressView()
                        .frame(width: 80, height: 80)
                }
            }
            .padding(2)
            .background(IMTheme.bubblePeer, in: RoundedRectangle(cornerRadius: 8))
        } else {
            Text(msg.content["text"] as? String ?? "")
                .font(.system(size: 16))
                .foregroundStyle(IMTheme.textPrimary)
                .padding(.horizontal, 12)
                .padding(.vertical, 9)
                .background(isSelf ? IMTheme.bubbleSelf : IMTheme.bubblePeer, in: bubbleShape)
                .shadow(color: Color.black.opacity(isSelf ? 0 : 0.04), radius: 2, y: 1)
        }
    }

    private var bubbleShape: RoundedRectangle {
        RoundedRectangle(cornerRadius: 8)
    }
}