import AppKit
import Foundation
import Observation
import SwiftUI

import ClubmateKit

@MainActor
@Observable
final class WindowRouter {
    private(set) var switcherWindow: String?
    private(set) var inboxWindow: String?
    private(set) var launched = false
    private let layout = WindowLayout(defaults: TestMode.defaults)

    @ObservationIgnored private(set) var keyWindowID: String?
    @ObservationIgnored private var openWindow: OpenWindowAction?
    @ObservationIgnored private let hosts = NSMapTable<NSString, NSWindow>.strongToWeakObjects()
    @ObservationIgnored private var captured: [String: Double] = [:]
    @ObservationIgnored private var thumbnails: Timer?

    private static let thumbnailEvery: TimeInterval = 2
    private static let thumbnailIdle: TimeInterval = 1
    @ObservationIgnored private var shownWindows: Set<String> = []
    @ObservationIgnored private var restored = false
    @ObservationIgnored private let sessions: SessionRegistry
    @ObservationIgnored private let opened: (Set<String>) -> Void
    @ObservationIgnored private let touched: (String) -> Void
    @ObservationIgnored private let focused: () -> Void

    init(
        sessions: SessionRegistry,
        opened: @escaping (Set<String>) -> Void,
        touched: @escaping (String) -> Void,
        focused: @escaping () -> Void
    ) {
        self.sessions = sessions
        self.opened = opened
        self.touched = touched
        self.focused = focused
    }

    func launch(_ openWindow: OpenWindowAction) {
        self.openWindow = openWindow
        guard !launched else { return }
        launched = true
        startThumbnails()
        for window in layout.windows where !shownWindows.contains(window.id) {
            openWindow(value: window.id)
        }
    }

    func terminating() {
        layout.terminating()
    }

    func window(_ id: String) -> LayoutWindow? {
        layout.window(id)
    }

    func window(holding workspace: String) -> String? {
        layout.windows.first { $0.workspaces.contains(workspace) }?.id
    }

    func host(_ window: String) -> NSWindow? {
        hosts.object(forKey: window as NSString)
    }

    var hasWindow: Bool { !layout.windows.isEmpty }

    var firstWindow: String? {
        layout.windows.first { host($0.id) != nil }?.id
    }

    var openWorkspaces: Set<String> {
        layout.workspaces
    }

    var activeWorkspace: String? {
        layout.activeWorkspace(preferring: keyWindowID)
    }

    var keyWorkspace: (workspaceID: String?, window: NSWindow?) {
        (keyWindowID.flatMap { layout.window($0)?.active }, keyWindowID.flatMap(host))
    }

    func reportWindow(_ workspaceID: String) -> String? {
        let shown = layout.windows.filter { host($0.id) != nil }
        return shown.first { $0.active == workspaceID }?.id ?? shown.first { $0.workspaces.contains(workspaceID) }?.id ?? keyWindowID.flatMap { id in shown.first { $0.id == id }?.id } ?? shown.first?.id
    }

    var attentionWindow: NSWindow? {
        keyWindowID.flatMap(host) ?? layout.windows.lazy.compactMap { self.host($0.id) }.first
    }

    func claimWindow() -> String {
        let id = layout.claim(excluding: shownWindows)
        shownWindows.insert(id)
        return id
    }

    func windowShown(_ window: String) {
        shownWindows.insert(window)
    }

    func open(_ workspaceID: String, in target: String? = nil) {
        let preferred = target ?? keyWindowID ?? layout.windows.last?.id
        let window = layout.open(workspaceID, preferring: preferred)
        syncSessions()
        touched(workspaceID)
        openWindow?(value: window)
        if !TestMode.current { NSApp.activate() }
    }

    func activateFromSwitcher(_ workspaceID: String, in window: String) {
        hideSwitcher()
        activate(workspaceID, in: window)
    }

    func activate(_ workspaceID: String, in window: String) {
        measured(in: window) { layout.activate(workspaceID, in: window) }
        touchActive(in: window)
    }

