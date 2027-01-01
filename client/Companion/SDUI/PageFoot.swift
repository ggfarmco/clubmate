import SwiftUI

import CompanionKit

extension SDUINode {
    private var onlyButtons: Bool {
        type == "button" || type == "stack" && !children.isEmpty && children.allSatisfy(\.onlyButtons)
    }

    private var flatButtons: [SDUINode] {
        type == "button" ? [self] : children.flatMap(\.flatButtons)
    }

    var footSplit: (rest: [SDUINode], buttons: [SDUINode]) {
        let end = children.lastIndex { !$0.onlyButtons }.map { $0 + 1 } ?? 0
        return (Array(children[..<end]), children[end...].flatMap(\.flatButtons))
    }
}

struct ActionRow: View {
    let buttons: [SDUINode]
    let context: SDUIContext
    let spread: Bool

    @Environment(\.dynamicTypeSize) private var size
    @Environment(DecisionDesk.self) private var desk: DecisionDesk?

    private var takesKeys: Bool { desk == nil }

    private var main: [SDUINode] { buttons.filter { $0.string("variant") == "primary" } }
    private var rest: [SDUINode] { buttons.filter { $0.string("variant") != "primary" } }

    var body: some View {
        if spread {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 10) {
                    each(rest)
                    Spacer(minLength: 10)
                    each(main)
                }
                VStack(spacing: 10) {
                    HStack(spacing: 10) {
                        each(rest)
                        Spacer(minLength: 0)
                    }
                    HStack(spacing: 10) {
                        Spacer(minLength: 0)
                        each(main)
                    }
                }
                column
            }
        } else if size.isAccessibilitySize {
            column
        } else {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 10) {
                    each(rest)
                    each(main).environment(\.sduiWideButtons, true)
                }
                VStack(spacing: 10) {
                    each(main)
                    HStack(spacing: 10) { each(rest) }
                }
                .environment(\.sduiWideButtons, true)
                VStack(spacing: 10) {
                    HStack(spacing: 10) {
                        each(Array(rest.prefix(1)))
                        each(main).environment(\.sduiWideButtons, true)
                    }
                    HStack(spacing: 10) { each(Array(rest.dropFirst())) }
                        .environment(\.sduiWideButtons, true)
                }
                column
            }
        }
    }

    private var column: some View {
        VStack(spacing: 10) {
            each(main)
            each(rest)
        }
        .environment(\.sduiWideButtons, true)
    }

    private func each(_ buttons: [SDUINode]) -> some View {
        ForEach(Array(buttons.enumerated()), id: \.offset) { _, node in
            SDUINodeView(node: node, context: context)
                .environment(\.compactActions, !spread && context.layout == .card)
                .comboShortcut(takesKeys ? node.string("shortcut") : nil)
        }
    }
}

extension EnvironmentValues {
    @Entry var glassButtons = false
}

extension View {
    /// What stands at the bottom of a page and has no ground of its own: the page goes on under it to the end of the screen,
    /// the system blurs it there, and the buttons are glass.
    func glassFoot(@ViewBuilder _ foot: () -> some View) -> some View {
        safeAreaBar(edge: .bottom, spacing: 0) { foot().environment(\.glassButtons, true) }
            .scrollEdgeEffectStyle(.soft, for: .bottom)
    }
}

/// A foot with words in it is one glass card: words with no ground would stand on the text of the page.
/// The glass turns on and off in place, so a field in the foot keeps the keyboard.
struct FootCard: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View {
        content
            .environment(\.glassButtons, !on)
            .glassEffect(on ? .regular.tint(Color.surface1.opacity(0.85)) : .identity, in: .rect(cornerRadius: 28))
            .padding(.horizontal, on ? 8 : 0)
            .padding(.bottom, on ? 8 : 0)
    }
}

struct PageActionBar<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        content
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .frame(maxWidth: .infinity)
            .dynamicTypeSize(...DynamicTypeSize.accessibility1)
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("page.actions")
    }
}

struct FloatingPost: View {
    let form: SDUINode
    let context: SDUIContext
    /// The field stands between other rows of the page, not over them.
    var inline = false

    private static let maxLines = 6

    private struct Line: Hashable {
        let text: String
        let tone: String?
    }

    @State private var state = SDUIFormState()
    @State private var mention = MentionPick()
    @State private var selection: TextSelection?
    @FocusState private var focused: Bool
    @Environment(SDUISends.self) private var sends: SDUISends?
    @Environment(AppNavigation.self) private var navigation: AppNavigation?

