import SwiftUI

import ClubmateKit
import ClubmateShared

struct PartsNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.scrollProxy) private var scroll
    @Environment(\.keysFocused) private var keysFocused

    @State private var width: CGFloat = 0

    private static let wideFrom: CGFloat = 820

    private var id: String { node.id ?? "" }
    private var k: CGFloat { theme.uiSize / 12 }
    private var views: SDUITimeViews { .shared }

    var body: some View {
        let parts = node.parts()
        let fold = "parts/\(dispatch.slot)/\(id)/\(parts.rows.first?.id ?? "")"
        let open = !parts.folded || views.isOpen(fold)
        VStack(alignment: .leading, spacing: 0) {
            head(parts, fold: fold, open: open)
            if open { list(parts).padding(.top, parts.stateRight ? theme.spacing.s : 0) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .onChange(of: parts.selected) { _, selected in
            if let selected { scroll?.scrollTo(anchorID(selected)) }
        }
    }

    private var wide: Bool { width >= Self.wideFrom * k }

    private func anchorID(_ row: String) -> String { "\(id)/\(row)" }

    private func head(_ parts: SDUIParts, fold: String, open: Bool) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.xl) {
                if parts.folded {
                    FoldHeading(title: parts.title, open: open) { views.toggle(fold) }
                        .fixedSize()
                } else {
                    Text(parts.title).font(theme.strong).foregroundStyle(theme.foreground).fixedSize()
                }
                if let summary = parts.summary {
                    Text(summary).font(theme.ui).foregroundStyle(theme.text2)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .testRow(id, label: [parts.title, parts.summary].compactMap(\.self).joined(separator: SDUIItem.separator), selected: open)
            if open {
                if let note = parts.note {
                    Text(note).font(theme.ui).foregroundStyle(theme.text2)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: 760 * k, alignment: .leading)
                }
                if !parts.acts.isEmpty { buttons(parts.acts, row: "", parts: parts) }
            }
        }
    }

    private func list(_ parts: SDUIParts) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            if !parts.columns.isEmpty {
                HStack(spacing: columnGap) {
                    Spacer(minLength: 0)
                    heading(parts.head(0), width: plannedWidth)
                    heading(parts.head(1), width: writtenWidth)
                }
                .padding(.top, theme.spacing.xs)
                .accessibilityHidden(true)
            }
            ForEach(parts.lines.map { AnchoredLine(id: anchorID($0.id), line: $0) }) { anchored in
                switch anchored.line {
                case .row(let rail, let nested):
                    row(rail, nested: nested, parts: parts)
                case .foot(let text):
                    small(text)
                        .padding(.top, theme.spacing.m)
                        .padding(.leading, 32 * k)
                }
            }
        }
    }

    private var columnGap: CGFloat { (wide ? 14 : 9) * k }
    private var plannedWidth: CGFloat { (wide ? 96 : 48) * k }
    private var writtenWidth: CGFloat { (wide ? 58 : 48) * k }

    private func heading(_ text: String, width: CGFloat) -> some View {
        Text(text).font(theme.uiSmall).foregroundStyle(theme.muted).lineLimit(1).fixedSize()
            .frame(width: width, alignment: .trailing)
    }

    private func row(_ rail: SDUIPartRail, nested: Bool, parts: SDUIParts) -> some View {
        let row = rail.row
        return PartsRowChrome(selected: parts.selected == row.id, focused: keysFocused) {
            open(row, parts)
        } content: {
            HStack(alignment: .top, spacing: columnGap) {
                PartsRail(rail: rail, line: lineHeight, inset: rowInset(parts), calm: parts.stateRight)
                    .frame(width: (18 + 18 * CGFloat(rail.lanes)) * k)
                VStack(alignment: .leading, spacing: theme.spacing.s) {
                    if parts.stateRight {
                        ViewThatFits(in: .horizontal) {
                            HStack(alignment: .firstTextBaseline, spacing: 0) {
                                title(row).fixedSize()
                                Spacer(minLength: columnGap)
                                state(row, font: theme.ui, calm: true).fixedSize()
                            }
                            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                                title(row)
                                state(row, font: theme.uiSmall, calm: true)
                            }
                        }
                    } else {
                        columns(row, nested: nested)
                    }
                    below(row, parts: parts)
                }
                .padding(.vertical, rowInset(parts))
            }
            .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.leading, nested ? 32 * k : 0)
        .testRow(anchorID(row.id), label: row.spoken, selected: parts.selected == row.id)
    }

    private func columns(_ row: SDUIPartRow, nested: Bool) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: columnGap) {
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                title(row)
                if !wide || nested { state(row, font: theme.uiSmall).padding(.leading, numberWidth(row) == 0 ? 0 : numberWidth(row) + theme.spacing.l) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if wide, !nested {
                state(row, font: theme.ui).lineLimit(1).frame(width: 320 * k, alignment: .leading)
            }
            number(row.planned, color: theme.muted, width: plannedWidth)
            number(row.written, color: theme.foreground, width: writtenWidth)
        }
    }

    private func rowInset(_ parts: SDUIParts) -> CGFloat { (parts.stateRight ? 7 : 4) * k }

    private var lineHeight: CGFloat {
        let font = theme.nsFont(size: theme.uiSize, bold: false)
        return (font.ascender - font.descender + font.leading).rounded(.up)
    }

    private func numberWidth(_ row: SDUIPartRow) -> CGFloat { row.number == nil ? 0 : 38 * k }

    @ViewBuilder
    private func title(_ row: SDUIPartRow) -> some View {
        let quiet = [.wait, .drop, .stop, .agree, .queue, .missing].contains(row.tone)
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
            if let number = row.number {
                Text(number).font(theme.ui).foregroundStyle(theme.muted).lineLimit(1)
                    .frame(minWidth: numberWidth(row), alignment: .leading)
                    .fixedSize()
            }
            Text(row.title).font(theme.ui)
                .foregroundStyle(quiet ? theme.text2 : theme.foreground)
                .strikethrough(row.tone == .drop, color: theme.muted)
                .fixedSize(horizontal: false, vertical: true)
            if row.kind == .finished {
                DisclosureChevron(expanded: row.opened).foregroundStyle(theme.muted)
            }
        }
    }

    @ViewBuilder
    private func state(_ row: SDUIPartRow, font: Font, calm: Bool = false) -> some View {
        if let state = row.state {
            Text(state).font(font).fontWeight(row.tone == .against ? .semibold : nil).foregroundStyle(calm && row.tone == .work ? theme.muted : stateColor(row.tone))
        }
    }

    private func stateColor(_ tone: SDUIPartRow.Tone) -> Color {
        switch tone {
        case .ask: theme.warningInk
        case .bad: theme.dangerInk
        case .work, .against: theme.foreground
        case .done, .wait, .stop, .drop, .agree, .remarks, .queue, .missing: theme.muted
        }
    }

    private func number(_ text: String?, color: Color, width: CGFloat) -> some View {
        Text(text ?? "").font(theme.ui).monospacedDigit().foregroundStyle(color).lineLimit(1).fixedSize()
            .frame(width: width, alignment: .trailing)
    }

    @ViewBuilder
    private func below(_ row: SDUIPartRow, parts: SDUIParts) -> some View {
        if row.detail != nil || row.change != nil || !row.acts.isEmpty || row.way != nil {
            VStack(alignment: .leading, spacing: row.cut == nil ? theme.spacing.m : theme.spacing.xs) {
                ForEach(Array(row.paragraphs.enumerated()), id: \.offset) { _, text in
                    if row.asksForYou || row.spoke {
                        Text(text).font(theme.ui).foregroundStyle(row.asksForYou || row.tone == .against ? theme.foreground : theme.text2)
                            .lineLimit(row.cut).fixedSize(horizontal: false, vertical: true)
                    } else {
                        small(text)
                    }
                }
                if let change = row.change {
                    let word = Text("Change: ").foregroundStyle(theme.muted)
                    let ask = Text(change).foregroundStyle(row.tone == .against ? theme.foreground : theme.text2)
                    Text("\(word)\(ask)").font(theme.ui).fixedSize(horizontal: false, vertical: true)
                }
                if !row.acts.isEmpty { buttons(row.acts, row: row.id, parts: parts) }
                if let way = row.way { small(way) }
            }
            .frame(maxWidth: 680 * k, alignment: .leading)
            .padding(.leading, numberWidth(row) == 0 ? 0 : numberWidth(row) + theme.spacing.l)
        }
    }

    private func small(_ text: String) -> some View {
        Text(text).font(theme.uiSmall).foregroundStyle(theme.muted).fixedSize(horizontal: false, vertical: true)
    }

    private func buttons(_ acts: [SDUIPartAct], row: String, parts: SDUIParts) -> some View {
        FlowLayout(spacing: theme.spacing.l) {
            ForEach(acts) { act in
                CardButton(label: act.label, icon: act.icon, shortcut: act.key, tone: act.variant == "danger" ? .danger : act.variant == "primary" ? .primary : .plain) {
                    press(act, row: row, parts: parts)
                }
                .testRow("\(anchorID(row))/\(act.id)", label: act.label, selected: false)
            }
        }
    }

    private func open(_ row: SDUIPartRow, _ parts: SDUIParts) {
        guard let action = parts.open else { return }
        dispatch(node, .named(action, .string(row.id)))
    }

    private func press(_ act: SDUIPartAct, row: String, parts: SDUIParts) {
        guard let action = parts.act else { return }
        let send = { dispatch(node, .named(action, parts.actValue(row: row, act: act.id))) }
        guard let confirm = act.confirm else { return send() }
        Task {
            if await Confirmation.ask(confirm, detail: act.message ?? "", action: act.confirmTitle, destructive: act.variant == "danger") { send() }
        }
    }
}

