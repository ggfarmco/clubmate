import AppKit
import Observation
import SwiftUI

import ClubmateKit

@MainActor
@Observable
final class SDUIPopover {
    static let dismissAction = "dismiss"
    static let width: CGFloat = 440
    static let createCursor = "\u{0}create"

    @ObservationIgnored var dismiss: () -> Void = {}
    @ObservationIgnored var submit: (() -> Void)?
    @ObservationIgnored var keys: ((String) -> Bool)?
    @ObservationIgnored var blocked = false
    @ObservationIgnored var held = false
    @ObservationIgnored var listFocused = false
    var cursor: String?
    var query = ""
    var footer: String?

    var cursorValue: JSONValue {
        .object(["cursor": .string(cursor == Self.createCursor ? "" : cursor ?? ""), "text": .string(query)])
    }

    static func keyName(_ event: NSEvent) -> String? {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        switch (event.keyCode, flags) {
        case (48, []): return "tab"
        case (48, .shift): return "shift+tab"
        case (53, []): return "esc"
        case (36, .command), (76, .command): return "cmd+return"
        default: return nil
        }
    }

    static func keyLabel(_ node: SDUINode) -> String? {
        switch node.string("action") {
        case nil: "↩"
        case dismissAction: "⎋"
        default: nil
        }
    }

    static func submits(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        let responder = event.window?.firstResponder
        guard [36, 76].contains(event.keyCode), (responder as? NSTextInputClient)?.hasMarkedText() != true else { return false }
        return flags == .command || flags.isEmpty && !(responder is NSTextView)
    }

    func handle(_ event: NSEvent) -> Bool {
        if blocked && Self.submits(event) { return true }
        if let name = Self.keyName(event), let keys, keys(name) { return true }
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        switch event.keyCode {
        case 53 where flags.isEmpty:
            dismiss()
            return true
        case 36, 76:
            if flags.isEmpty, listFocused { return false }
            guard Self.submits(event), let submit else { return false }
            submit()
            return true
        default:
            return false
        }
    }
}

private struct SDUIPopoverKey: EnvironmentKey {
    static let defaultValue: SDUIPopover? = nil
}

extension EnvironmentValues {
    var sduiPopover: SDUIPopover? {
        get { self[SDUIPopoverKey.self] }
        set { self[SDUIPopoverKey.self] = newValue }
    }
}

struct SDUIPopoverView: View {
    let form: SDUINode
    let popover: SDUIPopover

    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch

    private var reason: String? {
        let submit = form.actionRow?.children.first {
            $0.type == "button" && ($0.string("action") == nil || $0.bool("withForm") == true)
        }
        guard submit?.bool("disabled") == true else { return nil }
        return submit?.props["menu"]?["detail"]?.stringValue
    }

    private func installKeys() {
        popover.blocked = form.bool("disabled") == true || reason != nil
        let taken = Set(form.props["keys"]?.arrayValue?.compactMap(\.stringValue) ?? [])
        guard !taken.isEmpty else {
            popover.keys = nil
            return
        }
        let form = form
        let dispatch = dispatch
        let popover = popover
        popover.keys = { name in
            guard taken.contains(name) else { return false }
            var value = popover.cursorValue.objectValue ?? [:]
            value["key"] = .string(name)
            dispatch(form, .named(form.string("action") ?? "submit", .object(value)))
            return true
        }
    }

    var body: some View {
        VStack(spacing: theme.spacing.m) {
            if let reason {
                ScreenStrip(id: "screen.offline", text: reason, tone: theme.muted, action: nil)
            }
            SDUINodeView(node: form)
        }
            .onAppear(perform: installKeys)
            .onChange(of: form) { installKeys() }
            .environment(\.sduiPopover, popover)
            .environment(\.sduiHang, 0)
            .environment(\.sduiFlush, false)
            .padding(.horizontal, theme.gutter * 2)
            .frame(width: SDUIPopover.width, alignment: .leading)
            .fixedSize(horizontal: false, vertical: true)
            .glassPopover(theme.surface3)
            .keyMonitor(active: true, handle: popover.handle)
            .background(PopoverKeyWindow(takesFocus: form.firstNode(type: "textField") == nil))
    }
}

struct PopoverKeyWindow: NSViewRepresentable {
    /// False when a field of the popover takes the caret itself.
    var takesFocus = true

    func makeNSView(context: Context) -> PopoverKeyWindowView {
        let view = PopoverKeyWindowView()
        view.takesFocus = takesFocus
        return view
    }

    func updateNSView(_ view: PopoverKeyWindowView, context: Context) {}
}

final class PopoverKeyWindowView: NSView {
    var takesFocus = true

    override var acceptsFirstResponder: Bool { takesFocus }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        DispatchQueue.main.async { [weak self] in
            guard let self, let window else { return }
            if !window.isKeyWindow { window.makeKey() }
            // A popover answers with its parent's first responder until it has one of its own, and the keys then go to the composer behind it.
            if takesFocus, (window.firstResponder as? NSView).map({ $0.window !== window }) == true { window.makeFirstResponder(self) }
        }
    }
}

struct PopoverPresenter: ViewModifier {
    let target: String?
    let shown: Binding<Bool>

    func body(content: Content) -> some View {
        if let target {
            content.testPresenter(target, shown)
        } else {
            content
        }
    }
}

struct FileDrop: ViewModifier {
    let active: Bool
    @Binding var targeted: Bool
    let drop: ([URL]) -> Bool

    func body(content: Content) -> some View {
        if active {
            content.dropDestination(for: URL.self) { urls, _ in drop(urls) } isTargeted: { targeted = $0 }
        } else {
            content
        }
    }
}
