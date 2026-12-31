import AppKit
import SwiftUI

import ClubmateKit

struct CommandPaletteView: View {
    let make: () -> PaletteModel
    let run: (PaletteChoice) -> Void
    let dismiss: () -> Void

    @State private var model: PaletteModel?
    @State private var width = Self.width
    @Environment(\.theme) private var theme

    private static let width: CGFloat = 640
    private static let sideWidth: CGFloat = 238
    private static let iconWidth: CGFloat = 14

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: theme.gutter) {
                PaletteField(
                    text: Binding { model?.text ?? "" } set: { model?.update($0) },
                    placeholder: PaletteModel.placeholder,
                    move: { model?.move($0) }, submit: { model?.submit() }, cancel: dismiss
                )
                if model?.text.isEmpty != false {
                    Text(PaletteModel.hint)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .fixedSize()
                }
            }
            .frame(height: 30)
            .padding(.horizontal, inset)
            theme.border.frame(height: 1)
            VStack(spacing: 0) {
                if let note = model?.note {
                    Text(note)
                        .font(theme.ui)
                        .foregroundStyle(theme.muted)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, inset)
                        .frame(height: theme.rowHeight + 2)
                }
                ForEach(model?.rows ?? []) { row in
                    if row.ruled { theme.border.frame(height: 1).padding(.vertical, theme.spacing.s) }
                    line(row, selected: row.id == model?.selection)
                        .testRow(row.id, label: [row.number.map { "#\($0)" }, row.title, row.side].compactMap(\.self).joined(separator: " | "), selected: row.id == model?.selection)
                        .onTapGesture { model?.choose(row.id) }
                }
            }
            .padding(.vertical, theme.spacing.s)
            .environment(\.sduiParent, "palette")
        }
        .frame(maxWidth: Self.width)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .background(theme.surface3)
        .clipShape(RoundedRectangle(cornerRadius: theme.radius.xl))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.xl).stroke(theme.borderStrong, lineWidth: 1))
        .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
        .testNode("palette", role: "list", label: model?.text ?? "")
        .onAppear {
            guard model == nil else { return }
            let made = make()
            made.chosen = { choice in
                dismiss()
                run(choice)
            }
            model = made
        }
        .onDisappear { model?.close() }
    }

    private var inset: CGFloat { theme.gutter * 1.5 }

    private func line(_ row: PaletteRow, selected: Bool) -> some View {
        HStack(spacing: theme.spacing.m) {
            if model?.bare != true {
                Image(systemName: symbol(row.icon))
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .frame(width: Self.iconWidth)
            }
            Text(title(row))
                .truncationMode(.label)
                .help(row.title)
            Spacer(minLength: 0)
            Text(row.side)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .truncationMode(row.icon == .thing(.doc) ? .head : .label)
                .frame(maxWidth: Self.sideWidth, alignment: .trailing)
                .fixedSize(horizontal: sideWidth(row) < Self.sideWidth, vertical: false)
                .help(row.side)
        }
        .font(theme.ui)
        .lineLimit(1)
        .padding(.horizontal, inset)
        .frame(height: theme.rowHeight + 2)
        .rowHighlight(selected ? theme.selected : .clear, bar: selected ? theme.accent : nil, text: inset)
        .contentShape(Rectangle())
    }

    private func title(_ row: PaletteRow) -> AttributedString {
        let ink = row.ended ? theme.text2 : theme.foreground
        var number = AttributedString(row.number.map { "#\($0) " } ?? "")
        number.foregroundColor = row.numberMatches ? theme.foreground : theme.muted
        if row.numberMatches { number.font = theme.strong }
        let font = theme.nsFont(size: theme.uiSize, bold: false)
        let side = row.side.isEmpty ? 0 : min(sideWidth(row), Self.sideWidth) + theme.spacing.m
        let free = width - inset * 2 - Self.iconWidth - theme.spacing.m - side - measure(String(number.characters), font)
        let length = row.title.utf16.count
        let whole = row.match == nil ? 0 : measure(row.title, font)
        let (text, match) = whole > free ? PaletteFit.cut(row.title, match: row.match, room: Int(free / (whole / CGFloat(length)))) : (row.title, row.match)
        var title = AttributedString(text)
        title.foregroundColor = ink
        if let match, let range = Range(NSRange(match), in: title) { title[range].font = theme.strong }
        return number + title
    }

    private func sideWidth(_ row: PaletteRow) -> CGFloat {
        measure(row.side, theme.nsFont(size: theme.uiSize - 1, bold: false)).rounded(.up)
    }

    private func measure(_ text: String, _ font: NSFont) -> CGFloat {
        text.isEmpty ? 0 : (text as NSString).size(withAttributes: [.font: font]).width
    }

    private func symbol(_ icon: PaletteRow.Icon) -> String {
        switch icon {
        case .thing(.session): "sparkles"
        case .thing(.task): "checklist"
        case .thing(.card): "square.grid.3x2"
        case .thing(.wiki): "book.closed"
        case .thing(.doc): "doc.richtext"
        case .command: "command"
        case .search: "magnifyingglass"
        }
    }
}

