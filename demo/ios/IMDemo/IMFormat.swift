import Foundation

// IMFormat 提供头像字母、哈希配色与会话/消息时间格式化（对齐 demo/web）。
enum IMFormat {
    private static let avatarPalette: [UInt32] = [
        0x1C66E5, 0x07C160, 0xFF8F1F, 0xFA5151,
        0x8A64E5, 0x00B8A9, 0xED7B2F, 0x2B87DB,
    ]

    // initialOf 取用户 ID 首字符作为头像占位字母。
    static func initialOf(_ id: String) -> String {
        let s = id.replacingOccurrences(of: "u_", with: "")
        guard let first = s.first else { return "?" }
        return String(first).uppercased()
    }

    // avatarColorHex 按标识哈希生成稳定头像底色。
    static func avatarColorHex(_ id: String) -> UInt32 {
        guard !id.isEmpty else { return avatarPalette[0] }
        var hash: UInt32 = 0
        for scalar in id.unicodeScalars {
            hash = hash &* 31 &+ scalar.value
        }
        return avatarPalette[Int(hash % UInt32(avatarPalette.count))]
    }

    // formatConvTime 解析服务端 UTC 时间，按本地时区展示「今天 HH:mm / 昨天 / MM-dd」。
    static func formatConvTime(_ iso: String) -> String {
        guard !iso.isEmpty, let d = parseISO(iso) else { return "" }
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

    // formatMsgTime 聊天消息时间（HH:mm）。
    static func formatMsgTime(_ iso: String) -> String {
        guard !iso.isEmpty, let d = parseISO(iso) else { return "" }
        return d.formatted(date: .omitted, time: .shortened)
    }

    // showTimeDivider 相邻消息间隔超过 5 分钟时展示时间分割条。
    static func showTimeDivider(previous: String?, current: String) -> Bool {
        guard let prev = previous, !prev.isEmpty, !current.isEmpty,
              let pd = parseISO(prev), let cd = parseISO(current) else { return true }
        return cd.timeIntervalSince(pd) > 5 * 60
    }

    private static func parseISO(_ iso: String) -> Date? {
        var s = iso.replacingOccurrences(of: " ", with: "T")
        if !s.hasSuffix("Z") && !s.contains("+") { s += "Z" }
        let fmt = ISO8601DateFormatter()
        fmt.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = fmt.date(from: s) { return d }
        fmt.formatOptions = [.withInternetDateTime]
        return fmt.date(from: s)
    }
}