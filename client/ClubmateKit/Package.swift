// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "ClubmateKit",
    platforms: [.macOS("26.0")],
    products: [
        .library(name: "ClubmateKit", targets: ["ClubmateKit"])
    ],
    dependencies: [
        .package(path: "../ClubmateProtocol"),
        .package(path: "../ClubmateShared"),
    ],
    targets: [
        .target(name: "ClubmateKit", dependencies: ["ClubmateProtocol", "ClubmateShared"]),
        .testTarget(name: "ClubmateKitTests", dependencies: ["ClubmateKit"]),
    ]
)
