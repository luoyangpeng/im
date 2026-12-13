import Foundation

/// 自建 IM 协议消息类型枚举（对齐 docs/architecture/04-protocol-api.md）。
public enum IMMsgType: Int {
    case text = 1
    case image = 2
    case sound = 3
    case video = 4
    case file = 5
    case location = 6
    case face = 7
    case custom = 8
}

/// 客户端连接状态。
public enum IMConnectionState: String {
    case disconnected
    case connecting
    case connected
    case loggedIn = "logged_in"
    case kicked
}

/// 自建 IM 协议错误类型。
public struct IMClientError: Error, LocalizedError {
    public let code: Int
    public let message: String

    public var errorDescription: String? { "[\(code)] \(message)" }
}

/// 服务端下行事件代理。
public protocol SelfHostedIMDelegate: AnyObject {
    func imClient(_ client: SelfHostedIMClient, didChangeState state: IMConnectionState)
    func imClient(_ client: SelfHostedIMClient, didReceiveMessage msg: [String: Any])
    func imClient(_ client: SelfHostedIMClient, didReceiveRevoke event: [String: Any])
    func imClient(_ client: SelfHostedIMClient, didReceiveRead event: [String: Any])
    func imClient(_ client: SelfHostedIMClient, didUpdateConversation event: [String: Any])
    func imClient(_ client: SelfHostedIMClient, didReceiveFriendRequest event: [String: Any])
    func imClient(_ client: SelfHostedIMClient, didAddFriend event: [String: Any])
    func imClient(_ client: SelfHostedIMClient, didKicked reason: String)
    func imClient(_ client: SelfHostedIMClient, didCompleteSync resp: [String: Any])
    /// 音视频信令下行事件（push.av.* 统一入口，event 字段标识子类型：
    /// invite / accepted / rejected / canceled / hangup / timeout / busy / accepted_by_other）。
    func imClient(_ client: SelfHostedIMClient, didReceiveAVSignal event: [String: Any])
}

public extension SelfHostedIMDelegate {
    func imClient(_ client: SelfHostedIMClient, didChangeState state: IMConnectionState) {}
    func imClient(_ client: SelfHostedIMClient, didReceiveMessage msg: [String: Any]) {}
    func imClient(_ client: SelfHostedIMClient, didReceiveRevoke event: [String: Any]) {}
    func imClient(_ client: SelfHostedIMClient, didReceiveRead event: [String: Any]) {}
    func imClient(_ client: SelfHostedIMClient, didUpdateConversation event: [String: Any]) {}
    func imClient(_ client: SelfHostedIMClient, didReceiveFriendRequest event: [String: Any]) {}
    func imClient(_ client: SelfHostedIMClient, didAddFriend event: [String: Any]) {}
    func imClient(_ client: SelfHostedIMClient, didKicked reason: String) {}
    func imClient(_ client: SelfHostedIMClient, didCompleteSync resp: [String: Any]) {}
    func imClient(_ client: SelfHostedIMClient, didReceiveAVSignal event: [String: Any]) {}
}

/// SelfHostedIMClient 为原生 iOS 零三方依赖自建 IM 客户端（基于系统 URLSessionWebSocketTask）。
public final class SelfHostedIMClient: NSObject, URLSessionWebSocketDelegate {
    public weak var delegate: SelfHostedIMDelegate?

    private let wsURL: URL
    private let sdkAppID: String
    private let deviceID: String
    private let heartbeatInterval: TimeInterval
    private let requestTimeout: TimeInterval

    private let queue = DispatchQueue(label: "com.im.sdk.selfhosted.serial")
    private lazy var session: URLSession = URLSession(configuration: .default, delegate: self, delegateQueue: nil)
    private var wsTask: URLSessionWebSocketTask?
    private var heartbeatTimer: DispatchSourceTimer?
    private var reconnectWorkItem: DispatchWorkItem?

    private var state: IMConnectionState = .disconnected
    private var currentUserID: String = ""
    private var currentUserSig: String = ""
    private var lastSyncCursor: String = ""
    private var manualClosed: Bool = false
    private var reconnectAttempts: Int = 0

    private struct PendingReq {
        let completion: (Result<[String: Any], IMClientError>) -> Void
        let timeoutItem: DispatchWorkItem
    }
    private var pending: [String: PendingReq] = [:]
    private var pendingLoginCompletion: ((Result<[String: Any], IMClientError>) -> Void)?
    private var isReconnecting = false

