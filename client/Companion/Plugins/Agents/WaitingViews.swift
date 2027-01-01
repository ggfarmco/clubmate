import SwiftUI

import ClubmateShared
import CompanionKit

extension EnvironmentValues {
    /// The most height that the messages, requests and device rows above the composer take.
    @Entry var chatDockLimit: CGFloat?
}

/// An open row shows its text, so it needs more room than the one line of a closed row.
struct WaitingRowOpen: PreferenceKey {
    static let defaultValue = false
    static func reduce(value: inout Bool, nextValue: () -> Bool) { value = value || nextValue() }
}

struct WaitingNode: View {
    let node: SDUINode
    let context: SDUIContext

    @State private var width: CGFloat = 0

    private let headHeight: CGFloat = 28
    private var headed: Bool { node.children.contains { $0.type != "waitingRow" } }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(node.identifiedChildren) { child in
                if let row = SDUIWaitingRow(child.node) {
                    WaitingRowView(row: row, width: width, above: headed ? headHeight : 0, context: context)
                } else {
                    head(child.node)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .padding(.horizontal, 16)
    }

    private func head(_ node: SDUINode) -> some View {
        HStack(spacing: 8) {
            ForEach(node.identifiedChildren) { child in
                if child.node.type == "button" {
                    SDUINodeView(node: child.node, context: context)
                } else {
                    Text(child.node.string("text") ?? "")
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                    Spacer(minLength: 0)
                }
            }
        }
        .frame(minHeight: headHeight)
    }
}

private struct WaitingRowView: View {
    let row: SDUIWaitingRow
    let width: CGFloat
    let above: CGFloat
    let context: SDUIContext

    @Fold private var expanded: Bool
    @State private var wanted: CGFloat = 0
    @State private var given: CGFloat = 0
    @State private var textHeight: CGFloat = 0
    @ScaledMetric(relativeTo: .subheadline) private var lineHeight: CGFloat = 20
    @Environment(\.chatDockLimit) private var limit
    @Environment(\.dynamicTypeSize) private var typeSize

    init(row: SDUIWaitingRow, width: CGFloat, above: CGFloat, context: SDUIContext) {
        self.row = row
        self.width = width
        self.above = above
        self.context = context
        _expanded = Fold(row.id)
    }

    // The start is not drawn while the row is open, so what it measured stays.
    private var folds: Bool { row.foreign || row.more || wanted > given + 0.5 }
    private var beside: Bool { width >= SDUIWaiting.besideFrom && !typeSize.isAccessibilitySize }
    private var toAgent: Bool { width >= SDUIWaiting.toAgentFrom && !typeSize.isAccessibilitySize }
    private var timing: Bool { (width == 0 || width >= SDUIWaiting.timingFrom) && !typeSize.isAccessibilitySize }
    private var open: Bool { folds && expanded }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let reason = row.reason {
                small(reason)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.top, 8)
            }
            if row.foreign || !beside {
                line
                if !row.foreign { actions }
            } else {
                // The gap keeps a tap meant for the arrow away from Send now, which stops the turn.
                HStack(spacing: 16) {
                    line
                    actions
                }
            }
            if open {
                text
                if row.foreign { note }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .preference(key: WaitingRowOpen.self, value: open)
    }

    private func small(_ words: String) -> some View {
        Text(words)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
    }

    @ViewBuilder private var line: some View {
        if folds {
            Button { Motion.disclose { expanded.toggle() } } label: {
                HStack(spacing: 8) {
                    if open { head } else { start }
                    FoldChevron(expanded: open)
                }
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityLabel([row.title, row.start, row.meta()].compactMap { $0 }.joined(separator: ", "))
            .accessibilityValue(open ? "Expanded" : "Collapsed")
            .accessibilityIdentifier("waiting." + row.id)
        } else {
            start.frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
        }
    }

    private var start: some View {
        HStack(spacing: 8) {
            if let from = row.from {
                AtMostWidth(SDUIWaiting.nameWidth(width, timing: row.timing != nil && timing)) {
                    HStack(spacing: 4) {
                        small(SDUIWaiting.from).fixedSize()
                        small(from).truncationMode(.tail)
                        if toAgent { small(SDUIWaiting.toAgent).fixedSize() }
                    }
                    .fontWeight(.medium)
                    .lineLimit(1)
                }
                .layoutPriority(1)
            } else if let by = row.by {
                small(by).fontWeight(.medium).fixedSize()
            }
            if !row.start.isEmpty {
                Text(row.start)
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { given = $0 }
                    .background {
                        Text(row.start).font(.subheadline).lineLimit(1).fixedSize().hidden()
                            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { wanted = $0 }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            if let meta = row.meta(timing: timing) {
                small(meta).lineLimit(1).fixedSize()
            }
        }
    }

    @ViewBuilder private var head: some View {
        let title = small(row.title)
            .fontWeight(.medium)
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
        if timing {
            HStack(spacing: 8) {
                title
                if let meta = row.meta() { small(meta).fixedSize() }
            }
        } else {
            VStack(alignment: .leading, spacing: 2) {
                title
                if let meta = row.meta() { small(meta) }
            }
        }
    }

    private var text: some View {
        ScrollView {
            Text(row.text)
                .font(.subheadline)
                .foregroundStyle(Color.captionInk)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { textHeight = $0 }
        }
        .scrollBounceBehavior(.basedOnSize)
        .scrollDismissesKeyboard(.never)
        .frame(height: min(textHeight, SDUIWaiting.textHeight(line: lineHeight, limit: limit.map(Double.init), around: 104 + above)))
        .clipped()
        .padding(.bottom, 4)
    }

    private var actions: some View {
        HStack(spacing: 14) {
            ForEach(row.buttons, id: \.id) { SDUINodeView(node: $0, context: context) }
        }
        .padding(.leading, beside ? 0 : -4)
        .fixedSize()
    }

    @ViewBuilder private var note: some View {
        let words = small(row.note ?? "").fixedSize(horizontal: false, vertical: true)
        if row.reason != nil || typeSize.isAccessibilitySize {
            words
            actions
        } else {
            HStack(spacing: 8) {
                words
                Spacer(minLength: 0)
                actions
            }
        }
    }
}
