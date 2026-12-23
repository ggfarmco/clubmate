import AppKit
import SwiftUI

import ClubmateKit

extension EnvironmentValues {
    @Entry var paneCovered = false
}

enum KeyClaim: Int {
    case idle
    case docked
    case typed
}

extension View {
    func keyMonitor(active: Bool, overTerminals: Bool = false, fallback: Bool = false, gate: Bool = false, claims: (@MainActor (NSEvent) -> KeyClaim?)? = nil, handle: @escaping @MainActor (NSEvent) -> Bool) -> some View {
        background(KeyMonitor(active: active, overTerminals: overTerminals, fallback: fallback, gate: gate, claims: claims, handle: handle))
    }
}

private struct KeyMonitor: NSViewRepresentable {
    let active: Bool
    let overTerminals: Bool
    let fallback: Bool
    let gate: Bool
    let claims: (@MainActor (NSEvent) -> KeyClaim?)?
    let handle: @MainActor (NSEvent) -> Bool

    func makeNSView(context: Context) -> KeyMonitorView {
        KeyMonitorView()
    }

    func updateNSView(_ view: KeyMonitorView, context: Context) {
        view.handle = handle
        view.overTerminals = overTerminals
        view.fallback = fallback
        view.gate = gate
        view.claims = claims
        view.active = active && !context.environment.paneCovered
    }
}

final class KeyMonitorView: NSView {
    var handle: (@MainActor (NSEvent) -> Bool)?
    var overTerminals = false
    var fallback = false
    var gate = false
    var claims: (@MainActor (NSEvent) -> KeyClaim?)?
    var active = false {
        didSet { update() }
    }

    private var installed = false
    private var serial = 0

    private static let claimers = NSHashTable<KeyMonitorView>.weakObjects()
    private static let views = NSHashTable<KeyMonitorView>.weakObjects()
    private static var monitor: Any?
    private static var installs = 0

    static func ordered(_ views: [KeyMonitorView]) -> [KeyMonitorView] {
        views.sorted { ($0.turn, $0.serial) < ($1.turn, $1.serial) }
    }

    private var turn: Int { gate ? -1 : fallback ? 1 : 0 }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        super.viewWillMove(toWindow: newWindow)
        if newWindow == nil { remove() }
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        update()
    }

    private func update() {
        guard active, window != nil else { return remove() }
        if claims != nil { Self.claimers.add(self) }
        guard !installed else { return }
        installed = true
        Self.installs += 1
        serial = Self.installs
        Self.views.add(self)
        if Self.monitor == nil {
            Self.monitor = LocalEvents.monitor(.keyDown) { event in Self.ordered(Self.views.allObjects).contains { $0.deliver(event) } }
        }
        if TestMode.current { TestHarness.shared.register(self) }
    }

    func deliver(_ event: NSEvent) -> Bool {
        guard accepts(event) else { return false }
        if gate { return handle?(event) == true }
        let own = rank(of: event)
        if Self.claimers.allObjects.contains(where: { $0.rank(of: event) > own && $0.accepts(event) }) { return false }
        return handle?(event) == true
    }

    private func rank(of event: NSEvent) -> Int {
        claims?(event)?.rawValue ?? -1
    }

    private func accepts(_ event: NSEvent) -> Bool {
        guard installed, let window, event.window === window else { return false }
        if window.firstResponder is CaptureTextView { return false }
        if AskDocFocus.owns(window.firstResponder), !AskDocFocus.passes(event) { return false }
        return overTerminals || !(window.firstResponder is TerminalSurfaceView)
    }

    private func remove() {
        Self.claimers.remove(self)
        Self.views.remove(self)
        installed = false
    }
}
