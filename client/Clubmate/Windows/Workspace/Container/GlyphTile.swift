import SwiftUI

import ClubmateKit

struct GlyphTile: View {
    let mark: TileMark
    var state: ActivityState?
    var ring = false
    var digit: Int?

    @Environment(\.theme) private var theme

    static let size: CGFloat = 20
    static let overlap: CGFloat = 5
    static let dot: CGFloat = 7

    var body: some View {
        RoundedRectangle(cornerRadius: 6, style: .continuous)
            .fill(digit == nil ? theme.background : theme.surface3)
            .overlay(RoundedRectangle(cornerRadius: 6, style: .continuous).strokeBorder(ring ? theme.accent : digit == nil ? theme.border : theme.borderStrong, lineWidth: ring ? 1.5 : 1))
            .overlay {
                if let digit {
                    Text("\(digit)")
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(theme.foreground)
                        .testNode("digit", role: "hint", label: "\(digit)")
                } else {
                    glyph
                }
            }
            .overlay(alignment: .topTrailing) {
                if let tone = dotTone {
                    Circle()
                        .fill(tone)
                        .frame(width: Self.dot, height: Self.dot)
                        .overlay(Circle().strokeBorder(theme.background, lineWidth: 1.5))
                        .offset(x: 2, y: -2)
                }
            }
            .frame(width: Self.size, height: Self.size)
            .opacity(state == .notStarted ? 0.5 : 1)
    }

    @ViewBuilder private var glyph: some View {
        switch mark {
        case .symbol(let name):
            Image(systemName: name)
                .font(.system(size: 11, weight: .medium))
                .foregroundStyle(theme.text2)
        case .letter(let letter):
            Text(letter)
                .font(.system(size: 11, weight: .semibold, design: .rounded))
                .foregroundStyle(theme.text2)
                .frame(width: 13, height: 13)
                .overlay(RoundedRectangle(cornerRadius: 4, style: .continuous).strokeBorder(theme.text2, lineWidth: 1.2))
        }
    }

    private var dotTone: Color? {
        switch state {
        case .running: theme.accent
        case .needsYou: theme.warning
        case .exited: theme.danger
        default: nil
        }
    }
}

enum TileMark: Equatable {
    case symbol(String)
    case letter(String)

    static let empty = TileMark.symbol("circle.dashed")
    static let pad = TileMark.symbol("pencil")

    @MainActor
    static func of(_ activity: String?, in store: WorkspaceUIStore) -> TileMark {
        guard let activity else { return empty }
        let known = store.activities[activity]
        switch ActivityID.kind(of: activity) {
        case .session:
            return .letter(model(known?.model))
        case .nvim:
            return .symbol("chevron.left.forwardslash.chevron.right")
        case .terminal:
            return .symbol("apple.terminal")
        case .page:
            if let glyph = known?.glyph, !glyph.isEmpty { return .symbol(glyph) }
            let plugin = ActivityID.plugin(of: activity)
            let icon = store.allSections.first { $0.id == plugin }?.icon ?? ""
            return .symbol(icon.isEmpty ? "doc.text" : icon)
        }
    }

    private static func model(_ name: String?) -> String {
        switch name {
        case "openai": "O"
        case "gemini": "G"
        case "qwen": "Q"
        default: "C"
        }
    }
}
