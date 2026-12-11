import CryptoKit
import Foundation

/// UserSig 本地调试签发工具（对齐服务端 internal/auth/usersig.go 的 Sign）。
///
/// 安全警示：仅限本地联调使用！密钥内置在客户端等同于公开，生产环境必须由业务服务端签发 UserSig。
public enum GenerateTestUserSig {

    /// 以 HMAC-SHA256 本地签发 UserSig，输出格式 base64url(expire_at).hex(hmac)，
    /// 载荷明文为 "sdk_app_id:user_id:expire_at"。
    public static func sign(secret: String, sdkAppID: String, userID: String, ttlSec: TimeInterval = 7 * 24 * 3600) -> String {
        let expireAt = Int64(Date().timeIntervalSince1970) + Int64(ttlSec)
        let payload = "\(sdkAppID):\(userID):\(expireAt)"
        let key = SymmetricKey(data: Data(secret.utf8))
        let mac = HMAC<SHA256>.authenticationCode(for: Data(payload.utf8), using: key)
        let hex = mac.map { String(format: "%02x", $0) }.joined()
        // 与服务端 base64.RawURLEncoding 一致：URL 安全字母表且无填充
        let meta = Data(String(expireAt).utf8).base64EncodedString()
            .replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
        return "\(meta).\(hex)"
    }
}
