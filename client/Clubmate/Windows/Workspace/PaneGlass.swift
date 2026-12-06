import AppKit
import SwiftUI

enum PaneGlass {
    static let gap: CGFloat = 8
    static let tint = 0.8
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

    func makeNSView(context: Context) -> NSGlassEffectView {
        let view = NSGlassEffectView()
        view.cornerRadius = 0
        view.style = .regular
        view.tintColor = NSColor(tint).withAlphaComponent(PaneGlass.tint)
        return view
    }

    func updateNSView(_ view: NSGlassEffectView, context: Context) {
        view.tintColor = NSColor(tint).withAlphaComponent(PaneGlass.tint)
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

    func makeNSView(context: Context) -> LightsAlignView {
        LightsAlignView()
    }

    func updateNSView(_ view: LightsAlignView, context: Context) {
        view.center = center
    }
}

final class LightsAlignView: NSView {
    var center: CGFloat = 16 {
        didSet { if center != oldValue { align() } }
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
        guard abs(container.frame.minY - y) > 0.5 else { return }
        container.frame.origin.y = y
    }
}
