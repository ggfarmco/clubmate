import SwiftUI
import UIKit

import ClubmateDocument
import CompanionKit

extension DocumentTheme {
    static func phone(dark: Bool) -> DocumentTheme {
        system(dark: dark)
    }
}

extension Color {
    init(light: UInt32, dark: UInt32) {
        self.init(uiColor: UIColor { $0.userInterfaceStyle == .dark ? UIColor(hex: dark) : UIColor(hex: light) })
    }

    init(_ pair: RolePair) {
        self.init(light: pair.light, dark: pair.dark)
    }

    static func tone(_ name: String?) -> Color? {
        switch Roles.canonicalTone(name) {
        case "accent": .accentColor
        case "success": .successInk
        case "warning": .warningInk
        case "danger": .dangerInk
        default: nil
        }
    }

    static func stateTone(_ name: String?) -> Color? {
        Roles.canonicalTone(name) == "accent" ? nil : tone(name)
    }

    static func toneFill(_ name: String?) -> Color? {
        switch Roles.canonicalTone(name) {
        case "accent": .accentColor
        case "success": .success
        case "warning": .warning
        case "danger": .danger
        default: nil
        }
    }
}

extension SessionStateLine.Tone {
    var ink: Color {
        switch self {
        case .primary: .primary
        case .secondary: .captionInk
        case .faint: .faint
        case .needsYou: .warningInk
        case .danger: .dangerInk
        case .accent: .accentColor
        case .success: .successInk
        }
    }
}

private extension UIColor {
    convenience init(hex: UInt32) {
        self.init(red: CGFloat((hex >> 16) & 0xFF) / 255, green: CGFloat((hex >> 8) & 0xFF) / 255, blue: CGFloat(hex & 0xFF) / 255, alpha: 1)
    }
}
