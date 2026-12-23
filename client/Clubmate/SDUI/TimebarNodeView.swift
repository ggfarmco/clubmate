import SwiftUI

import ClubmateKit

struct TimebarNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme

    private var k: CGFloat { theme.uiSize / 12 }

    var body: some View {
        let rows = node.timeRows(), segments = node.timeSegments()
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            HeadLine {
                Text(node.string("title") ?? "").font(theme.strong).foregroundStyle(theme.foreground)
            } trailing: {
                Text(node.string("span") ?? "").font(theme.uiSmall).foregroundStyle(theme.muted)
            }
            if !segments.isEmpty {
                TimeStrip(segments: segments)
                    .frame(height: 8 * k)
                    .accessibilityHidden(true)
            }
            if let note = node.string("note"), !note.isEmpty, !node.timeValues || rows.isEmpty { SmallLine(text: note) }
            if node.timeValues {
                TimeValues(id: node.id ?? "", rows: rows, heads: node.timeHeads())
            } else if rows.contains(where: { $0.bar != nil }) {
                TimeBars(id: node.id ?? "", rows: rows, parts: node.timeParts)
            } else {
                VStack(alignment: .leading, spacing: theme.spacing.s) {
                    ForEach(Array(rows.enumerated()), id: \.offset) { index, row in
                        line(row)
                            .testRow("\(node.id ?? "")/\(index)", label: [row.label, row.value, row.detail].compactMap(\.self).joined(separator: SDUIItem.separator), selected: false)
                    }
                }
            }
            if let foot = node.timeFoot() { SmallLine(text: foot.words) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func line(_ row: SDUITimeRow) -> some View {
        HStack(alignment: .top, spacing: theme.spacing.l) {
            TimeGlyph(shape: row.shape)
                .frame(height: theme.pill)
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                    Text(row.label).font(theme.ui).foregroundStyle(theme.text2)
                        .fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 0)
                    if let value = row.value {
                        Text(value).font(theme.strong).foregroundStyle(theme.foreground).lineLimit(1).fixedSize()
                    }
                }
                .frame(minHeight: theme.pill)
                if let detail = row.detail {
                    Text(detail).font(theme.uiSmall).foregroundStyle(theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .accessibilityElement(children: .combine)
    }
}

struct SmallLine: View {
    let text: String

    @Environment(\.theme) private var theme

    var body: some View {
        Text(text)
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .fixedSize(horizontal: false, vertical: true)
    }
}

struct ShareBar: View {
    let share: Double

    @Environment(\.theme) private var theme

    var body: some View {
        Canvas { context, size in
            context.fill(Path(CGRect(x: 0, y: 0, width: max(size.width * min(max(share, 0), 1), 2), height: size.height)), with: .color(theme.muted))
        }
        .frame(height: (5 * theme.uiSize / 12).rounded())
        .accessibilityHidden(true)
    }
}

struct TimeBars: View {
    let id: String
    let rows: [SDUITimeRow]
    var parts = false

    @Environment(\.theme) private var theme

    var body: some View {
        let labels = PathText.width(rows.map(\.label), theme: theme)
        let values = PathText.width(rows.compactMap(\.value), theme: theme, bold: parts)
        let amounts = PathText.width(rows.compactMap(\.amount), theme: theme)
        let was = PathText.width(rows.compactMap(\.was), theme: theme)
        VStack(alignment: .leading, spacing: theme.spacing.s) {
            ForEach(Array(rows.enumerated()), id: \.offset) { index, row in
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    HStack(spacing: theme.spacing.xl) {
                        Text(row.label).foregroundStyle(theme.text2).lineLimit(1).truncationMode(.label).help(row.label)
                            .frame(width: labels, alignment: .leading)
                        if row.shape == .limit {
                            TimeGlyph(shape: row.shape).frame(maxWidth: .infinity, alignment: .leading)
                        } else {
                            ShareBar(share: row.bar ?? 0)
                        }
                        if values > 0 {
                            Text(row.value ?? "").font(parts ? theme.strong : theme.ui).foregroundStyle(theme.foreground).frame(width: values, alignment: .trailing)
                        }
                        Text(row.amount ?? "").foregroundStyle(values > 0 && !parts ? theme.muted : theme.foreground).frame(width: amounts, alignment: .trailing)
                        if was > 0 {
                            Text(row.was ?? "").foregroundStyle(theme.muted).frame(width: was, alignment: .trailing)
                        }
                    }
                    .font(theme.ui)
                    .lineLimit(1)
                    .frame(minHeight: theme.pill)
                    if let detail = row.detail { SmallLine(text: detail) }
                }
                .padding(.top, row.shape == .limit ? theme.spacing.m : 0)
                .accessibilityElement(children: .combine)
                .testRow("\(id)/\(index)", label: row.words, selected: false)
            }
        }
    }
}

struct TimeValues: View {
    static let main = 3

    let id: String
    let rows: [SDUITimeRow]
    let heads: [String]

    @Environment(\.theme) private var theme

    var body: some View {
        let before = rows.contains { $0.was != nil }
        let values = width(rows.compactMap(\.value), heads.first)
        let was = before ? width(rows.compactMap(\.was), heads.dropFirst().first) : 0
        VStack(alignment: .leading, spacing: theme.spacing.s) {
            if !heads.isEmpty {
                line("", heads.first, before ? heads.dropFirst().first : nil, values: values, was: was)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
            }
            ForEach(Array(rows.enumerated()), id: \.offset) { index, row in
                let quiet = row.shape == .unknown
                line(row.label, row.value, row.was, values: values, was: was, label: quiet ? theme.muted : theme.text2, value: quiet ? theme.muted : theme.foreground)
                    .font(quiet ? theme.uiSmall : theme.ui)
                    .frame(minHeight: theme.pill)
                    .padding(.top, index == Self.main ? theme.spacing.m : 0)
                    .testRow("\(id)/\(index)", label: row.words, selected: false)
            }
        }
    }

    private func line(_ label: String, _ value: String?, _ before: String?, values: CGFloat, was: CGFloat, label ink: Color? = nil, value strong: Color? = nil) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.xxl) {
            Text(label).foregroundStyle(ink ?? theme.muted).lineLimit(2).fixedSize(horizontal: false, vertical: true).help(label)
                .frame(maxWidth: .infinity, alignment: .leading)
            Text(value ?? "").foregroundStyle(strong ?? theme.muted).fixedSize()
                .frame(width: values, alignment: .trailing)
            if was > 0 {
                Text(before ?? "").foregroundStyle(theme.muted).fixedSize()
                    .frame(width: was, alignment: .trailing)
            }
        }
        .monospacedDigit()
    }

    private func width(_ texts: [String], _ head: String?) -> CGFloat {
        max(PathText.width(texts, theme: theme), PathText.width([head ?? ""], theme: theme, small: true))
    }
}

