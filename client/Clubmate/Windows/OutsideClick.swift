import AppKit
import SwiftUI

extension View {
    func onClickOutside(or part: CGRect? = nil, _ action: @escaping @MainActor () -> Void) -> some View {
        background(OutsideClickMonitor(part: part, action: action))
    }
}

private struct OutsideClickMonitor: NSViewRepresentable {
    let part: CGRect?
    let action: @MainActor () -> Void

    func makeNSView(context: Context) -> OutsideClickView {
        OutsideClickView()
    }

    func updateNSView(_ view: OutsideClickView, context: Context) {
        view.action = action
        view.part = part
    }
}

final class OutsideClickView: NSView {
    var action: (@MainActor () -> Void)?
    var part: CGRect?

    private var monitor: Any?

    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard window != nil else { return remove() }
        guard monitor == nil else { return }
        monitor = LocalEvents.monitor([.leftMouseDown, .rightMouseDown, .otherMouseDown]) { [weak self] event in
            self?.check(event)
            return false
        }
    }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        super.viewWillMove(toWindow: newWindow)
        if newWindow == nil { remove() }
    }

    private func check(_ event: NSEvent) {
        guard let window, let action else { return }
        let point = convert(event.locationInWindow, from: nil)
        if event.window === window, bounds.contains(point) || part?.contains(CGPoint(x: point.x, y: bounds.height - point.y)) == true { return }
        Task { @MainActor in action() }
    }

    private func remove() {
        guard let monitor else { return }
        NSEvent.removeMonitor(monitor)
        self.monitor = nil
    }
}