private struct AnchoredLine: Identifiable {
    let id: String
    let line: SDUIPartLine
}

private struct PartsRowChrome<Content: View>: View {
    let selected: Bool
    let focused: Bool
    let press: () -> Void
    @ViewBuilder let content: Content

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        content
            .frame(maxWidth: .infinity, alignment: .leading)
            .background {
                ZStack(alignment: .leading) {
                    RoundedRectangle(cornerRadius: theme.radius.m)
                        .fill(selected ? focused ? theme.selected : theme.selectedIdle : hovering ? theme.hover : .clear)
                    if selected, focused {
                        UnevenRoundedRectangle(topLeadingRadius: theme.radius.m, bottomLeadingRadius: theme.radius.m)
                            .fill(theme.accent)
                            .frame(width: 2)
                    }
                }
                .padding(.horizontal, -theme.spacing.l)
            }
            .contentShape(Rectangle())
            .onHover { hovering = $0 }
            .onTapGesture(perform: press)
            .accessibilityElement(children: .contain)
            .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
            .accessibilityAction(.default, press)
    }
}

private struct PartsRail: View {
    let rail: SDUIPartRail
    let line: CGFloat
    let inset: CGFloat
    let calm: Bool

    @Environment(\.theme) private var theme

    private var k: CGFloat { theme.uiSize / 12 }

