// swift-tools-version:5.7
import PackageDescription

// 自建 IM iOS SDK 本地 Swift Package：零第三方依赖（URLSessionWebSocketTask + CryptoKit），
// 供 demo 及业务 Xcode 工程以本地包方式引用。
let package = Package(
    name: "SelfHostedIM",
    platforms: [.iOS(.v13)],
    products: [
        .library(name: "SelfHostedIM", targets: ["SelfHostedIM"])
    ],
    targets: [
        .target(name: "SelfHostedIM", path: "Sources/SelfHostedIM")
    ]
)
