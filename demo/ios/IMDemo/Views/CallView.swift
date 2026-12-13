import SwiftUI

// 通话页：深色全屏，呼出 / 来电 / 通话中 / 结束四态（信令演示，媒体为 mock Token）。
struct CallView: View {
    @EnvironmentObject var store: IMStore
    @State private var now = Date()

    private let timer = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

    var body: some View {
        let call = store.call
        ZStack {
            IMTheme.callBackground.ignoresSafeArea()
            VStack(spacing: 16) {
                callAvatar(call.peer)
                Text(call.peer)
                    .font(.system(size: 22, weight: .medium))
                    .foregroundStyle(.white)

                statusView(call)

                mediaPlaceholder

                actionButtons(call)

                Text("call_id: \(call.callID.isEmpty ? "—" : call.callID)")
                    .font(.system(size: 11))
                    .foregroundStyle(Color(red: 0x4B / 255, green: 0x56 / 255, blue: 0x63 / 255))
                    .lineLimit(1)
                    .padding(.horizontal, 24)
            }
            .padding(.top, 40)
        }
        .onReceive(timer) { now = $0 }
    }

    private func callAvatar(_ userID: String) -> some View {
        ZStack {
            Circle()
                .fill(IMTheme.primary)
                .frame(width: 96, height: 96)
            Text(IMFormat.initialOf(userID))
                .font(.system(size: 40, weight: .semibold))
                .foregroundStyle(.white)
        }
    }

    @ViewBuilder
    private func statusView(_ call: CallInfo) -> some View {
        switch call.phase {
        case .outgoing:
            Text("正在等待对方接听（\(call.mediaType == "audio" ? "语音" : "视频")通话）…")
                .foregroundStyle(IMTheme.callMutedText)
                .font(.system(size: 14))
        case .incoming:
            Text("邀请你进行\(call.mediaType == "audio" ? "语音" : "视频")通话…")
                .foregroundStyle(IMTheme.callMutedText)
                .font(.system(size: 14))
        case .inCall:
            VStack(spacing: 8) {
                Text(durationText(call))
                    .font(.system(size: 32, weight: .medium, design: .monospaced))
                    .foregroundStyle(.white)
                Text("通话中（\(call.mediaType == "audio" ? "语音" : "视频")）")
                    .foregroundStyle(IMTheme.callMutedText)
                    .font(.system(size: 14))
            }
        case .ended:
            Text("通话已结束\(call.reason.isEmpty ? "" : "：\(call.reason)")")
                .foregroundStyle(IMTheme.callMutedText)
                .font(.system(size: 14))
                .multilineTextAlignment(.center)
                .padding(.horizontal, 24)
        case .idle:
            EmptyView()
        }
    }

    private var mediaPlaceholder: some View {
        Text("信令演示环境：媒体房 Token 为服务端 mock。接入真实 RTC 后，此处渲染本地/远端画面。")
            .font(.system(size: 13))
            .foregroundStyle(Color(red: 0x6B / 255, green: 0x72 / 255, blue: 0x80 / 255))
            .multilineTextAlignment(.center)
            .padding(.horizontal, 24)
            .frame(maxWidth: .infinity, minHeight: 160)
            .background(IMTheme.callPanel, in: RoundedRectangle(cornerRadius: 8))
            .overlay(
                RoundedRectangle(cornerRadius: 8)
                    .stroke(Color(red: 0x37 / 255, green: 0x41 / 255, blue: 0x51 / 255), style: StrokeStyle(lineWidth: 1, dash: [6]))
            )
            .padding(.horizontal, 24)
            .padding(.vertical, 12)
    }

    @ViewBuilder
    private func actionButtons(_ call: CallInfo) -> some View {
        HStack(spacing: 48) {
            switch call.phase {
            case .outgoing:
                CallCircleButton(symbol: "phone.down.fill", label: "取消", color: IMTheme.danger) {
                    store.cancelCall()
                }
            case .incoming:
                CallCircleButton(symbol: "phone.down.fill", label: "拒绝", color: IMTheme.danger) {
                    store.rejectCall()
                }
                CallCircleButton(symbol: "phone.fill", label: "接听", color: IMTheme.success) {
                    store.acceptCall()
                }
            case .inCall:
                CallCircleButton(symbol: "phone.down.fill", label: "挂断", color: IMTheme.danger) {
                    store.hangupCall()
                }
            case .ended:
                Button("返回") { store.dismissCall() }
                    .font(.system(size: 17, weight: .semibold))
                    .foregroundStyle(.white)
                    .padding(.horizontal, 40)
                    .padding(.vertical, 12)
                    .background(IMTheme.primary, in: Capsule())
            case .idle:
                EmptyView()
            }
        }
        .padding(.top, 8)
    }

    private func durationText(_ call: CallInfo) -> String {
        guard let start = call.startedAt else { return "00:00" }
        let total = max(0, Int(now.timeIntervalSince(start)))
        let h = total / 3600
        let m = (total % 3600) / 60
        let s = total % 60
        return h > 0
            ? String(format: "%02d:%02d:%02d", h, m, s)
            : String(format: "%02d:%02d", m, s)
    }
}

// CallCircleButton 通话页圆形操作按钮。
struct CallCircleButton: View {
    let symbol: String
    let label: String
    let color: Color
    let action: () -> Void

    var body: some View {
        VStack(spacing: 8) {
            Button(action: action) {
                Image(systemName: symbol)
                    .font(.system(size: 24))
                    .foregroundStyle(.white)
                    .frame(width: 64, height: 64)
                    .background(color, in: Circle())
            }
            Text(label)
                .font(.system(size: 12))
                .foregroundStyle(IMTheme.callMutedText)
        }
    }
}