import XCTest

import ClubmateKit

final class ThemeRolesTests: XCTestCase {
    func testMateRolesKeepTheirValues() {
        assert(Roles.mateDark, hexes: [0x1D231F, 0x232924, 0x2C312C, 0xA6D85B, 0x151B17, 0x4FB3A0, 0xF2B84B, 0x151B17, 0xFF6B5E], muted: 0.5754384995, text2: 0.7879571915)
        assert(Roles.mateLight, hexes: [0xEEE9DE, 0xE8E3D8, 0xE0DBD0, 0x357A27, 0xF6F1E6, 0x1F7C6D, 0x95641F, 0x1A1A1A, 0xC93A30], muted: 0.6895971298, text2: 0.8489036560)
    }

    private func assert(_ base: RoleBase, hexes: [UInt32], muted: Double, text2: Double, file: StaticString = #filePath, line: UInt = #line) {
        let roles = ThemeRoles(
            background: RGB(hex: base.bg), foreground: RGB(hex: base.fg), accent: RGB(hex: base.accent),
            success: RGB(hex: base.success), warning: RGB(hex: base.warning), danger: RGB(hex: base.danger)
        )
        let values = [roles.surface1, roles.surface2, roles.surface3, roles.accentInk, roles.onAccent, roles.successInk, roles.warningInk, roles.onWarning, roles.dangerInk]
        XCTAssertEqual(values.map(\.hex), hexes, file: file, line: line)
        XCTAssertEqual(roles.mutedAlpha, muted, accuracy: 1e-6, file: file, line: line)
        XCTAssertEqual(roles.text2Alpha, text2, accuracy: 1e-6, file: file, line: line)
    }
}
