import SwiftUI
import UIKit

import CompanionKit

@MainActor
enum SDUIPress {
    static func run(_ button: SDUINode, context: SDUIContext, form: SDUIFormState?) {
        if let copy = button.string("copy") {
            UIPasteboard.general.string = copy
        } else if let form, button.string("action") == nil {
            form.submit()
        } else if let form, button.bool("withForm") == true {
            context.run { await $0.fire(button, .submit(form.collected)) }
        } else {
            context.run { await $0.fire(button, .click) }
        }
    }
}

struct ButtonNode: View {
    let node: SDUINode
    let context: SDUIContext
    @State private var confirming = false
    @State private var pressed = 0
    @Environment(\.sduiForm) private var form
    @Environment(\.sduiInset) private var inset
    @Environment(\.sduiRowHeight) private var panelRows
    @Environment(\.sduiFlush) private var flush
    @Environment(\.sduiWideButtons) private var wide
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(DecisionDesk.self) private var desk: DecisionDesk?
    @Environment(SDUISends.self) private var sends: SDUISends?
    @Environment(\.sduiQuiet) private var quiet
    @Environment(\.glassButtons) private var glass

    private var hidden: Bool {
        node.string("showsWith").map { form?.values[$0] == nil } == true
    }

    private var partial: String? { node.string("action") == nil ? form?.sendLabel : nil }

    private var key: String? {
        guard !quiet, desk != nil, PadLayout.on(sizeClass) else { return nil }
        return (node.string("shortcut") ?? node.string("hint")).map { (KeyCombo($0)?.label ?? $0).textGlyphs }
    }

    private var sending: Bool { node.id != nil && desk?.sending == node.id }

    private var submitting: Bool { node.string("action") == nil && form?.id != nil && form?.id == sends?.node }

    private var loading: String? {
        if sending { return node.string("sending") }
        if let verb = node.string("loading"), !verb.isEmpty { return verb }
        if form != nil, node.string("action") == nil, form?.saving == true { return UIFormSave.verb }
        if submitting { return node.string("label") }
        return nil
    }

    private var disabled: Bool {
        desk?.sending != nil || submitting || node.bool("disabled") == true || node.string("loading")?.isEmpty == false || form?.unanswered == true && (node.string("action") == nil || node.bool("withForm") == true)
    }

    var body: some View {
        if node.string("clientAction") == nil, !hidden {
            if row, disabled {
                DecisionRow(node: node, marked: false)
            } else {
                button
            }
        }
    }

    /// The buttons of a question have only words, except the wide bar of a card on the iPad.
    private var iconed: Bool { desk == nil || context.layout == .card && PadLayout.on(sizeClass) }
    private var row: Bool { desk != nil && node.bool("fill") == true }
    private var plain: Bool { partial != nil || desk != nil && node.string("variant") == "ghost" || (desk != nil || quiet) && disabled && !busy }
    private var busy: Bool { sending || submitting }
    private var off: Bool {
        disabled && !busy && (glass || quiet && node.string("variant") == "primary")
    }

    private var button: some View {
        let label = partial ?? node.string("label") ?? ""
        return Button(action: tap) {
            if row {
                DecisionRow(node: node, marked: desk?.mark == node.id)
            } else if desk == nil, node.bool("fill") == true, let opens = node.string("detail"), !opens.isEmpty {
                SessionRow(name: label, icon: node.string("icon"), opens: opens)
                    .padding(.horizontal, panelRows == nil ? inset : 0)
            } else if flush, node.string("variant") == "ghost", node.bool("iconOnly") != true {
                FlushButtonLabel(label: label, icon: node.string("icon"))
            } else {
                SDUIButtonLabel(label: label, icon: iconed ? node.string("icon") : nil, variant: off ? "off" : plain ? "secondary" : node.string("variant"), iconOnly: node.bool("iconOnly") == true && node.string("icon") != nil, loading: loading, fill: node.bool("fill") == true || wide, key: key, detail: desk == nil ? nil : node.string("detail"))
            }
        }
        .onChange(of: desk?.pressed) { _, press in
            if let press, press.id == node.id, !disabled { tap() }
        }
        .modifier(PressStyle(glass: glass))
        .padding(.horizontal, panelRows == nil ? 0 : inset)
        .disabled(disabled && !busy)
        .allowsHitTesting(!busy)
        .opacity(disabled && !busy && !off ? 0.5 : 1)
        .accessibilityLabel(label)
        .sensoryFeedback(.success, trigger: pressed)
        .alert(node.confirmation() ?? "", isPresented: $confirming) {
            Button(node.confirmActionTitle(), role: node.string("variant") == "danger" ? .destructive : nil) { press() }
            Button("Cancel", role: .cancel) {}
        } message: {
            if let message = node.confirmMessage() { Text(message) }
        }
    }

