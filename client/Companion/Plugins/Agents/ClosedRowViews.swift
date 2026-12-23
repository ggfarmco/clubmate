import SwiftUI

import ClubmateProtocol
import CompanionKit

struct ClosedLineRow: View {
    let store: AgentsStore
    let line: ClosedLine

    var body: some View {
        switch line.content {
        case .fold(let label, let icon, let count, let words, let open):
            Button {
                Motion.disclose { store.toggleSection(line.key) }
            } label: {
                fold(label: label, icon: icon, count: count, words: words, open: open)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("fold." + line.key)
            .accessibilityValue(open ? "Expanded" : "Collapsed")
        case .session(let item, let label, let time, let step):
            HStack(spacing: 0) {
                if let label {
                    ClosedSessionRow(session: item.node.session, label: label, time: time, step: step, depth: line.depth)
                } else {
                    SessionRow(session: item.node.session, depth: line.depth, chevron: item.toggleCount == nil)
                }
                if let count = item.toggleCount {
                    SubagentToggle(count: count, expanded: item.expanded) {
                        Motion.disclose { store.toggleTree(item) }
                    }
                }
            }
        case .more(let left, let batch):
            Button {
                Task { await store.showMore(line.key) }
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "chevron.down")
                        .font(.caption.weight(.semibold))
                    Text(left > batch ? "Show \(batch) more · \(left) left" : "Show \(left) more")
                }
                .font(.footnote.weight(.semibold))
                .foregroundStyle(.tint)
                .frame(maxWidth: .infinity, minHeight: 44)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("closed.more")
        case .loading:
            ProgressView()
                .frame(maxWidth: .infinity, minHeight: 44)
                .accessibilityIdentifier("closed.loading")
        case .failed(let error):
            HStack(spacing: 12) {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(Color.dangerInk)
                    .lineLimit(2)
                Spacer(minLength: 0)
                Button("Retry") { Task { await store.showMore(line.key) } }
                    .buttonStyle(.borderless)
                    .tint(Color.accent)
                    .fontWeight(.semibold)
                    .accessibilityIdentifier("closed.retry")
            }
            .frame(minHeight: 44)
        }
    }

    private func fold(label: String, icon: ClosedLine.Icon, count: Int, words: String?, open: Bool) -> some View {
        HStack(alignment: .center, spacing: 12) {
            Image(systemName: icon.symbol)
                .font(.system(size: line.size * 0.5, weight: .medium))
                .foregroundStyle(Color.captionInk)
                .frame(width: line.size, height: line.size)
                .background(Color.chipFill, in: .circle)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(label)
                    .foregroundStyle(line.depth > 0 ? Color.captionInk : .primary)
                    .lineLimit(2)
                if let words {
                    Text(words)
                        .font(.footnote)
                        .foregroundStyle(Color.warningInk)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            HStack(spacing: 8) {
                Text("\(count)")
                    .monospacedDigit()
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .rotationEffect(.degrees(open ? 90 : 0))
            }
            .font(.subheadline)
            .foregroundStyle(Color.captionInk)
        }
        .padding(.leading, CGFloat(min(line.depth, 2)) * 24)
        .frame(minHeight: 44)
        .contentShape(.rect)
    }
}

struct ClosedSessionRow: View {
    let session: AgentSession
    let label: String
    let time: String?
    let step: Bool
    let depth: Int

    var body: some View {
        HStack(alignment: .center, spacing: 12) {
            SessionGlyphView(glyph: session.glyph, size: depth > 0 ? 24 : 28)
            Text(label)
                .foregroundStyle(Color.captionInk)
                .lineLimit(step ? 1 : 2)
                .truncationMode(step ? .middle : .tail)
                .frame(maxWidth: .infinity, alignment: .leading)
            if let time {
                Text(time)
                    .font(.subheadline)
                    .monospacedDigit()
                    .foregroundStyle(Color.captionInk)
                    .fixedSize()
            }
        }
        .padding(.leading, CGFloat(min(depth, 2)) * 24)
        .frame(minHeight: 44)
        .contentShape(.rect)
        .accessibilityElement(children: .combine)
    }
}

struct ClosedLineSelection: ViewModifier {
    let line: ClosedLine
    let picked: String?

    func body(content: Content) -> some View {
        if case .session(let item, _, _, _) = line.content {
            content
                .tag(item.id)
                .selectionDisabled(item.repo != nil || item.node.session.settings != nil)
                .columnRow(selected: picked == item.id)
                .accessibilityIdentifier("row." + item.id)
        } else {
            content
                .selectionDisabled()
                .columnRow()
        }
    }
}

extension ClosedLine {
    var size: CGFloat { depth > 0 ? 24 : 28 }
}

extension ClosedLine.Icon {
    var symbol: String {
        switch self {
        case .card: "rectangle.stack"
        case .graph: "point.3.connected.trianglepath.dotted"
        case .job: "clock"
        }
    }
}
