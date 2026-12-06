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

    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        NotificationCenter.default.removeObserver(self)
        guard let window else { return }
        for name in [NSWindow.didResizeNotification, NSWindow.didExitFullScreenNotification, NSWindow.didEnterFullScreenNotification] {
            NotificationCenter.default.addObserver(self, selector: #selector(changed), name: name, object: window)
        }
        align()
    }

    @objc private func changed(_ note: Notification) {
        align()
    }

    private func align() {
        guard let window, !window.styleMask.contains(.fullScreen), let container = window.standardWindowButton(.closeButton)?.superview?.superview else { return }
        let y = window.frame.height - container.frame.height - (center - container.frame.height / 2)
        let frame = NSRect(x: lead, y: y, width: window.frame.width - lead, height: container.frame.height)
        guard !NSEqualRects(container.frame.integral, frame.integral) else { return }
        container.frame = frame
    }
}