    func next(in window: String) {
        guard (layout.window(window)?.workspaces.count ?? 0) > 1 else { return }
        measured(in: window) { layout.next(in: window) }
        touchActive(in: window)
    }

    func previous(in window: String) {
        guard (layout.window(window)?.workspaces.count ?? 0) > 1 else { return }
        measured(in: window) { layout.previous(in: window) }
        touchActive(in: window)
    }

    private func measured(in window: String, _ change: () -> Void) {
        let before = layout.window(window)?.active
        change()
        guard let active = layout.window(window)?.active, active != before else { return }
        Speed.begin(.workspace) { [weak self] in
            guard let self, self.layout.window(window)?.active == active else { return .gone }
            return self.sessions.existing(active)?.speedContent ?? .waiting
        }
    }

    func closeWorkspace(_ workspaceID: String, in window: String) {
        layout.close(workspaceID, in: window)
        syncSessions()
    }

    func moveToNewWindow(_ workspaceID: String) {
        let window = layout.move(workspaceID, toNewWindow: true)
        syncSessions()
        openWindow?(value: window)
    }

    func windowBecameKey(_ window: String) {
        keyWindowID = window
        focused()
    }

    func windowAttached(_ window: String, _ host: NSWindow) {
        hosts.setObject(host, forKey: window as NSString)
    }

    func toggleSwitcher(in window: String) {
        guard switcherWindow != window else { return hideSwitcher() }
        switcherWindow = window
    }

    func hideSwitcher() {
        switcherWindow = nil
    }

    func toggleInbox(in window: String) {
        inboxWindow = inboxWindow == window ? nil : window
    }

    func hideInbox() {
        inboxWindow = nil
    }

    func windowClosed(_ window: String) {
        if keyWindowID == window { keyWindowID = nil }
        if switcherWindow == window { switcherWindow = nil }
        if inboxWindow == window { inboxWindow = nil }
        shownWindows.remove(window)
        layout.closeWindow(window)
        syncSessions()
    }

    /// `stays` answers for a workspace of another computer: the list of this Mac says nothing about it.
    func restore(_ listed: [Workspace], stays: (String) -> Bool) {
        guard !restored else { return }
        restored = true
        let listed = Set(listed.map(\.id))
        layout.forget(missing: layout.workspaces.filter { WorkspaceKey($0).isLocal ? !listed.contains($0) : !stays($0) })
        syncSessions()
    }

    func isActive(_ workspace: String) -> Bool {
        layout.windows.contains { $0.active == workspace }
    }

    func forget(_ gone: Set<String>) {
        layout.forget(missing: gone)
        syncSessions()
    }

    func syncSessions() {
        opened(layout.workspaces)
        sessions.sync(layout)
    }

    func startThumbnails() {
        guard thumbnails == nil else { return }
        thumbnails = Timer.scheduledTimer(withTimeInterval: Self.thumbnailEvery, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated { self?.keepThumbnail(idle: Self.thumbnailIdle) }
        }
        thumbnails?.tolerance = Self.thumbnailEvery / 4
        NotificationCenter.default.addObserver(forName: NSApplication.willResignActiveNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.keepThumbnail(idle: 0) }
        }
    }

    func keepThumbnail(idle: TimeInterval) {
        let now = Interactions.clock()
        guard let window = keyWindowID, switcherWindow != window, now - Interactions.lastInput >= idle,
              let active = layout.window(window)?.active, let session = sessions.existing(active), session.overlay == nil,
              let host = host(window), host.isVisible, !OverlayFocus.isShown(in: host) else { return }
        let last = captured[active] ?? -.infinity
        guard session.thumbnail == nil || max(Interactions.lastInput, Interactions.lastChange) > last else { return }
        captured[active] = now
        session.thumbnail = WorkspaceThumbnail.capture(host)
        Interactions.mark("thumbnail")
    }

    private func touchActive(in window: String) {
        if let active = layout.window(window)?.active { touched(active) }
    }
}
