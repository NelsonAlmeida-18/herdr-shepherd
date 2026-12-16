// swift-tools-version:5.10
import PackageDescription

// BridgeKit: signing + HTTP client (no UI). HerdrUI: SwiftUI screens. HerdrMobile: @main shell.
// For iOS, add this package to an Xcode iOS App target and use HerdrUI.RootView (see README).
let package = Package(
    name: "HerdrMobile",
    platforms: [.iOS(.v17), .macOS(.v14)],
    products: [.library(name: "HerdrUI", targets: ["HerdrUI"])],
    targets: [
        .target(name: "BridgeKit"),
        .target(name: "HerdrUI", dependencies: ["BridgeKit"]),
        .executableTarget(name: "HerdrMobile", dependencies: ["HerdrUI"]),
        .testTarget(name: "BridgeKitTests", dependencies: ["BridgeKit"]),
    ]
)
