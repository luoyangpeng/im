import Combine
import Foundation
import SelfHostedIM

// ChatMsg 为聊天页消息模型（id 即 msg_id）。
struct ChatMsg: Identifiable {
    let id: String
    let fromID: String
    let toID: String
    let seq: Int64
    let type: Int
    let content: [String: Any]
    var status: String
    let createdAt: String

    init?(raw: [String: Any]) {
        guard let id = raw["msg_id"] as? String else { return nil }
        self.id = id
        fromID = raw["from_id"] as? String ?? ""
        toID = raw["to_id"] as? String ?? ""
        seq = (raw["msg_seq"] as? NSNumber)?.int64Value ?? 0
        type = (raw["msg_type"] as? NSNumber)?.intValue ?? 0
        content = raw["content"] as? [String: Any] ?? [:]
        status = raw["status"] as? String ?? "normal"
        createdAt = raw["created_at"] as? String ?? ""
    }
}

// ConvItem 为会话列表项模型（id 即 conv_id）。
struct ConvItem: Identifiable {
    let id: String
    let peerID: String
    let preview: String
    let timeText: String
    let unread: Int
    let pinned: Bool
    let peerReadSeq: Int64
}

// FriendItem 为好友列表项模型。
struct FriendItem: Identifiable {
    var id: String { peerID }
    let peerID: String
}

// AppItem 为好友申请模型。
struct AppItem: Identifiable {
    let id: String
    let fromID: String
    let message: String
}

// CallPhase 覆盖音视频通话 UI 状态机。
enum CallPhase {
    case idle, outgoing, incoming, inCall, ended
}

struct CallInfo {
    var phase: CallPhase = .idle
    var callID = ""
    var peer = ""
    var mediaType = "video"
    var token = ""
    var roomID = ""
    var reason = ""
    var startedAt: Date?
}

// IMStore 为全局状态层：包装 SelfHostedIMClient，把 delegate 回调桥接到 @Published 状态。
final class IMStore: NSObject, ObservableObject {
    @Published var state: IMConnectionState = .disconnected
    @Published var userID = ""
    @Published var conversations: [ConvItem] = []
    @Published var unreadTotal = 0
    @Published var messages: [String: [ChatMsg]] = [:]
    @Published var peerReadSeq: [String: Int64] = [:]
    @Published var roamDone: [String: Bool] = [:]
    @Published var friends: [FriendItem] = []
    @Published var applications: [AppItem] = []
    @Published var call = CallInfo()
    @Published var toast: String?

    var activePeer = ""
    private(set) var client: SelfHostedIMClient?

    // onMain 将 SDK 请求回调（运行在 SDK 串行队列）切回主线程再更新 @Published 状态；
    // delegate 下行事件已由 SDK 切主线程，无需包装。
    private func onMain(_ work: @escaping (Result<[String: Any], IMClientError>) -> Void) -> (Result<[String: Any], IMClientError>) -> Void {
        { res in DispatchQueue.main.async { work(res) } }
    }

    // MARK: - 连接生命周期

    // login 本地签发测试 UserSig 并登录（仅 Demo 调试用，生产必须由业务服务端签发）。
    func login(wsURL: String, sdkAppID: String, userID: String, secret: String) {
        guard let url = URL(string: wsURL) else {
            toast = "WS 地址非法"
            return
        }
        let c = SelfHostedIMClient(wsURL: url, sdkAppID: sdkAppID)
        c.delegate = self
        client = c
        self.userID = userID
        let sig = GenerateTestUserSig.sign(secret: secret, sdkAppID: sdkAppID, userID: userID)
        c.login(userID: userID, userSig: sig) { [weak self] res in
            DispatchQueue.main.async {
                guard let self = self else { return }
                switch res {
                case .success:
                    self.refreshConversations()
                    self.loadFriends()
                    self.loadApplications()
                    self.client?.syncPull()
                    self.toast = "欢迎，\(userID)"
                case .failure(let err):
                    self.toast = "登录失败：\(err.errorDescription ?? "")"
                }
            }
        }
    }

    func logout() {
        let c = client
        client = nil
        state = .disconnected
        conversations = []
        messages = [:]
        peerReadSeq = [:]
        roamDone = [:]
        friends = []
        applications = []
        call = CallInfo()
        activePeer = ""
        c?.logout()
    }

