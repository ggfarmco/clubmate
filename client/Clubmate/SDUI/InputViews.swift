import AppKit
import SwiftUI

import ClubmateKit

struct ButtonNodeView: View {
    let node: SDUINode

    @State private var hovering = false
    @State private var keyboardFocus = false
    @State private var popoverShown = false
    @State private var popoverLink = SDUIPopover()
    @FocusState private var focused: Bool
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(FormState.self) private var form: FormState?
    @Environment(\.theme) private var theme
    @Environment(\.buttonKeyHint) private var keyHint
    @Environment(\.buttonIsDefault) private var isDefault
    @Environment(\.sduiPopover) private var popover
    @Environment(\.formDocked) private var docked
    @Environment(\.sduiClientAction) private var clientAction
    @Environment(\.paneFocus) private var panes
    @Environment(\.keysHandle) private var keysHandle
    @Environment(\.keysFocused) private var keysFocused
    @Environment(\.sduiFlush) private var flush
    @Environment(\.sduiUnderRow) private var underRow
    @Environment(\.sduiWholeLabel) private var wholeLabel
    @Environment(\.decisionDesk) private var desk
    @Environment(\.chatColumnShown) private var chatShown
    @Environment(\.sduiReading) private var reading
    @Environment(\.sduiSheet) private var sheet
    @Environment(\.chatKeys) private var chatKeys
    @Environment(\.composerDrafts) private var drafts
    @Environment(\.formFramed) private var framed

    private static let stopCombo = KeyCombo("cmd+.")

    private var ownsKey: Bool {
        if node.string("shortcut").flatMap(KeyCombo.init) == Self.stopCombo { return AgentsKeys.stopsHere(button: dispatch.slot, focused: panes?.slot) }
        return KeysScope.owns(combo, inside: keysHandle != nil, focused: keysFocused)
    }

    private var unseen: Bool { node.bool("hidden") == true }
    private var leads: Bool { node.bool("next") == true }
    private var typing: Bool { form?.focusedField != nil }
    private var quiet: Bool { reading && (chatKeys?.held == true || leads && !keysFocused) || (form.map { drafts?.formTyping.elsewhere(than: $0.key) == true || $0.folds && $0.focusedField == nil } ?? false) }

    private var variant: String? {
        if leads { return form?.openChoice.map { form?.answered($0) == true } == true ? "primary" : "secondary" }
        return partial == nil ? node.string("variant") : "secondary"
    }
    private var disabled: Bool { press.disabled }
    private var loading: String? { press.loading ?? press.saving }
    private var combo: KeyCombo? { press.combo }

    private var hidden: Bool {
        if leads { return form?.next == nil }
        guard let field = node.string("showsWith") else { return false }
        return form?.values[field] == nil
    }

    private var partial: String? { node.string("action") == nil && !leads ? form?.sendLabel : nil }
    private var title: String { partial ?? (chatShown ? node.string("shownLabel") : nil) ?? node.string("label") ?? "" }

    private var row: Bool { desk != nil && fullWidth }
    private var marked: Bool { row && desk?.mark == node.id }

    var body: some View {
        if !hidden { button }
    }

    private var button: some View {
        Button(action: press.click) {
            if unseen { Color.clear.frame(width: 0, height: 0) } else { chrome }
        }
            .buttonStyle(.plain)
            .disabled(disabled && loading == nil)
            .focusable(!disabled && !unseen, interactions: framed ? [.activate, .edit] : .activate)
            .focusEffectDisabled()
            .focused($focused)
            .onChange(of: focused) { _, now in
                keyboardFocus = now && !Self.mouseEvents.contains(NSApp.currentEvent?.type ?? .keyDown)
                if keyboardFocus, desk?.rows.contains(node.id ?? "") == true { desk?.mark = node.id }
            }
            .onKeyPress(keys: [.space, .return]) { _ in
                press.click()
                return .handled
            }
            .onHover { hovering = $0 }
            .keyMonitor(active: combo != nil && (!disabled || press.unanswered) && !popoverShown && ownsKey && !quiet, overTerminals: combo?.passesTerminals == true && !docked, claims: docked || typing ? claim : nil, handle: press.handle)
            .keyMonitor(active: popoverShown, handle: popoverLink.handle)
            .help(tooltip)
            .accessibilityLabel(node.string("label") ?? "")
            .accessibilityHidden(unseen)
            .popover(isPresented: $popoverShown, arrowEdge: .bottom) {
                if let popoverForm {
                    SDUIPopoverView(form: popoverForm, popover: popoverLink)
                        .environment(\.theme, theme.withGutter())
                }
            }
            .onAppear {
                popoverLink.dismiss = { popoverShown = false }
                popoverLink.held = held != nil
            }
            .onChange(of: held, initial: true) { _, open in
                popoverLink.held = open != nil
                if let open, open != popoverShown { popoverShown = open }
            }
            .onChange(of: popoverShown) { _, shown in
                guard held == true, !shown else { return }
                dispatch(node, .named(actionName, .object(["open": .bool(false)])))
            }
            .modifier(PopoverPresenter(target: popoverForm == nil ? nil : node.id.map { "popover:" + $0 }, shown: $popoverShown))
    }

    private var held: Bool? { popoverForm == nil ? nil : node.bool("open") }

    private var actionName: String { node.string("action") ?? node.id ?? "" }

    private var openPopover: (() -> Void)? {
        guard popoverForm != nil else { return nil }
        guard held != nil else { return { popoverShown = true } }
        return { dispatch(node, .named(actionName, .object(["open": .bool(true)]))) }
    }

    private func claim(_ event: NSEvent) -> KeyClaim? {
        combo?.fires(on: event) == true ? typing ? .typed : .docked : nil
    }

    private var popoverForm: SDUINode? { node.children.first { $0.type == "form" } }

    private var confirms: Bool { popover != nil && node.string("action") == nil }

    private var iconOnly: Bool { node.bool("iconOnly") == true && node.string("icon") != nil }
    private var fullWidth: Bool { node.bool("fill") == true }
    /// The agent of a card: a filled row that says at its end what a press opens.
    private var opens: Bool { sheet && fullWidth && variant == nil && node.string("detail") != nil }
    private var flat: Bool { flush && variant == "ghost" }

    private var height: CGFloat { variant == nil ? theme.rowHeight : theme.control }

