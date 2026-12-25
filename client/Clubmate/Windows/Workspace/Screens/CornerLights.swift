import SwiftUI

import ClubmateKit

struct CornerLights: View {
    @Binding var shown: Bool
    var lights = true
    let showSidebar: (() -> Void)?

    @State private var inside = false
    @State private var width: CGFloat = 0
    @Environment(\.paneGap) private var gap
    @Environment(\.theme) private var theme

    static let height: CGFloat = 28
    private static let shape = RoundedRectangle(cornerRadius: height / 2, style: .circular)
    private static let zone = CGSize(width: 120, height: 52)

    var body: some View {
        ZStack(alignment: .topLeading) {
            PointerInside { inside = $0 }
                .frame(width: shown ? max(Self.zone.width, gap + width) : Self.zone.width, height: Self.zone.height)
            if shown {
                HStack(spacing: 0) {
                    Color.clear.frame(width: lead)
                    if let showSidebar {
                        SidebarButton(id: "corner.sidebar", shown: false, action: showSidebar)
                    }
                }
                .padding(.trailing, theme.spacing.s)
                .frame(height: Self.height)
                .background(GlassGround(tint: theme.surface3, alpha: PaneGlass.popoverTint).clipShape(Self.shape))
                .overlay(Self.shape.strokeBorder(theme.borderStrong, lineWidth: 1))
                .shadow(color: .black.opacity(0.18), radius: 3, y: 1)
                .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
                .testNode(lights ? "corner.lights" : "corner.button", role: "tag", label: lights ? "Window buttons" : "Sidebar button")
                .padding(.leading, gap)
                .padding(.top, gap + theme.pageHeader / 2 - Self.height / 2)
                .transition(.opacity)
            }
        }
        .task(id: inside) {
            try? await Task.sleep(for: .milliseconds(inside ? 150 : 300))
            guard !Task.isCancelled else { return }
            withAnimation(.easeOut(duration: 0.12)) { shown = inside }
        }
        .onDisappear { shown = false }
    }

    private var lead: CGFloat {
        guard showSidebar != nil else { return WindowLights.inset - theme.spacing.s }
        return lights ? WindowLights.button : theme.spacing.s
    }
}

struct SidebarButton: View {
    let id: String
    let shown: Bool
    let action: () -> Void

    @State private var hovering = false
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    static let size: CGFloat = 24

    var body: some View {
        Button(action: action) {
            Image(systemName: app.settings.sidebarSide == .left ? "sidebar.left" : "sidebar.right")
                .font(theme.ui)
                .foregroundStyle(hovering ? theme.foreground : theme.text2)
                .frame(width: Self.size, height: Self.size)
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering ? theme.hover : .clear))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help("\(label) (\(ShortcutOverrides.shared.label(AppShortcuts.toggleSidebar) ?? "⌃⌘S"))")
        .accessibilityLabel(label)
        .testNode(id, role: "button", label: label)
    }

    private var label: String {
        shown ? "Hide the sidebar" : "Show the sidebar"
    }
}
