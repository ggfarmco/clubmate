import AppKit
import SwiftUI

import ClubmateKit

struct CommandPaletteView: View {
    let entries: [PaletteEntry]
    let run: (PaletteAction) -> Void
    let dismiss: () -> Void

    @State private var query = ""
    @State private var selection = 0
    @Environment(\.theme) private var theme

    private var ranked: [PaletteEntry] {
        Array(CommandPalette.rank(entries, query: query).prefix(12))
    }

    var body: some View {
        let rows = ranked
        VStack(spacing: 0) {
            PaletteField(text: $query, placeholder: "Type a command", move: move, submit: submit, cancel: dismiss)
                .frame(height: 30)
                .padding(.horizontal, theme.gutter)
            theme.border.frame(height: 1)
            VStack(spacing: 0) {
                ForEach(Array(rows.enumerated()), id: \.element.id) { index, entry in
                    row(entry, selected: index == selection)
                        .onTapGesture { choose(entry) }
                }
                if rows.isEmpty {
                    Text("No matches")
                        .font(theme.ui)
                        .foregroundStyle(theme.muted)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, theme.gutter * 1.5)
                        .frame(height: theme.rowHeight + 2)
                }
            }
            .padding(.vertical, theme.spacing.s)
        }
        .frame(width: 480)
        .background(theme.surface3)
        .clipShape(RoundedRectangle(cornerRadius: theme.radius.xl))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.xl).stroke(theme.borderStrong, lineWidth: 1))
        .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
        .onChange(of: query) { selection = 0 }
    }

    private func row(_ entry: PaletteEntry, selected: Bool) -> some View {
        HStack(spacing: theme.gutter) {
            Text(entry.title)
                .foregroundStyle(theme.foreground)
            Spacer(minLength: theme.gutter)
            Text(entry.detail)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
        }
        .font(theme.ui)
        .lineLimit(1)
        .padding(.horizontal, theme.gutter * 1.5)
        .frame(height: theme.rowHeight + 2)
        .background(selected ? theme.selected : .clear, ignoresSafeAreaEdges: [])
        .overlay(alignment: .leading) {
            if selected { theme.accent.frame(width: 2) }
        }
        .contentShape(Rectangle())
    }

    private func move(_ delta: Int) {
        let count = ranked.count
        guard count > 0 else { return }
        selection = (selection + delta + count) % count
    }

    private func submit() {
        let rows = ranked
        guard rows.indices.contains(selection) else { return }
        choose(rows[selection])
    }

    private func choose(_ entry: PaletteEntry) {
        dismiss()
        if let action = PaletteAction(entryID: entry.id) { run(action) }
    }
}

struct PaletteField: NSViewRepresentable {
    @Binding var text: String
    let placeholder: String
    let move: (Int) -> Void
    let submit: () -> Void
    let cancel: () -> Void
    var alternateSubmit: (() -> Void)?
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

final class PaletteTextField: NSTextField {
    private weak var previous: NSView?

    static func isShown(in window: NSWindow) -> Bool {
        owner(of: window.firstResponder) != nil
    }

    static func focusIfUnfocused(in window: NSWindow) -> Bool {
        guard !isShown(in: window), let field = window.contentView.flatMap(firstAutofocus) else { return false }
        return window.makeFirstResponder(field)
    }

    private static func firstAutofocus(in view: NSView) -> PaletteTextField? {
        if let field = view as? PaletteTextField, field.autofocus { return field }
        return view.subviews.lazy.compactMap(firstAutofocus).first
    }

    private static func owner(of responder: NSResponder?) -> PaletteTextField? {
        responder as? PaletteTextField ?? (responder as? NSTextView)?.delegate as? PaletteTextField
    }

    var autofocus = true
    var onListKey: ((ListKeyAction) -> Bool)?
    var onBecomeFirst: (() -> Void)?

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        let flags = event.modifierFlags.intersection(.deviceIndependentFlagsMask)
        guard let window, Self.owner(of: window.firstResponder) === self,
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
        remember(window.firstResponder)
        window.makeFirstResponder(self)
    }

    override func becomeFirstResponder() -> Bool {
        if !autofocus, let responder = window?.firstResponder, Self.owner(of: responder) !== self {
            remember(responder)
        }
        let accepted = super.becomeFirstResponder()
        if accepted { onBecomeFirst?() }
        return accepted
    }

    private func remember(_ responder: NSResponder?) {
        if let owner = Self.owner(of: responder) {
            previous = owner.previous
        } else {
            previous = responder as? NSView
        }
    }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        if newWindow == nil, let window, let previous, previous.window === window,
           autofocus && window.firstResponder === window || Self.owner(of: window.firstResponder) === self {
            window.makeFirstResponder(previous)
        }
        super.viewWillMove(toWindow: newWindow)
    }
}

extension View {
    func commandPalette(_ session: WorkspaceSession?, entries: @escaping () -> [PaletteEntry], run: @escaping (PaletteAction) -> Void) -> some View {
        overlay(alignment: .top) {
            if let session, session.overlay == .palette {
                CommandPaletteView(entries: entries(), run: run) { session.close(.palette) }
                    .onClickOutside { session.close(.palette) }
                    .padding(.top, Theme.fallback.spacing.overlay)
            }
        }
    }
}