    private var tooltip: String {
        KeyEntryLabel.tooltip(node.string("help") ?? title, key: combo?.label ?? hintLabel)
    }

    private var chrome: some View {
        ZStack {
            label
                .fixedSize(horizontal: wholeLabel && !fullWidth, vertical: false)
                .opacity(loading == nil ? 1 : 0)
            if let loading {
                Text(loading)
                    .lineLimit(1)
            }
        }
        .font(theme.ui)
        .foregroundStyle(foreground)
        .padding(.horizontal, iconOnly || flat ? 0 : (variant == nil && !opens ? theme : theme.withGutter()).gutter)
        .frame(width: iconOnly ? height : nil, height: row && !underRow || opens ? height + theme.spacing.xl : height)
        .frame(maxWidth: fullWidth ? .infinity : nil)
        .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(fill))
        .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering && !disabled ? theme.hover : .clear).padding(.horizontal, flat ? -theme.spacing.s : 0))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.m).stroke(stroke, lineWidth: 1))
        .overlay {
            if isDefault || keyboardFocus && focused {
                RoundedRectangle(cornerRadius: theme.radius.m + Self.ringGap)
                    .stroke(theme.accent, lineWidth: theme.focusRing)
                    .padding(-Self.ringGap)
            }
        }
        .overlay(alignment: .leading) {
            if marked { theme.accent.frame(width: Self.ringGap) }
        }
        .contentShape(Rectangle())
        .padding(.horizontal, row ? -theme.gutter : 0)
    }

    static let ringGap: CGFloat = 2
    static let mouseEvents: Set<NSEvent.EventType> = [.leftMouseDown, .leftMouseUp, .rightMouseDown, .rightMouseUp, .otherMouseDown, .otherMouseUp]

    private static let leaving = "arrow.up.right"

    /// A link that leaves the page: its arrow stands after the words.
    private var leaves: Bool { variant == "ghost" && !iconOnly && node.string("icon") == Self.leaving }

    private var label: some View {
        HStack(spacing: theme.spacing.m) {
            if let icon = node.string("icon"), !leaves {
                Image(systemName: SymbolName.resolve(icon))
            }
            if opens {
                Text(title)
                    .font(theme.strong)
                    .lineLimit(1)
                    .truncationMode(.label)
                Spacer(minLength: theme.spacing.m)
                Group {
                    Text(node.string("detail") ?? "")
                    Image(systemName: "arrow.up.right")
                }
                .foregroundStyle(theme.accentInk)
            } else if !iconOnly {
                Text(title)
                    .lineLimit(1)
                    .truncationMode(.tail)
                if row, underRow { Spacer(minLength: theme.spacing.m) }
                if let detail = node.string("detail"), node.bool("pill") != true {
                    Text(detail)
                        .font(theme.uiSmall)
                        .foregroundStyle(node.string("detailTone").flatMap { theme.tone($0) } ?? theme.muted)
                        .lineLimit(1)
                        .layoutPriority(row && underRow ? 1 : 0)
                }
            }
            if leaves { Image(systemName: Self.leaving) }
            if fullWidth, !opens, !(row && underRow) {
                Spacer(minLength: 0)
            }
        }
    }

    private var press: ButtonPress {
        ButtonPress(node: node, dispatch: dispatch, form: form, open: openPopover, dismiss: popover?.dismiss, client: clientAction, picker: popover, desk: desk)
    }

    private var hintLabel: String? {
        ShortcutOverrides.shared.label(node.string("hint"), slot: dispatch.slot) ?? (popover == nil ? nil : SDUIPopover.keyLabel(node)) ?? keyHint
    }

    private var foreground: Color {
        if loading != nil { return variant == "primary" ? theme.onAccent : theme.text2 }
        if disabled { return theme.faint }
        switch variant {
        case "primary": return theme.onAccent
        case "danger": return confirms ? theme.onAccent : theme.dangerInk
        case "ghost" where leaves: return theme.accentInk
        case "ghost": return hovering ? theme.foreground : theme.text2
        default: return theme.foreground
        }
    }

    private var fill: Color {
        switch variant {
        case _ where marked: theme.selected
        case "primary": disabled && loading == nil ? theme.selectedIdle : theme.accent
        case "secondary": theme.surface2
        case _ where opens: theme.surface2
        case "danger" where confirms: disabled ? theme.selectedIdle : theme.danger
        default: .clear
        }
    }

    private var stroke: Color {
        switch variant {
        case "secondary": theme.borderStrong
        case "danger" where !confirms: theme.toneBorder(theme.dangerInk)
        default: .clear
        }
    }
}

extension KeyCombo {
    @MainActor
    func fires(on event: NSEvent, overUndo: Bool = false, overMenu: Bool = false) -> Bool {
        let flags = event.modifierFlags
        guard matches(keyCode: event.keyCode, command: flags.contains(.command), control: flags.contains(.control), option: flags.contains(.option), shift: flags.contains(.shift)) else { return false }
        if bare || movesCaret, event.window?.firstResponder is NSTextView { return false }
        if overMenu { return true }
        guard let item = NSApp.mainMenu.flatMap({ MenuKeys.item(in: $0, matching: event) }) else { return true }
        return overUndo && item.action == Selector(("undo:"))
    }
}

@MainActor
struct ButtonPress {
    let node: SDUINode
    let dispatch: SDUIDispatch
    let form: FormState?
    var open: (() -> Void)?
    var dismiss: (() -> Void)?
    var client: ClientAction?
    var picker: SDUIPopover?
    var desk: DecisionDesk?

    var combos: [KeyCombo] {
        ShortcutOverrides.shared.combos(node.string("shortcut"), slot: dispatch.slot) + ShortcutOverrides.shared.combos(node.string("altShortcut"), slot: dispatch.slot)
    }
    var combo: KeyCombo? { combos.first }
    var loading: String? { node.string("loading").flatMap { $0.isEmpty ? nil : $0 } }
    var unanswered: Bool { form?.unanswered == true && node.bool("next") != true && (node.string("action") == nil || node.bool("withForm") == true) }
    var disabled: Bool { node.bool("disabled") == true || loading != nil || unanswered }
    var saving: String? { form?.saving == true && node.string("action") == nil ? UIFormSave.verb : nil }

    func handle(_ event: NSEvent) -> Bool {
        let yields = node.bool("yieldsToText") == true
        guard let combo = combos.first(where: { $0.fires(on: event, overUndo: yields) }), desk?.leavesToSidebar(combo) != true else { return false }
        if yields, let text = event.window?.firstResponder as? NSText, !text.string.isEmpty { return false }
        click()
        return true
    }

