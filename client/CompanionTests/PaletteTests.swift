import SwiftUI
import UIKit
import XCTest

@testable import Companion

final class PaletteTests: XCTestCase {
    func testCaptionInkReachesFourAndAHalfOnEveryCaptionSurface() {
        for style in [UIUserInterfaceStyle.light, .dark] {
            let traits = UITraitCollection(userInterfaceStyle: style)
            let ink = rgb(UIColor(Color.captionInk), traits)
            let surface1 = rgb(UIColor(Color.surface1), traits)
            let surfaces = [
                "surface-1": surface1,
                "surface-2": rgb(UIColor(Color.surface2), traits),
                "grouped": rgb(.systemGroupedBackground, traits),
                "selected row": rgb(UIColor(Color.selectedRow), traits),
                "question card": mix(rgb(UIColor(Color.warning), traits), over: surface1, 0.10),
                "child waiting": mix(rgb(UIColor(Color.warning), traits), over: surface1, 0.18),
            ]
            for (name, surface) in surfaces {
                XCTAssertGreaterThanOrEqual(contrast(ink, surface), 4.5, "\(style == .dark ? "dark" : "light") \(name)")
            }
        }
    }

    func testEveryPhoneRoleMatchesRolesJSON() throws {
        let colours: [String: Color] = [
            "accent": .accent, "onAccent": .onAccent, "success": .success, "successInk": .successInk,
            "warning": .warning, "warningInk": .warningInk, "onWarning": .onWarning, "danger": .danger,
            "dangerInk": .dangerInk, "listGround": .listGround, "surface1": .surface1, "surface2": .surface2,
            "selectedRow": .selectedRow, "captionInk": .captionInk, "ground": .ground, "plainGround": .plainGround,
            "raisedGround": .raisedGround, "faint": .faint, "border": .border, "text": .text, "chipFill": .chipFill,
            "accentWash": .accentWash, "accentLine": .accentLine, "accentLineSoft": .accentLineSoft, "rowFaint": .rowFaint, "accentWashSteady": .accentWashSteady,
        ]
        let systems: [String: UIColor] = [
            "systemGroupedBackground": .systemGroupedBackground, "systemBackground": .systemBackground,
            "secondarySystemBackground": .secondarySystemBackground, "tertiaryLabel": .tertiaryLabel,
            "separator": .separator, "label": .label, "tertiarySystemFill": .tertiarySystemFill,
        ]
        let file = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appending(path: "design/system/tokens/roles.json")
        let source = try JSONDecoder().decode(Source.self, from: Data(contentsOf: file))
        let roles = source.phone
        func value(_ role: Role, _ style: UIUserInterfaceStyle) throws -> [Int] {
            let hex: String?
            if let base = role.base {
                hex = (style == .dark ? source.base.mate.dark : source.base.mate.light)[base]
            } else {
                hex = style == .dark ? role.dark : role.light
            }
            let value = try XCTUnwrap(Int(try XCTUnwrap(hex).dropFirst(), radix: 16))
            return [value >> 16, value >> 8 & 0xFF, value & 0xFF, 255]
        }
        XCTAssertEqual(Set(colours.keys), Set(roles.keys))
        for (name, role) in roles {
            let colour = UIColor(try XCTUnwrap(colours[name], name))
            for style in [UIUserInterfaceStyle.light, .dark] {
                let traits = UITraitCollection(userInterfaceStyle: style)
                let expected: [Int]
                if let system = role.system {
                    expected = bytes(try XCTUnwrap(systems[system], system), traits)
                } else if let alpha = role.alpha {
                    let amount = Int((Double(Float(alpha.amount)) * 255).rounded())
                    if alpha.role == "tint" {
                        XCTAssertEqual(bytes(colour, traits).last, amount, "\(style == .dark ? "dark" : "light") \(name)")
                        continue
                    }
                    let target = try XCTUnwrap(roles[alpha.role], alpha.role)
                    let source = try target.system.map { bytes(try XCTUnwrap(systems[$0], $0), traits) } ?? value(target, style)
                    expected = source.dropLast() + [amount]
                } else {
                    expected = try value(role, style)
                }
                XCTAssertEqual(bytes(colour, traits), expected, "\(style == .dark ? "dark" : "light") \(name)")
            }
        }
    }

    func testToneAliasesShareTheirColour() {
        XCTAssertEqual(Color.tone("warn"), Color.warningInk)
        XCTAssertEqual(Color.tone("warning"), Color.warningInk)
        XCTAssertEqual(Color.toneFill("ok"), Color.success)
        XCTAssertNil(Color.tone("bogus"))
    }

    func testStateToneLeavesAccentToTheFallback() {
        XCTAssertNil(Color.stateTone("accent"))
        XCTAssertEqual(Color.stateTone("warning"), Color.warningInk)
    }

    private struct Source: Decodable {
        let base: Base
        let phone: [String: Role]
    }

    private struct Base: Decodable {
        let mate: Variants
    }

    private struct Variants: Decodable {
        let light: [String: String]
        let dark: [String: String]
    }

    private struct Role: Decodable {
        let light: String?
        let dark: String?
        let base: String?
        let system: String?
        let alpha: Alpha?
    }

    private struct Alpha: Decodable {
        let role: String
        let amount: Double

        init(from decoder: any Decoder) throws {
            var parts = try decoder.unkeyedContainer()
            role = try parts.decode(String.self)
            amount = try parts.decode(Double.self)
        }
    }

    private func bytes(_ color: UIColor, _ traits: UITraitCollection) -> [Int] {
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
        color.resolvedColor(with: traits).getRed(&r, green: &g, blue: &b, alpha: &a)
        return [r, g, b, a].map { Int(($0 * 255).rounded()) }
    }

    private func rgb(_ color: UIColor, _ traits: UITraitCollection) -> [CGFloat] {
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 0
        color.resolvedColor(with: traits).getRed(&r, green: &g, blue: &b, alpha: &a)
        return [r, g, b]
    }

    private func mix(_ top: [CGFloat], over bottom: [CGFloat], _ amount: CGFloat) -> [CGFloat] {
        zip(top, bottom).map { $0 * amount + $1 * (1 - amount) }
    }

    private func contrast(_ a: [CGFloat], _ b: [CGFloat]) -> CGFloat {
        func luminance(_ c: [CGFloat]) -> CGFloat {
            let l = c.map { $0 <= 0.03928 ? $0 / 12.92 : pow(($0 + 0.055) / 1.055, 2.4) }
            return 0.2126 * l[0] + 0.7152 * l[1] + 0.0722 * l[2]
        }
        let (x, y) = (luminance(a), luminance(b))
        return (max(x, y) + 0.05) / (min(x, y) + 0.05)
    }
}
