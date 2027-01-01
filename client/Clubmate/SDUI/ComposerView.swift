import AppKit
import SwiftUI

import ClubmateKit
import ClubmateClient
import ClubmateShared

extension ScreenModel {
    func attach(_ value: JSONValue, to editor: ComposerModel, node: String) {
        editor.attach(value) { set(Self.composerFiles(node), $0) }
    }
}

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

private struct ComposerLead {
    let text: String
    let action: String
    let help: String
}

private struct DraftText: Equatable {
    let id: String?
    let text: String
}

private struct SubmitRequest: Equatable {
    let id: String?
    let count: Int
}

struct ComposerNodeView: View {
    let node: SDUINode

    @State private var startOptions: [String: String] = [:]
    @State private var selection: TextSelection?
    @FocusState private var focused: Bool
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.filePicker) private var filePicker
    @Environment(\.theme) private var theme
    @Environment(\.composerDrafts) private var shared
    @Environment(\.composerFocusSlot) private var focusSlot
    @Environment(\.focusRouter) private var router
    @Environment(\.undoManager) private var undoManager
    @State private var local = ComposerDrafts()
    /// The composer on screen now. A closure that waited has the node of its own time.
    @State private var shownID: String?
    @State private var keeping: Task<Void, Never>?
    @Environment(\.chatScreen) private var screen
    @Environment(\.screenField) private var screenField
    @Environment(\.formSheet) private var formSheet

    private var drafts: ComposerDrafts { shared ?? local }
    private var model: ComposerModel { drafts.model(for: node.id ?? "") }
    private var running: Bool { node.bool("running") == true }
    private var queues: Bool { running && node.bool("steers") != true }
    private var disabled: Bool { node.bool("disabled") == true }
    /// The page is of another computer: a path of this Mac means nothing there.
    private var remote: Bool { screen?.isLocal == false }
    /// The editor is on the computer itself.
    private var attachKinds: [String] { node.attachKinds().filter { !remote || $0 != "selection" } }
    private var picksFile: Bool { attachKinds.contains("file") && (remote || filePicker != nil) }
    private var suggestion: String? { node.string("suggestion").flatMap { $0.isEmpty ? nil : $0 } }
    private var stepsOut: Bool { AgentsKeys.isAgents(slot: focusSlot) }
    private var pane: FocusedPane { .composer(running: running, queues: queues, steps: stepsOut) }

    var body: some View {
        sheet
        // Here and not at the options: the row of options is made again when it wraps, and would read the old choices.
        .onChange(of: startKey, initial: true) { _, key in
            startOptions = key.flatMap { TestMode.defaults.dictionary(forKey: $0) as? [String: String] } ?? [:]
        }
        .onChange(of: startOptions) { _, options in
            if let startKey { TestMode.defaults.set(options, forKey: startKey) }
        }
        .keyMonitor(active: focused && !disabled, claims: claim, handle: handle)
        .reportsFocus(pane, focused, slot: focusSlot)
        .onChange(of: node.composerCommands(), initial: true) { _, commands in model.commands = commands }
        .onChange(of: running, initial: true) { _, running in model.running = running }
        .onChange(of: (node.string("continue").map { !$0.isEmpty } ?? false) && node.attachments().isEmpty, initial: true) { _, continues in model.continues = continues }
        .onChange(of: disabled ? nil : suggestion, initial: true) { _, suggestion in model.prompt = suggestion }
        .onChange(of: node.string("text"), initial: true) { _, value in
            guard screen != nil, model.text != (value ?? "") else { return }
            model.text = value ?? ""
            selection = TextSelection(insertionPoint: model.text.endIndex)
        }
        .onChange(of: node.composerDraft(), initial: true) { _, draft in
            guard let draft, model.apply(draft: draft.text, rev: draft.rev) else { return }
            undoManager?.removeAllActions()
            selection = TextSelection(insertionPoint: model.text.endIndex)
        }
        .onChange(of: focused, initial: true) { _, focused in drafts.focus(node.id ?? "", focused) }
        .onChange(of: SubmitRequest(id: node.id, count: model.submitRequest)) { old, new in
            guard old.id == new.id, new.count > old.count, !disabled, case .send(let text) = model.handle(.send) else { return }
            send(text)
        }
        .onChange(of: DraftText(id: node.id, text: model.text)) { old, new in
            if old.id == new.id { keep(new) }
        }
        .onChange(of: node.props["draftFiles"], initial: true) { _, value in
            if screen != nil { model.files = value?.arrayValue ?? [] }
        }
        .onChange(of: selection) { model.caret = caret.map { model.text.distance(from: model.text.startIndex, to: min($0, model.text.endIndex)) } }
        .onChange(of: node.id, initial: true) {
            guard model.text.isEmpty, let kept = node.string("text"), !kept.isEmpty else { return }
            model.text = kept
            selection = TextSelection(insertionPoint: model.text.endIndex)
        }
        .onDisappear {
            shownID = nil
            drafts.focus(node.id ?? "", false)
            guard let keeping, !keeping.isCancelled, let id = node.id else { return }
            keeping.cancel()
            screenField?(id, .string(model.text))
        }
        .onFocusPending(router, initial: true) { claim() }
        .onChange(of: node.id) { claim() }
        .onChange(of: node.id, initial: true) {
            shownID = node.id
            drafts.shown(node.id ?? "")
        }
        .onAppear {
            shownID = node.id
            guard let session = ComposerFocus.afterSend, session == ComposerFocus.session(of: node.id), !disabled else { return }
            ComposerFocus.afterSend = nil
            focused = true
        }
    }

    @ViewBuilder private var sheet: some View {
        let content = VStack(alignment: .leading, spacing: theme.spacing.l) {
            if formSheet, let title = screen?.model.title {
                Text(title)
                    .font(theme.title)
                    .foregroundStyle(theme.foreground)
            }
            if !model.suggestions.isEmpty { suggestions }
            editor
        }
        if formSheet {
            // The scroll of the sheet cuts the outer half of the border.
            content.padding(.horizontal, 1)
        } else {
            ChatSheet(theme, full: focusSlot?.hasPrefix(AgentsSection.pageViewPrefix) == true) { content }
                .padding(.vertical, theme.gutter + theme.spacing.s)
                .overlay(alignment: .top) { theme.border.frame(height: 1) }
        }
    }

    /// A pasted or dropped path of an image, such as the thumbnail of a screenshot, attaches the image. The path leaves the text when the attachment is saved.
    /// Only an edit of the user in the field comes here: the text can also come from the other computer, which must not name files of this Mac.
    private func takeImages(old: String, new: String) {
        guard attachKinds.contains("file") else { return }
        let model = model
        let id = node.id
        Task { @MainActor in
            guard shownID == id, model.text == new else { return }
            for image in model.pastedImages(after: old) { attach(image.path, pasted: image.id) }
        }
    }

    /// The user can have typed more or gone to another session since the paste.
    private func settle(_ image: UUID?, saved: Bool, in editor: ComposerModel, node id: String, page: ScreenModel?) {
        guard let image else { return }
        guard saved else { return editor.forgetPasted(image) }
        let shown = shownID == id
        // Out of view the page has the newest draft. A draft with no text is empty.
        if !shown, let node = page?.tree?.node(id) { editor.text = node.string("text") ?? "" }
        let text = editor.text
        let ends = selected.map { [$0.lowerBound, $0.upperBound].map { text.distance(from: text.startIndex, to: min($0, text.endIndex)) } }
        guard let moved = editor.removePasted(image) else { return }
        if let page { page.set(id, .string(editor.text)) } else { screenField?(id, .string(editor.text)) }
        guard shown else { return }
        undoManager?.removeAllActions()
        guard let ends else { return }
        let places = ends.map { editor.text.index(editor.text.startIndex, offsetBy: moved($0)) }
        selection = places[0] == places[1] ? TextSelection(insertionPoint: places[0]) : TextSelection(range: places[0]..<places[1])
    }

    /// The device keeps the text after a pause: each write draws the page again.
    private func keep(_ draft: DraftText) {
        guard let screenField, let id = draft.id else { return }
        if let screen {
            if (screen.model.tree?.node(id)?.string("text") ?? "") != draft.text {
                screen.model.set(id, .string(draft.text))
            }
            return
        }
        keeping?.cancel()
        keeping = Task { @MainActor in
            guard (try? await Task.sleep(for: Self.keepDelay)) != nil else { return }
            screenField(id, .string(draft.text))
            keeping = nil
        }
    }

    private static let keepDelay = Duration.milliseconds(300)

    private func claim() {
        guard let focusSlot, shows(focusSlot), router?.take(focusSlot, node: node.id) == true, !disabled else { return }
        DispatchQueue.main.async { focused = true }
    }

    private func shows(_ slot: String) -> Bool {
        guard slot.hasPrefix(AgentsSection.sessionViewPrefix) else { return true }
        return slot.dropFirst(AgentsSection.sessionViewPrefix.count) == ComposerFocus.session(of: node.id) ?? ""
    }

    private var editor: some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            let attachments = node.attachments() + model.chips
            if !attachments.isEmpty || contextLabel != nil || lead != nil {
                FlowLayout(spacing: theme.spacing.m) {
                    if let lead { leadChip(lead) }
                    ForEach(attachments) { attachment in chip(attachment) }
                    if let contextLabel {
                        contextControl(contextLabel)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            ZStack(alignment: .topLeading) {
                Text(model.text.isEmpty ? " " : model.text + " ")
                    .font(theme.ui)
                    .lineLimit(10)
                    .frame(maxWidth: .infinity, minHeight: theme.rowHeight * 2, alignment: .topLeading)
                    .padding(.horizontal, theme.spacing.m)
                if model.text.isEmpty { hint.accessibilityHidden(true) }
            }
                .opacity(0)
                .overlay {
                    TextEditor(text: Binding(get: { model.text }, set: { text in
                        let old = model.text
                        model.text = text
                        if let screen, let id = node.id { screen.model.set(id, .string(text)) }
                        if text != old { takeImages(old: old, new: text) }
                    }), selection: $selection)
                        .font(theme.ui)
                        .foregroundStyle(theme.foreground)
                        .tint(theme.accentInk)
                        .scrollContentBackground(.hidden)
                        .dropDestination(for: URL.self) { urls, _ in
                            guard !disabled else { return false }
                            guard attachKinds.contains("file"), ComposerPaste.attaches(urls, any: remote) else { return insert(urls) }
                            for url in urls { attach(url.path) }
                            return true
                        }
                        .autocorrectionDisabled(false)
                        .focused($focused)
                        .disabled(disabled)
                }
                .overlay(alignment: .topLeading) {
                    if model.text.isEmpty {
                        hint.allowsHitTesting(false)
                    }
                }
            controls
            if let caption {
                Text(caption)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .wholeText()
            }
        }
        .padding(theme.gutter)
        .background(RoundedRectangle(cornerRadius: theme.radius.l).fill(theme.surface2))
        .keyMonitor(active: contextLabel != nil, handle: contextKey)
        .overlay(RoundedRectangle(cornerRadius: theme.radius.l).stroke(focused ? theme.accent : theme.border, lineWidth: 1))
        .contentShape(Rectangle())
        .onTapGesture { if !disabled { focused = true } }
    }

    private var hint: some View {
        placeholder
            .font(theme.ui)
            .foregroundStyle(theme.muted)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, theme.spacing.m)
    }

    @ViewBuilder private var placeholder: some View {
        if let suggestion, !disabled {
            let text = Text("Try \"\(suggestion)\"")
            let accept = HStack(spacing: theme.spacing.s) {
                KeyCapLabel(label: "⇥")
                Text("to use")
            }
            .fixedSize()
            ViewThatFits(in: .horizontal) {
                HStack(spacing: theme.spacing.s) {
                    text.fixedSize()
                    Text("·")
                    accept
                }
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    text.wholeText()
                    accept
                }
            }
        } else {
            Text(node.string("placeholder") ?? "")
                .wholeText()
        }
    }

    private static let contextCombo = KeyCombo("cmd+i")

    private func ownsKeys(_ responder: NSResponder?) -> Bool {
        guard responder is NSText else { return true }
        return focused || focusSlot.map { PaneMarker.holds($0, responder) } == true
    }

    private var contextLabel: String? { node.string("context").flatMap { $0.isEmpty ? nil : $0 } }

    private var caption: String? { node.string("caption").flatMap { $0.isEmpty ? nil : $0 } }

    private var sendLabel: String { node.string("sendLabel").flatMap { $0.isEmpty ? nil : $0 } ?? (queues ? "Queue" : "Send") }

    private var lead: ComposerLead? {
        guard let object = node.props["lead"]?.objectValue, let text = object["text"]?.stringValue, let action = object["action"]?.stringValue else { return nil }
        return ComposerLead(text: text, action: action, help: object["help"]?.stringValue ?? "")
    }

    private var stopOffline: Bool {
        guard let screen else { return false }
        return screen.model.status != .live || screen.client.line == nil
    }

    private func stopAgent() {
        guard !stopOffline else { dispatch.banner?.show("Connect to stop the agent."); return }
        if let screen, let id = node.id { screen.model.send(node: id, action: "tap") }
        else { dispatch(node, .named("stop", .null)) }
    }

    private var stop: SDUINode? {
        guard node.bool("stops") == true, let session = ComposerFocus.session(of: node.id) else { return nil }
        return SDUINode(type: "button", id: session + "/stop", props: ["label": .string("Stop"), "icon": .string("stop.fill"), "action": .string("stop"), "shortcut": .string("cmd+.")])
    }

    private func leadChip(_ lead: ComposerLead) -> some View {
        HStack(spacing: theme.spacing.s) {
            Text(lead.text)
                .lineLimit(1)
                .truncationMode(.tail)
                .layoutPriority(1)
            Button {
                dispatch(node, .named(lead.action, .null))
            } label: {
                Image(systemName: "xmark")
                    .font(theme.glyph)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(lead.help)
            .accessibilityLabel(lead.help)
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.warningInk)
        .padding(theme.spacing.chip)
        .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(theme.toneBg(theme.warningInk)))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.s).stroke(theme.toneBorder(theme.warningInk), lineWidth: 1))
        .help(lead.text)
    }

    private func contextKey(_ event: NSEvent) -> Bool {
        guard Self.contextCombo?.fires(on: event) == true, ownsKeys(event.window?.firstResponder) else { return false }
        dispatch(node, .named("context", .null))
        return true
    }

    private func contextControl(_ label: String) -> some View {
        let key = Self.contextCombo?.label ?? ""
        return Button {
            dispatch(node, .named("context", .null))
        } label: {
            Text(label)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .padding(theme.spacing.chip)
                .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.border, style: StrokeStyle(lineWidth: 1, dash: [3, 2])))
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
                    if model.chips.contains(where: { $0.id == key }) {
                        model.files.removeAll { $0["id"]?.stringValue == key }
                        if let screen, let id = node.id { screen.model.set(ScreenModel.composerFiles(id), .array(model.files)) }
                    } else {
                        dispatch(node, .named("detach", .object(["id": .string(key)])))
                    }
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
                .font(theme.strong)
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
        .rowHighlight(highlighted ? theme.selected : .clear, bar: highlighted ? theme.accent : nil, text: theme.gutter)
        .contentShape(Rectangle())
        .onTapGesture {
            model.choose(command)
            focused = true
        }
        .testRow(command.name, label: "/" + command.name, selected: highlighted)
    }

    @ViewBuilder private var controls: some View {
        Group {
            if startKey != nil {
                // The options wrap beside Send, so Attach never stands alone in a row.
                HStack(alignment: .bottom, spacing: theme.gutter) {
                    settings
                        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
                        .padding(.bottom, theme.spacing.chip.bottom)
                    HStack(spacing: theme.gutter) {
                        tools
                        actions
                    }
                }
            } else {
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: theme.gutter) {
                        settings.fixedSize()
                        tools
                        Spacer(minLength: theme.gutter)
                        actions
                    }
                    VStack(alignment: .leading, spacing: theme.spacing.s) {
                        settings
                        HStack(spacing: theme.gutter) {
                            tools
                            Spacer(minLength: theme.gutter)
                            actions
                        }
                    }
                }
            }
        }
        .font(theme.ui)
        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private var tools: some View {
        if !disabled {
            attachMenu
        }
    }

    private var chipParts: [ComposerChipPart] { node.composerChip() }

    private var chipHelp: String {
        let parts = chipParts.map(\.text)
        if !parts.isEmpty { return parts.joined(separator: " · ") }
        let mode = node.modes().first { $0.value == node.string("mode") }?.label ?? node.string("mode")
        return [node.string("agent"), mode].compactMap { $0 }.joined(separator: " · ")
    }

    @ViewBuilder private var settings: some View {
        let parts = chipParts
        if startKey != nil {
            VStack(alignment: .leading, spacing: theme.spacing.s) {
                if let reason = startBlock ?? node.string("note") {
                    Text(reason)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                }
                NewSessionOptions(node: node, choices: $startOptions)
            }
        } else if disabled || parts.isEmpty {
            Text(chipHelp)
                .font(theme.uiSmall)
                .foregroundStyle(theme.faint)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(chipHelp)
        } else {
            ComposerChip(parts: parts, node: node, pickers: node.pickers())
        }
    }

    @ViewBuilder private var actions: some View {
        if node.bool("stops") == true, screen != nil {
            CardButton(label: "Stop", icon: "stop.fill", shortcut: "⌘.", tone: .plain, disabled: stopOffline, help: stopOffline ? "Connect to stop the agent." : nil) { stopAgent() }
                .keyboardShortcut(".", modifiers: .command)
                .fixedSize()
        } else if let stop {
            SDUINodeView(node: stop)
                .equatable()
                .fixedSize()
        }
        CardButton(label: sendLabel, icon: "paperplane.fill", shortcut: "↩", tone: node.bool("docked") == true ? .plain : .primary, disabled: disabled || startBlock != nil || model.uploads > 0 || model.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty) {
            if case .send(let text) = model.handle(.send) { send(text) }
        }
        .fixedSize()
    }

    @ViewBuilder private var attachMenu: some View {
        let kinds = attachKinds
        let file = picksFile
        if !kinds.isEmpty {
            Menu {
                if file {
                    Button("File") { pickFile() }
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
            .testMenu("\(node.id ?? "composer").attach", (file ? [LayoutMenuItem(title: "File")] : []) + (kinds.contains("selection") ? [LayoutMenuItem(title: "Editor Selection")] : []))
        }
    }

    /// Where this Mac keeps the choices of the New Session form.
    private var startKey: String? {
        guard let screen, screen.model.behaves.layout == .start else { return nil }
        let params = screen.model.ref.params
        return "agents.new." + screen.key(params["root"] ?? "") + screen.key(params["from"] ?? "")
    }

    private var startBlock: String? {
        guard screen?.model.behaves.layout == .start else { return nil }
        return node.string("blocked")
    }

    private func send(_ text: String) {
        if let startBlock {
            dispatch.banner?.show(startBlock)
            return
        }
        guard model.uploads == 0 else {
            dispatch.banner?.show("Wait for the attachments to finish uploading.")
            return
        }
        dispatch.banner?.clear()
        if let screen, let id = node.id {
            var fields: [String: JSONValue] = ["text": .string(text)]
            if !model.files.isEmpty { fields["attachments"] = .array(model.submittedFiles) }
            if screen.model.behaves.layout == .start {
                fields["session"] = .string(CaptureThought(text: text, kind: .session).session)
                fields["root"] = node.props["root"]
                fields["agent"] = node.props["agent"]
                for (key, value) in startOptions { fields[key] = .string(value) }
            }
            screen.model.set(id, .string(model.text))
            if screen.model.behaves.submits {
                screen.model.send(node: id, action: "submit", value: .object(fields))
            } else {
                dispatch(node, .named("send", .object(fields)))
            }
            undoManager?.removeAllActions()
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

    private var caret: String.Index? { selected?.lowerBound }

    private var selected: Range<String.Index>? {
        guard case .selection(let range)? = selection?.indices else { return nil }
        return range
    }

    /// The drop of a file that is not attached puts its path in the text, and the drop of a link its address.
    private func insert(_ urls: [URL]) -> Bool {
        guard !urls.isEmpty else { return false }
        let words = urls.map { $0.isFileURL ? $0.path : $0.absoluteString }.joined(separator: " ")
        let text = model.text
        let end = text.endIndex
        let range = selected.map { min($0.lowerBound, end)..<min($0.upperBound, end) } ?? end..<end
        let caret = text.distance(from: text.startIndex, to: range.lowerBound) + words.count
        undoManager?.removeAllActions()
        model.text = text.replacingCharacters(in: range, with: words)
        selection = TextSelection(insertionPoint: model.text.index(model.text.startIndex, offsetBy: caret))
        focused = true
        return true
    }

    private func pickFile() {
        let focus = $focused
        guard !remote else {
            for path in Self.chooseFiles() { attach(path) }
            focus.wrappedValue = true
            return
        }
        guard let filePicker else { return }
        filePicker.pick { path in
            attach(path)
            focus.wrappedValue = true
        }
    }

    /// The picker of the app lists the files of the other computer. What goes up is a file of this Mac.
    private static func chooseFiles() -> [String] {
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = true
        panel.prompt = "Attach"
        guard !TestMode.current, panel.runModal() == .OK else { return [] }
        return panel.urls.map(\.path)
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

    private func attach(_ path: String, pasted: UUID? = nil, done: @escaping @MainActor () -> Void = {}) {
        let editor = model
        guard let screen else {
            let id = node.id ?? ""
            dispatch(node, .attachFile(path)) { saved in
                settle(pasted, saved: saved, in: editor, node: id, page: nil)
                done()
            }
            return
        }
        guard screen.client.line != nil else {
            dispatch.banner?.show("Connect to upload a file.")
            if let pasted { editor.forgetPasted(pasted) }
            done()
            return
        }
        guard let id = node.id else { done(); return }
        editor.uploads += 1
        // The page stays open until the file is in its draft, also when the user goes to another session.
        let page = screen.client.open(screen.model.ref)
        let draft = page.draftGeneration
        Task {
            defer {
                screen.client.close(page.ref)
                editor.uploads -= 1
                done()
            }
            let url = URL(fileURLWithPath: path)
            do {
                let file = try await ComposerUpload.send(url, over: screen.client) {
                    guard page.draftGeneration == draft, !editor.isDiscarded else { return }
                    dispatch.banner?.show("\(url.lastPathComponent) waits for the connection.")
                }
                // The message went without this file, or Esc threw the form away with its files.
                guard page.draftGeneration == draft, !editor.isDiscarded else { return settle(pasted, saved: false, in: editor, node: id, page: page) }
                page.attach(file, to: editor, node: id)
                settle(pasted, saved: true, in: editor, node: id, page: page)
            } catch {
                settle(pasted, saved: false, in: editor, node: id, page: page)
                guard page.draftGeneration == draft, !editor.isDiscarded else { return }
                let reason = UploadError.reason(error, lost: "The connection was lost. Attach it again when it is back.")
                dispatch.banner?.add("Could not attach \(url.lastPathComponent). \(reason)")
            }
        }
    }

    private func pasteFiles(_ event: NSEvent) -> Bool {
        guard event.keyCode == 9, event.modifierFlags.intersection(.deviceIndependentFlagsMask) == .command,
              attachKinds.contains("file"), let pasted = ComposerPaste.files(on: Clipboard.board, any: remote) else { return false }
        for (index, path) in pasted.paths.enumerated() {
            attach(path) {
                if index == pasted.paths.count - 1, let scratch = pasted.scratch { try? FileManager.default.removeItem(at: scratch) }
            }
        }
        return true
    }

    private func handle(_ event: NSEvent) -> Bool {
        if pasteFiles(event) { return true }
        guard let key = Self.key(event) else { return false }
        if key != .send, (event.window?.firstResponder as? NSTextInputClient)?.hasMarkedText() == true { return false }
        // In a workspace of another computer @ stays text: a file dialog would cut the typing.
        if key == .attach, remote || !picksFile { return false }
        if drafts.confirming.contains(ComposerDrafts.session(of: node.id ?? "")), event.keyCode == 53 || event.keyCode == 36 { return false }
        model.stepsOut = stepsOut
        switch model.handle(key, before: model.character(before: caret)) {
        case .send(let text): send(text)
        case .continueStep: dispatch(node, .named("send", .object(["text": .string("")])))
        case .stop: stopAgent()
        case .attachFile: pickFile()
        case .handled: break
        case nil: return false
        }
        return true
    }
}
