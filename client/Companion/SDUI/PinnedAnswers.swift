import SwiftUI

import ClubmateShared
import CompanionKit

/// The height that a request card over the message field can have.
struct DockRoom: Equatable {
    /// The card takes no more than this when its text does not need it.
    var wish: CGFloat
    /// All that is free beside the other rows, so that the answers stay in view over the keyboard.
    var most: CGFloat
    /// All that is free when the other rows go out of view: the answers come before a queued message.
    var whole: CGFloat

    /// The space between the text and the answers.
    static let gap: CGFloat = 12
    /// Under this height the text shows no whole line at the largest size.
    private static let floor: CGFloat = 64

    /// The height for the text of a card, or nil when so little is left that the whole card scrolls. `least` is wanted
    /// before the chat over the card shows. `start` is the part of the text that must be in view over the answers.
    func text(foot: CGFloat, around: CGFloat, least: CGFloat, start: CGFloat?) -> CGFloat? {
        guard let free = [most, whole].first(where: { $0 - foot - around >= start ?? min(least, Self.floor) }) else { return nil }
        return min(free - foot - around, max(wish - foot - around, least))
    }

    /// If this foot leaves a line of text and the other rows in view. `text` is the part that must be read before an answer.
    func fits(foot: CGFloat, around: CGFloat, text: CGFloat?) -> Bool { most - foot - around >= max(Self.floor, text ?? 0) }
}

extension EnvironmentValues {
    /// Only for the request card over the message field. Nil draws a card at its full height.
    @Entry var dockRoom: DockRoom?
    /// Ask in a doc of the question around a card. The card draws it beside its answers.
    @Entry var askInDoc: AskInDoc?
    /// The field in the text of a request card says that the user types in it, so it stays in view.
    @Entry var holdsField: ((String?) -> Void)?
}

/// The text of a request card scrolls, and the row with the answers under it stays in view.
struct PinnedAnswers<Text: View, Foot: View>: View {
    private let gap = DockRoom.gap
    private let edge: CGFloat = 24

    /// The padding of the card around both parts.
    let around: CGFloat
    /// At the accessibility sizes this much of the text shows over the answers, or the whole card scrolls.
    var start: CGFloat?
    /// This much of the text must be read before an answer. When it does not fit over the answers, the foot says so.
    var whole: CGFloat?
    @ViewBuilder let text: Text
    /// The argument: a part of `whole` is out of view.
    @ViewBuilder let foot: (Bool) -> Foot

    @Environment(\.dockRoom) private var room
    @Environment(\.dynamicTypeSize) private var typeSize
    @ScaledMetric(relativeTo: .body) private var least: CGFloat = 96
    @State private var textHeight: CGFloat?
    @State private var footHeight: CGFloat = 0
    /// The height of the foot with and without the words about the part out of view. Both are measured while they are not
    /// on the screen: a choice by the height of the foot that shows would change that height, and the app would hang.
    @State private var footHeights: [Bool: CGFloat] = [:]
    @State private var continues = false
    @State private var field: String?

    private struct Place: Equatable {
        let field: String?
        let text: CGFloat?
        let view: CGFloat?
    }

    /// The soft edge must not cover the part that has to be read.
    private var needed: CGFloat? {
        guard typeSize.isAccessibilitySize, let start else { return nil }
        return min(start + edge, textHeight ?? .infinity)
    }

    private func cap(_ room: DockRoom, foot: CGFloat) -> CGFloat? {
        room.text(foot: foot, around: around + gap, least: max(min(least, textHeight ?? least), needed ?? 0), start: needed)
    }

    private func isCut(_ room: DockRoom) -> Bool {
        guard let whole, let textHeight, let bare = footHeights[false], let worded = footHeights[true],
              let free = cap(room, foot: bare), cap(room, foot: worded) != nil else { return false }
        return whole > free - (textHeight > free + 1 ? edge : 0) + 1
    }

