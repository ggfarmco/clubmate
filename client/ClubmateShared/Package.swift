// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "ClubmateShared",
    platforms: [.iOS("27.0"), .macOS("26.0")],
    products: [
        .library(name: "ClubmateShared", targets: ["ClubmateShared"])
    ],
    targets: [
        .target(name: "ClubmateShared"),
        .testTarget(name: "ClubmateSharedTests", dependencies: ["ClubmateShared"]),
    ]
)