    func click() {
        guard !disabled, desk?.takes != false else { return }
        guard let message = node.confirmation() else { return perform() }
        Task {
            if await Confirmation.ask(message, detail: node.confirmMessage() ?? "", action: node.confirmActionTitle()) { perform() }
        }
    }

    private func perform() {
        if let text = node.string("copy") { return Clipboard.copy(text) }
        if let open = dispatch.openPage, let target = PageTarget(node.props["openPage"]) { return open(target) }
        if let action = node.string("clientAction"), client?(action) == true { return }
        if let open { return open() }
        if node.string("opens") == "session", let action = node.string("action"), !HeldKeys.option || action != AgentsSection.newAction, let opening = dispatch.opens?() {
            return dispatch(node, .named(action, .object(["session": .string(opening.session)])), done: opening.done)
        }
        if let dismiss, node.string("action") == SDUIPopover.dismissAction { return dismiss() }
        if node.string("cursorOf") != nil, let picker { return dispatch(node, .named(node.string("action") ?? node.id ?? "", picker.cursorValue)) }
        guard let form else { return dispatch(node, .click) }
        if node.bool("next") == true {
            form.openChoice = form.next ?? form.openChoice
            return
        }
        if node.string("action") == nil { return form.submit() }
        guard node.bool("withForm") == true else { return dispatch(node, .click) }
        dispatch(node, .submit(.object(form.values))) { ok in
            guard ok, !form.autosave else { return }
            form.sent()
            form.answered()
            form.posted()
        }
    }
}

@MainActor
enum Clipboard {
    static let testName = NSPasteboard.Name("com.clubmate.test")

    static var board: NSPasteboard { TestMode.current ? NSPasteboard(name: testName) : .general }

    static func copy(_ text: String) {
        board.clearContents()
        board.setString(text, forType: .string)
    }
}

@MainActor
enum Confirmation {
    private static let bodySize = NSSize(width: 560, height: 300)

    static func ask(_ request: ConfirmRequest, font: NSFont, window: NSWindow?, expiry: ConfirmExpiry?) async -> Bool {
        await ask(request.question, detail: request.detail, facts: request.facts, body: request.displayBody, font: font, action: "Allow", cancel: "Deny", cancelFirst: true, window: window, expiry: expiry)
    }

    static func ask(_ message: String, detail: String = "", facts: String = "", body: String? = nil, files: [String] = [], font: NSFont? = nil, action: String, cancel: String = "Cancel", destructive: Bool = false, cancelFirst: Bool = false, window: NSWindow? = nil, expiry: ConfirmExpiry? = nil) async -> Bool {
        let alert = NSAlert()
        alert.messageText = message
        alert.informativeText = detail
        alert.accessoryView = files.isEmpty ? accessory(facts: facts, body: body, font: font ?? GhosttyApp.shared.theme.nsMono(size: NSFont.smallSystemFontSize, bold: false)) : fileList(files)
        if TestMode.current, let view = alert.window.contentView {
            TestHarness.shared.probe("alert.detail", role: "text", label: detail, filling: view)
        }
        let buttons = (cancelFirst ? [cancel, action] : [action, cancel]).map { alert.addButton(withTitle: $0) }
        let (confirm, dismiss) = cancelFirst ? (buttons[1], buttons[0]) : (buttons[0], buttons[1])
        let confirmed: NSApplication.ModalResponse = cancelFirst ? .alertSecondButtonReturn : .alertFirstButtonReturn
        let denied: NSApplication.ModalResponse = cancelFirst ? .alertFirstButtonReturn : .alertSecondButtonReturn
        let safe = destructive || cancelFirst
        if safe {
            confirm.hasDestructiveAction = destructive
            confirm.keyEquivalent = ""
            confirm.refusesFirstResponder = true
            dismiss.keyEquivalent = "\r"
            alert.window.initialFirstResponder = dismiss
        }
        let escape = safe ? LocalEvents.monitor(.keyDown) { event in
            guard event.window === alert.window, event.charactersIgnoringModifiers == "\u{1b}" else { return false }
            dismiss.performClick(nil)
            return true
        } : nil
        defer { escape.map(NSEvent.removeMonitor) }
        guard let window = window ?? NSApp.promptWindow else {
            if TestMode.current { return false }
            expiry?.onExpire { NSApp.abortModal() }
            return alert.runModal() == confirmed
        }
        expiry?.onExpire { [weak window] in window?.endSheet(alert.window, returnCode: denied) }
        return await alert.beginSheetModal(for: window) == confirmed
    }

    static func choose(_ message: String, detail: String = "", actions: [String], destructive: Int? = nil, window: NSWindow? = nil) async -> Int? {
        let alert = NSAlert()
        alert.messageText = message
        alert.informativeText = detail
        let buttons = (actions + ["Cancel"]).map { alert.addButton(withTitle: $0) }
        if let destructive, actions.indices.contains(destructive) { buttons[destructive].hasDestructiveAction = true }
        let response: NSApplication.ModalResponse
        if let window = window ?? NSApp.promptWindow {
            response = await alert.beginSheetModal(for: window)
        } else {
            if TestMode.current { return nil }
            response = alert.runModal()
        }
        let index = response.rawValue - NSApplication.ModalResponse.alertFirstButtonReturn.rawValue
        return actions.indices.contains(index) ? index : nil
    }

    private static func accessory(facts: String, body: String?, font: NSFont) -> NSView? {
        let small = NSFont(descriptor: font.fontDescriptor, size: max(font.pointSize - 1, NSFont.smallSystemFontSize)) ?? font
        let label: NSTextField? = facts.isEmpty ? nil : {
            let label = NSTextField(wrappingLabelWithString: facts)
            label.font = small
            label.textColor = .secondaryLabelColor
            label.isSelectable = false
            label.preferredMaxLayoutWidth = bodySize.width
            label.frame.size = NSSize(width: bodySize.width, height: neededHeight(label, width: bodySize.width))
            return label
        }()
        let scroll = body.map { bodyView($0, font: font) }
        guard label != nil || scroll != nil else { return nil }
        let gap: CGFloat = label != nil && scroll != nil ? factsGap : 0
        let height = (label?.frame.height ?? 0) + gap + (scroll?.frame.height ?? 0)
        let container = NSView(frame: NSRect(x: 0, y: 0, width: bodySize.width, height: height))
        if let scroll {
            scroll.frame.origin = .zero
            container.addSubview(scroll)
        }
        if let label {
            label.frame.origin = NSPoint(x: 0, y: height - label.frame.height)
            container.addSubview(label)
            if TestMode.current {
                TestHarness.shared.probe("alert.facts", role: neededHeight(label, width: label.frame.width) > label.frame.height ? "text clipped" : "text", label: facts, filling: label)
                TestHarness.shared.probe("alert.accessory", role: "stack", label: "", filling: container)
            }
        }
        return container
    }

