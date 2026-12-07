import AppKit
import SwiftUI

import ClubmateKit

struct SidebarHeader: View {
    let title: String
    let lights: Bool
    var side: SidebarSide = .left
    var hide: (() -> Void)?

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.m) {
            Text(title)
                .font(theme.strong)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(title)
                .layoutPriority(1)
            Spacer(minLength: 0)
            BellButton(id: "sidebar.bell")
            if let hide {
                Button(action: hide) {
                    Image(systemName: side == .left ? "sidebar.left" : "sidebar.right")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .frame(width: 24, height: 24)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help("Hide sidebar (\(ShortcutOverrides.shared.label(AppShortcuts.toggleSidebar) ?? "⌃⌘S"))")
                .accessibilityLabel("Hide sidebar")
                .testNode("sidebar.hide", role: "button", label: "Hide sidebar")
            }
        }
        .padding(.leading, lights ? WindowLights.inset : theme.gutter)
        .padding(.trailing, theme.spacing.m)
        .frame(height: theme.header)
        .background(WindowDragArea())
        .testNode("sidebar.header", role: "header", label: title)
    }
}

struct BellButton: View {
    let id: String

    @Environment(AppModel.self) private var app
    @Environment(WindowRouter.self) private var windows
    @Environment(\.workspaceWindow) private var windowID
    @Environment(\.theme) private var theme

    var body: some View {
        Button { windowID.map(windows.toggleInbox) } label: {
            HStack(spacing: theme.spacing.s) {
                Image(systemName: "bell")
                if count > 0 {
                    Text("\(count)")
                        .font(theme.count.monospacedDigit())
                        .foregroundStyle(theme.text2)
                        .padding(.horizontal, theme.spacing.s)
                        .frame(minWidth: 16, minHeight: 16)
                        .background(Capsule().fill(theme.pressed))
                }
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .padding(.horizontal, theme.spacing.s)
            .frame(height: 24)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help("Notifications (\(ShortcutOverrides.shared.label(AppShortcuts.notifications) ?? "⇧⌘I"))")
        .accessibilityLabel(count > 0 ? "Notifications, \(count) unread" : "Notifications")
        .disabled(windowID == nil)
        .testNode(id, role: "button", label: "\(count)")
        .popover(isPresented: shown, arrowEdge: .bottom) {
            InboxView()
                .environment(app)
                .environment(windows)
                .environment(\.theme, theme)
                .glassPopover(theme.background)
        }
    }

    private var count: Int {
        app.notifications.hub.bellCount
    }

    private var shown: Binding<Bool> {
        Binding { windowID != nil && windows.inboxWindow == windowID } set: { shown in
            if !shown, windows.inboxWindow == windowID { windows.hideInbox() }
        }
    }
}

enum WindowLights {
    static let inset: CGFloat = 78
}

struct WindowDragArea: NSViewRepresentable {
    func makeNSView(context: Context) -> WindowDragView {
        WindowDragView()
    }

    func updateNSView(_ view: WindowDragView, context: Context) {}
}

final class WindowDragView: NSView {
    override var mouseDownCanMoveWindow: Bool { false }

    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

    override func mouseDown(with event: NSEvent) {
        guard let window else { return }
        if event.clickCount == 2 {
            switch UserDefaults.standard.string(forKey: "AppleActionOnDoubleClick") {
            case "Minimize": window.miniaturize(nil)
            case "None": break
            default: window.zoom(nil)
            }
            return
        }
        window.performDrag(with: event)
    }
}

extension EnvironmentValues {
    @Entry var workspaceWindow: String?
    @Entry var windowFullScreen = false
}