    public init(
        wsURL: URL,
        sdkAppID: String,
        deviceID: String = "ios_\(UUID().uuidString)",
        heartbeatInterval: TimeInterval = 30,
        requestTimeout: TimeInterval = 10
    ) {
        self.wsURL = wsURL
        self.sdkAppID = sdkAppID
        self.deviceID = deviceID
        self.heartbeatInterval = heartbeatInterval
        self.requestTimeout = requestTimeout
        super.init()
    }

    public func login(userID: String, userSig: String, completion: ((Result<[String: Any], IMClientError>) -> Void)? = nil) {
        queue.async {
            self.currentUserID = userID
            self.currentUserSig = userSig
            self.manualClosed = false
            self.reconnectAttempts = 0
            self.isReconnecting = false
            self.pendingLoginCompletion = completion
            self.connectLocked()
        }
    }

    public func logout(completion: (() -> Void)? = nil) {
        queue.async {
            self.manualClosed = true
            self.stopTimersLocked()
            if self.state == .loggedIn {
                self.sendRequestLocked(cmd: "auth.logout", body: [:]) { _ in
                    self.queue.async {
                        self.teardownSocketLocked()
                        self.updateStateLocked(.disconnected)
                        completion?()
                    }
                }
            } else {
                self.teardownSocketLocked()
                self.updateStateLocked(.disconnected)
                completion?()
            }
        }
    }

    /// 在 UIApplication.willEnterForegroundNotification 中调用，切前台快速探测并补齐断网消息。
    public func onAppForeground() {
        queue.async {
            guard !self.manualClosed, !self.currentUserID.isEmpty else { return }
            if self.state == .loggedIn {
                self.sendRequestLocked(cmd: "ping", body: [:]) { res in
                    switch res {
                    case .success:
                        self.syncPull()
                    case .failure:
                        self.queue.async {
                            self.teardownSocketLocked()
                            self.scheduleReconnectLocked(overrideDelay: 0.2)
                        }
                    }
                }
            } else if self.state == .disconnected {
                self.scheduleReconnectLocked(overrideDelay: 0.1)
            }
        }
    }

    public func sendC2CMessage(
        to: String,
        type: IMMsgType,
        content: [String: Any],
        clientMsgID: String = "c_\(UUID().uuidString)",
        completion: @escaping (Result<[String: Any], IMClientError>) -> Void
    ) {
        let body: [String: Any] = [
            "to": to,
            "type": type.rawValue,
            "content": content,
            "client_msg_id": clientMsgID
        ]
        request(cmd: "c2c.send", body: body, completion: completion)
    }

    /// 富媒体直传与发送：media.prepare -> URLSession PUT OSS -> media.finish -> c2c.send。
    public func uploadAndSendMedia(
        to: String,
        msgType: IMMsgType,
        mediaType: String,
        filename: String,
        mime: String,
        data: Data,
        extraMeta: [String: Any] = [:],
        completion: @escaping (Result<[String: Any], IMClientError>) -> Void
    ) {
        let prepBody: [String: Any] = [
            "media_type": mediaType,
            "filename": filename,
            "mime": mime,
            "size": data.count
        ]
        request(cmd: "media.prepare", body: prepBody) { [weak self] res in
            guard let self = self else { return }
            switch res {
            case .failure(let err):
                completion(.failure(err))
            case .success(let prep):
                guard let urlStr = prep["upload_url"] as? String,
                      let uploadURL = URL(string: urlStr),
                      let objectKey = prep["object_key"] as? String else {
                    completion(.failure(IMClientError(code: 3003, message: "invalid presign response")))
                    return
                }
                var req = URLRequest(url: uploadURL)
                req.httpMethod = "PUT"
                req.setValue(mime, forHTTPHeaderField: "Content-Type")
                self.session.uploadTask(with: req, from: data) { _, resp, err in
                    if let err = err {
                        completion(.failure(IMClientError(code: 3003, message: err.localizedDescription)))
                        return
                    }
                    let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
                    guard (200..<300).contains(status) else {
                        completion(.failure(IMClientError(code: 3003, message: "upload http \(status)")))
                        return
                    }
                    var finBody: [String: Any] = ["object_key": objectKey, "size": data.count]
                    if let w = extraMeta["width"] { finBody["width"] = w }
                    if let h = extraMeta["height"] { finBody["height"] = h }
                    if let d = extraMeta["duration"] { finBody["duration"] = d }
                    self.request(cmd: "media.finish", body: finBody) { finRes in
                        switch finRes {
                        case .failure(let e):
                            completion(.failure(e))
                        case .success(let fin):
                            var content = extraMeta
                            content["url"] = fin["url"] as? String ?? ""
                            content["object_key"] = objectKey
                            content["mime"] = mime
                            content["size"] = data.count
                            self.sendC2CMessage(to: to, type: msgType, content: content) { sendRes in
                                switch sendRes {
                                case .failure(let err):
                                    completion(.failure(err))
                                case .success(var data):
                                    if let url = fin["url"] as? String { data["url"] = url }
                                    completion(.success(data))
                                }
                            }
                        }
                    }
                }.resume()
            }
        }
    }