    private static func neededHeight(_ label: NSTextField, width: CGFloat) -> CGFloat {
        (label.cell?.cellSize(forBounds: NSRect(x: 0, y: 0, width: width, height: .greatestFiniteMagnitude)).height ?? label.fittingSize.height).rounded(.up)
    }

    private static let filesWidth: CGFloat = 320
    private static let filesHeight: CGFloat = 132

    private static func fileList(_ files: [String]) -> NSView {
        let text = files.joined(separator: "\n")
        let scroll = bodyView(text, font: GhosttyApp.shared.theme.nsMono(size: NSFont.smallSystemFontSize, bold: false), size: NSSize(width: filesWidth, height: filesHeight))
        if let view = scroll.documentView as? NSTextView, let layout = view.layoutManager, let container = view.textContainer {
            view.textContainerInset = NSSize(width: 4, height: 6)
            layout.ensureLayout(for: container)
            scroll.frame.size.height = min(filesHeight, (layout.usedRect(for: container).height + view.textContainerInset.height * 2 + 2).rounded(.up))
        }
        if TestMode.current { TestHarness.shared.probe("alert.files", role: "list", label: text, filling: scroll) }
        return scroll
    }

    private static let factsGap: CGFloat = 10
    private static let headerGap: CGFloat = 8

    private static func bodyView(_ text: String, font: NSFont, size: NSSize = bodySize) -> NSScrollView {
        let scroll = NSScrollView(frame: NSRect(origin: .zero, size: size))
        scroll.borderType = .bezelBorder
        scroll.hasVerticalScroller = true
        let view = NSTextView(usingTextLayoutManager: false)
        view.frame = NSRect(origin: .zero, size: scroll.contentSize)
        view.autoresizingMask = .width
        view.isEditable = false
        view.isSelectable = false
        view.font = font
        view.minSize = NSSize(width: 0, height: size == bodySize ? scroll.contentSize.height : 0)
        view.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        view.isVerticallyResizable = true
        view.textContainer?.widthTracksTextView = true
        scroll.documentView = view
        view.textStorage?.setAttributedString(styledBody(text, font: font))
        return scroll
    }

    private static func styledBody(_ text: String, font: NSFont) -> NSAttributedString {
        let indent = NSMutableParagraphStyle()
        indent.headIndent = ("  " as NSString).size(withAttributes: [.font: font]).width
        let plain: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: NSColor.textColor, .paragraphStyle: indent]
        let spaced = NSMutableParagraphStyle()
        spaced.paragraphSpacingBefore = headerGap
        func header(_ first: Bool) -> [NSAttributedString.Key: Any] {
            [
                .font: NSFontManager.shared.convert(font, toHaveTrait: .boldFontMask),
                .foregroundColor: NSColor.textColor,
                .backgroundColor: NSColor.selectedContentBackgroundColor.withAlphaComponent(0.25),
                .paragraphStyle: first ? NSParagraphStyle.default : spaced,
            ]
        }
        let result = NSMutableAttributedString()
        let lines = text.components(separatedBy: "\n")
        for (index, line) in lines.enumerated() {
            let end = index < lines.count - 1 ? "\n" : ""
            result.append(NSAttributedString(string: line + end, attributes: line.hasPrefix("──── ") ? header(index == 0) : plain))
        }
        return result
    }
}

@MainActor
enum TextPrompt {
    static func ask(_ message: String, text: String, action: String) async -> String? {
        let alert = NSAlert()
        alert.messageText = message
        alert.addButton(withTitle: action)
        alert.addButton(withTitle: "Cancel")
        let field = NSTextField(string: text)
        field.frame = NSRect(x: 0, y: 0, width: 260, height: 22)
        alert.accessoryView = field
        alert.window.initialFirstResponder = field
        alert.testProbe()
        let response: NSApplication.ModalResponse
        if let window = NSApp.promptWindow {
            response = await alert.beginSheetModal(for: window)
        } else if TestMode.current {
            return nil
        } else {
            response = alert.runModal()
        }
        return response == .alertFirstButtonReturn ? field.stringValue : nil
    }
}

@MainActor
enum ChoicePrompt {
    static func ask(_ message: String, options: [String], selected: Int = 0, action: String) async -> Int? {
        let alert = NSAlert()
        alert.messageText = message
        alert.addButton(withTitle: action)
        alert.addButton(withTitle: "Cancel")
        let popup = NSPopUpButton(frame: NSRect(x: 0, y: 0, width: 260, height: 26), pullsDown: false)
        for option in options {
            popup.menu?.addItem(NSMenuItem(title: option, action: nil, keyEquivalent: ""))
        }
        if options.indices.contains(selected) { popup.selectItem(at: selected) }
        alert.accessoryView = popup
        alert.window.initialFirstResponder = popup
        alert.testProbe(options)
        let response: NSApplication.ModalResponse
        if let window = NSApp.promptWindow {
            response = await alert.beginSheetModal(for: window)
        } else if TestMode.current {
            return nil
        } else {
            response = alert.runModal()
        }
        return response == .alertFirstButtonReturn ? popup.indexOfSelectedItem : nil
    }
}

struct TextFieldNodeView: View {
    let node: SDUINode

    @State private var text = ""
    @State private var typed = false
    @State private var pending: Task<Void, Never>?
    @State private var targeted = false
    @State private var hovering = false
    @State private var caretAtEnd = false
    @State private var handed = false
    @State private var mention = MentionPick()
    @FocusState private var focused: Bool
    @Environment(AppModel.self) private var app: AppModel?
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(FormState.self) private var form: FormState?
    @Environment(\.theme) private var theme
    @Environment(\.focusRouter) private var router
    @Environment(\.sidebarSlot) private var sidebarSlot
    @Environment(\.sidebarField) private var sidebarField
    @Environment(\.formAnchor) private var formAnchor
    @Environment(\.scrollProxy) private var scroll
    @Environment(\.filePicker) private var filePicker
    @Environment(\.keysRefocus) private var keysRefocus
    @Environment(\.treeHold) private var treeHold
    @Environment(\.decisionDesk) private var desk
    @Environment(\.chatScreen) private var screen