@MainActor
enum PathText {
    static func size(_ text: String, theme: Theme, size: CGFloat, bold: Bool = false) -> CGSize {
        let size = (text as NSString).size(withAttributes: [.font: theme.nsFont(size: size, bold: bold)])
        return CGSize(width: size.width.rounded(.up) + 1, height: size.height.rounded(.up))
    }

    static func width(_ texts: [String], theme: Theme, small: Bool = false, bold: Bool = false) -> CGFloat {
        texts.map { size($0, theme: theme, size: small ? theme.typeSize - 1 : theme.typeSize, bold: bold).width }.max() ?? 0
    }
}

struct HeadLine<Leading: View, Trailing: View>: View {
    @ViewBuilder let leading: Leading
    @ViewBuilder let trailing: Trailing

    @Environment(\.theme) private var theme

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                leading.lineLimit(1)
                Spacer(minLength: theme.spacing.l)
                trailing.lineLimit(1)
            }
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                leading
                trailing
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

struct TimeStrip: View {
    let segments: [SDUITimeSegment]

    @Environment(\.theme) private var theme

    var body: some View {
        Canvas { context, size in
            for bar in SDUITimeBar.strip(segments, width: size.width) {
                TimeInk.draw(bar.shape, in: CGRect(x: bar.from, y: 0, width: bar.to - bar.from, height: size.height), context: &context, theme: theme)
            }
        }
    }
}

struct TimeGlyph: View {
    let shape: SDUITimeShape
    var colour: Color?

    @Environment(\.theme) private var theme

    private var k: CGFloat { theme.uiSize / 12 }

    var body: some View {
        Group {
            if shape == .back {
                Text("↑").font(theme.ui).foregroundStyle(theme.muted)
            } else {
                Canvas { context, size in
                    TimeInk.draw(shape, in: CGRect(origin: .zero, size: size), context: &context, theme: theme, colour: colour)
                }
                .frame(width: 16 * k, height: 7 * k)
            }
        }
        .accessibilityHidden(true)
    }
}

enum TimeInk {
    static func colour(_ shape: SDUITimeShape, theme: Theme) -> Color {
        switch shape {
        case .work, .limit: theme.foreground
        case .waited: theme.text2
        case .pause, .unknown, .back: theme.muted
        }
    }

    static func draw(_ shape: SDUITimeShape, in box: CGRect, context: inout GraphicsContext, theme: Theme, colour: Color? = nil) {
        let ink = GraphicsContext.Shading.color(colour ?? Self.colour(shape, theme: theme))
        switch shape {
        case .waited:
            context.fill(Path(box), with: .color(theme.background))
            context.stroke(Path(roundedRect: box.insetBy(dx: min(0.5, box.width / 4), dy: 0.5), cornerRadius: 1), with: ink, lineWidth: 1)
        case .limit:
            var inside = context
            inside.clip(to: Path(box))
            var lines = Path()
            for line in SDUITimeHatch.lines(in: box, k: theme.uiSize / 12) { lines.addLines(line) }
            inside.stroke(lines, with: ink, lineWidth: SDUITimeHatch.line * theme.uiSize / 12)
        case .pause:
            context.fill(Path(CGRect(x: box.minX, y: box.midY - 0.75, width: box.width, height: 1.5)), with: ink)
        case .work, .unknown, .back:
            context.fill(Path(box), with: ink)
        }
    }
}