    private func x(_ lane: Int) -> CGFloat { (9 + 18 * CGFloat(lane)) * k }

    var body: some View {
        let y = inset + line / 2, gap = 8 * k
        ZStack(alignment: .topLeading) {
            Canvas { context, size in
                var path = Path()
                func stroke(_ x: CGFloat, _ from: CGFloat, _ to: CGFloat) {
                    path.move(to: CGPoint(x: x, y: from))
                    path.addLine(to: CGPoint(x: x, y: to))
                }
                for lane in rail.up where !(rail.elbow == lane && !rail.down.contains(lane)) {
                    stroke(x(lane), 0, rail.lane == lane ? y - gap : y)
                }
                for lane in rail.down {
                    stroke(x(lane), rail.lane == lane ? y + gap : y, size.height)
                }
                if let from = rail.elbow {
                    if !rail.down.contains(from) { stroke(x(from), 0, y) }
                    path.move(to: CGPoint(x: x(from), y: y))
                    path.addLine(to: CGPoint(x: x(rail.lane) - gap, y: y))
                }
                context.stroke(path, with: .color(theme.borderStrong), lineWidth: 1)
            }
            Image(systemName: SymbolName.resolve(rail.row.tone.symbol))
                .font(.system(size: 13 * k))
                .foregroundStyle(color)
                .frame(width: 18 * k, height: 18 * k)
                .position(x: x(rail.lane), y: y)
        }
        .accessibilityHidden(true)
    }

    private var color: Color {
        switch rail.row.tone {
        case .work: calm ? theme.muted : theme.accentInk
        case .against: theme.foreground
        case .ask: theme.warningInk
        case .bad: theme.dangerInk
        case .done, .wait, .stop, .drop, .agree, .remarks, .queue, .missing: theme.muted
        }
    }
}