    static let liveDelay: Duration = .milliseconds(250)

    private var live: Bool { form == nil && node.bool("live") == true }

    private var drops: Bool { node.bool("drop") == true }

    private var plain: Bool { node.bool("plain") == true }

    private var secure: Bool { node.bool("secure") == true }

    private var searches: Bool { sidebarSlot != nil && node.id == sidebarField && live }

    private var mentions: [SDUIMention] { secure ? [] : node.mentions }

    private var lines: Int? {
        node.props["lines"]?.numberValue.flatMap { Int(exactly: $0) }.flatMap { $0 >= 2 ? min($0, 50) : nil }
    }

    private var addsLine: Bool { lines != nil && (desk != nil || node.limit != nil || form?.actionless == true && node.string("action") == nil) }

    var body: some View {
        field
            .focused($focused)
            .reportsFocus(.field, focused, slot: sidebarSlot.map { node.id == sidebarField ? $0 + SidebarField.suffix : $0 })
            .onFocusPending(router, initial: true) {
                if let sidebarSlot, node.id == sidebarField, router?.take(sidebarSlot + SidebarField.suffix) == true { focused = true }
                if let id = node.id, router?.pending?.node != nil, router?.take(sidebarSlot ?? dispatch.slot, node: id) == true {
                    if let formAnchor { scroll?.scrollTo(formAnchor) }
                    caretAtEnd = lines != nil
                    handed = sidebarSlot == nil && keysRefocus == nil
                    focused = true
                }
            }
            .modifier(DecisionField(id: node.id ?? "", focused: $focused) { caretAtEnd = lines != nil })
            .textFieldStyle(.plain)
            .font(node.bool("mono") == true ? theme.ui.monospaced() : theme.ui)
            .foregroundStyle(theme.foreground)
            .padding(.horizontal, theme.spacing.m)
            .padding(.vertical, lines == nil ? 0 : theme.spacing.s)
            .frame(minWidth: sidebarSlot == nil ? 160 : 0, idealWidth: 160, minHeight: theme.control, alignment: lines == nil ? .center : .topLeading)
            .clipped()
            .fieldChrome(focused: focused || targeted, error: node.overLimit(text) ?? node.string("error"), dashed: drops, bare: plain && !focused && !targeted && !hovering)
            .modifier(MentionPicker(mentions: mentions, id: node.id ?? "", focused: focused, text: text, pick: $mention))
            .onHover { hovering = $0 }
            .padding(.leading, plain ? -theme.spacing.m : 0)
            .overlay(alignment: .trailing) {
                if let treeHold, node.id == sidebarField {
                    HoldPill(hold: treeHold)
                        .padding(.trailing, theme.spacing.s)
                }
            }
            .padding(.bottom, searches ? theme.spacing.m : 0)
            .modifier(FileDrop(active: drops && remote == nil, targeted: $targeted, drop: drop))
            .onSubmit(submit)
            .modifier(ExitToKeys(refocus: keysRefocus, focused: focused))
            .keyMonitor(active: focused && addsLine, handle: addLine)
            .keyMonitor(active: focused && handed) { event in
                guard ExitToKeys.leaves(event) else { return false }
                focused = false
                return true
            }
            .onChange(of: focused) { _, now in
                if now, node.id == sidebarField { treeHold?.land() }
                if now, caretAtEnd {
                    caretAtEnd = false
                    DispatchQueue.main.async { FieldCaret.toEnd(of: text) }
                }
                if let id = node.id { form?.focus(id, now) }
                guard !now else { return }
                form?.flush()
                if !typed { sync(node.string("value")) }
            }
            .onChange(of: node.string("value"), initial: true) { _, value in
                if value == text { typed = false }
                if !secure, form?.autosave == true || live, focused, typed { return }
                sync(value)
                if let id = node.id { form?.hold.check(id, text, in: node) }
            }
            .onChange(of: text, initial: true) { _, value in
                if lines == nil, value.contains(where: \.isNewline) {
                    text = value.split(whereSeparator: \.isNewline).joined(separator: " ")
                    return
                }
                guard let id = node.id else { return }
                form?.values[id] = .string(value)
                form?.hold.check(id, value, in: node)
            }
            .onDisappear {
                if let id = node.id { form?.focus(id, false) }
            }
    }

    @ViewBuilder
    private var field: some View {
        if drops {
            HStack(spacing: theme.spacing.m) {
                Image(systemName: "paperclip")
                    .foregroundStyle(theme.muted)
                TextField("", text: binding).wrappingFieldHint(hint, shown: text.isEmpty) { focused = true }
            }
        } else if secure {
            SecureField("", text: binding).fieldHint(hint, shown: text.isEmpty)
        } else if let lines {
            TextField("", text: binding, axis: .vertical).lineLimit(2...lines).wrappingFieldHint(hint, shown: text.isEmpty) { focused = true }
        } else if searches {
            HStack(spacing: theme.spacing.m) {
                Image(systemName: "magnifyingglass")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                TextField("", text: binding).searchHint(hint, taken: pillWidth, shown: text.isEmpty)
            }
            .help(KeyEntryLabel.tooltip(hint, key: SidebarField.key))
        } else {
            TextField("", text: binding).wrappingFieldHint(hint, shown: text.isEmpty) { focused = true }
        }
    }

    /// The page is of another computer: a file of this Mac means nothing there.
    private var remote: ClientHost? { app?.hosts.host(dispatch.workspaceID).flatMap { $0.remote == nil ? nil : $0 } }

    private var hint: String {
        if drops, let remote { return "Paste a link or type a path on \(remote.name)" }
        return node.string("placeholder") ?? ""
    }

    private var pillWidth: CGFloat {
        guard let pending = treeHold?.pending, pending > 0 else { return 0 }
        return TextLines.width(HoldPill.label(pending), font: theme.nsFont(size: theme.typeSize - 1, bold: false)) + theme.spacing.xl
    }

