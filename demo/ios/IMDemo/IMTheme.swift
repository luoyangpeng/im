import SwiftUI

// IMTheme 对标腾讯云 IM / TUIKit 经典移动端配色与间距。
enum IMTheme {
    static let primary = Color(red: 0x1C / 255, green: 0x66 / 255, blue: 0xE5 / 255)
    static let primaryDark = Color(red: 0x17 / 255, green: 0x56 / 255, blue: 0xC4 / 255)
    static let primarySoft = Color(red: 0x1C / 255, green: 0x66 / 255, blue: 0xE5 / 255).opacity(0.08)

    static let chatBackground = Color(red: 0xF0 / 255, green: 0xF2 / 255, blue: 0xF5 / 255)
    static let bubbleSelf = Color(red: 0x95 / 255, green: 0xEC / 255, blue: 0x69 / 255)
    static let bubblePeer = Color.white

    static let bgApp = Color(red: 0xE8 / 255, green: 0xEB / 255, blue: 0xF0 / 255)
    static let bgFunction = Color(red: 0xF3 / 255, green: 0xF4 / 255, blue: 0xF6 / 255)
    static let bgOperate = Color(red: 0xF6 / 255, green: 0xF7 / 255, blue: 0xF9 / 255)

    static let textPrimary = Color.black.opacity(0.9)
    static let textSecondary = Color.black.opacity(0.6)
    static let textTertiary = Color.black.opacity(0.4)
    static let stroke = Color.black.opacity(0.08)

    static let danger = Color(red: 0xE5 / 255, green: 0x45 / 255, blue: 0x45 / 255)
    static let success = Color(red: 0x2B / 255, green: 0xA4 / 255, blue: 0x71 / 255)
    static let appsIcon = Color(red: 0xFA / 255, green: 0x9D / 255, blue: 0x3B / 255)

    static let callBackground = Color(red: 0x14 / 255, green: 0x18 / 255, blue: 0x1F / 255)
    static let callPanel = Color(red: 0x1D / 255, green: 0x24 / 255, blue: 0x2F / 255)
    static let callMutedText = Color(red: 0x8A / 255, green: 0x94 / 255, blue: 0xA6 / 255)

    static let avatarCorner: CGFloat = 6
    static let avatarCornerLarge: CGFloat = 8
}