    private func tap() {
        guard !busy else { return }
        if node.confirmation() != nil { confirming = true } else { press() }
    }

    private func press() {
        if node.string("copy") != nil { pressed += 1 }
        SDUIPress.run(node, context: context, form: form)
    }
}

extension EnvironmentValues {
    @Entry var compactActions = false
}

extension View {
    /// The ink of the words and the glyph on a `.glassProminent` button. The system draws them white on the accent.
    func prominentInk() -> some View { modifier(ProminentInk()) }
}

private struct ProminentInk: ViewModifier {
    @Environment(\.isEnabled) private var enabled

    func body(content: Content) -> some View {
        content
            .foregroundStyle(enabled ? AnyShapeStyle(Color.onAccent) : AnyShapeStyle(.secondary))
            .tint(enabled ? Color.onAccent : Color.captionInk)
    }
}

struct SDUIButtonLabel: View {
    @Environment(\.compactActions) private var compact
    @Environment(\.glassButtons) private var glass
    let label: String
    let icon: String?
    let variant: String?
    let iconOnly: Bool
    let loading: String?
    var fill = false
    var key: String?
    var detail: String?
    @Environment(\.dynamicTypeSize) private var typeSize

    private static let leaving = "arrow.up.right"

    /// A link that leaves the page: its arrow stands after the words.
    private var leaves: Bool { variant == "ghost" && icon == Self.leaving }

    private var foreground: Color {
        switch variant {
        case _ where leaves: .accent
        case "primary": .onAccent
        case "danger": .dangerInk
        case "off": .captionInk
        default: .primary
        }
    }

    private var background: Color {
        switch variant {
        case "primary": .accentColor
        case "secondary", "danger": .surface2
        case "off": .chipFill
        default: glass ? .surface2 : .clear
        }
    }

    var body: some View {
        if iconOnly, let icon {
            Image(systemName: icon)
                .font(.body.weight(.semibold))
                .foregroundStyle(foreground)
                .frame(width: 44, height: 44)
                .modifier(ButtonGround(fill: variant == nil || variant == "ghost" ? .surface2 : background, tinted: variant == "primary", shape: AnyShape(.circle)))
                .contentShape(.circle)
        } else {
            HStack(spacing: 6) {
                if loading != nil {
                    ProgressView().controlSize(.small)
                } else if let icon, !leaves {
                    Image(systemName: icon)
                }
                if let detail {
                    VStack(spacing: 0) {
                        Text(loading ?? label)
                            .lineLimit(1)
                        Text(detail)
                            .font(.caption)
                            .opacity(0.8)
                            .lineLimit(1)
                            .minimumScaleFactor(0.8)
                    }
                } else {
                    Text(loading ?? label)
                        .lineLimit(typeSize.isAccessibilitySize ? 2 : 1)
                        .minimumScaleFactor(compact ? 0.9 : 1)
                }
                if leaves { Image(systemName: Self.leaving).font(.subheadline) }
                if let key {
                    Text(key)
                        .font(.footnote)
                        .opacity(0.7)
                }
            }
            .font(variant == "primary" ? .headline : .body.weight(.medium))
            .foregroundStyle(foreground)
            .padding(.horizontal, background == .clear ? 4 : compact ? 12 : 18)
            .padding(.vertical, detail == nil ? 0 : 6)
            .frame(maxWidth: fill ? .infinity : nil, minHeight: 44)
            .modifier(ButtonGround(fill: background, tinted: variant == "primary", shape: shape))
            .contentShape(shape)
        }
    }