    // MARK: - 会话

    func refreshConversations() {
        client?.getConversationList(limit: 50, completion: onMain { [weak self] res in
            guard let self = self, case .success(let data) = res else { return }
            self.mergeConversations(data["conversations"] as? [[String: Any]] ?? [])
            self.unreadTotal = (data["unread_total"] as? NSNumber)?.intValue ?? 0
        })
    }

    private func mergeConversations(_ list: [[String: Any]]) {
        var map = Dictionary(uniqueKeysWithValues: conversations.map { ($0.id, $0) })
        for raw in list {
            let item = Self.makeConv(raw)
            map[item.id] = item
        }
        conversations = Self.sortConvs(Array(map.values))
    }

    private func upsertConversation(_ raw: [String: Any]) {
        let item = Self.makeConv(raw)
        conversations = Self.sortConvs([item] + conversations.filter { $0.id != item.id })
    }

    private static func sortConvs(_ list: [ConvItem]) -> [ConvItem] {
        list.sorted { a, b in
            if a.pinned != b.pinned { return a.pinned }
            return a.timeText > b.timeText
        }
    }

    private static func makeConv(_ raw: [String: Any]) -> ConvItem {
        let summary = raw["last_msg_summary"] as? [String: Any]
        let preview = msgPreview(summary)
        return ConvItem(
            id: raw["conv_id"] as? String ?? "",
            peerID: raw["peer_id"] as? String ?? "",
            preview: preview,
            timeText: raw["last_time"] as? String ?? raw["updated_at"] as? String ?? "",
            unread: (raw["unread"] as? NSNumber)?.intValue ?? 0,
            pinned: (raw["pinned"] as? NSNumber)?.boolValue ?? false,
            peerReadSeq: (raw["peer_read_seq"] as? NSNumber)?.int64Value ?? 0
        )
    }

    static func msgPreview(_ summary: [String: Any]?) -> String {
        guard let s = summary else { return "" }
        if s["status"] as? String == "revoked" { return "[消息已撤回]" }
        switch (s["msg_type"] as? NSNumber)?.intValue ?? 0 {
        case 1: return (s["text"] as? String).flatMap { $0.isEmpty ? nil : $0 } ?? "[文本]"
        case 2: return "[图片]"
        case 3: return "[语音]"
        case 4: return "[视频]"
        case 5: return "[文件]"
        case 6: return "[位置]"
        case 7: return "[表情]"
        default: return "[自定义消息]"
        }
    }

    // MARK: - 单聊消息

    func loadRoam(peer: String, lastSeq: Int64 = 0) {
        client?.roamMessages(peer: peer, lastSeq: lastSeq, count: 20, direction: "older", completion: onMain { [weak self] res in
            guard let self = self, case .success(let data) = res else { return }
            let older = ((data["messages"] as? [[String: Any]]) ?? []).reversed().compactMap(ChatMsg.init(raw:))
            let cur = self.messages[peer] ?? []
            let seen = Set(cur.map { $0.id })
            self.messages[peer] = older.filter { !seen.contains($0.id) } + cur
            self.roamDone[peer] = !((data["has_more"] as? NSNumber)?.boolValue ?? false)
        })
    }

    // appendSelfMessage 用发送 ack 补齐当前连接的本端气泡（push 不回显当前连接）。
    private func appendSelfMessage(peer: String, ack: [String: Any], msgType: Int, content: [String: Any]) {
        var raw = ack
        raw["from_id"] = userID
        raw["to_id"] = peer
        raw["msg_type"] = msgType
        raw["content"] = content
        raw["status"] = "normal"
        guard let m = ChatMsg(raw: raw) else { return }
        var cur = messages[peer] ?? []
        guard !cur.contains(where: { $0.id == m.id }) else { return }
        cur.append(m)
        messages[peer] = cur
    }

    func sendText(peer: String, text: String) {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        let content = ["text": trimmed]
        client?.sendC2CMessage(to: peer, type: .text, content: content, completion: onMain { [weak self] res in
            guard let self = self else { return }
            switch res {
            case .success(let data):
                self.appendSelfMessage(peer: peer, ack: data, msgType: 1, content: content)
            case .failure(let err):
                self.toast = "发送失败：\(err.errorDescription ?? "")"
            }
        })
    }