    private func sync(_ value: String?) {
        // A secure field is cleared when the line ends. Do not revive it from FormState.
        let draft = secure ? nil : node.id.flatMap { form?.draft($0)?.stringValue }
        text = draft ?? value ?? ""
        typed = false
    }

    private var binding: Binding<String> {
        Binding(get: { text }, set: { value in
            guard value != text else { return }
            if drops, text.isEmpty, value == "@", filePicker != nil, remote == nil { return pickFile() }
            typed = true
            mention.typed(value, from: text, in: mentions)
            text = value
            if let id = node.id { form?.touch(id) }
            form?.edited(after: FormState.typingDelay)
            if live { schedule(value) }
        })
    }

    private func searchValue(_ text: String) -> JSONValue {
        node.id == "search" && dispatch.slot == AgentsSection.sidebarSlot ? AgentSearch.request(text) : .string(text)
    }

    private func schedule(_ value: String) {
        pending?.cancel()
        pending = Task { @MainActor in
            try? await Task.sleep(for: Self.liveDelay)
            guard !Task.isCancelled else { return }
            dispatch(node, .submit(searchValue(value)))
        }
    }

    private func submit() {
        pending?.cancel()
        guard !addsLine else { return }
        guard let form, node.string("action") == nil else {
            dispatch(node, .submit(searchValue(text)))
            if secure { sync(nil) }
            return
        }
        form.submit()
    }

    private func addLine(_ event: NSEvent) -> Bool {
        guard event.keyCode == 36 || event.keyCode == 76, event.modifierFlags.intersection([.command, .control, .option]).isEmpty,
              let editor = event.window?.firstResponder as? NSTextView, editor.isFieldEditor, !editor.hasMarkedText() else { return false }
        editor.insertNewlineIgnoringFieldEditor(nil)
        return true
    }

    private func pickFile() {
        let node = node
        let dispatch = dispatch
        let focus = $focused
        filePicker?.pick { path in
            dispatch(node, .named("drop", .array([.string(path)])))
            focus.wrappedValue = true
        }
    }

    private func drop(_ urls: [URL]) -> Bool {
        let files = urls.filter(\.isFileURL).map { $0.standardizedFileURL.path }
        if !files.isEmpty {
            // The field takes a path, and the other computer would read its own file under it.
            guard screen?.isLocal != false else {
                dispatch.banner?.show("This field takes files of the other computer. A file of this Mac can't be dropped here.")
                return true
            }
            dispatch(node, .named("drop", .array(files.map(JSONValue.string))))
            return true
        }
        guard let link = urls.first(where: { ["http", "https"].contains($0.scheme?.lowercased()) }) else { return false }
        text = link.absoluteString
        typed = true
        focused = true
        return true
    }
}

struct ToggleNodeView: View {
    let node: SDUINode

    @State private var isOn = false
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(FormState.self) private var form: FormState?
    @Environment(\.theme) private var theme

    private var disabled: Bool { node.bool("disabled") == true }

    var body: some View {
        control
            .tint(theme.accent)
            .disabled(disabled)
            .onChange(of: node.bool("value"), initial: true) { _, value in
                isOn = node.id.flatMap { form?.draft($0)?.boolValue } ?? value ?? false
            }
            .onChange(of: isOn, initial: true) { _, value in
                guard let id = node.id else { return }
                form?.values[id] = .bool(value)
            }
    }

    @ViewBuilder private var control: some View {
        let label = node.string("label") ?? ""
        if node.string("style") == "checkbox" {
            Toggle(isOn: Binding(get: { isOn }, set: change)) {
                Text(label)
                    .font(theme.ui)
                    .foregroundStyle(disabled ? theme.muted : theme.text2)
                    .lineLimit(1)
            }
            .toggleStyle(.checkbox)
            .controlSize(.small)
            .fixedSize()
            .modifier(FormStop(radius: theme.radius.s) { if !disabled { change(!isOn) } })
        } else if label.isEmpty {
            Toggle("", isOn: Binding(get: { isOn }, set: change))
                .toggleStyle(.switch)
                .controlSize(.mini)
                .labelsHidden()
        } else {
            HStack(spacing: theme.spacing.s) {
                Text(label)
                    .font(theme.ui)
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
                Toggle("", isOn: Binding(get: { isOn }, set: change))
                    .toggleStyle(.switch)
                    .controlSize(.mini)
                    .labelsHidden()
            }
        }
    }

    private func change(_ value: Bool) {
        isOn = value
        if let id = node.id {
            form?.values[id] = .bool(value)
            form?.touch(id)
        }
        form?.edited()
        if form == nil || node.string("action") != nil { dispatch(node, .toggle(value)) }
    }
}

struct RadioNodeView: View {
    let node: SDUINode

