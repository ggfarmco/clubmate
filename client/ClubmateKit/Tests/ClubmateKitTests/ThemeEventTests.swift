import Foundation
import XCTest

import ClubmateKit

@MainActor
final class ThemeEventTests: XCTestCase {
    private var core: TestCore?
    private let event = ThemeEvent(
        name: nil,
        dark: true,
        background: "#1f1f28",
        foreground: "#dcd7ba",
        palette: Array(repeating: "#000000", count: 16)
    )

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    func testResolveDarkLightPair() {
        let value = " light : Light Owl , dark:Kanagawa Wave "
        XCTAssertEqual(GhosttyThemeName.resolve(value, dark: true), "Kanagawa Wave")
        XCTAssertEqual(GhosttyThemeName.resolve(value, dark: false), "Light Owl")
    }

    func testResolveBareName() {
        XCTAssertEqual(GhosttyThemeName.resolve(" Nord ", dark: false), "Nord")
    }

    func testResolveEmptyIsNil() {
        XCTAssertNil(GhosttyThemeName.resolve(nil, dark: true))
        XCTAssertNil(GhosttyThemeName.resolve("  ", dark: true))
    }

    func testLastValueWins() {
        let config = GhosttyConfigText(["theme = Nord\n", "theme = \"dark:A,light:B\"\n"])
        XCTAssertEqual(config.last("theme"), "dark:A,light:B")
        XCTAssertNil(GhosttyConfigText(["theme = Nord\ntheme =\n"]).last("theme"))
    }
}
