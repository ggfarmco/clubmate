import SwiftUI

import ClubmateProtocol

struct TreeBlockFrame<Row: View>: View {
    struct Section: Identifiable {
        let id: String
        let block: SDUITreeBlock
        var rows: [String]
    }

    let sections: [Section]
    @ViewBuilder let row: (String) -> Row

    @Environment(\.theme) private var theme

    static func sections(_ rows: [(id: String, section: Bool, block: SDUITreeBlock?)]) -> [Section] {
        var out: [Section] = []
        for row in rows {
            guard let block = row.block else { continue }
            if row.section || out.isEmpty {
                out.append(Section(id: row.id, block: block, rows: [row.id]))
            } else {
                out[out.count - 1].rows.append(row.id)
            }
        }
        return out
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: theme.radius.l)
        VStack(spacing: 0) {
            ForEach(Array(sections.enumerated()), id: \.element.id) { index, section in
                let ink = ink(section.block)
                VStack(spacing: 0) {
                    ForEach(section.rows, id: \.self) { row($0) }
                }
                .background(section.block.fill ? theme.toneBg(ink) : .clear)
                .overlay(alignment: .top) {
                    if index > 0 { theme.toneBorder(ink).frame(height: 1) }
                }
            }
        }
        .clipShape(shape)
        .overlay(shape.strokeBorder(theme.toneBorder(sections.first.map { ink($0.block) } ?? theme.warningInk)))
        .padding(theme.spacing.s)
        .accessibilityElement(children: .contain)
    }

    private func ink(_ block: SDUITreeBlock) -> Color {
        theme.tone(block.tone) ?? theme.warningInk
    }
}
