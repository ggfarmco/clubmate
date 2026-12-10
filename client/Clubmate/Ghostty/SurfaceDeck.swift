import AppKit
import SwiftUI

import ClubmateKit

@MainActor
final class SurfaceDeck {
    weak var panes: PaneFocus?
    var takesKeys: (@MainActor (String) -> Bool)?
    var focusSerial: (@MainActor () -> Int)?
    private var hosts: [UUID: Host] = [:]
    private var views: [String: TerminalSurfaceView] = [:]
    private var slots: [String: String] = [:]
    private var mountedAt: [String: Date] = [:]
    private var placements = 0
    private var wanted: String?
    private var closed = false

    private struct Host {
        let container: SurfaceDeckView
        var claim: SurfaceClaim?
    }

    func container(for host: UUID) -> SurfaceDeckView {
        if let existing = hosts[host] { return existing.container }
        let container = SurfaceDeckView()
        container.onWindowChange = { [weak self] in self?.shown(self?.hosts[host]?.claim?.session) }
        hosts[host] = Host(container: container)
        return container
    }

    func place(_ sessionID: String, in host: UUID, slot: String = "") {
        _ = container(for: host)
        slots[sessionID] = slot
        guard !closed, hosts[host]?.claim?.session != sessionID || views[sessionID] == nil else { return }
        placements += 1
        hosts[host]?.claim = SurfaceClaim(host: host, session: sessionID, order: placements)
        if views[sessionID] == nil { mount(sessionID) }
        shown(sessionID)
    }

    private func shown(_ sessionID: String?) {
        guard let sessionID, sessionID != wanted, let slot = slots[sessionID], takesKeys?(slot) == false else { return apply(focus: sessionID) }
        apply(focus: nil)
    }

    func remove(_ sessionID: String, from host: UUID) {
        guard let removed = hosts[host], removed.claim.map({ $0.session == sessionID }) ?? true else { return }
        hosts[host] = nil
        removed.container.onWindowChange = nil
        if wanted == sessionID, !claimed(sessionID) { wanted = nil }
        apply(focus: nil)
    }

    func focus(_ sessionID: String) {
        guard let view = views[sessionID], view.window != nil, !view.isHidden else {
            wanted = sessionID
            return
        }
        wanted = nil
        view.focus()
    }

    func surfaceClosed(_ sessionID: String) {
        slots[sessionID] = nil
        unmount(sessionID)
    }

    private func claimed(_ sessionID: String) -> Bool {
        hosts.values.contains { $0.claim?.session == sessionID }
    }

    private func childExited(_ sessionID: String, closing: Bool) {
        let mountedFor = mountedAt[sessionID].map { Date().timeIntervalSince($0) } ?? 0
        let alive = SurfaceDeckPolicy.sessionListening(at: ClubmatePaths.resolve().sessionSocket(sessionID))
        let shown = claimed(sessionID)
        guard !closed, SurfaceDeckPolicy.shouldRemount(shown: shown, sessionAlive: alive, mountedFor: mountedFor) else {
            if closing {
                surfaceClosed(sessionID)
            } else if !closed, alive, !shown {
                unmount(sessionID)
            }
            return
        }
        ghosttyLog.notice("remounting terminal \(sessionID, privacy: .public): attach ended while the session lives")
        let hadFocus = views[sessionID].map { $0.window?.firstResponder === $0 } ?? false
        unmount(sessionID)
        mount(sessionID)
        apply(focus: hadFocus ? sessionID : nil)
    }

    private func unmount(_ sessionID: String) {
        mountedAt[sessionID] = nil
        guard let view = views.removeValue(forKey: sessionID) else { return }
        view.destroy()
        view.removeFromSuperview()
    }

    func closeAll() {
        closed = true
        guard !views.isEmpty else { return }
        ghosttyLog.notice("freeing \(self.views.count, privacy: .public) surfaces")
        views.keys.forEach(surfaceClosed)
    }

    private func mount(_ sessionID: String) {
        let view = TerminalSurfaceView(sessionID: sessionID)
        view.onClose = { [weak self] in self?.childExited(sessionID, closing: true) }
        view.onChildExited = { [weak self] in self?.childExited(sessionID, closing: false) }
        view.onFocus = { [weak self] focused in self?.panes?.report(.terminal, from: "terminal:" + sessionID, slot: self?.slots[sessionID], focused: focused) }
        view.focusSerial = { [weak self] in self?.focusSerial?() ?? 0 }
        view.autoresizingMask = [.width, .height]
        view.setVisible(false)
        views[sessionID] = view
        mountedAt[sessionID] = Date()
    }

    private func apply(focus: String?) {
        let claims = hosts.values.compactMap { host in
            host.claim.map { SurfaceClaim(host: $0.host, session: $0.session, order: $0.order, onScreen: host.container.window != nil) }
        }
        let placement = SurfaceDeckPolicy.placement(claims)
        for (id, view) in views {
            guard let container = placement[id].flatMap({ hosts[$0]?.container }) else {
                detach(view)
                continue
            }
            if view.superview !== container {
                detach(view)
                view.frame = container.bounds
                container.addSubview(view)
            }
            view.setVisible(container.window != nil)
        }
        if let focus {
            self.focus(focus)
        } else if let wanted, let view = views[wanted], view.window != nil, !view.isHidden {
            self.wanted = nil
            view.focus()
        }
    }

    private func detach(_ view: TerminalSurfaceView) {
        if let window = view.window, window.firstResponder === view { window.makeFirstResponder(nil) }
        view.setVisible(false)
        view.removeFromSuperview()
    }
}

final class SurfaceDeckView: NSView {
    var onWindowChange: (() -> Void)?

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        onWindowChange?()
    }
}

private struct SurfaceDeckKey: EnvironmentKey {
    static let defaultValue: SurfaceDeck? = nil
}

extension EnvironmentValues {
    var surfaceDeck: SurfaceDeck? {
        get { self[SurfaceDeckKey.self] }
        set { self[SurfaceDeckKey.self] = newValue }
    }
}
