import AppKit
import SwiftUI

import ClubmateKit

struct FilePicker {
    let pick: @MainActor (@escaping @MainActor (String) -> Void) -> Void
}

private struct FilePickerKey: EnvironmentKey {
    static let defaultValue: FilePicker? = nil
}

private struct ComposerFocusSlotKey: EnvironmentKey {
    static let defaultValue: String? = nil
}

extension EnvironmentValues {
    var filePicker: FilePicker? {
        get { self[FilePickerKey.self] }
        set { self[FilePickerKey.self] = newValue }
    }

    var composerFocusSlot: String? {
        get { self[ComposerFocusSlotKey.self] }
        set { self[ComposerFocusSlotKey.self] = newValue }
    }
}

@MainActor
private enum ComposerFocus {
    static var afterSend: String?

    static func session(of id: String?) -> String? {
        id.flatMap { $0.split(separator: "/", maxSplits: 1).first.map(String.init) }
    }
}

private struct DraftText: Equatable {
    let id: String?
    let text: String
}

struct ComposerNodeView: View {
    let node: SDUINode

    @State private var selection: TextSelection?
    @FocusState private var focused: Bool
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.filePicker) private var filePicker
    @Environment(\.theme) private var theme
    @Environment(\.composerDrafts) private var shared
    @Environment(\.composerFocusSlot) private var focusSlot
    @Environment(\.focusRouter) private var router
    @Environment(\.voice) private var voice
    @Environment(\.undoManager) private var undoManager
    @State private var local = ComposerDrafts()

    private var drafts: ComposerDrafts { shared ?? local }
    private var model: ComposerModel { drafts.model(for: node.id ?? "") }
    private var running: Bool { node.bool("running") == true }
    private var queues: Bool { running && node.bool("steers") != true }
    private var disabled: Bool { node.bool("disabled") == true }
    private var suggestion: String? { node.string("suggestion").flatMap { $0.isEmpty ? nil : $0 } }
    private var stepsOut: Bool { AgentsKeys.isAgents(slot: focusSlot) }
    private var pane: FocusedPane { .composer(running: running, queues: queues, steps: stepsOut) }

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            if !model.suggestions.isEmpty { suggestions }
            editor
        }
        .padding(.horizontal, theme.gutter * 2)
        .padding(.vertical, theme.gutter + theme.spacing.s)
        .overlay(alignment: .top) { theme.border.frame(height: 1) }
        .keyMonitor(active: focused && !disabled, claims: claim, handle: handle)
        .reportsFocus(pane, focused, slot: focusSlot)
        .onChange(of: node.composerCommands(), initial: true) { _, commands in model.commands = commands }
        .onChange(of: running, initial: true) { _, running in model.running = running }
        .onChange(of: (node.string("continue").map { !$0.isEmpty } ?? false) && node.attachments().isEmpty, initial: true) { _, continues in model.continues = continues }
        .onChange(of: disabled ? nil : suggestion, initial: true) { _, suggestion in model.prompt = suggestion }
        .onChange(of: node.composerDraft(), initial: true) { _, draft in
            guard let draft, model.apply(draft: draft.text, rev: draft.rev) else { return }
            undoManager?.removeAllActions()
            selection = TextSelection(insertionPoint: model.text.endIndex)
        }
        .onChange(of: focused, initial: true) { _, focused in drafts.focus(node.id ?? "", focused) }
        .onChange(of: DraftText(id: node.id, text: model.text)) { old, new in
            guard old.id == new.id, node.attachKinds().contains("file") else { return }
            let model = model
            let undoManager = undoManager
            Task { @MainActor in
                guard model.text == new.text else { return }
                let paths = model.takePastedImages(after: old.text)
                guard !paths.isEmpty else { return }
                undoManager?.removeAllActions()
                if let caret = model.caret { selection = TextSelection(insertionPoint: model.text.index(model.text.startIndex, offsetBy: caret)) }
                for path in paths { dispatch(node, .attachFile(path)) }
            }
        }
        .onChange(of: selection) { model.caret = caret.map { model.text.distance(from: model.text.startIndex, to: min($0, model.text.endIndex)) } }
        .onDisappear { drafts.focus(node.id ?? "", false) }
        .onChange(of: router?.pending, initial: true) { claim() }
        .onChange(of: node.id) { claim() }
        .onChange(of: node.id, initial: true) { drafts.shown(node.id ?? "") }
        .onAppear {
            guard let session = ComposerFocus.afterSend, session == ComposerFocus.session(of: node.id), !disabled else { return }
            ComposerFocus.afterSend = nil
            focused = true
        }
    }

    private func claim() {
        guard let focusSlot, router?.take(focusSlot, node: node.id) == true, !disabled else { return }
        focused = true
    }

    private var editor: some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            let attachments = node.attachments()
            if !attachments.isEmpty || contextLabel != nil {
                FlowLayout(spacing: theme.spacing.m) {
                    ForEach(attachments) { attachment in chip(attachment) }
                    if let contextLabel {
                        contextControl(contextLabel, alone: attachments.isEmpty)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            Text(model.text.isEmpty ? " " : model.text + " ")
                .font(theme.ui)
                .lineLimit(10)
                .frame(maxWidth: .infinity, minHeight: theme.rowHeight * 2, alignment: .topLeading)
                .padding(.horizontal, theme.spacing.m)
                .opacity(0)
                .overlay {
                    TextEditor(text: Bindable(model).text, selection: $selection)
                        .font(theme.ui)
                        .foregroundStyle(theme.foreground)
                        .scrollContentBackground(.hidden)
                        .autocorrectionDisabled(false)
                        .focused($focused)
                        .disabled(disabled)
                }
                .overlay(alignment: .topLeading) {
                    if model.text.isEmpty {
                        placeholder
                            .font(theme.ui)
                            .foregroundStyle(theme.muted)
                            .lineLimit(1)
                            .truncationMode(.label)
                            .padding(.horizontal, theme.spacing.m)
                            .allowsHitTesting(false)
                    }
                }
            controls
        }
        .padding(theme.gutter)
        .background(RoundedRectangle(cornerRadius: theme.radius.l).fill(theme.surface2))
        .keyMonitor(active: contextLabel != nil, handle: contextKey)
        .overlay(RoundedRectangle(cornerRadius: theme.radius.l).stroke(focused ? theme.accent : theme.border, lineWidth: 1))
        .contentShape(Rectangle())
        .onTapGesture { if !disabled { focused = true } }
    }

    @ViewBuilder private var placeholder: some View {
        if let suggestion, !disabled {
            HStack(spacing: theme.spacing.s) {
                Text("Try \"\(suggestion)\"")
                    .layoutPriority(1)
                Text("·")
                KeyCapLabel(label: "⇥")
                Text("to use")
            }
        } else {
            Text(node.string("placeholder") ?? "")
        }
    }

    private static let contextCombo = KeyCombo("cmd+i")

    private func ownsKeys(_ responder: NSResponder?) -> Bool {
        guard responder is NSText else { return true }
        return focused || focusSlot.map { PaneMarker.holds($0, responder) } == true
    }

    private var contextLabel: String? { node.string("context").flatMap { $0.isEmpty ? nil : $0 } }

    private func contextKey(_ event: NSEvent) -> Bool {
        guard Self.contextCombo?.fires(on: event) == true, ownsKeys(event.window?.firstResponder) else { return false }
        dispatch(node, .named("context", .null))
        return true
    }

    private func contextControl(_ label: String, alone: Bool) -> some View {
        let key = Self.contextCombo?.label ?? ""
        return Button {
            dispatch(node, .named("context", .null))
        } label: {
            HStack(spacing: theme.spacing.s) {
                if alone {
                    Text(label)
                }
                KeyCapLabel(label: key)
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .padding(alone ? theme.spacing.chip : EdgeInsets())
            .overlay {
                if alone {
                    RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.border, style: StrokeStyle(lineWidth: 1, dash: [3, 2]))
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help("\(label) \(key)")
        .accessibilityLabel("\(label) \(key)")
    }

    private func chip(_ attachment: SDUIAttachment) -> some View {
        HStack(spacing: theme.spacing.s) {
            if attachment.context {
                Button {
                    dispatch(node, .named("context", attachment.key.map { .string($0) } ?? .null))
                } label: {
                    HStack(spacing: theme.spacing.s) {
                        Image(systemName: attachment.icon)
                            .font(theme.glyph)
                            .foregroundStyle(theme.muted)
                        Text(attachment.label)
                            .lineLimit(1)
                            .truncationMode(attachment.kind == "file" ? .middle : .label)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(attachment.tooltip)
                .accessibilityLabel("Context: \(attachment.label)")
            } else {
                Text(attachment.label)
                    .lineLimit(1)
                    .truncationMode(.label)
                    .help(attachment.tooltip)
            }
            if let key = attachment.key, !attachment.context || attachment.removable {
                Button {
                    dispatch(node, .named("detach", .object(["id": .string(key)])))
                } label: {
                    Image(systemName: "xmark")
                        .font(theme.glyph)
                        .foregroundStyle(theme.muted)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(attachment.context ? "Leave out of the next message" : "Remove")
                .accessibilityLabel("Remove \(attachment.label)")
            }
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.foreground)
        .padding(theme.spacing.chip)
        .overlay(RoundedRectangle(cornerRadius: 5).stroke(theme.border, lineWidth: 1))
    }

    private static let visibleSuggestions = 8

    private var suggestions: some View {
        let shown = model.suggestions
        let rowHeight = theme.rowHeight + theme.spacing.xs
        return ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(shown.enumerated()), id: \.element.id) { index, command in
                        suggestion(command, highlighted: index == model.highlighted)
                            .frame(height: rowHeight)
                            .id(command.id)
                    }
                }
            }
            .frame(height: rowHeight * CGFloat(min(shown.count, Self.visibleSuggestions)))
            .onChange(of: model.highlighted) { _, highlighted in
                if shown.indices.contains(highlighted) { proxy.scrollTo(shown[highlighted].id) }
            }
        }
        .padding(.vertical, theme.spacing.s)
        .agentCard()
    }

    private func suggestion(_ command: ComposerCommand, highlighted: Bool) -> some View {
        HStack(spacing: theme.gutter) {
            Text("/" + command.name)
                .fontWeight(.semibold)
                .lineLimit(1)
                .layoutPriority(1)
            Text(command.description)
                .foregroundStyle(theme.muted)
                .lineLimit(1)
            Spacer(minLength: theme.gutter)
            if !command.hint.isEmpty {
                Text(command.hint)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .lineLimit(1)
            }
        }
        .font(theme.ui)
        .foregroundStyle(theme.foreground)
        .padding(.horizontal, theme.gutter)
        .frame(maxHeight: .infinity)
        .background(highlighted ? theme.selected : .clear, ignoresSafeAreaEdges: [])
        .overlay(alignment: .leading) {
            if highlighted { theme.accent.frame(width: 2) }
        }
        .contentShape(Rectangle())
        .onTapGesture {
            model.choose(command)
            focused = true
        }
        .testRow(command.name, label: "/" + command.name, selected: highlighted)
    }

    private var controls: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: theme.gutter) {
                settings.fixedSize()
                tools
                hint
                Spacer(minLength: theme.gutter)
                actions
            }
            VStack(alignment: .leading, spacing: theme.spacing.s) {
                settings
                HStack(spacing: theme.gutter) {
                    tools
                    hint
                    Spacer(minLength: theme.gutter)
                    actions
                }
            }
        }
        .font(theme.ui)
        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private var tools: some View {
        if !disabled {
            attachMenu
            mic
        }
    }

    private var chipParts: [ComposerChipPart] { node.composerChip() }

    private var chipHelp: String {
        let parts = chipParts.map(\.text)
        if !parts.isEmpty { return parts.joined(separator: " · ") }
        let mode = node.modes().first { $0.value == node.string("mode") }?.label ?? node.string("mode")
        return [node.string("agent"), mode].compactMap { $0 }.joined(separator: " · ")
    }

    private func chipLabel(menu: Bool) -> Text {
        let parts = chipParts
        let ink = menu ? theme.muted : theme.faint
        guard !parts.isEmpty else { return Text(chipHelp).foregroundStyle(ink) }
        var label = Text("")
        for (i, part) in parts.enumerated() {
            if i > 0 { label = label + Text(" · ").foregroundStyle(theme.faint) }
            label = label + Text(part.text).foregroundStyle(part.nonDefault ? theme.warning : ink)
        }
        return menu ? label + Text(" \(Image(systemName: "chevron.down"))").foregroundStyle(theme.muted) : label
    }

    @ViewBuilder private var settings: some View {
        if disabled {
            chipLabel(menu: false)
                .font(theme.uiSmall)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(chipHelp)
        } else {
            settingsMenu
        }
    }

    private var settingsMenu: some View {
        let modes = node.modes()
        let sections = SDUIPicker.sections(node.pickers())
        return Menu {
            Section(Self.modeSection) {
                if let agent = node.string("agent") {
                    Text(agent)
                }
                ForEach(modes) { mode in
                    Toggle(mode.label, isOn: Binding(get: { mode.value == node.string("mode") }, set: { _ in
                        dispatch(node, .named("mode", .object(["mode": .string(mode.value)])))
                    }))
                }
            }
            ForEach(sections) { section in
                Section(section.title) {
                    ForEach(section.pickers) { picker in pickerItem(picker) }
                }
            }
        } label: {
            chipLabel(menu: true)
                .font(theme.uiSmall)
                .lineLimit(1)
                .truncationMode(.tail)
        }
        .menuStyle(.button)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .help(chipHelp)
        .accessibilityLabel("Session settings: \(chipHelp)")
        .testMenu("\(node.id ?? "composer").settings", [LayoutMenuItem(title: Self.modeSection, children: modes.map { LayoutMenuItem(title: ($0.value == node.string("mode") ? "✓ " : "") + $0.label) })] + sections.map { section in
            LayoutMenuItem(title: section.title, children: section.pickers.map { picker in
                picker.toggle
                    ? LayoutMenuItem(title: (picker.isOn ? "✓ " : "") + (picker.title ?? picker.id))
                    : LayoutMenuItem(title: picker.title ?? "Model", children: picker.options.map { LayoutMenuItem(title: ($0.value == picker.value ? "✓ " : "") + $0.label) })
            })
        })
    }

    private static let modeSection = "Agent and mode"

    @ViewBuilder private func pickerItem(_ picker: SDUIPicker) -> some View {
        if picker.toggle {
            Toggle(picker.title ?? picker.id, isOn: Binding(get: { picker.isOn }, set: { on in
                dispatch(node, .named("config", .object(["id": .string(picker.id), "value": .string(on ? "true" : "false")])))
            }))
            .help(picker.help ?? picker.label)
        } else {
            Menu(picker.label) {
                ForEach(picker.options) { option in
                    Toggle(option.label, isOn: Binding(get: { option.value == picker.value }, set: { _ in
                        dispatch(node, .named("config", .object(["id": .string(picker.id), "value": .string(option.value)])))
                    }))
                }
            }
            .help(picker.help ?? picker.label)
        }
    }

    @ViewBuilder private var mic: some View {
        if let voice {
            let on = voice.active && voice.target == node.id
            Button {} label: {
                Image(systemName: on ? "mic.fill" : "mic")
                    .foregroundStyle(on ? theme.accentInk : theme.foreground)
                    .contentShape(Rectangle())
            }
            .buttonStyle(VoicePressStyle(
                press: {
                    focused = true
                    voice.press(at: ProcessInfo.processInfo.systemUptime, into: node.id)
                },
                release: { voice.release(at: ProcessInfo.processInfo.systemUptime) }
            ))
            .help(on ? "Stop dictating (⌥Space)" : "Dictate into this message: click, or hold ⌥Space while typing")
            .accessibilityLabel(on ? "Stop dictating" : "Dictate")
        }
    }

    @ViewBuilder private var hint: some View {
        if !disabled, let hint = node.string("hint"), !hint.isEmpty {
            Text(hint)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .lineLimit(1)
                .fixedSize()
        }
    }

    @ViewBuilder private var actions: some View {
        CardButton(label: queues ? "Queue" : "Send", icon: "paperplane.fill", tone: node.bool("docked") == true ? .plain : .primary, disabled: disabled || model.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty) {
            if case .send(let text) = model.handle(.send) { send(text) }
        }
        .fixedSize()
    }

    @ViewBuilder private var attachMenu: some View {
        let kinds = node.attachKinds()
        if !kinds.isEmpty {
            Menu {
                if kinds.contains("file"), filePicker != nil {
                    Button("File…") { pickFile() }
                }
                if kinds.contains("selection") {
                    Button("Editor Selection") { dispatch(node, .named("attachSelection", .null)) }
                }
            } label: {
                Image(systemName: "paperclip")
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .fixedSize()
            .help("Attach")
            .accessibilityLabel("Attach")
            .testMenu("\(node.id ?? "composer").attach", (kinds.contains("file") && filePicker != nil ? [LayoutMenuItem(title: "File…")] : []) + (kinds.contains("selection") ? [LayoutMenuItem(title: "Editor Selection")] : []))
        }
    }

    private func send(_ text: String) {
        if let id = node.id, drafts.quizNeedsRating(session: ComposerDrafts.session(of: id)), let focusSlot {
            router?.request(focusSlot + AgentsKeys.cardSuffix)
            return
        }
        let session = ComposerFocus.session(of: node.id)
        let drafts = drafts
        let id = node.id ?? ""
        ComposerFocus.afterSend = session
        let echo = drafts.send(id, text: text)
        let undoManager = undoManager
        undoManager?.removeAllActions()
        dispatch(node, .named("send", .object(["text": .string(text)]))) { sent in
            guard !sent else { return }
            drafts.failed(echo, text: text, composer: id)
            undoManager?.removeAllActions()
            if ComposerFocus.afterSend == session { ComposerFocus.afterSend = nil }
        }
    }

    private var caret: String.Index? {
        guard case .selection(let range)? = selection?.indices else { return nil }
        return range.lowerBound
    }

    private func pickFile() {
        guard let filePicker else { return }
        let node = node
        let dispatch = dispatch
        let focus = $focused
        filePicker.pick { path in
            dispatch(node, .attachFile(path))
            focus.wrappedValue = true
        }
    }

    private static func key(_ event: NSEvent) -> ComposerKey? {
        let flags = event.modifierFlags
        return ComposerKey(
            keyCode: event.keyCode,
            characters: event.characters,
            command: flags.contains(.command),
            control: flags.contains(.control),
            option: flags.contains(.option),
            shift: flags.contains(.shift)
        )
    }

    private func claim(_ event: NSEvent) -> KeyClaim? {
        guard Self.key(event) == .send else { return nil }
        return model.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? .idle : .typed
    }

    private func pasteImages(_ event: NSEvent) -> Bool {
        guard event.keyCode == 9, event.modifierFlags.intersection(.deviceIndependentFlagsMask) == .command,
              node.attachKinds().contains("file"), let pasted = ComposerPaste.images(on: Clipboard.board) else { return false }
        for (index, path) in pasted.paths.enumerated() {
            dispatch(node, .attachFile(path)) { _ in
                if index == pasted.paths.count - 1, let scratch = pasted.scratch { try? FileManager.default.removeItem(at: scratch) }
            }
        }
        return true
    }

    private func handle(_ event: NSEvent) -> Bool {
        if pasteImages(event) { return true }
        guard let key = Self.key(event) else { return false }
        if key != .send, (event.window?.firstResponder as? NSTextInputClient)?.hasMarkedText() == true { return false }
        if key == .attach, filePicker == nil || !node.attachKinds().contains("file") { return false }
        if drafts.confirming.contains(ComposerDrafts.session(of: node.id ?? "")), event.keyCode == 53 || event.keyCode == 36 { return false }
        model.stepsOut = stepsOut
        switch model.handle(key, before: model.character(before: caret)) {
        case .send(let text): send(text)
        case .continueStep: dispatch(node, .named("send", .object(["text": .string("")])))
        case .stop: dispatch(node, .named("stop", .null))
        case .attachFile: pickFile()
        case .handled: break
        case nil: return false
        }
        return true
    }
}
