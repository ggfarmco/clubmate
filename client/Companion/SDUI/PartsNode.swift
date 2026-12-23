import SwiftUI

import CompanionKit

struct PartsNode: View {
    let node: SDUINode
    let context: SDUIContext

    @Environment(\.sduiInset) private var inset
    @Environment(\.dynamicTypeSize) private var typeSize

    @State private var width: CGFloat = 0
    @State private var confirming: Press?

    @ScaledMetric(relativeTo: .subheadline) private var stateColumn: CGFloat = 270
    @ScaledMetric(relativeTo: .body) private var plannedColumn: CGFloat = 88
    @ScaledMetric(relativeTo: .body) private var writtenColumn: CGFloat = 58
    @ScaledMetric(relativeTo: .body) private var compactColumn: CGFloat = 76
    @ScaledMetric(relativeTo: .body) private var line: CGFloat = 22
    @ScaledMetric(relativeTo: .subheadline) private var step: CGFloat = 18

    private static let wideFrom: CGFloat = 620

    private struct Press {
        let act: SDUIPartAct
        let row: String
    }

    private var id: String { node.id ?? "" }
    private var views: SDUITimeViews { .shared }
    private var wide: Bool { width >= Self.wideFrom && !typeSize.isAccessibilitySize }

    var body: some View {
        let parts = node.parts()
        let fold = "parts/\(context.slot)/\(id)/\(parts.rows.first?.id ?? "")"
        let open = !parts.folded || views.isOpen(fold)
        VStack(alignment: .leading, spacing: 0) {
            head(parts, fold: fold, open: open)
            if open { list(parts) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .padding(.horizontal, inset)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sdui.parts")
        .alert(confirming?.act.confirm ?? "", isPresented: Binding(get: { confirming != nil }, set: { if !$0 { confirming = nil } }), presenting: confirming) { press in
            Button(press.act.confirmTitle, role: press.act.variant == "danger" ? .destructive : nil) { send(press, parts) }
            Button("Cancel", role: .cancel) {}
        } message: { press in
            if let message = press.act.message { Text(message) }
        }
    }

    private func head(_ parts: SDUIParts, fold: String, open: Bool) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            if parts.folded {
                FoldTitle(title: parts.title, open: open) { views.toggle(fold) }
                    .accessibilityIdentifier("sdui.parts.fold")
            } else if !parts.stateRight {
                Text(parts.title).font(.title3.weight(.semibold)).accessibilityAddTraits(.isHeader)
            }
            if parts.stateRight, !parts.folded {
                ViewThatFits(in: .horizontal) {
                    HStack(alignment: .firstTextBaseline, spacing: 10) { opinionHead(parts) }.fixedSize()
                    VStack(alignment: .leading, spacing: 2) { opinionHead(parts) }
                }
                .padding(.bottom, 10)
            } else if let summary = parts.summary {
                Text(summary).font(.body)
            }
            if open {
                if let note = parts.note {
                    Text(note).font(.subheadline).foregroundStyle(Color.captionInk).padding(.top, 4)
                }
                if !parts.acts.isEmpty { buttons(parts.acts, row: "", parts: parts).padding(.top, 6) }
            }
        }
        .fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder
    private func opinionHead(_ parts: SDUIParts) -> some View {
        Text(parts.title).font(.headline).accessibilityAddTraits(.isHeader)
        if let summary = parts.summary { Text(summary).font(.subheadline).foregroundStyle(Color.captionInk) }
    }

    private func list(_ parts: SDUIParts) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            if !parts.columns.isEmpty {
                HStack(spacing: 10) {
                    Spacer(minLength: 0)
                    if wide {
                        heading(parts.head(0), width: plannedColumn)
                        heading(parts.head(1), width: writtenColumn)
                    } else {
                        Text(parts.narrowHead).font(.footnote).foregroundStyle(Color.captionInk)
                    }
                }
                .padding(.top, 8)
                .accessibilityHidden(true)
            }
            ForEach(parts.lines) { item in
                switch item {
                case .row(let rail, let nested):
                    row(rail, nested: nested, parts: parts)
                case .foot(let text):
                    small(text).padding(.vertical, 6).padding(.leading, 30)
                }
            }
        }
    }

    private func heading(_ text: String, width: CGFloat) -> some View {
        Text(text).font(.footnote).foregroundStyle(Color.captionInk).lineLimit(1).fixedSize()
            .frame(width: width, alignment: .trailing)
    }

    private func row(_ rail: SDUIPartRail, nested: Bool, parts: SDUIParts) -> some View {
        let row = rail.row
        return HStack(alignment: .top, spacing: 12) {
            PartsRail(rail: rail, line: line, step: step, flat: typeSize.isAccessibilitySize, calm: parts.stateRight)
                .frame(width: step * CGFloat(typeSize.isAccessibilitySize ? 1 : 1 + rail.lanes))
            VStack(alignment: .leading, spacing: 6) {
                Button { open(row, parts) } label: {
                    Group {
                        if parts.stateRight { stateLine(row) } else { columns(row, nested: nested, parts: parts) }
                    }
                    .frame(minHeight: line)
                    .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(row.spoken)
                .accessibilityAddTraits(parts.selected == row.id ? .isSelected : [])
                .accessibilityIdentifier("sdui.parts.row.\(row.id)")
                below(row, parts: parts)
            }
            .padding(.bottom, 12)
        }
        .fixedSize(horizontal: false, vertical: true)
        .padding(.top, 2)
        .padding(.leading, nested ? 30 : 0)
    }

    private func columns(_ row: SDUIPartRow, nested: Bool, parts: SDUIParts) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                title(row)
                if !wide || nested { state(row) }
                if typeSize.isAccessibilitySize { numbers(row, parts: parts, alignment: .leading) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if wide {
                if !nested { state(row).frame(width: stateColumn, alignment: .leading) }
                number(row.planned, color: .captionInk, width: plannedColumn)
                number(row.written, color: .text, width: writtenColumn)
            } else if !typeSize.isAccessibilitySize {
                numbers(row, parts: parts, alignment: .trailing).frame(minWidth: compactColumn, alignment: .trailing)
            }
        }
    }

    private func stateLine(_ row: SDUIPartRow) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: 0) {
                    title(row).fixedSize()
                    Spacer(minLength: 10)
                    state(row, calm: true).fixedSize()
                }
                VStack(alignment: .leading, spacing: 2) {
                    title(row)
                    state(row, calm: true)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            Image(systemName: row.opened ? "chevron.down" : "chevron.right")
                .font(.footnote.weight(.semibold))
                .foregroundStyle(Color.captionInk)
        }
    }

    private func title(_ row: SDUIPartRow) -> some View {
        let quiet = row.tone == .wait || row.tone == .drop || row.tone == .stop
        let number = Text(row.number.map { $0 + " " } ?? "").foregroundStyle(Color.captionInk)
        let name = Text(row.title).foregroundStyle(quiet ? Color.captionInk : .text).strikethrough(row.tone == .drop)
        return HStack(alignment: .firstTextBaseline, spacing: 6) {
            Text("\(number)\(name)").font(.body).multilineTextAlignment(.leading)
            if row.kind == .finished {
                Image(systemName: row.opened ? "chevron.down" : "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.captionInk)
            }
        }
    }

    @ViewBuilder
    private func state(_ row: SDUIPartRow, calm: Bool = false) -> some View {
        if let state = row.state {
            Text(state).font(.subheadline.weight(row.tone == .against ? .semibold : .regular)).foregroundStyle(calm && row.tone == .work ? .captionInk : ink(row.tone)).multilineTextAlignment(.leading)
        }
    }

    private func ink(_ tone: SDUIPartRow.Tone) -> Color {
        switch tone {
        case .ask: .warningInk
        case .bad: .dangerInk
        case .work, .against: .text
        case .done, .wait, .stop, .drop, .agree, .remarks, .queue, .missing: .captionInk
        }
    }

    private func number(_ text: String?, color: Color, width: CGFloat) -> some View {
        Text(text ?? "").font(.body.monospacedDigit()).foregroundStyle(color).lineLimit(1).fixedSize()
            .frame(width: width, alignment: .trailing)
    }

    private func numbers(_ row: SDUIPartRow, parts: SDUIParts, alignment: HorizontalAlignment) -> some View {
        VStack(alignment: alignment, spacing: 0) {
            if let written = row.written {
                Text(written).font(.body.weight(.semibold).monospacedDigit()).foregroundStyle(Color.text)
            }
            if let planned = row.planned {
                Text([parts.plannedWord, planned].compactMap(\.self).joined(separator: " "))
                    .font(.footnote.monospacedDigit())
                    .foregroundStyle(Color.captionInk)
            }
        }
        .lineLimit(1)
        .fixedSize()
    }

    @ViewBuilder
    private func below(_ row: SDUIPartRow, parts: SDUIParts) -> some View {
        if row.detail != nil || row.change != nil || !row.acts.isEmpty || row.way != nil {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(Array(row.paragraphs.enumerated()), id: \.offset) { _, text in
                    if row.asksForYou || row.spoke {
                        Text(text).font(.subheadline).foregroundStyle(row.asksForYou || row.tone == .against ? Color.text : .captionInk).lineLimit(row.cut)
                    } else {
                        small(text)
                    }
                }
                if let change = row.change {
                    let word = Text("Change: ").foregroundStyle(Color.captionInk)
                    let ask = Text(change).foregroundStyle(row.tone == .against ? Color.text : .captionInk)
                    Text("\(word)\(ask)").font(.subheadline)
                }
                if !row.acts.isEmpty { buttons(row.acts, row: row.id, parts: parts) }
                if let way = row.way { small(way) }
            }
            .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func small(_ text: String) -> some View {
        Text(text).font(.footnote).foregroundStyle(Color.captionInk).fixedSize(horizontal: false, vertical: true)
    }

    private func buttons(_ acts: [SDUIPartAct], row: String, parts: SDUIParts) -> some View {
        let all = ForEach(acts) { act in
            Button {
                let press = Press(act: act, row: row)
                if act.confirm == nil { send(press, parts) } else { confirming = press }
            } label: {
                SDUIButtonLabel(label: act.label, icon: nil, variant: act.variant ?? "secondary", iconOnly: false, loading: nil)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("sdui.parts.act.\(act.id)")
        }
        return ViewThatFits(in: .horizontal) {
            HStack(spacing: 8) { all }
            VStack(alignment: .leading, spacing: 8) { all }
        }
    }

    private func open(_ row: SDUIPartRow, _ parts: SDUIParts) {
        guard let action = parts.open else { return }
        context.run { await $0.fire(node, .named(action, .string(row.id))) }
    }

    private func send(_ press: Press, _ parts: SDUIParts) {
        guard let action = parts.act else { return }
        let value = parts.actValue(row: press.row, act: press.act.id)
        context.run { await $0.fire(node, .named(action, value)) }
    }
}

private struct PartsRail: View {
    let rail: SDUIPartRail
    let line: CGFloat
    let step: CGFloat
    let flat: Bool
    let calm: Bool

    private func x(_ lane: Int) -> CGFloat { step * (0.5 + CGFloat(flat ? 0 : lane)) }

    var body: some View {
        let y = line / 2 + 2, gap = step / 2
        ZStack(alignment: .topLeading) {
            if !flat {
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
                    context.stroke(path, with: .color(.border), lineWidth: 1)
                }
                .padding(.top, -2)
            }
            Image(systemName: rail.row.tone.symbol)
                .font(.subheadline)
                .foregroundStyle(color)
                .position(x: x(rail.lane), y: y - 2)
        }
        .accessibilityHidden(true)
    }

    private var color: Color {
        switch rail.row.tone {
        case .work: calm ? .captionInk : .accent
        case .against: .text
        case .ask: .warningInk
        case .bad: .dangerInk
        case .done, .wait, .stop, .drop, .agree, .remarks, .queue, .missing: .captionInk
        }
    }
}