    public func roamMessages(
        peer: String,
        lastSeq: Int64 = 0,
        count: Int = 20,
        direction: String = "older",
        completion: @escaping (Result<[String: Any], IMClientError>) -> Void
    ) {
        request(cmd: "c2c.roam", body: ["peer": peer, "last_seq": lastSeq, "count": count, "direction": direction], completion: completion)
    }

    public func revokeMessage(msgID: String, completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "c2c.revoke", body: ["msg_id": msgID], completion: completion)
    }

    public func markC2CRead(peer: String, readSeq: Int64, completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "c2c.read", body: ["peer": peer, "read_seq": readSeq], completion: completion)
    }

    public func getConversationList(limit: Int = 20, cursor: String = "", completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "conv.list", body: ["limit": limit, "cursor": cursor], completion: completion)
    }

    public func syncPull(limit: Int = 100, completion: ((Result<[String: Any], IMClientError>) -> Void)? = nil) {
        queue.async {
            let cursor = self.lastSyncCursor
            self.sendRequestLocked(cmd: "sync.pull", body: ["updated_after": cursor, "limit": limit]) { res in
                if case .success(let data) = res {
                    self.queue.async {
                        if let next = (data["next_updated_after"] as? String) ?? (data["server_time"] as? String), !next.isEmpty {
                            self.lastSyncCursor = next
                        }
                    }
                    DispatchQueue.main.async {
                        self.delegate?.imClient(self, didCompleteSync: data)
                    }
                }
                completion?(res)
            }
        }
    }

    public func getProfiles(userIDs: [String], completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "profile.get", body: ["user_ids": userIDs], completion: completion)
    }

    public func setProfile(_ fields: [String: Any], completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "profile.set", body: fields, completion: completion)
    }

    public func addFriend(toUserID: String, message: String = "", remark: String = "", completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "friend.add", body: ["to_user_id": toUserID, "message": message, "remark": remark], completion: completion)
    }

    public func respondFriend(requestID: String, action: String, remark: String = "", completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "friend.response", body: ["request_id": requestID, "action": action, "remark": remark], completion: completion)
    }

    public func deleteFriend(peerID: String, completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "friend.delete", body: ["peer_id": peerID], completion: completion)
    }

    public func getFriendList(limit: Int = 50, cursor: String = "", completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "friend.list", body: ["limit": limit, "cursor": cursor], completion: completion)
    }

    /// 查询发给当前用户的好友申请列表；status 取 pending / all。
    public func getFriendApplications(status: String = "pending", limit: Int = 50, completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "friend.application.list", body: ["status": status, "limit": limit], completion: completion)
    }

    public func addBlacklist(peerID: String, completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "blacklist.add", body: ["peer_id": peerID], completion: completion)
    }

    public func removeBlacklist(peerID: String, completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "blacklist.remove", body: ["peer_id": peerID], completion: completion)
    }

    public func getBlacklist(limit: Int = 50, cursor: String = "", completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "blacklist.list", body: ["limit": limit, "cursor": cursor], completion: completion)
    }

    /// 发起音视频呼叫；服务端创建媒体房、签发主叫 Token，并向被叫下行 push.av.invite。
    public func avInvite(callees: [String], mediaType: String, timeoutSec: Int = 60, extra: [String: Any] = [:], completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        let body: [String: Any] = ["callees": callees, "media_type": mediaType, "timeout_sec": timeoutSec, "extra": extra]
        request(cmd: "av.invite", body: body, completion: completion)
    }

    /// 被叫接听，返回媒体房 Token 并通知主叫 push.av.accepted。
    public func avAccept(callID: String, completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "av.accept", body: ["call_id": callID], completion: completion)
    }

    /// 被叫拒绝，主叫将收到 push.av.rejected。
    public func avReject(callID: String, completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "av.reject", body: ["call_id": callID], completion: completion)
    }

    /// 主叫在无人接通前取消呼叫，被叫将收到 push.av.canceled。
    public func avCancel(callID: String, completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "av.cancel", body: ["call_id": callID], completion: completion)
    }

    /// 接通后任一方挂断，其余参与方将收到 push.av.hangup。
    public func avHangup(callID: String, completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        request(cmd: "av.hangup", body: ["call_id": callID], completion: completion)
    }

    private func request(cmd: String, body: [String: Any], completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        queue.async {
            self.sendRequestLocked(cmd: cmd, body: body, completion: completion)
        }
    }

    private func connectLocked() {
        teardownSocketLocked()
        updateStateLocked(.connecting)
        let task = session.webSocketTask(with: wsURL)
        wsTask = task
        task.resume()
        receiveNextLocked(task: task)
    }

    public func urlSession(_ session: URLSession, webSocketTask: URLSessionWebSocketTask, didOpenWithProtocol protocol: String?) {
        queue.async {
            self.updateStateLocked(.connected)
            let body: [String: Any] = [
                "user_id": self.currentUserID,
                "user_sig": self.currentUserSig,
                "platform": "ios",
                "device_id": self.deviceID
            ]
            let loginCB = self.pendingLoginCompletion
            self.pendingLoginCompletion = nil
            let wasReconnect = self.isReconnecting
            self.sendRequestLocked(cmd: "auth.login", body: body) { res in
                switch res {
                case .success(let data):
                    self.queue.async {
                        self.reconnectAttempts = 0
                        self.updateStateLocked(.loggedIn)
                        self.startHeartbeatLocked()
                    }
                    if wasReconnect {
                        self.syncPull()
                    }
                    loginCB?(.success(data))
                case .failure(let err):
                    if err.code == 1001 || err.code == 1002 || err.code == 1008 {
                        self.queue.async { self.manualClosed = true }
                    }
                    self.queue.async { self.teardownSocketLocked() }
                    loginCB?(.failure(err))
                }
            }
        }
    }

    public func urlSession(_ session: URLSession, webSocketTask: URLSessionWebSocketTask, didCloseWith closeCode: URLSessionWebSocketTask.CloseCode, reason: Data?) {
        queue.async {
            self.handleDisconnectLocked(reason: "closed \(closeCode.rawValue)")
        }
    }

    private func receiveNextLocked(task: URLSessionWebSocketTask) {
        task.receive { [weak self] result in
            guard let self = self else { return }
            self.queue.async {
                switch result {
                case .success(let msg):
                    if case .string(let text) = msg {
                        self.handleRawFrameLocked(text)
                    }
                    if self.wsTask === task {
                        self.receiveNextLocked(task: task)
                    }
                case .failure(let err):
                    if self.wsTask === task {
                        self.handleDisconnectLocked(reason: err.localizedDescription)
                    }
                }
            }
        }
    }

    private func handleRawFrameLocked(_ raw: String) {
        guard let data = raw.data(using: .utf8),
              let json = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] else {
            return
        }
        if let reqID = json["req_id"] as? String, let pendingReq = pending.removeValue(forKey: reqID) {
            pendingReq.timeoutItem.cancel()
            let code = json["code"] as? Int ?? 0
            if code == 0 {
                pendingReq.completion(.success(json["body"] as? [String: Any] ?? [:]))
            } else {
                pendingReq.completion(.failure(IMClientError(code: code, message: json["msg"] as? String ?? "error")))
            }
            return
        }

        let cmd = json["cmd"] as? String ?? ""
        let body = json["body"] as? [String: Any] ?? [:]
        switch cmd {
        case "push.c2c.msg":
            DispatchQueue.main.async { self.delegate?.imClient(self, didReceiveMessage: body) }
        case "push.c2c.revoke":
            DispatchQueue.main.async { self.delegate?.imClient(self, didReceiveRevoke: body) }
        case "push.c2c.read":
            DispatchQueue.main.async { self.delegate?.imClient(self, didReceiveRead: body) }
        case "push.conv.update":
            DispatchQueue.main.async { self.delegate?.imClient(self, didUpdateConversation: body) }
        case "push.friend.request":
            DispatchQueue.main.async { self.delegate?.imClient(self, didReceiveFriendRequest: body) }
        case "push.friend.added":
            DispatchQueue.main.async { self.delegate?.imClient(self, didAddFriend: body) }
        case "push.auth.kick":
            manualClosed = true
            stopTimersLocked()
            updateStateLocked(.kicked)
            sendRequestLocked(cmd: "auth.kick_ack", body: [:]) { _ in }
            let reason = body["reason"] as? String ?? "kicked"
            DispatchQueue.main.async { self.delegate?.imClient(self, didKicked: reason) }
        default:
            // 音视频信令一族统一透传为 didReceiveAVSignal，事件子类型取 cmd 后缀。
            if cmd.hasPrefix("push.av.") {
                var event = body
                event["event"] = String(cmd.dropFirst("push.av.".count))
                DispatchQueue.main.async { self.delegate?.imClient(self, didReceiveAVSignal: event) }
            }
        }
    }

    private func sendRequestLocked(cmd: String, body: [String: Any], completion: @escaping (Result<[String: Any], IMClientError>) -> Void) {
        guard let task = wsTask else {
            completion(.failure(IMClientError(code: 1003, message: "not connected")))
            return
        }
        let reqID = "r_\(UUID().uuidString)"
        let frame: [String: Any] = [
            "ver": 1,
            "cmd": cmd,
            "req_id": reqID,
            "sdk_app_id": sdkAppID,
            "user_id": currentUserID,
            "body": body
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: frame),
              let text = String(data: data, encoding: .utf8) else {
            completion(.failure(IMClientError(code: 9000, message: "encode frame failed")))
            return
        }
        let timeoutItem = DispatchWorkItem { [weak self] in
            guard let self = self, let p = self.pending.removeValue(forKey: reqID) else { return }
            p.completion(.failure(IMClientError(code: 9000, message: "request timeout: \(cmd)")))
        }
        pending[reqID] = PendingReq(completion: completion, timeoutItem: timeoutItem)
        queue.asyncAfter(deadline: .now() + requestTimeout, execute: timeoutItem)

        task.send(.string(text)) { [weak self] err in
            if let err = err {
                self?.queue.async {
                    if let p = self?.pending.removeValue(forKey: reqID) {
                        p.timeoutItem.cancel()
                        p.completion(.failure(IMClientError(code: 9000, message: err.localizedDescription)))
                    }
                }
            }
        }
    }

    private func startHeartbeatLocked() {
        heartbeatTimer?.cancel()
        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now() + heartbeatInterval, repeating: heartbeatInterval)
        timer.setEventHandler { [weak self] in
            guard let self = self, self.state == .loggedIn else { return }
            self.sendRequestLocked(cmd: "ping", body: [:]) { res in
                if case .failure = res {
                    self.queue.async {
                        self.teardownSocketLocked()
                        self.scheduleReconnectLocked()
                    }
                }
            }
        }
        timer.resume()
        heartbeatTimer = timer
    }

    private func handleDisconnectLocked(reason: String) {
        heartbeatTimer?.cancel()
        for (_, p) in pending {
            p.timeoutItem.cancel()
            p.completion(.failure(IMClientError(code: 9000, message: reason)))
        }
        pending.removeAll()
        if let loginCB = pendingLoginCompletion {
            pendingLoginCompletion = nil
            loginCB(.failure(IMClientError(code: 9000, message: reason)))
        }
        if state != .kicked {
            updateStateLocked(.disconnected)
        }
        if !manualClosed && state != .kicked {
            scheduleReconnectLocked()
        }
    }

    private func scheduleReconnectLocked(overrideDelay: TimeInterval? = nil) {
        guard !manualClosed, !currentUserID.isEmpty else { return }
        let attempt = reconnectAttempts
        reconnectAttempts += 1
        let delay = overrideDelay ?? min(pow(2.0, Double(min(attempt, 5))), 30.0)
        reconnectWorkItem?.cancel()
        let item = DispatchWorkItem { [weak self] in
            guard let self = self, !self.manualClosed else { return }
            self.isReconnecting = true
            self.connectLocked()
        }
        reconnectWorkItem = item
        queue.asyncAfter(deadline: .now() + delay, execute: item)
    }

    private func stopTimersLocked() {
        heartbeatTimer?.cancel()
        heartbeatTimer = nil
        reconnectWorkItem?.cancel()
        reconnectWorkItem = nil
    }

    private func teardownSocketLocked() {
        wsTask?.cancel(with: .normalClosure, reason: nil)
        wsTask = nil
    }

    private func updateStateLocked(_ next: IMConnectionState) {
        guard state != next else { return }
        state = next
        DispatchQueue.main.async {
            self.delegate?.imClient(self, didChangeState: next)
        }
    }
}
