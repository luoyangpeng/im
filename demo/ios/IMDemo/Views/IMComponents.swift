import SwiftUI

// IMAvatarView 圆角方形头像，按 userID 哈希多色（对齐腾讯 IM Demo）。
struct IMAvatarView: View {
    let userID: String
    var size: CGFloat = 44
    var cornerRadius: CGFloat? = nil

    private var color: Color {
        let hex = IMFormat.avatarColorHex(userID)
        return Color(
            red: Double((hex >> 16) & 0xFF) / 255,
            green: Double((hex >> 8) & 0xFF) / 255,
            blue: Double(hex & 0xFF) / 255
        )
    }

    var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: cornerRadius ?? (size >= 48 ? IMTheme.avatarCornerLarge : IMTheme.avatarCorner))
                .fill(color)
            Text(IMFormat.initialOf(userID))
                .foregroundStyle(.white)
                .font(.system(size: size * 0.38, weight: .semibold))
        }
        .frame(width: size, height: size)
    }
}

// IMUnreadBadge 会话未读角标。
struct IMUnreadBadge: View {
    let count: Int
    var muted: Bool = false

    var body: some View {
        if count > 0 {
            Text(count > 99 ? "99+" : "\(count)")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(.white)
                .padding(.horizontal, count > 9 ? 5 : 6)
                .frame(minWidth: 18, minHeight: 18)
                .background(muted ? Color.gray : IMTheme.danger, in: Capsule())
        }
    }
}

// IMIconCircleButton 列表顶栏圆形图标按钮（+ / 搜索旁操作）。
struct IMIconCircleButton: View {
    let systemName: String
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: systemName)
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(IMTheme.textPrimary)
                .frame(width: 32, height: 32)
                .background(IMTheme.bgFunction, in: Circle())
        }
        .buttonStyle(.plain)
    }
}

// IMPrimaryCapsuleButton 主色填充按钮（登录等）。
struct IMPrimaryCapsuleButton: View {
    let title: String
    var loading = false
    var disabled = false
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack {
                Spacer()
                if loading {
                    ProgressView()
                        .tint(.white)
                } else {
                    Text(title)
                        .font(.system(size: 17, weight: .semibold))
                }
                Spacer()
            }
            .foregroundStyle(.white)
            .padding(.vertical, 14)
            .background(disabled || loading ? IMTheme.primary.opacity(0.5) : IMTheme.primary, in: RoundedRectangle(cornerRadius: 8))
        }
        .disabled(disabled || loading)
        .buttonStyle(.plain)
    }
}

// IMFormField 登录表单单行输入。
struct IMFormField: View {
    let label: String
    @Binding var text: String
    var isSecure = false
    var keyboard: UIKeyboardType = .default

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(label)
                .font(.system(size: 13))
                .foregroundStyle(IMTheme.textSecondary)
            Group {
                if isSecure {
                    SecureField("", text: $text)
                } else {
                    TextField("", text: $text)
                        .keyboardType(keyboard)
                }
            }
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .padding(.horizontal, 12)
            .padding(.vertical, 10)
            .background(IMTheme.bgFunction, in: RoundedRectangle(cornerRadius: 8))
        }
    }
}

// DividerLine 列表分割线。
struct IMDivider: View {
    var leading: CGFloat = 68

    var body: some View {
        Rectangle()
            .fill(IMTheme.stroke)
            .frame(height: 0.5)
            .padding(.leading, leading)
    }
}