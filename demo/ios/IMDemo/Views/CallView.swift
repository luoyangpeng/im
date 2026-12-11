import SwiftUI

// 通话页：呼出 / 来电 / 通话中 / 结束四态 UI；信令走 av.*，媒体为 mock Token 占位。
struct CallView: View {
    @EnvironmentObject var store: IMStore
    @State private var now = Date()

    private let timer = Timer.publish(every: 1, on: .main, in: .common).autoconnect()

    var body: some View {
        let call = store.call
        ZStack {
            Color(red: 0x14 / 255, green: 0x18 / 255, blue: 0x1F / 255).ignoresSafeArea()
            VStack(spacing: 16) {
                AvatarView(initial: ConversationView.initialOf(call.peer), size: 96)
                Text(call.peer)
                    .font(.title)
                    .foregroundStyle(.white)

                statusView(call)

                Text("信令演示环境：媒体房 Token 为服务端 mock（room_id: \(call.roomID.isEmpty ? "—" : call.roomID)）。接入真实 RTC 后，此处渲染本地/远端画面，并用该 Token 进房。")
                    .font(.caption)
                    .foregroundStyle(Color(.systemGray))
                    .multilineTextAlignment(.center)
                    .padding()
                    .frame(maxWidth: .infinity, minHeight: 180)
                    .background(Color(red: 0x1D / 255, green: 0x24 / 255, blue: 0x2F / 255), in: RoundedRectangle(cornerRadius: 12))
                    .overlay(RoundedRectangle(cornerRadius: 12).stroke(Color(.darkGray), style: StrokeStyle(lineWidth: 1, dash: [6])))
                    .padding(.horizontal, 24)
                    .padding(.vertical, 20)

                HStack(spacing: 48) {
                    switch call.phase {
                    case .outgoing:
                        CircleButton(symbol: "xmark", label: "取消", color: .red) {
                            store.cancelCall()
                        }
                    case .incoming:
                        CircleButton(symbol: "xmark", label: "拒绝", color: .red) {
                            store.rejectCall()
                        }
                        CircleButton(symbol: "checkmark", label: "接听", color: .green) {
                            store.acceptCall()
                        }
                    case .inCall:
                        CircleButton(symbol: "xmark", label: "挂断", color: .red) {
                            store.hangupCall()
                        }
                    case .ended:
                        Button("返回") { store.dismissCall() }
                            .buttonStyle(.borderedProminent)
                    case .idle:
                        EmptyView()
                    }
                }

                Text("call_id: \(call.callID.isEmpty ? "—" : call.callID) · token: \(call.token.isEmpty ? "—" : call.token)")
                    .font(.caption2)
                    .foregroundStyle(Color(.darkGray))
                    .lineLimit(1)
                    .padding(.horizontal, 24)
            }
        }
        .onReceive(timer) { now = $0 }
    }

    @ViewBuilder
    private func statusView(_ call: CallInfo) -> some View {
        switch call.phase {
        case .outgoing:
            Text("正在等待对方接听（\(call.mediaType == "audio" ? "语音" : "视频")通话）…")
                .foregroundStyle(Color(.systemGray))
        case .incoming:
            Text("邀请你进行\(call.mediaType == "audio" ? "语音" : "视频")通话…")
                .foregroundStyle(Color(.systemGray))
        case .inCall:
            VStack(spacing: 8) {
                Text(durationText(call))
                    .font(.system(size: 40, weight: .medium, design: .monospaced))
                    .foregroundStyle(.white)
                Text("通话中（\(call.mediaType == "audio" ? "语音" : "视频")）")
                    .foregroundStyle(Color(.systemGray))
            }
        case .ended:
            Text("通话已结束\(call.reason.isEmpty ? "" : "：\(call.reason)")")
                .foregroundStyle(Color(.systemGray))
        case .idle:
            EmptyView()
        }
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

// CircleButton 为通话页圆形操作按钮（接听 / 拒绝 / 挂断 / 取消）。
struct CircleButton: View {
    let symbol: String
    let label: String
    let color: Color
    let action: () -> Void

    var body: some View {
        VStack(spacing: 8) {
            Button(action: action) {
                Image(systemName: symbol)
                    .font(.title2)
                    .foregroundStyle(.white)
                    .frame(width: 64, height: 64)
                    .background(color, in: Circle())
            }
            Text(label)
                .font(.caption)
                .foregroundStyle(Color(.systemGray))
        }
    }
}