    private var shape: AnyShape {
        typeSize.isAccessibilitySize ? AnyShape(.rect(cornerRadius: 22)) : AnyShape(.capsule)
    }
}

/// The plain style makes a button that is off see-through, and on glass the text of the page would show in its label.
private struct PressStyle: ViewModifier {
    let glass: Bool

    private struct Steady: ButtonStyle {
        func makeBody(configuration: Configuration) -> some View { configuration.label }
    }

    func body(content: Content) -> some View {
        if glass { content.buttonStyle(Steady()) } else { content.buttonStyle(.plain) }
    }
}

private struct ButtonGround: ViewModifier {
    let fill: Color
    var tinted = false
    let shape: AnyShape
    @Environment(\.glassButtons) private var glass

    func body(content: Content) -> some View {
        if glass {
            content.glassEffect(.regular.tint(tinted ? fill : .surface1.opacity(0.7)).interactive(), in: shape)
        } else {
            content.background(fill, in: shape)
        }
    }
}

@MainActor
@Observable
final class SDUILiveFocus {
    var target: String?
    var focused = false
    @ObservationIgnored var field = CGRect.null
    @ObservationIgnored var editor: UUID?
    /// A field grew over the keyboard: the page scrolls it into view.
    var grew = 0
    private(set) var dismissals = 0

    func dismiss(at point: CGPoint) {
        if focused, !field.contains(point) { dismissals += 1 }
    }
}

private struct DismissesLiveField: ViewModifier {
    @Environment(SDUILiveFocus.self) private var focus: SDUILiveFocus?

    func body(content: Content) -> some View {
        content.gesture(LiveFieldTap(focus: focus))
    }
}

private struct LiveFieldTap: UIGestureRecognizerRepresentable {
    let focus: SDUILiveFocus?

    final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith otherGestureRecognizer: UIGestureRecognizer) -> Bool {
            true
        }
    }

    func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator {
        Coordinator()
    }

    func makeUIGestureRecognizer(context: Context) -> UITapGestureRecognizer {
        let tap = UITapGestureRecognizer()
        tap.cancelsTouchesInView = false
        tap.delaysTouchesEnded = false
        tap.delegate = context.coordinator
        return tap
    }

    func handleUIGestureRecognizerAction(_ recognizer: UITapGestureRecognizer, context: Context) {
        guard recognizer.state == .ended else { return }
        focus?.dismiss(at: recognizer.location(in: nil))
    }
}

extension View {
    func dismissesLiveField() -> some View {
        modifier(DismissesLiveField())
    }
}

/// A live field sends its text when the typing stops.
@MainActor
final class LiveSender {
    private var pending: Task<Void, Never>?

    func typed(_ value: String, _ node: SDUINode, _ context: SDUIContext, now: Bool = false) {
        pending?.cancel()
        pending = Task {
            if !now { try? await Task.sleep(for: .milliseconds(250)) }
            guard !Task.isCancelled else { return }
            await context.fire(node, .submit(.string(value)))
        }
    }

    func cancel() { pending?.cancel() }
}

/// The field of the header as the system search of the page.
struct PageSearch: ViewModifier {
    let node: SDUINode?
    let context: SDUIContext
    @State private var text = ""
    @State private var sender = LiveSender()
    @FocusState private var focused: Bool

    func body(content: Content) -> some View {
        if let node {
            content
                .searchable(text: Binding(get: { text }, set: { value in
                    guard value != text else { return }
                    text = value
                    sender.typed(value, node, context, now: value.isEmpty)
                }), placement: .navigationBarDrawer(displayMode: .always), prompt: node.string("search") ?? "")
                .searchFocused($focused)
                .onChange(of: node.string("value"), initial: true) { _, value in
                    if !focused { text = value ?? "" }
                }
        } else {
            content
        }
    }
}