    @State private var hovering = false
    @State private var keyboardFocus = false
    @FocusState private var focused: Bool
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.theme) private var theme

    private var on: Bool { node.bool("on") == true }
    private var disabled: Bool { node.bool("disabled") == true }
    private var label: String { node.string("label") ?? "" }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            row
                .padding(.horizontal, theme.gutter)
            if !node.children.isEmpty {
                VStack(alignment: .leading, spacing: theme.spacing.s) {
                    SDUIChildren(node: node)
                }
                .padding(.leading, Self.mark + theme.spacing.s)
            }
        }
    }

    private static let mark: CGFloat = 14

    private var row: some View {
        Button(action: pick) {
            HStack(spacing: theme.spacing.s) {
                mark
                if !label.isEmpty {
                    Text(label)
                        .font(theme.ui)
                        .foregroundStyle(disabled ? theme.muted : theme.foreground)
                        .lineLimit(1)
                }
            }
            .frame(minHeight: theme.control + 6)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .focusable(!disabled, interactions: .activate)
        .focusEffectDisabled()
        .focused($focused)
        .onChange(of: focused) { _, now in
            keyboardFocus = now && !ButtonNodeView.mouseEvents.contains(NSApp.currentEvent?.type ?? .keyDown)
        }
        .onKeyPress(keys: [.space, .return]) { _ in
            pick()
            return .handled
        }
        .onHover { hovering = $0 }
        .accessibilityLabel(label)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private var mark: some View {
        ZStack {
            if on {
                Circle().fill(theme.accent)
                Circle().fill(theme.onAccent).frame(width: 6, height: 6)
            } else {
                Circle().fill(hovering && !disabled ? theme.hover : .clear)
                Circle().strokeBorder(theme.borderStrong, lineWidth: 1)
            }
        }
        .frame(width: Self.mark, height: Self.mark)
        .overlay {
            if keyboardFocus {
                Circle().stroke(theme.accent, lineWidth: theme.focusRing).padding(-3)
            }
        }
        .opacity(disabled ? 0.5 : 1)
    }

    private func pick() {
        guard !disabled, !on, let value = node.string("value") else { return }
        dispatch(node, .change(value))
    }
}

struct SelectNodeView: View {
    let node: SDUINode

    @State private var value = ""
    @FocusState private var focused: Bool
    @State private var hovering = false
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(FormState.self) private var form: FormState?
    @Environment(\.theme) private var theme
    @Environment(\.focusRouter) private var router
    @Environment(\.keysHandle) private var keysHandle
    @Environment(\.keysPane) private var keysPane

    private var plain: Bool { node.bool("plain") == true }

    @State private var anchor = SelectMenuAnchor()

    private static let opening = ["return", "space", "down"].compactMap(KeyCombo.init)

    private var options: [SDUIOption] { node.options() }

    private var label: String { options.first { $0.value == value }?.label ?? value }

    private var combo: KeyCombo? { ShortcutOverrides.shared.combos(node.string("shortcut"), slot: dispatch.slot).first }

    private var key: String? { ShortcutOverrides.shared.label(node.string("shortcut"), slot: dispatch.slot) }

    var body: some View {
        Group {
            if node.bool("inline") == true { choices } else { field }
        }
        .onChange(of: node.string("value"), initial: true) { _, current in
            let draft = node.string("action") == nil ? node.id.flatMap { form?.draft($0)?.stringValue } : nil
            value = draft ?? current ?? options.first?.value ?? ""
        }
        .onChange(of: value, initial: true) { _, current in
            guard let id = node.id else { return }
            form?.values[id] = .string(current)
        }
    }

    private var choices: some View {
        let segments = SegmentedChoice(title: node.id ?? "", selection: value, options: options.map { ($0.value, $0.label) }, set: choose)
        return ViewThatFits(in: .horizontal) {
            segments
            VStack(alignment: .leading, spacing: theme.spacing.s) {
                ForEach(options) { option in
                    Button { segments.set(option.value) } label: {
                        Label(option.label, systemImage: "checkmark")
                            .labelStyle(CheckedLabel(on: option.value == value))
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .focusable(false)
                    .accessibilityAddTraits(option.value == value ? .isSelected : [])
                }
            }
        }
        .modifier(FormStop(step: { segments.step($0) }))
        .testNode("\(node.id ?? "select").choice", role: "segmented", label: label)
    }

    private var field: some View {
        ViewThatFits(in: .horizontal) {
            menu
                .fixedSize()
            menu
        }
        .background(SelectMenuAnchorView(anchor: anchor))
        .keyMonitor(active: combo != nil, handle: openFromKey)
        .help(KeyEntryLabel.tooltip(label, key: key))
        .testMenu("\(node.id ?? "select").menu", options.map { LayoutMenuItem(title: $0.label) })
        .padding(.horizontal, theme.spacing.m)
        .frame(height: theme.control)
        .fieldChrome(focused: focused, error: node.string("error"), bare: plain && !hovering && !focused)
        .focusable(keysHandle != nil)
        .focusEffectDisabled()
        .focused($focused)
        .keyMonitor(active: focused, handle: handle)
        .reportsFocus(keysPane ?? .field, focused)
        .onFocusPending(router, initial: true) {
            guard let id = node.id, router?.pending?.node != nil, router?.take(dispatch.slot, node: id) == true else { return }
            Task { focused = true }
        }
        .onHover { hovering = $0 }
        .padding(.leading, plain ? -theme.spacing.m - theme.spacing.xs : 0)
    }

    private var menu: some View {
        Menu {
            ForEach(options) { option in
                Button(option.label) { choose(option.value) }
            }
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.s) {
                Text(label)
                    .font(theme.ui)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.tail)
                Image(systemName: "chevron.down")
                    .font(.system(size: max(8, theme.uiSize - 3), weight: .semibold))
                    .foregroundStyle(theme.muted)
                    .alignmentGuide(.firstTextBaseline) { $0[.firstTextBaseline] + 1 }
            }
            .padding(.horizontal, theme.spacing.xs)
            .contentShape(Rectangle())
        }
        .menuStyle(.button)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .environment(\.colorScheme, theme.isDark ? .dark : .light)
    }

    private func handle(_ event: NSEvent) -> Bool {
        if Self.opening.contains(where: { $0.fires(on: event) }) { return openMenu() }
        return keysHandle?(event) ?? false
    }

    private func openFromKey(_ event: NSEvent) -> Bool {
        combo?.fires(on: event) == true && openMenu()
    }

    private func openMenu() -> Bool {
        guard let view = anchor.view else { return false }
        let menu = NSMenu()
        for option in options {
            let item = SelectMenuItem(title: option.label) { choose(option.value) }
            item.state = option.value == value ? .on : .off
            menu.addItem(item)
        }
        let current = menu.items.first { $0.state == .on }
        DispatchQueue.main.async {
            menu.popUp(positioning: current, at: NSPoint(x: 0, y: view.isFlipped ? 0 : view.bounds.height), in: view)
        }
        return true
    }

    private func choose(_ option: String) {
        value = option
        if let id = node.id {
            form?.values[id] = .string(option)
            form?.touch(id)
        }
        form?.edited()
        if form == nil || node.string("action") != nil { dispatch(node, .change(option)) }
    }
}

private struct CheckedLabel: LabelStyle {
    let on: Bool
    @Environment(\.theme) private var theme

    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: theme.spacing.m) {
            configuration.icon.foregroundStyle(theme.accent).opacity(on ? 1 : 0)
            configuration.title.font(theme.ui).foregroundStyle(on ? theme.foreground : theme.text2)
        }
    }
}

final class SelectMenuAnchor {
    weak var view: NSView?
}

struct SelectMenuAnchorView: NSViewRepresentable {
    let anchor: SelectMenuAnchor

    func makeNSView(context: Context) -> NSView {
        let view = NSView()
        anchor.view = view
        return view
    }

    func updateNSView(_ view: NSView, context: Context) {
        anchor.view = view
    }
}

final class SelectMenuItem: NSMenuItem {
    private let pick: () -> Void