    func sendImage(peer: String, data: Data, mime: String) {
        client?.uploadAndSendMedia(
            to: peer, msgType: .image, mediaType: "image",
            filename: "image_\(Int(Date().timeIntervalSince1970)).jpg", mime: mime, data: data,
            completion: onMain { [weak self] res in
                guard let self = self else { return }
                switch res {
                case .success(let data):
                    var content: [String: Any] = ["mime": mime, "size": data.count]
                    if let url = data["url"] as? String { content["url"] = url }
                    self.appendSelfMessage(peer: peer, ack: data, msgType: 2, content: content)
                case .failure(let err):
                    self.toast = "图片发送失败：\(err.errorDescription ?? "")"
                }
            }
        )
    }

    func revoke(msgID: String) {
        client?.revokeMessage(msgID: msgID, completion: onMain { [weak self] res in
            switch res {
            case .success: self?.markRevoked(msgID)
            case .failure(let err): self?.toast = "撤回失败：\(err.errorDescription ?? "")"
            }
        })
    }

    private func markRevoked(_ msgID: String) {
        for (peer, list) in messages {
            messages[peer] = list.map { m in
                var m = m
                if m.id == msgID { m.status = "revoked" }
                return m
            }
        }
    }

    // markRead 上报已读游标（服务端联动清零会话未读并回执对端）。
    func markRead(peer: String) {
        guard let lastFromPeer = (messages[peer] ?? []).last(where: { $0.fromID == peer }) else { return }
        client?.markC2CRead(peer: peer, readSeq: lastFromPeer.seq) { _ in }
    }

    // MARK: - 好友

    func loadFriends() {
        client?.getFriendList(limit: 100, completion: onMain { [weak self] res in
            guard let self = self, case .success(let data) = res else { return }
            self.friends = ((data["friends"] as? [[String: Any]]) ?? []).map {
                FriendItem(peerID: $0["peer_id"] as? String ?? "")
            }
        })
    }

    func loadApplications() {
        client?.getFriendApplications(status: "pending", limit: 50, completion: onMain { [weak self] res in
            guard let self = self, case .success(let data) = res else { return }
            self.applications = ((data["applications"] as? [[String: Any]]) ?? []).map {
                AppItem(
                    id: $0["request_id"] as? String ?? UUID().uuidString,
                    fromID: $0["from_id"] as? String ?? "",
                    message: $0["message"] as? String ?? ""
                )
            }
        })
    }

    func addFriend(toUserID: String, message: String) {
        client?.addFriend(toUserID: toUserID, message: message, completion: onMain { [weak self] res in
            switch res {
            case .success: self?.toast = "好友申请已发送"
            case .failure(let err): self?.toast = "申请失败：\(err.errorDescription ?? "")"
            }
        })
    }

    func respondFriend(requestID: String, action: String) {
        client?.respondFriend(requestID: requestID, action: action, completion: onMain { [weak self] res in
            guard let self = self, case .success = res else { return }
            self.applications.removeAll { $0.id == requestID }
            if action == "accept" { self.loadFriends() }
        })
    }

    func removeFriend(peerID: String) {
        client?.deleteFriend(peerID: peerID, completion: onMain { [weak self] res in
            guard let self = self, case .success = res else { return }
            self.friends.removeAll { $0.peerID == peerID }
        })
    }

    // MARK: - 音视频通话信令

    func startCall(peer: String, mediaType: String) {
        guard let client = client, call.phase == .idle else { return }
        client.avInvite(callees: [peer], mediaType: mediaType, timeoutSec: 60, completion: onMain { [weak self] res in
            guard let self = self else { return }
            switch res {
            case .success(let data):
                self.call = CallInfo(
                    phase: .outgoing,
                    callID: data["call_id"] as? String ?? "",
                    peer: peer,
                    mediaType: mediaType,
                    token: data["token"] as? String ?? "",
                    roomID: data["room_id"] as? String ?? ""
                )
            case .failure(let err):
                self.toast = "呼叫失败：\(err.errorDescription ?? "")"
            }
        })
    }

    func acceptCall() {
        guard let client = client, call.phase == .incoming else { return }
        client.avAccept(callID: call.callID, completion: onMain { [weak self] res in
            guard let self = self else { return }
            if case .success(let data) = res {
                self.call.phase = .inCall
                self.call.token = data["token"] as? String ?? ""
                self.call.roomID = data["room_id"] as? String ?? ""
                self.call.startedAt = Date()
            }
        })
    }

