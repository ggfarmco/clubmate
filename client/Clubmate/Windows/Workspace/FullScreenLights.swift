import AppKit
import SwiftUI

struct FullScreenSidebar {
    let shown: Bool
    let toggle: () -> Void
}

struct FullScreenLights: NSViewRepresentable {
    let tint: Color
    var sidebar: FullScreenSidebar?

    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    func makeNSView(context: Context) -> FullScreenLightsView {
        FullScreenLightsView()
    }

    func updateNSView(_ view: FullScreenLightsView, context: Context) {
        view.tint = NSColor(tint).withAlphaComponent(PaneGlass.tint)
        view.button = sidebar.map { sidebar in
            AnyView(SidebarButton(id: "fullscreen.sidebar", shown: sidebar.shown, action: sidebar.toggle).environment(app).environment(\.theme, theme))
        }
    }
}

final class FullScreenLightsView: NSView {
    var tint: NSColor? {
        didSet { capsule?.tintColor = tint }
    }

    var button: AnyView? {
        didSet {
            if let button {
                if let host = buttonHost { host.rootView = button } else { buttonHost = NSHostingView(rootView: button) }
            } else {
                buttonHost?.removeFromSuperview()
                buttonHost = nil
            }
            if updates != nil { sync() }
        }
    }

    private var capsule: NSGlassEffectView?
    private var buttonHost: NSHostingView<AnyView>?
    private var updates: NSObjectProtocol?

    private static let height: CGFloat = 30
    private static let padding: CGFloat = 9
    private static let buttonGap: CGFloat = 8
    private static let buttonTrail: CGFloat = 4

    isolated deinit {
        if let updates { NotificationCenter.default.removeObserver(updates) }
    }

    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        super.viewWillMove(toWindow: newWindow)
        if let window {
            NotificationCenter.default.removeObserver(self, name: NSWindow.didEnterFullScreenNotification, object: window)
            NotificationCenter.default.removeObserver(self, name: NSWindow.willExitFullScreenNotification, object: window)
        }
        if newWindow == nil { follow(false) }
        if let newWindow {
            NotificationCenter.default.addObserver(self, selector: #selector(entered), name: NSWindow.didEnterFullScreenNotification, object: newWindow)
            NotificationCenter.default.addObserver(self, selector: #selector(exiting), name: NSWindow.willExitFullScreenNotification, object: newWindow)
        }
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        if let window, window.styleMask.contains(.fullScreen) { follow(true) }
    }

    @objc private func entered(_ note: Notification) {
        follow(true)
    }

    @objc private func exiting(_ note: Notification) {
        follow(false)
    }

    private func follow(_ on: Bool) {
        if on {
            if updates == nil {
                updates = NotificationCenter.default.addObserver(forName: NSApplication.didUpdateNotification, object: nil, queue: .main) { [weak self] _ in
                    MainActor.assumeIsolated { self?.sync() }
                }
            }
            sync()
        } else {
            if let updates { NotificationCenter.default.removeObserver(updates) }
            updates = nil
            capsule?.removeFromSuperview()
            capsule = nil
            buttonHost?.removeFromSuperview()
        }
    }

    private func sync() {
        guard let window, window.styleMask.contains(.fullScreen),
              let close = window.standardWindowButton(.closeButton),
              let zoom = window.standardWindowButton(.zoomButton),
              let host = close.window, host !== window,
              let bar = close.superview else { return }
        if host.isOpaque { host.isOpaque = false }
        if host.backgroundColor != .clear { host.backgroundColor = .clear }
        for view in Self.siblings(holding: close) where !view.isHidden { view.isHidden = true }
        var view: NSView? = bar
        while let current = view, current !== host.contentView?.superview {
            if current.layer?.backgroundColor != nil { current.layer?.backgroundColor = nil }
            view = current.superview
        }
        let lights = close.frame.union(zoom.frame)
        let frames = Self.frames(lights: lights, button: buttonHost.map { _ in SidebarButton.size })
        let glass = capsule ?? makeCapsule()
        if glass.superview !== bar { bar.addSubview(glass, positioned: .below, relativeTo: close) }
        if glass.frame != frames.capsule { glass.frame = frames.capsule }
        if let buttonHost, let frame = frames.button {
            if buttonHost.superview !== bar { bar.addSubview(buttonHost, positioned: .above, relativeTo: glass) }
            if buttonHost.frame != frame { buttonHost.frame = frame }
        }
    }

    static func frames(lights: NSRect, button: CGFloat?) -> (capsule: NSRect, button: NSRect?) {
        let minX = lights.minX - padding
        let y = lights.midY - height / 2
        guard let button else {
            return (NSRect(x: minX, y: y, width: lights.maxX + padding - minX, height: height), nil)
        }
        let frame = NSRect(x: lights.maxX + buttonGap, y: lights.midY - button / 2, width: button, height: button)
        return (NSRect(x: minX, y: y, width: frame.maxX + buttonTrail - minX, height: height), frame)
    }

    private func makeCapsule() -> NSGlassEffectView {
        let glass = NSGlassEffectView()
        glass.style = .regular
        glass.cornerRadius = Self.height / 2
        glass.tintColor = tint
        capsule = glass
        return glass
    }

    private static func siblings(holding close: NSButton) -> [NSView] {
        guard let frame = close.window?.contentView?.superview, var child = close.superview else { return [] }
        var out: [NSView] = []
        while let parent = child.superview, parent !== frame {
            out += parent.subviews.filter { $0 !== child }
            child = parent
        }
        return out
    }
}