    init(title: String, pick: @escaping () -> Void) {
        self.pick = pick
        super.init(title: title, action: #selector(fire), keyEquivalent: "")
        target = self
    }

    required init(coder: NSCoder) {
        fatalError("init(coder:) is not supported")
    }

    @objc private func fire() {
        pick()
    }
}

extension View {
    func fieldChrome(focused: Bool, error: String? = nil, dashed: Bool = false, bare: Bool = false) -> some View {
        modifier(FieldChrome(focused: focused, error: error.flatMap { $0.isEmpty ? nil : $0 }, dashed: dashed, bare: bare))
    }
}

private struct FieldChrome: ViewModifier {
    let focused: Bool
    let error: String?
    var dashed = false
    var bare = false

    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        let tone = error == nil ? theme.accent : theme.dangerInk
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            content
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(bare ? .clear : theme.background))
                .overlay(RoundedRectangle(cornerRadius: theme.radius.m).stroke(focused || error != nil ? tone : bare ? .clear : theme.borderStrong, style: StrokeStyle(lineWidth: 1, dash: dashed && !focused && error == nil ? [4, 3] : [])))
                .background(RoundedRectangle(cornerRadius: theme.radius.m).stroke(focused ? theme.toneBg(tone) : .clear, lineWidth: 6))
            if let error {
                Text(error)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.dangerInk)
                    .lineLimit(3)
                    .truncationMode(.tail)
                    .fixedSize(horizontal: false, vertical: true)
                    .help(error)
            }
        }
    }
}

@MainActor
enum MenuKeys {
    static func claims(_ menu: NSMenu, _ event: NSEvent) -> Bool {
        item(in: menu, matching: event) != nil
    }

    static func item(in menu: NSMenu, matching event: NSEvent) -> NSMenuItem? {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        let key = (event.charactersIgnoringModifiers?.lowercased() ?? "").replacingOccurrences(of: "\u{7f}", with: "\u{8}")
        for item in menu.items {
            if let found = item.submenu.flatMap({ Self.item(in: $0, matching: event) }) { return found }
            guard !item.keyEquivalent.isEmpty else { continue }
            if item.keyEquivalentModifierMask.contains(.function), !event.modifierFlags.contains(.function) { continue }
            var mask = item.keyEquivalentModifierMask.intersection([.command, .control, .option, .shift])
            if item.keyEquivalent != item.keyEquivalent.lowercased() { mask.insert(.shift) }
            if item.keyEquivalent.lowercased() == key, mask == flags { return item }
        }
        return nil
    }
}

struct ExitToKeys: ViewModifier {
    let refocus: KeysRefocus?
    let focused: Bool

    func body(content: Content) -> some View {
        if let refocus {
            content
                .onExitCommand { refocus.take() }
                .keyMonitor(active: focused) { event in
                    guard Self.leaves(event) else { return false }
                    refocus.take()
                    return true
                }
        } else {
            content
        }
    }

    static func leaves(_ event: NSEvent) -> Bool {
        guard event.keyCode == 53, event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty else { return false }
        return (event.window?.firstResponder as? NSTextInputClient)?.hasMarkedText() != true
    }
}

extension View {
    func fieldHint(_ text: String, shown: Bool) -> some View {
        accessibilityLabel(text)
            .overlay(alignment: .leading) {
                if shown, !text.isEmpty {
                    FieldHint(text: text)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
            }
    }

    /// The whole prompt of a sidebar search, else a shorter one that fits beside the pill of held changes.
    func searchHint(_ text: String, taken: CGFloat, shown: Bool) -> some View {
        accessibilityLabel(text)
            .overlay(alignment: .leading) {
                if shown, !text.isEmpty {
                    ViewThatFits(in: .horizontal) {
                        FieldHint(text: text).fixedSize()
                        if text.contains("#") { FieldHint(text: "Find or #123").fixedSize() }
                        FieldHint(text: "Search").wholeText()
                    }
                    .padding(.trailing, taken)
                }
            }
    }

    func wrappingFieldHint(_ text: String, shown: Bool, focus: @escaping () -> Void) -> some View {
        WrappingHintLayout {
            accessibilityLabel(text)
            if shown, !text.isEmpty {
                FieldHint(text: text)
                    .lineLimit(nil)
            }
        }
        .contentShape(Rectangle())
        .onTapGesture(perform: focus)
    }
}

private struct FieldHint: View {
    let text: String
    @Environment(\.theme) private var theme

    var body: some View {
        Text(text)
            .foregroundStyle(theme.muted)
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }
}

private struct WrappingHintLayout: Layout {
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let field = subviews[0].sizeThatFits(proposal)
        let hint = subviews.dropFirst().first?.sizeThatFits(ProposedViewSize(width: field.width, height: nil))
        return CGSize(width: field.width, height: max(field.height, hint?.height ?? 0))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for subview in subviews {
            subview.place(at: bounds.origin, proposal: ProposedViewSize(width: bounds.width, height: nil))
        }
    }
}

struct DecisionField: ViewModifier {
    let id: String
    var focused: FocusState<Bool>.Binding
    var handed: () -> Void = {}

    @Environment(\.decisionDesk) private var desk

    func body(content: Content) -> some View {
        content
            .onChange(of: focused.wrappedValue) { _, now in desk?.typing(id, now) }
            .onDisappear { desk?.typing(id, false) }
            .background(Color.clear.onChange(of: desk?.field, initial: true) { _, field in
                guard field == id else { return }
                desk?.field = nil
                handed()
                focused.wrappedValue = true
            })
    }
}

@MainActor
enum FieldCaret {
    private static let tries = 25
    private static let pause = Duration.milliseconds(10)

    static func editor(of text: String) -> NSTextView? {
        NSApp.windows.lazy.compactMap { $0.firstResponder as? NSTextView }.first { $0.isFieldEditor && $0.string == text }
    }

    @discardableResult
    static func toEnd(of text: String) -> Bool {
        var found = false
        for window in NSApp.windows {
            guard let editor = window.firstResponder as? NSTextView, editor.isFieldEditor, editor.string == text else { continue }
            editor.setSelectedRange(NSRange(location: editor.string.utf16.count, length: 0))
            found = true
        }
        return found
    }

    static func toEndWhenFocused(of text: @MainActor () -> String) async {
        for _ in 0..<tries {
            if toEnd(of: text()) { return }
            try? await Task.sleep(for: pause)
        }
    }
}