    private var field: SDUINode? { Self.find("textField", in: form) }
    private var button: SDUINode? { Self.find("button", in: form) }
    private var label: String { form.props["folded"]?["label"]?.stringValue ?? field?.string("placeholder") ?? "" }
    private var note: String? { form.props["folded"]?["note"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
    /// The form says who gets the text, and its lines change with the names in it. An older plugin sends one note for all.
    private var lines: [Line] {
        let own = form.children.flatMap(Self.texts)
        return own.isEmpty ? note.map { [Line(text: $0, tone: nil)] } ?? [] : own
    }
    private var text: String { field?.id.flatMap { state.values[$0]?.stringValue } ?? "" }
    private var ids: [String] { [form.id, button?.id].compactMap(\.self) }
    private var sending: Bool { sends?.node.map(ids.contains) == true }
    private var steppedAside: Bool { !inline && navigation?.typing == true && !focused }
    private var ready: Bool { button?.bool("disabled") != true && !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !sending && field?.overLimit(text) == nil }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if focused, let list = mention.list {
                MentionListView(list: list, cursor: mention.cursor, take: typing.take)
                    .padding(.top, 12)
                    .padding(.trailing, 14)
            }
            if !lines.isEmpty, focused || !text.isEmpty {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(lines, id: \.self) { line in
                        Text(line.text)
                            .foregroundStyle(Color.tone(line.tone) ?? Color.captionInk)
                    }
                }
                .font(.footnote)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, 12)
                .padding(.trailing, text.isEmpty ? 0 : 14)
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("page.post.note")
            }
            HStack(alignment: .bottom, spacing: 8) {
                TextField(label, text: Binding(get: { text }, set: typing.typed), selection: $selection, axis: .vertical)
                    .lineLimit(1...Self.maxLines)
                    .focused($focused)
                    .mentionKeys(typing)
                    .padding(.vertical, 12)
                    .accessibilityLabel(label)
                    .accessibilityHint(lines.map(\.text).joined(separator: " "))
                    .accessibilityIdentifier("page.post")
                if !text.isEmpty {
                    Button(action: send) {
                        Image(systemName: "arrow.up.circle.fill")
                            .font(.title)
                            .foregroundStyle(ready ? Color.accent : Color.faint)
                            .frame(width: 44, height: 44)
                            .contentShape(.rect)
                    }
                    .buttonStyle(.plain)
                    .disabled(!ready)
                    .accessibilityLabel(button?.string("label") ?? "Post")
                    .accessibilityIdentifier("page.post.send")
                }
            }
        }
        .padding(.leading, 18)
        .padding(.trailing, text.isEmpty ? 18 : 4)
        .glassEffect(.regular.tint(Color.surface1.opacity(0.85)).interactive(), in: .rect(cornerRadius: 24))
        .overlay { RoundedRectangle(cornerRadius: 24).strokeBorder(Color.border, lineWidth: 1).allowsHitTesting(false) }
        .frame(maxWidth: PadLayout.measure)
        .padding(.horizontal, inline ? 0 : 16)
        .padding(.vertical, inline ? 0 : 8)
        .frame(maxWidth: .infinity)
        .frame(height: steppedAside ? 0 : nil)
        .opacity(steppedAside ? 0 : 1)
        .allowsHitTesting(!steppedAside)
        .accessibilityHidden(steppedAside)
        .onChange(of: form, initial: true) { state.update(form, context: context) }
        .onChange(of: field?.string("value"), initial: true) { _, value in
            if let id = field?.id { state.values[id] = .string(value ?? "") }
        }
        .onChange(of: focused) { _, now in if !now { mention = MentionPick() } }
        .onChange(of: sends?.answered) { _, answered in
            guard answered?.first.map(ids.contains) == true else { return }
            state.clear()
            focused = false
        }
        .holdsScreen(when: UIForm.holds(.string(text)))
    }

    private var typing: MentionTyping {
        MentionTyping(mentions: field?.mentions ?? [], text: text, pick: $mention, selection: $selection, show: write, write: write, focus: { focused = true })
    }

    private func write(_ text: String) {
        guard let id = field?.id else { return }
        state.values[id] = .string(text)
        context.draft?(id, .string(text))
        state.typed(id)
    }

    private func send() {
        guard ready, let button else { return }
        SDUIPress.run(button, context: context, form: state)
    }

    private static func texts(_ node: SDUINode) -> [Line] {
        if node.type == "text" { return node.string("text").map { [Line(text: $0, tone: node.string("tone"))] } ?? [] }
        return node.type == "stack" ? node.children.flatMap(texts) : []
    }

    private static func find(_ type: String, in node: SDUINode) -> SDUINode? {
        node.type == type ? node : node.children.lazy.compactMap { find(type, in: $0) }.first
    }
}
