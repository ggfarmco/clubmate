import SwiftUI

import ClubmateKit

struct CornerLights: View {
    @Binding var shown: Bool
    let showSidebar: (() -> Void)?

    @State private var inside = false
    @State private var width: CGFloat = 0
    @Environment(\.paneGap) private var gap
    @Environment(\.theme) private var theme

    static let height: CGFloat = 26
    private static let shape = RoundedRectangle(cornerRadius: height / 2, style: .circular)
    private static let zone = CGSize(width: 80, height: 40)

    static func align(gap: CGFloat) -> (center: CGFloat, lead: CGFloat) {
        (gap + NameTag.inset + height / 2, gap + NameTag.inset)
    }

    var body: some View {
        ZStack(alignment: .topLeading) {
            PointerInside { inside = $0 }
                .frame(width: shown ? max(Self.zone.width, gap + NameTag.inset + width) : Self.zone.width, height: Self.zone.height)
            if shown {
                HStack(spacing: 0) {
                    Color.clear.frame(width: WindowLights.inset - theme.spacing.s)
                    if let showSidebar {
                        ShowSidebarButton(id: "corner.sidebar", action: showSidebar)
                    }
                }
                .padding(.trailing, theme.spacing.s)
                .frame(height: Self.height)
                .background(GlassGround(tint: theme.surface3, alpha: PaneGlass.popoverTint).clipShape(Self.shape))
                .overlay(Self.shape.strokeBorder(theme.borderStrong, lineWidth: 1))
                .shadow(color: .black.opacity(0.18), radius: 3, y: 1)
                .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
                .testNode("corner.lights", role: "tag", label: "Window buttons")
                .padding(.leading, gap + NameTag.inset)
                .padding(.top, gap + NameTag.inset)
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
}

struct ShowSidebarButton: View {
    let id: String
    var tight = false
    let action: () -> Void

    @State private var hovering = false
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            Image(systemName: app.settings.sidebarSide == .left ? "sidebar.left" : "sidebar.right")
                .font(theme.uiSmall)
                .foregroundStyle(hovering ? theme.foreground : theme.text2)
                .frame(width: tight ? nil : 22, height: 22)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help("Show sidebar (\(ShortcutOverrides.shared.label(AppShortcuts.toggleSidebar) ?? "⌃⌘S"))")
        .accessibilityLabel("Show sidebar")
        .testNode(id, role: "button", label: "Show sidebar")
    }
}
