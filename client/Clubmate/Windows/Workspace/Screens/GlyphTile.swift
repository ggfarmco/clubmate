import SwiftUI

import ClubmateKit

struct GlyphTile: View {
    let mark: TileMark
    var state: ActivityState?
    var ring = false
    var digit: Int?
    var hint: String?
    var small = false
    var dim = false

    @Environment(\.theme) private var theme

    static let size: CGFloat = 20
    static let smallSize: CGFloat = 16
    static let overlap: CGFloat = 5
    static let smallOverlap: CGFloat = 4
    static let dot: CGFloat = 7

    private var key: String? {
        hint ?? digit.map(String.init)
    }

    private var side: CGFloat {
        small ? Self.smallSize : Self.size
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: small ? 5 : 6, style: .continuous)
        ZStack {
            if mark == .blank, key == nil {
                shape.strokeBorder(theme.borderStrong, style: StrokeStyle(lineWidth: 1, dash: [2, 2]))
            } else {
                shape
                    .fill(key == nil ? theme.background : theme.surface3)
                    .overlay(shape.strokeBorder(ring ? theme.accent : key == nil ? theme.border : theme.borderStrong, lineWidth: ring ? 1.5 : 1))
                    .overlay {
                        if let key {
                            Text(key)
                                .font(.system(size: small ? 9 : 11, weight: .bold))
                                .foregroundStyle(theme.foreground)
                                .testNode("digit", role: "hint", label: key)
                        } else {
                            glyph
                        }
                    }
                    .opacity(dim && key == nil ? 0.45 : 1)
            }
        }
        .overlay(alignment: .topTrailing) {
            if let tone = dotTone {
                let dot = small ? 5 : Self.dot
                Circle()
                    .fill(tone)
                    .frame(width: dot, height: dot)
                    .overlay(Circle().strokeBorder(theme.background, lineWidth: small ? 1 : 1.5))
                    .offset(x: 2, y: -2)
            }
        }
        .frame(width: side, height: side)
        .opacity(state == .notStarted ? 0.5 : 1)
    }

    @ViewBuilder private var glyph: some View {
        switch mark {
        case .symbol(let name):
            Image(systemName: name)
                .resizable()
                .scaledToFit()
                .fontWeight(.medium)
                .foregroundStyle(theme.text2)
                .frame(width: small ? 10 : 12, height: small ? 9 : 11)
        case .letter(let letter):
            Text(letter)
                .font(.system(size: small ? 8 : 11, weight: .semibold, design: .rounded))
                .foregroundStyle(theme.text2)
                .frame(width: small ? 11 : 13, height: small ? 11 : 13)
                .overlay(RoundedRectangle(cornerRadius: small ? 3 : 4, style: .continuous).strokeBorder(theme.text2, lineWidth: small ? 1 : 1.2))
        case .blank:
            EmptyView()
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
    case blank

    static let empty = TileMark.symbol("circle.dashed")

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
