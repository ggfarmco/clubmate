import SwiftUI

import CompanionKit

struct ResultPage: Equatable {
    static let show = "Show Transcript"
    static let hide = "Hide Transcript"

    let key: String
    let open: @MainActor (Bool) -> Void

    static func == (a: Self, b: Self) -> Bool {
        a.key == b.key
    }
}

extension EnvironmentValues {
    @Entry var resultPage: ResultPage?
}

struct ResultPageView: View {
    let result: SessionResult
    let keys: Bool
    @Environment(\.resultPage) private var page

    var body: some View {
        VStack(alignment: .leading, spacing: 9) {
            Button { page?.open(true) } label: {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    FlushButtonLabel(label: "Show transcript", icon: "chevron.right")
                    Group {
                        Text(result.turns == 1 ? "1 turn" : "\(result.turns) turns")
                        if keys { Text("⌥⌘R") }
                    }
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
                }
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("result.show")
            ResultNodes(result: result)
        }
        .padding(.top, -8)
    }
}

struct ResultPageFoot: View {
    let result: SessionResult

    var body: some View {
        VStack(alignment: .leading, spacing: 15) {
            ResultNode(node: result.earlier)
            ResultNode(node: result.shots)
        }
        .padding(.top, 5)
    }
}

struct ResultRow: View {
    let result: SessionResult
    @Environment(\.resultPage) private var page

    var body: some View {
        VStack(alignment: .leading, spacing: 15) {
            HStack {
                Text("Result")
                    .font(.body.weight(.semibold))
                Spacer(minLength: 8)
                if result.foldable {
                    Button { page?.open(false) } label: { FlushButtonLabel(label: "Hide transcript") }
                        .buttonStyle(.plain)
                        .accessibilityIdentifier("result.hide")
                }
            }
            .frame(minHeight: 44)
            .padding(.bottom, -6)
            ResultNodes(result: result)
            ResultNode(node: result.shots)
        }
        .padding(.top, 8)
    }
}

struct ResultLineRow: View {
    let line: SessionResult.Line
    @Fold private var expanded: Bool

    init(line: SessionResult.Line, key: String) {
        self.line = line
        _expanded = Fold(key)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Button {
                Motion.disclose { expanded.toggle() }
            } label: {
                HStack(spacing: FlushStack.iconGap) {
                    Image(systemName: "chevron.right")
                        .font(.footnote.weight(.semibold))
                        .rotationEffect(.degrees(expanded ? 90 : 0))
                        .frame(width: FlushStack.icon)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(AttributedString(line.caption).monoHashes(.footnote))
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                        Text(line.subject)
                            .font(.callout)
                            .lineLimit(3)
                    }
                    .multilineTextAlignment(.leading)
                }
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("result.line")
            .accessibilityHint(expanded ? "Hides the result" : "Shows the result")
            if expanded {
                ResultNode(node: line.node)
                ResultNode(node: line.shots)
            }
        }
    }
}

private struct ResultNodes: View {
    let result: SessionResult
    @Fold private var more: Bool

    init(result: SessionResult) {
        self.result = result
        _more = Fold("result/\(result.turn)/more")
    }

    var body: some View {
        ResultNode(node: more ? result.full ?? result.node : result.node) { more = true }
    }
}

private struct ResultNode: View {
    let node: SDUINode?
    var showMore: @MainActor () -> Void = {}
    @Environment(\.resultPage) private var page

    var body: some View {
        if let node {
            SDUINodeView(node: node, context: SDUIContext(slot: "", send: { _, action, _ in
                switch action {
                case "resultMore": showMore()
                case "resultShow": page?.open(true)
                default: break
                }
            }, open: { _ in }))
            .environment(\.sduiInset, 0)
            .environment(\.sduiInScroll, true)
        }
    }
}