struct TextFieldNode: View {
    let node: SDUINode
    let context: SDUIContext
    @State private var text = ""
    @State private var sender = LiveSender()
    @State private var mention = MentionPick()
    @State private var selection: TextSelection?
    @FocusState private var focused: Bool
    @State private var anchor = UUID()
    @Environment(SDUILiveFocus.self) private var liveFocus: SDUILiveFocus?
    @Environment(\.sduiForm) private var form
    @Environment(\.sduiFormRow) private var formRow
    @Environment(\.sduiInset) private var inset
    @Environment(DecisionDesk.self) private var desk: DecisionDesk?
    @Environment(\.firstField) private var firstField
    @Environment(\.dynamicTypeSize) private var fieldSize

    /// The page scrolls the whole row of the field above the keyboard, not only its text.
    private static let revealMargin = 16.0

    private var live: Bool { form == nil && node.bool("live") == true }

    private var mentions: [SDUIMention] { node.bool("secure") == true ? [] : node.mentions }

    private var lines: Int? {
        node.props["lines"]?.numberValue.flatMap { Int(exactly: $0) }.flatMap { $0 >= 2 ? min($0, 50) : nil }
    }

    private var error: String? {
        node.overLimit(text) ?? node.string("error").flatMap { $0.isEmpty ? nil : $0 }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if focused, let list = mention.list {
                MentionListView(list: list, cursor: mention.cursor, take: typing.take)
            }
            field
                .disabled(node.bool("disabled") == true)
                .focused($focused)
                .onGeometryChange(for: CGRect.self, of: { $0.frame(in: .global) }) { frame in
                    if live { liveFocus?.field = frame }
                }
                .onSubmit(submit)
                .mentionKeys(typing)
                .padding(.horizontal, formRow ? 0 : 14)
                .padding(.vertical, formRow ? 4 : 10)
                .frame(minHeight: formRow ? 32 : 44)
                .background {
                    if !formRow { RoundedRectangle(cornerRadius: 12).fill(desk?.page == true ? Color.surface1 : Color.surface2) }
                }
                .overlay {
                    if error != nil, !formRow {
                        RoundedRectangle(cornerRadius: 12).strokeBorder(Color.danger, lineWidth: 1)
                    } else if desk != nil, focused, !formRow {
                        RoundedRectangle(cornerRadius: 12).strokeBorder(Color.accentColor, lineWidth: 1)
                    }
                }
                .background { Color.clear.id(anchor).padding(.vertical, -Self.revealMargin) }
            if let error {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(Color.dangerInk)
            }
        }
        .padding(.horizontal, inset)
        .onChange(of: liveFocus?.target, initial: true) { _, target in
            guard let target, target == node.id else { return }
            liveFocus?.target = nil
            focused = true
        }
        .onChange(of: desk?.asksFocus) { _, ask in
            if let ask, ask.id == node.id { focused = ask.on }
        }
        .task { if let firstField, firstField == node.id, text.isEmpty { focused = true } }
        .onChange(of: focused) { _, now in
            if now { liveFocus?.editor = anchor }
            else if liveFocus?.editor == anchor { liveFocus?.editor = nil }
            desk?.typing(node.id, now)
            if !now {
                form?.flush()
                mention = MentionPick()
            }
            if live { liveFocus?.focused = now }
        }
        .onChange(of: mention.list == nil) { _, closed in
            if !closed { liveFocus?.grew += 1 }
        }
        .onChange(of: error) { _, now in
            if now != nil, focused { liveFocus?.grew += 1 }
        }
        .onChange(of: liveFocus?.dismissals) {
            if live { focused = false }
        }
        .onChange(of: node.string("value"), initial: true) { _, value in
            if form?.autosave == true || live, focused { return }
            text = form?.draft(node.id) ?? value ?? ""
            if let id = node.id { form?.hold.check(id, text, in: node) }
        }
        .onChange(of: text, initial: true) { _, value in
            if let id = node.id { form?.hold.check(id, value, in: node) }
            guard let id = node.id, form?.draft(id) == nil else { return }
            form?.values[id] = .string(value)
        }
    }

    @ViewBuilder
    private var field: some View {
        let placeholder = node.string("placeholder") ?? ""
        if node.bool("secure") == true {
            SecureField(placeholder, text: typed)
        } else if let lines {
            let wrapHint = fieldSize.isAccessibilitySize && !placeholder.isEmpty
            ZStack(alignment: .topLeading) {
                if wrapHint && text.isEmpty {
                    Text(placeholder)
                        .foregroundStyle(Color.captionInk)
                        .fixedSize(horizontal: false, vertical: true)
                        .allowsHitTesting(false)
                        .accessibilityHidden(true)
                }
                TextField(placeholder, text: typed, selection: mentions.isEmpty ? .constant(nil) : $selection, prompt: wrapHint ? Text("") : nil, axis: .vertical)
                    .lineLimit(2...lines)
                    .accessibilityLabel(Text(placeholder), isEnabled: wrapHint)
            }
            // An empty field of several lines has no baseline of its own, and the label beside it would jump at the first letter.
            .alignmentGuide(.firstTextBaseline) { _ in
                UIFont.preferredFont(forTextStyle: .body, compatibleWith: UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(fieldSize))).ascender
            }
        } else {
            // An empty field is as high as its hint, so a long hint is read whole; a tap under its first line focuses the editor.
            let shown = text.isEmpty && !placeholder.isEmpty
            ZStack(alignment: .topLeading) {
                TextField(placeholder, text: typed, selection: mentions.isEmpty ? .constant(nil) : $selection, prompt: shown ? Text("") : nil)
                    .accessibilityLabel(Text(placeholder), isEnabled: shown)
                if shown {
                    Text(placeholder)
                        .foregroundStyle(Color.hint)
                        .wholeText()
                        .allowsHitTesting(false)
                        .accessibilityHidden(true)
                }
            }
            .background { Color.clear.contentShape(.rect).onTapGesture { focused = true } }
        }
    }

    private var typing: MentionTyping {
        MentionTyping(mentions: mentions, text: text, pick: $mention, selection: $selection, show: { text = $0 }, write: write, focus: { focused = true })
    }

    private var typed: Binding<String> { Binding(get: { text }, set: typing.typed) }

    private func write(_ value: String) {
        text = value
        if let id = node.id, let form {
            form.values[id] = .string(value)
            context.draft?(id, .string(value))
        }
        form?.typed(node.id)
        if live { sender.typed(value, node, context) }
    }

    private func submit() {
        if let picked = mention.picked { return typing.returned(text, picked) }
        sender.cancel()
        if let form, node.string("action") == nil { return form.submit() }
        let value = text
        context.run { await $0.fire(node, .submit(.string(value))) }
    }
}

