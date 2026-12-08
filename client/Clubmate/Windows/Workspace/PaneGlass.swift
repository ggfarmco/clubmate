import AppKit
import SwiftUI

enum PaneGlass {
    static let gap: CGFloat = 8
    static let tint = 0.6
    static let popoverTint = 0.72
}

extension EnvironmentValues {
    @Entry var paneGap: CGFloat = 0
}

struct PaneCard: ViewModifier {
    let on: Bool

    @Environment(\.theme) private var theme

    private var shape: RoundedRectangle {
        RoundedRectangle(cornerRadius: on ? theme.radius.xl : 0, style: .continuous)
    }

    func body(content: Content) -> some View {
        content
            .clipShape(shape)
            .overlay { shape.strokeBorder(theme.border.opacity(on ? 1 : 0)).allowsHitTesting(false) }
    }
}

extension View {
    func paneCard(_ on: Bool) -> some View {
        modifier(PaneCard(on: on))
    }
}

struct GlassGround: NSViewRepresentable {
    let tint: Color
    var alpha = PaneGlass.tint

    func makeNSView(context: Context) -> NSGlassEffectView {
        let view = NSGlassEffectView()
        view.cornerRadius = 0
        view.style = .regular
        view.tintColor = NSColor(tint).withAlphaComponent(alpha)
        return view
    }

    func updateNSView(_ view: NSGlassEffectView, context: Context) {
        view.tintColor = NSColor(tint).withAlphaComponent(alpha)
    }
}

struct WindowGroundView: NSViewRepresentable {
    let tint: Color
    let solid: Color

    func makeNSView(context: Context) -> WindowGroundNSView {
        WindowGroundNSView()
    }

    func updateNSView(_ view: WindowGroundNSView, context: Context) {
        view.tint = NSColor(tint).withAlphaComponent(PaneGlass.tint)
        view.solid = NSColor(solid)
    }
}

final class WindowGroundNSView: NSView {
    var tint: NSColor? {
        didSet { apply() }
    }
    var solid: NSColor? {
        didSet { apply() }
    }

    private let glass = NSGlassEffectView()
    private var solidOn = false {
        didSet { if solidOn != oldValue { apply() } }
    }

    private static let names: [NSNotification.Name] = [
        NSWindow.willEnterFullScreenNotification,
        NSWindow.didEnterFullScreenNotification,
        NSWindow.didExitFullScreenNotification,
    ]

    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        glass.cornerRadius = 0
        glass.style = .regular
        glass.frame = bounds
        glass.autoresizingMask = [.width, .height]
        addSubview(glass)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) is not used")
    }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        super.viewWillMove(toWindow: newWindow)
        for name in Self.names {
            if let window { NotificationCenter.default.removeObserver(self, name: name, object: window) }
            if let newWindow { NotificationCenter.default.addObserver(self, selector: #selector(changed), name: name, object: newWindow) }
        }
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        solidOn = window?.styleMask.contains(.fullScreen) ?? false
    }

    @objc private func changed(_ note: Notification) {
        solidOn = note.name != NSWindow.didExitFullScreenNotification
    }

    private func apply() {
        glass.tintColor = tint
        glass.isHidden = solidOn
        layer?.backgroundColor = solidOn ? solid?.cgColor : nil
    }
}

extension View {
    func glassPopover(_ tint: Color) -> some View {
        presentationBackground { GlassGround(tint: tint, alpha: PaneGlass.popoverTint) }
    }
}

@MainActor
enum WindowGround {
    static func apply(_ window: NSWindow) {
        guard window.isOpaque || window.backgroundColor != .clear else { return }
        window.isOpaque = false
        window.backgroundColor = .clear
    }
}

struct LightsAlign: NSViewRepresentable {
    let center: CGFloat
    let lead: CGFloat

    func makeNSView(context: Context) -> LightsAlignView {
        LightsAlignView()
    }

    func updateNSView(_ view: LightsAlignView, context: Context) {
        view.center = center
        view.lead = lead
    }
}

final class LightsAlignView: NSView {
    var center: CGFloat = 16 {
        didSet { if center != oldValue { align() } }
    }

    var lead: CGFloat = 0 {
        didSet { if lead != oldValue { align() } }
    }

    private var watched: [ObjectIdentifier: NSButton] = [:]
    private var base: [ObjectIdentifier: NSPoint] = [:]
    private var placed: [ObjectIdentifier: NSPoint] = [:]
    private var paused = false

    private static let kinds: [NSWindow.ButtonType] = [.closeButton, .miniaturizeButton, .zoomButton]

    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        super.viewWillMove(toWindow: newWindow)
        if newWindow == nil { restore() }
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        NotificationCenter.default.removeObserver(self)
        watched = [:]
        guard let window else { return }
        paused = window.styleMask.contains(.fullScreen)
        for name in [NSWindow.didResizeNotification, NSWindow.didUpdateNotification, NSWindow.didExitFullScreenNotification] {
            NotificationCenter.default.addObserver(self, selector: #selector(changed), name: name, object: window)
        }
        NotificationCenter.default.addObserver(self, selector: #selector(entering), name: NSWindow.willEnterFullScreenNotification, object: window)
        align()
    }

    private var queued = false

    @objc private func changed(_ note: Notification) {
        if note.name == NSWindow.didExitFullScreenNotification { paused = false }
        if note.name == NSView.frameDidChangeNotification {
            guard !queued else { return }
            queued = true
            DispatchQueue.main.async { [weak self] in
                self?.queued = false
                self?.align()
            }
            return
        }
        align()
    }

    @objc private func entering(_ note: Notification) {
        restore()
        paused = true
    }

    private func restore() {
        for (id, button) in watched {
            if let origin = base[id], placed[id] == button.frame.origin { button.setFrameOrigin(origin) }
        }
        base = [:]
        placed = [:]
    }

    private func align() {
        guard let window, !paused, !window.styleMask.contains(.fullScreen) else { return }
        for kind in Self.kinds {
            guard let button = window.standardWindowButton(kind), button.window === window, let bar = button.superview else { continue }
            let id = ObjectIdentifier(button)
            if watched[id] == nil {
                watched[id] = button
                button.postsFrameChangedNotifications = true
                NotificationCenter.default.addObserver(self, selector: #selector(changed), name: NSView.frameDidChangeNotification, object: button)
            }
            if placed[id] != button.frame.origin { base[id] = button.frame.origin }
            guard let origin = base[id] else { continue }
            let half = button.frame.height / 2
            let barTop = window.frame.height - bar.convert(NSPoint(x: 0, y: bar.isFlipped ? 0 : bar.bounds.height), to: nil).y
            let fromTop = bar.isFlipped ? origin.y + half : bar.bounds.height - origin.y - half
            let down = center - barTop - fromTop
            let target = NSPoint(x: origin.x + lead, y: bar.isFlipped ? origin.y + down : origin.y - down)
            placed[id] = target
            if button.frame.origin != target { button.frame = NSRect(origin: target, size: button.frame.size) }
        }
    }
}
