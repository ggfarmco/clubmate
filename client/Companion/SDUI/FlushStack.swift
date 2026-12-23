import SwiftUI

import ClubmateShared
import CompanionKit

struct FlushStack: View {
    static let icon: CGFloat = 16
    static let iconGap: CGFloat = 8

    let node: SDUINode
    let context: SDUIContext
    @Environment(\.sduiInset) private var inset
    @Environment(\.sduiFacts) private var inFacts

    private var horizontal: Bool { node.string("direction") == "horizontal" }
    private var wraps: Bool { horizontal && node.bool("wrap") == true }
    private var labelled: Bool { node.bool("labelled") == true && node.children.count == 2 }
    private var ruled: Bool { node.string("inset") == "rule" }
    private var startsWithIcon: Bool { horizontal && node.children.first?.type == "icon" }

    private var gap: CGFloat {
        node.props["gap"]?.numberValue.map { CGFloat($0) } ?? (horizontal ? 8 : 12)
    }

    private var mark: String? {
        guard labelled, let first = node.children.first, first.type == "text", let text = first.string("text"), text.count <= 2 else { return nil }
        return text
    }

    var body: some View {
        placed
            .environment(\.sduiInset, 0)
            .environment(\.sduiFlush, true)
            .environment(\.sduiFacts, inFacts || wraps || startsWithIcon)
            .frame(maxWidth: horizontal && !wraps && !labelled && !ruled ? nil : .infinity, alignment: .leading)
            .padding(.horizontal, inset)
    }

    @ViewBuilder private var placed: some View {
        if node.string("action") != nil {
            Button { context.run { await $0.fire(node, .click) } } label: {
                insetContent
                    .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                    .contentShape(.rect)
            }
            .buttonStyle(.plain)
        } else {
            insetContent
        }
    }

    @ViewBuilder private var insetContent: some View {
        switch node.string("inset") {
        case "quote":
            content
                .environment(\.sduiQuote, true)
                .padding(.leading, 15)
                .overlay(alignment: .leading) { Color.border.frame(width: 2) }
        case "icon" where !horizontal:
            content.padding(.leading, Self.icon + Self.iconGap)
        default:
            content
        }
    }

    @ViewBuilder private var content: some View {
        if let mark, let item = node.identifiedChildren.last {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Text(mark)
                    .monospacedDigit()
                    .foregroundStyle(Color.captionInk)
                    .frame(minWidth: 10, alignment: .leading)
                child(item)
            }
        } else if labelled {
            VStack(alignment: .leading, spacing: 3) { children }
        } else if wraps {
            FlowLayout(spacing: gap, rowSpacing: 5) { children }
        } else if horizontal {
            HStack(alignment: .firstTextBaseline, spacing: startsWithIcon ? Self.iconGap : inFacts ? 4 : gap) {
                ForEach(node.identifiedChildren) { item in
                    if ruled, item.node.type == "divider" {
                        Color.border.frame(maxWidth: .infinity).frame(height: 1)
                    } else {
                        child(item)
                    }
                }
            }
        } else {
            VStack(alignment: .leading, spacing: gap) { children }
        }
    }

    private var children: some View {
        SDUIChildren(node: node, context: context)
    }

    private func child(_ item: SDUIChild) -> some View {
        SDUINodeView(node: item.node, context: context)
    }
}

struct FlushText: View {
    let node: SDUINode
    @Environment(\.sduiFacts) private var facts
    @Environment(\.sduiQuote) private var quote

    private var style: Font.TextStyle {
        if facts { return .subheadline }
        return switch node.string("style") {
        case "heading", "title": .title2
        case "strong", "muted": .subheadline
        case "secondary": .callout
        case "caption": quote ? .subheadline : .footnote
        default: .body
        }
    }

    private var weight: Font.Weight {
        switch node.string("style") {
        case "heading", "title": .bold
        case "strong": .semibold
        default: .regular
        }
    }

    private var color: Color {
        if let tone = Color.tone(node.string("tone")) { return tone }
        return !facts && ["muted", "caption"].contains(node.string("style")) ? Color.captionInk : .primary
    }

    var body: some View {
        Text(AttributedString(node.string("text") ?? "").monoHashes(style))
            .font(.system(style, weight: weight))
            .foregroundStyle(color)
            .lineLimit(node.props["lines"]?.numberValue.flatMap { Int(exactly: $0) })
            .truncationMode(.tail)
            .fixedSize(horizontal: false, vertical: true)
            .textSelection(.enabled)
    }
}

struct FlushButtonLabel: View {
    let label: String
    var icon: String?

    var body: some View {
        HStack(spacing: FlushStack.iconGap) {
            if let icon {
                Image(systemName: icon)
                    .font(.footnote.weight(.semibold))
                    .frame(width: FlushStack.icon)
            }
            Text(label)
                .lineLimit(1)
        }
        .font(.body)
        .foregroundStyle(.tint)
        .frame(minHeight: 44)
        .contentShape(.rect)
    }
}
