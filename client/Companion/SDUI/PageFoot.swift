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
                .environment(\.compactActions, !spread && context.slot == "factory.main")
                .comboShortcut(takesKeys ? node.string("shortcut") : nil)
        }
    }
}

struct PageActionBar<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        VStack(spacing: 0) {
            Divider()
            content
                .padding(.horizontal, 16)
                .padding(.vertical, 12)
                .frame(maxWidth: .infinity)
        }
        .background(Color.ground)
        .dynamicTypeSize(...DynamicTypeSize.accessibility1)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("page.actions")
    }
}

struct FloatingPost: View {
    let form: SDUINode
    let context: SDUIContext

    private static let lines = 6

    @State private var state = SDUIFormState()
    @FocusState private var focused: Bool
    @Environment(SDUISends.self) private var sends: SDUISends?
    @Environment(AppNavigation.self) private var navigation: AppNavigation?

    private var field: SDUINode? { Self.find("textField", in: form) }
    private var button: SDUINode? { Self.find("button", in: form) }
    private var label: String { form.props["folded"]?["label"]?.stringValue ?? field?.string("placeholder") ?? "" }
    private var note: String? { form.props["folded"]?["note"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
    private var text: String { field?.id.flatMap { state.values[$0]?.stringValue } ?? "" }
    private var ids: [String] { [form.id, button?.id].compactMap(\.self) }
    private var sending: Bool { sends?.node.map(ids.contains) == true }
    private var steppedAside: Bool { navigation?.typing == true && !focused }
    private var ready: Bool { button?.bool("disabled") != true && !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !sending && field?.overLimit(text) == nil }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let note, focused || !text.isEmpty {
                Text(note)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.top, 12)
                    .padding(.trailing, text.isEmpty ? 0 : 14)
                    .accessibilityIdentifier("page.post.note")
            }
            HStack(alignment: .bottom, spacing: 8) {
                TextField(label, text: Binding(get: { text }, set: write), axis: .vertical)
                    .lineLimit(1...Self.lines)
                    .focused($focused)
                    .padding(.vertical, 12)
                    .accessibilityLabel(label)
                    .accessibilityHint(note ?? "")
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
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity)
        .frame(height: steppedAside ? 0 : nil)
        .opacity(steppedAside ? 0 : 1)
        .allowsHitTesting(!steppedAside)
        .accessibilityHidden(steppedAside)
        .onChange(of: form, initial: true) { state.update(form, context: context) }
        .onChange(of: field?.string("value"), initial: true) { _, value in
            if let id = field?.id { state.values[id] = .string(value ?? "") }
        }
        .onChange(of: sends?.answered) { _, answered in
            guard answered?.first.map(ids.contains) == true else { return }
            state.clear()
            focused = false
        }
        .holdsScreen(when: UIForm.holds(.string(text)))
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

    private static func find(_ type: String, in node: SDUINode) -> SDUINode? {
        node.type == type ? node : node.children.lazy.compactMap { find(type, in: $0) }.first
    }
}
