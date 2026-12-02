import Foundation

/// 业务登录接口下发的灰度路由配置。
public struct IMRouteConfig {
    public let provider: String // "tencent" | "self"
    public let sdkAppID: String
    public let userID: String
    public let userSig: String
    public let wsURL: URL?

    public init(provider: String, sdkAppID: String, userID: String, userSig: String, wsURL: URL? = nil) {
        self.provider = provider
        self.sdkAppID = sdkAppID
        self.userID = userID
        self.userSig = userSig
        self.wsURL = wsURL
    }
}

/// 对应现有 iOS 业务侧统一 IM 管理层协议；业务 ViewController / SwiftUI 视图零改动。
public protocol UnifiedIMProvider: AnyObject {
    func login(userID: String, userSig: String, completion: @escaping (Result<Void, Error>) -> Void)
    func logout(completion: @escaping () -> Void)
    func sendText(to: String, text: String, completion: @escaping (Result<String, Error>) -> Void)
    func sendCustom(to: String, payload: [String: Any], completion: @escaping (Result<String, Error>) -> Void)
    func getConversationList(limit: Int, completion: @escaping (Result<[String: Any], Error>) -> Void)
    func roamMessages(peer: String, lastSeq: Int64, count: Int, completion: @escaping (Result<[String: Any], Error>) -> Void)
    func markRead(peer: String, readSeq: Int64, completion: @escaping (Result<Void, Error>) -> Void)
    func revokeMessage(msgID: String, completion: @escaping (Result<Void, Error>) -> Void)
}

/// 自建 IM Provider 实现：将 SelfHostedIMClient 适配到现有 UnifiedIMProvider。
public final class SelfHostedIMProvider: UnifiedIMProvider {
    private let client: SelfHostedIMClient

    public init(client: SelfHostedIMClient) {
        self.client = client
    }

    public func login(userID: String, userSig: String, completion: @escaping (Result<Void, Error>) -> Void) {
        client.login(userID: userID, userSig: userSig) { res in
            completion(res.map { _ in () }.mapError { $0 })
        }
    }

    public func logout(completion: @escaping () -> Void) {
        client.logout(completion: completion)
    }

    public func sendText(to: String, text: String, completion: @escaping (Result<String, Error>) -> Void) {
        client.sendC2CMessage(to: to, type: .text, content: ["text": text]) { res in
            completion(res.map { $0["msg_id"] as? String ?? "" }.mapError { $0 })
        }
    }

    public func sendCustom(to: String, payload: [String: Any], completion: @escaping (Result<String, Error>) -> Void) {
        client.sendC2CMessage(to: to, type: .custom, content: payload) { res in
            completion(res.map { $0["msg_id"] as? String ?? "" }.mapError { $0 })
        }
    }

    public func getConversationList(limit: Int, completion: @escaping (Result<[String: Any], Error>) -> Void) {
        client.getConversationList(limit: limit) { res in
            completion(res.mapError { $0 })
        }
    }

    public func roamMessages(peer: String, lastSeq: Int64, count: Int, completion: @escaping (Result<[String: Any], Error>) -> Void) {
        client.roamMessages(peer: peer, lastSeq: lastSeq, count: count) { res in
            completion(res.mapError { $0 })
        }
    }

    public func markRead(peer: String, readSeq: Int64, completion: @escaping (Result<Void, Error>) -> Void) {
        client.markC2CRead(peer: peer, readSeq: readSeq) { res in
            completion(res.map { _ in () }.mapError { $0 })
        }
    }

    public func revokeMessage(msgID: String, completion: @escaping (Result<Void, Error>) -> Void) {
        client.revokeMessage(msgID: msgID) { res in
            completion(res.map { _ in () }.mapError { $0 })
        }
    }
}