    var body: some View {
        if let room {
            let isCut = isCut(room)
            let cap = cap(room, foot: footHeight)
            VStack(alignment: .leading, spacing: gap) {
                ScrollViewReader { proxy in
                    ScrollView {
                        text
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { textHeight = $0 }
                            .environment(\.holdsField) { field = $0 }
                    }
                    .onChange(of: Place(field: field, text: textHeight, view: cap)) { _, place in
                        if let field = place.field { proxy.scrollTo(field, anchor: .bottom) }
                    }
                }
                .frame(height: textHeight.map { min($0, cap ?? $0) })
                .scrollBounceBehavior(.basedOnSize)
                .scrollDisabled(cap == nil)
                .onScrollGeometryChange(for: Bool.self) {
                    $0.contentOffset.y + $0.containerSize.height < $0.contentSize.height - 1
                } action: { continues = $1 }
                .mask {
                    VStack(spacing: 0) {
                        Color.black
                        LinearGradient(colors: [.black, .black.opacity(continues && field == nil ? 0 : 1)], startPoint: .top, endPoint: .bottom)
                            .frame(height: edge)
                    }
                }
                foot(isCut)
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { footHeight = $0 }
                    .background(alignment: .top) {
                        if whole != nil {
                            ForEach([false, true], id: \.self) { words in
                                foot(words)
                                    .fixedSize(horizontal: false, vertical: true)
                                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { footHeights[words] = $0 }
                            }
                            .hidden()
                            .accessibilityHidden(true)
                        }
                    }
            }
        } else {
            VStack(alignment: .leading, spacing: gap) {
                text
                foot(false)
            }
        }
    }
}

struct AskInDoc {
    let action: FormHeaderAction
    let form: SDUINode
}

struct AskInDocButton: View {
    let ask: AskInDoc
    var iconOnly = false
    let context: SDUIContext
    @Environment(\.sduiForm) private var form
    @Environment(\.chatSeat) private var seat

    private var off: Bool { seat.map { $0.drawn?.acting != nil || $0.screens.computer.line == nil } ?? false }

    var body: some View {
        let action = ask.action
        Button {
            let answers = form?.collected ?? .object([:])
            context.run { await $0.fire(ask.form, .named(action.action, answers)) }
        } label: {
            SDUIButtonLabel(label: action.label, icon: action.glyph, variant: "ghost", iconOnly: iconOnly, loading: nil)
        }
        .buttonStyle(.plain)
        .comboShortcut(action.key)
        .disabled(off)
        .opacity(off ? 0.5 : 1)
        .accessibilityLabel(action.label)
        .accessibilityHint(action.tooltip(answered: FormHeaderAction.answered(in: ask.form, values: form?.values ?? [:])))
        .accessibilityIdentifier(action.id)
    }
}

/// The answers of a question: Ask in a doc at the left, Skip and Send at the right.
struct QuestionFoot: View {
    let row: SDUINode
    let context: SDUIContext
    @Environment(\.askInDoc) private var ask
    @Environment(\.chatSeat) private var seat

    private var hints: [SDUIChild] { row.identifiedChildren.filter { $0.node.type == "text" } }
    private var buttons: [SDUIChild] { row.identifiedChildren.filter { $0.node.type != "text" } }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let seat, seat.screens.computer.line == nil {
                Text("Connect to send answers.").font(.footnote).foregroundStyle(Color.captionInk)
            }
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 8) {
                    asking(iconOnly: false)
                    Spacer(minLength: 8)
                    drawn(hints)
                    drawn(buttons)
                }
                under(iconOnly: false)
                under(iconOnly: true)
                FlowLayout(spacing: 8, centred: true) {
                    drawn(hints)
                    asking(iconOnly: true)
                    drawn(buttons)
                }
            }
        }
        .environment(\.sduiInset, 0)
    }

    private func under(iconOnly: Bool) -> some View {
        VStack(alignment: .trailing, spacing: 6) {
            drawn(hints)
            HStack(spacing: 8) {
                asking(iconOnly: iconOnly)
                Spacer(minLength: 8)
                drawn(buttons)
            }
        }
    }

    @ViewBuilder private func asking(iconOnly: Bool) -> some View {
        if let ask { AskInDocButton(ask: ask, iconOnly: iconOnly, context: context) }
    }

    private func drawn(_ children: [SDUIChild]) -> some View {
        ForEach(children) { SDUINodeView(node: $0.node, context: context) }
    }
}