struct PaletteField: NSViewRepresentable {
    @Binding var text: String
    let placeholder: String
    let move: (Int) -> Void
    let submit: () -> Void
    let cancel: () -> Void
    var alternateSubmit: (() -> Void)?
    /// ⌘↩.
    var commandSubmit: (() -> Void)?
    var autofocus = true
    var fontSize: CGFloat = 13
    var claim = 0
    var onFocus: ((Bool) -> Void)?

    @Environment(\.theme) private var theme

    func makeCoordinator() -> Coordinator {
        Coordinator(self)
    }

    func makeNSView(context: Context) -> PaletteTextField {
        let field = PaletteTextField()
        field.isBordered = false
        field.drawsBackground = false
        field.focusRingType = .none
        field.placeholderString = placeholder
        field.font = theme.nsFont(size: fontSize, bold: false)
        field.autofocus = autofocus
        field.delegate = context.coordinator
        field.onBecomeFirst = { [weak coordinator = context.coordinator] in coordinator?.parent.onFocus?(true) }
        field.onCommandReturn = { [weak coordinator = context.coordinator] in
            guard let submit = coordinator?.parent.commandSubmit else { return false }
            submit()
            return true
        }
        field.onListKey = { [weak coordinator = context.coordinator] action in
            guard let parent = coordinator?.parent else { return false }
            switch action {
            case .move(let delta): parent.move(delta)
            case .open: parent.submit()
            }
            return true
        }
        return field
    }

    func updateNSView(_ field: PaletteTextField, context: Context) {
        context.coordinator.parent = self
        field.textColor = NSColor(theme.foreground)
        if let typed = context.coordinator.typed {
            if text == typed { context.coordinator.typed = nil }
        } else if field.stringValue != text {
            field.stringValue = text
        }
        context.coordinator.syncPlaceholder(field)
        if claim != context.coordinator.claimed {
            context.coordinator.claimed = claim
            DispatchQueue.main.async { [weak field] in
                guard let field, let window = field.window, field.currentEditor() == nil else { return }
                window.makeFirstResponder(field)
            }
        }
    }

    @MainActor
    final class Coordinator: NSObject, NSTextFieldDelegate {
        var parent: PaletteField
        var claimed = 0
        var typed: String?

        init(_ parent: PaletteField) {
            self.parent = parent
        }

        func controlTextDidChange(_ notification: Notification) {
            guard let field = notification.object as? NSTextField else { return }
            typed = field.stringValue
            parent.text = field.stringValue
            syncPlaceholder(field)
        }

        func controlTextDidEndEditing(_ notification: Notification) {
            parent.onFocus?(false)
        }

        func syncPlaceholder(_ field: NSTextField) {
            let placeholder = field.stringValue.isEmpty ? parent.placeholder : nil
            if field.placeholderString != placeholder { field.placeholderString = placeholder }
        }

        func control(_ control: NSControl, textView: NSTextView, doCommandBy selector: Selector) -> Bool {
            switch selector {
            case #selector(NSResponder.moveUp(_:)): parent.move(-1)
            case #selector(NSResponder.moveDown(_:)): parent.move(1)
            case #selector(NSResponder.insertNewline(_:)): parent.submit()
            case #selector(NSResponder.insertNewlineIgnoringFieldEditor(_:)):
                guard let alternate = parent.alternateSubmit else { return false }
                alternate()
            case #selector(NSResponder.cancelOperation(_:)): parent.cancel()
            default: return false
            }
            return true
        }
    }
}

