import AppKit
import SwiftUI

import ClubmateKit

extension EnvironmentValues {
    @Entry var dockHint = false
}

extension View {
    func keyHints() -> some View {
        modifier(KeyHints())
    }
}

private struct KeyHints: ViewModifier {
    @State private var hint = false

    func body(content: Content) -> some View {
        content
            .environment(\.dockHint, hint)
            .background(KeyHintHold { hint = $0 })
    }
}

private struct KeyHintHold: NSViewRepresentable {
    let changed: @MainActor (Bool) -> Void

    func makeNSView(context: Context) -> KeyHintHoldView {
        KeyHintHoldView()
    }

    func updateNSView(_ view: KeyHintHoldView, context: Context) {
        view.changed = changed
    }
}

final class KeyHintHoldView: NSView {
    var changed: (@MainActor (Bool) -> Void)?

    private var monitor: Any?
    private var timer: Timer?
    private var pending = false
    private var shown = false

    static let delay: TimeInterval = 0.5

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        super.viewWillMove(toWindow: newWindow)
        if newWindow == nil { remove() }
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard window != nil, monitor == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.flagsChanged, .keyDown, .leftMouseDown, .rightMouseDown]) { [weak self] event in
            MainActor.assumeIsolated { self?.observe(event) }
            return event
        }
    }

    private func observe(_ event: NSEvent) {
        guard event.window === window, window?.isKeyWindow == true, event.type == .flagsChanged else { return set(false) }
        let flags = event.modifierFlags
        set(KeyHint.dock(control: flags.contains(.control), command: flags.contains(.command), option: flags.contains(.option), shift: flags.contains(.shift)))
    }

    private func set(_ hint: Bool) {
        guard hint != pending || !hint else { return }
        pending = hint
        timer?.invalidate()
        timer = nil
        guard hint else { return show(false) }
        timer = Timer.scheduledTimer(withTimeInterval: Self.delay, repeats: false) { [weak self] _ in
            MainActor.assumeIsolated { self?.show(true) }
        }
    }

    private func show(_ hint: Bool) {
        timer = nil
        guard shown != hint else { return }
        shown = hint
        changed?(hint)
    }

    private func remove() {
        set(false)
        guard let monitor else { return }
        NSEvent.removeMonitor(monitor)
        self.monitor = nil
    }
}
