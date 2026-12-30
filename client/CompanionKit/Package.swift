// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "CompanionKit",
    platforms: [.iOS("27.0"), .macOS("26.0")],
    products: [
        .library(name: "CompanionKit", targets: ["CompanionKit"])
    ],
    dependencies: [
        .package(path: "../ClubmateClient"),
        .package(path: "../ClubmateProtocol"),
        .package(path: "../ClubmateShared"),
    ],
    targets: [
        .target(name: "CompanionKit", dependencies: ["ClubmateClient", "ClubmateProtocol", "ClubmateShared"], resources: [.copy("Resources/silero-vad-v6.mlmodelc")]),
        .testTarget(name: "CompanionKitTests", dependencies: ["CompanionKit"], resources: [.copy("Fixtures")]),
    ]
)