    func rejectCall() {
        guard call.phase == .incoming else { return }
        client?.avReject(callID: call.callID) { _ in }
        call = CallInfo()
    }

    func cancelCall() {
        guard call.phase == .outgoing else { return }
        client?.avCancel(callID: call.callID) { _ in }
        call = CallInfo()
    }

    func hangupCall() {
        guard call.phase == .inCall else { return }
        client?.avHangup(callID: call.callID) { _ in }
        call = CallInfo()
    }

    // dismissCall 关闭通话结束页，回到空闲态。
    func dismissCall() {
        call = CallInfo()
    }

    private func endCallWithReason(_ reason: String) {
        call.phase = .ended
        call.reason = reason
    }

    private func handleAVSignal(_ e: [String: Any]) {
        let event = e["event"] as? String ?? ""
        let callID = e["call_id"] as? String ?? ""
        switch event {
        case "invite":
            if call.phase == .idle {
                call = CallInfo(
                    phase: .incoming,
                    callID: callID,
                    peer: e["caller"] as? String ?? "",
                    mediaType: e["media_type"] as? String ?? "video"
                )
            }
        case "accepted":
            if call.phase == .outgoing && callID == call.callID {
                call.phase = .inCall
                call.startedAt = Date()
            }
        case "rejected": if callID == call.callID { endCallWithReason("对方已拒绝") }
        case "canceled": if callID == call.callID { endCallWithReason("对方已取消呼叫") }
        case "hangup": if callID == call.callID { endCallWithReason("对方已挂断") }
        case "timeout": if callID == call.callID { endCallWithReason("呼叫超时未接听") }
        case "busy": if callID == call.callID { endCallWithReason("对方忙线中") }
        case "accepted_by_other":
            if call.phase == .incoming && callID == call.callID {
                call = CallInfo()
            }
        default:
            break
        }
    }
}

// MARK: - SelfHostedIMDelegate（回调已由 SDK 切到主线程）

extension IMStore: SelfHostedIMDelegate {
    func imClient(_ client: SelfHostedIMClient, didChangeState state: IMConnectionState) {
        self.state = state
    }

    func imClient(_ client: SelfHostedIMClient, didReceiveMessage msg: [String: Any]) {
        guard let m = ChatMsg(raw: msg) else { return }
        let peer = m.fromID == userID ? m.toID : m.fromID
        var cur = messages[peer] ?? []
        if !cur.contains(where: { $0.id == m.id }) {
            cur.append(m)
            messages[peer] = cur
        }
        if peer == activePeer && m.fromID != userID {
            markRead(peer: peer)
        }
    }

    func imClient(_ client: SelfHostedIMClient, didReceiveRevoke event: [String: Any]) {
        markRevoked(event["msg_id"] as? String ?? "")
    }

    func imClient(_ client: SelfHostedIMClient, didReceiveRead event: [String: Any]) {
        // 服务端 push.c2c.read 中 from_id 即阅读者
        let reader = event["from_id"] as? String ?? ""
        peerReadSeq[reader] = (event["read_seq"] as? NSNumber)?.int64Value ?? 0
    }

    func imClient(_ client: SelfHostedIMClient, didUpdateConversation event: [String: Any]) {
        upsertConversation(event)
        unreadTotal = (event["unread_total"] as? NSNumber)?.intValue ?? unreadTotal
    }

    func imClient(_ client: SelfHostedIMClient, didReceiveFriendRequest event: [String: Any]) {
        loadApplications()
    }

    func imClient(_ client: SelfHostedIMClient, didAddFriend event: [String: Any]) {
        loadFriends()
    }

    func imClient(_ client: SelfHostedIMClient, didKicked reason: String) {
        logout()
        toast = "账号在他端登录（\(reason)）"
    }

    func imClient(_ client: SelfHostedIMClient, didCompleteSync resp: [String: Any]) {
        mergeConversations(resp["conversations"] as? [[String: Any]] ?? [])
        unreadTotal = (resp["unread_total"] as? NSNumber)?.intValue ?? unreadTotal
    }

    func imClient(_ client: SelfHostedIMClient, didReceiveAVSignal event: [String: Any]) {
        handleAVSignal(event)
    }
}