@MainActor
protocol OverlayField: NSView {
    var previous: NSView? { get set }
    var previousSelection: NSRange? { get set }
    var autofocus: Bool { get }
}

@MainActor
enum OverlayFocus {
    static func isShown(in window: NSWindow) -> Bool {
        owner(of: window.firstResponder) != nil
    }

    static func focusIfUnfocused(in window: NSWindow) -> Bool {
        guard !isShown(in: window), let field = window.contentView.flatMap(firstAutofocus) else { return false }
        return window.makeFirstResponder(field)
    }

    static func owner(of responder: NSResponder?) -> (any OverlayField)? {
        responder as? any OverlayField ?? (responder as? NSTextView)?.delegate as? any OverlayField
    }

    static func take(_ field: any OverlayField, in window: NSWindow) {
        remember(window.firstResponder, for: field)
        window.makeFirstResponder(field)
    }

    static func remember(_ responder: NSResponder?, for field: any OverlayField) {
        if let overlay = owner(of: responder) {
            field.previous = overlay.previous
            field.previousSelection = overlay.previousSelection
        } else if let editor = responder as? NSTextView, editor.isFieldEditor, let edited = editor.delegate as? NSView {
            field.previous = edited
            field.previousSelection = editor.selectedRange()
        } else {
            field.previous = responder as? NSView
            field.previousSelection = nil
        }
    }

    static func giveBack(_ field: any OverlayField) {
        guard let window = field.window, let previous = field.previous, previous.window === window,
              field.autofocus && window.firstResponder === window || owner(of: window.firstResponder) === field else { return }
        window.makeFirstResponder(previous)
        if let selection = field.previousSelection, let editor = (previous as? NSTextField)?.currentEditor(), NSMaxRange(selection) <= (editor.string as NSString).length {
            editor.selectedRange = selection
        }
    }

    private static func firstAutofocus(in view: NSView) -> (any OverlayField)? {
        if let field = view as? any OverlayField, field.autofocus { return field }
        return view.subviews.lazy.compactMap(firstAutofocus).first
    }
}

final class PaletteTextField: NSTextField, OverlayField {
    weak var previous: NSView?
    var previousSelection: NSRange?

    var autofocus = true
    var onListKey: ((ListKeyAction) -> Bool)?
    var onBecomeFirst: (() -> Void)?
    var onCommandReturn: (() -> Bool)?

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        let flags = event.modifierFlags.intersection(.deviceIndependentFlagsMask)
        if event.keyCode == 36, flags == .command, OverlayFocus.owner(of: window?.firstResponder) === self, onCommandReturn?() == true { return true }
        guard let window, OverlayFocus.owner(of: window.firstResponder) === self,
              let action = ListKeys.action(
                keyCode: event.keyCode,
                control: flags.contains(.control),
                command: flags.contains(.command),
                option: flags.contains(.option)
              ),
              onListKey?(action) == true else { return super.performKeyEquivalent(with: event) }
        return true
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard autofocus, let window else { return }
        guard !window.isVisible else { return OverlayFocus.take(self, in: window) }
        // A popover gives the field an editor of its own when it shows. An editor from before stays in the field with the placeholder.
        DispatchQueue.main.async { [weak self] in
            guard let self, let window = self.window, OverlayFocus.owner(of: window.firstResponder) !== self else { return }
            OverlayFocus.take(self, in: window)
        }
    }

    override func becomeFirstResponder() -> Bool {
        if !autofocus, let responder = window?.firstResponder, OverlayFocus.owner(of: responder) !== self {
            OverlayFocus.remember(responder, for: self)
        }
        let accepted = super.becomeFirstResponder()
        if accepted { onBecomeFirst?() }
        return accepted
    }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        if newWindow == nil { OverlayFocus.giveBack(self) }
        super.viewWillMove(toWindow: newWindow)
    }
}

extension View {
    func commandPalette(_ session: WorkspaceSession?, make: @escaping () -> PaletteModel, run: @escaping (PaletteChoice) -> Void) -> some View {
        overlay(alignment: .top) {
            if let session, session.overlay == .palette {
                CommandPaletteView(make: make, run: run) { session.close(.palette) }
                    .onClickOutside { session.close(.palette) }
                    .padding(.top, Theme.fallback.spacing.overlay)
                    .padding(.horizontal, Theme.fallback.spacing.xl)
            }
        }
    }
}
