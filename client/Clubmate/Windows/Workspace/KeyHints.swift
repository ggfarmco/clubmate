import AppKit
import SwiftUI

import ClubmateKit

extension EnvironmentValues {
    @Entry var keyHint: KeyHint?
}

extension View {
    func keyHints() -> some View {
        modifier(KeyHints())
    }
}

private struct KeyHints: ViewModifier {
    @State private var hint: KeyHint?

    func body(content: Content) -> some View {
        content
            .environment(\.keyHint, hint)
            .background(KeyHintHold { hint = $0 })
    }
}

private struct KeyHintHold: NSViewRepresentable {
    let changed: @MainActor (KeyHint?) -> Void

    func makeNSView(context: Context) -> KeyHintHoldView {
        KeyHintHoldView()
    }

    func updateNSView(_ view: KeyHintHoldView, context: Context) {
        view.changed = changed
    }
}

final class KeyHintHoldView: NSView {
    var changed: (@MainActor (KeyHint?) -> Void)?

    private var monitor: Any?
    private var timer: Timer?
    private var pending: KeyHint?
    private var shown: KeyHint?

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
        guard event.window === window, window?.isKeyWindow == true, event.type == .flagsChanged else { return set(nil) }
        let flags = event.modifierFlags
        set(KeyHint.held(control: flags.contains(.control), command: flags.contains(.command), option: flags.contains(.option), shift: flags.contains(.shift)))
    }

    private func set(_ hint: KeyHint?) {
        guard hint != pending || hint == nil else { return }
        pending = hint
        timer?.invalidate()
        timer = nil
        if shown != nil, shown != hint { show(nil) }
        guard let hint else { return }
        timer = Timer.scheduledTimer(withTimeInterval: Self.delay, repeats: false) { [weak self] _ in
            MainActor.assumeIsolated { self?.show(hint) }
        }
    }

    private func show(_ hint: KeyHint?) {
        timer = nil
        guard shown != hint else { return }
        shown = hint
        changed?(hint)
    }

    private func remove() {
        set(nil)
        guard let monitor else { return }
        NSEvent.removeMonitor(monitor)
        self.monitor = nil
    }
}