struct ToggleNode: View {
    let node: SDUINode
    let context: SDUIContext
    @State private var isOn = false
    @Environment(\.sduiForm) private var form
    @Environment(\.sduiInset) private var inset

    var body: some View {
        if let label = node.string("label"), !label.isEmpty {
            HStack(spacing: 12) {
                Text(label).frame(maxWidth: .infinity, alignment: .leading)
                control.accessibilityLabel(label)
            }
            .frame(minHeight: 44)
            .padding(.horizontal, inset)
        } else {
            control
        }
    }

    private var control: some View {
        Toggle("", isOn: Binding(get: { isOn }, set: change))
            .labelsHidden()
            .tint(Color.accent)
            .fixedSize()
            .disabled(node.bool("disabled") == true)
            .accessibilityIdentifier(node.id ?? "toggle")
            .onChange(of: node.bool("value"), initial: true) { _, value in
                isOn = value ?? false
            }
            .onChange(of: isOn, initial: true) { _, value in
                guard let id = node.id else { return }
                form?.values[id] = .bool(value)
            }
    }

    private func change(_ value: Bool) {
        isOn = value
        let form = form
        context.run { await $0.changed(node, .toggle(value), in: form) }
    }
}

extension EnvironmentValues {
    /// The form shows the picked values in the accent colour.
    @Entry var accentValues = false
}

