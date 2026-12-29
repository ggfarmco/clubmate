// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "ClubmateClient",
    platforms: [.iOS("27.0"), .macOS("26.0")],
    products: [
        .library(name: "ClubmateClient", targets: ["ClubmateClient"])
    ],
    dependencies: [
        .package(path: "../ClubmateProtocol")
    ],
    targets: [
        .systemLibrary(name: "CZlib", path: "Sources/CZlib"),
        .target(name: "ClubmateClient", dependencies: ["ClubmateProtocol", "CZlib"], resources: [.copy("Resources/dict-v1.bin")]),
        .testTarget(name: "ClubmateClientTests", dependencies: ["ClubmateClient"], resources: [.copy("Fixtures")]),
    ]
)