struct SelectNode: View {
    let node: SDUINode
    let context: SDUIContext
    @State private var value = ""
    @Environment(\.sduiForm) private var form
    @Environment(\.sduiFormRow) private var formRow
    @Environment(\.sduiFilterRow) private var filterRow
    @Environment(\.sduiChipRow) private var chipRow
    @Environment(\.accentValues) private var accented
    @Environment(\.sduiInset) private var inset
    @Environment(\.dynamicTypeSize) private var typeSize

    private var options: [SDUIOption] { node.options() }

    var body: some View {
        let label = (chipRow ? options.first : options.first { $0.value == value })?.label ?? value
        VStack(alignment: .leading, spacing: 4) {
            if node.bool("inline") == true { choices } else { menu(label) }
            if let error = node.string("error"), !error.isEmpty {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(Color.dangerInk)
            }
        }
        .padding(.horizontal, inset)
        .onChange(of: node.string("value"), initial: true) { _, current in
            value = current ?? options.first?.value ?? ""
        }
        .onChange(of: value, initial: true) { _, current in
            guard let id = node.id else { return }
            form?.values[id] = .string(current)
        }
    }

    /// Segments do not grow with the text, so large text gets a row for each option.
    @ViewBuilder private var choices: some View {
        if typeSize >= .xxLarge {
            VStack(spacing: 0) {
                ForEach(options) { option in
                    if option.value != options.first?.value { Divider().padding(.leading, 16) }
                    Button { choose(option.value) } label: {
                        HStack(spacing: 8) {
                            Text(option.label)
                                .fontWeight(option.value == value ? .semibold : .regular)
                                .frame(maxWidth: .infinity, alignment: .leading)
                            Image(systemName: "checkmark")
                                .fontWeight(.semibold)
                                .foregroundStyle(Color.accent)
                                .opacity(option.value == value ? 1 : 0)
                        }
                        .padding(.horizontal, 16)
                        .padding(.vertical, 6)
                        .frame(minHeight: 44)
                        .contentShape(.rect)
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(option.value == value ? .isSelected : [])
                }
            }
            .background(Color.surface1, in: .rect(cornerRadius: 22))
        } else {
            Picker("", selection: Binding(get: { value }, set: choose)) {
                ForEach(options) { Text($0.label).tag($0.value) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .accessibilityIdentifier(node.id ?? "")
        }
    }

    private func menu(_ label: String) -> some View {
        Menu {
            Picker(selection: Binding(get: { value }, set: choose)) {
                ForEach(options.dropFirst(chipRow ? 1 : 0)) { option in
                    Text(option.label).tag(option.value)
                }
            } label: {
                EmptyView()
            }
        } label: {
            HStack(spacing: filterRow ? 5 : 6) {
                Text(label)
                    .multilineTextAlignment(.leading)
                    .wholeText()
                Image(systemName: filterRow ? "chevron.down" : "chevron.up.chevron.down")
                    .font(filterRow ? .caption2.weight(.bold) : .footnote.weight(.semibold))
            }
            .font(filterRow ? .footnote.weight(.semibold) : nil)
            .foregroundStyle(filterRow || accented ? Color.accent : .text)
            .padding(.horizontal, formRow ? 0 : filterRow ? 12 : 14)
            .padding(.vertical, 8)
            .frame(minHeight: 44)
            .background {
                if !formRow { Capsule().fill(filterRow ? Color.surface1 : .surface2).padding(.vertical, filterRow ? 4 : 0) }
            }
            .overlay {
                if node.string("error")?.isEmpty == false, !formRow { Capsule().strokeBorder(Color.danger, lineWidth: 1) }
            }
            .contentShape(.rect)
        }
        .disabled(node.bool("disabled") == true)
        .tint(.primary)
    }

    private func choose(_ option: String) {
        if !chipRow { value = option }
        let form = form
        context.run { await $0.changed(node, .change(option), in: form) }
    }
}
