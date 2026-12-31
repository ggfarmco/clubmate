import AppKit
import SwiftUI

import ClubmateKit

struct SidebarHeader: View {
    let store: WindowShell
    let title: String
    let lights: Bool
    var side: SidebarSide = .left
    var hide: (() -> Void)?

    @Environment(\.theme) private var theme

    var body: some View {
        ViewThatFits(in: .horizontal) {
            controls {
                name.lineLimit(1).fixedSize()
            }
            VStack(alignment: .leading, spacing: 0) {
                controls {}
                name.wholeText()
                    .padding(.horizontal, theme.gutter)
                    .padding(.bottom, theme.spacing.s)
            }
        }
        .frame(maxWidth: .infinity, minHeight: theme.pageHeader, alignment: .leading)
        .background(WindowDragArea())
        .testNode("sidebar.header", role: "header", label: title)
    }

    private func controls(@ViewBuilder title: () -> some View) -> some View {
        HStack(spacing: theme.spacing.s) {
            if side == .left, let hide {
                SidebarButton(id: "sidebar.hide", shown: true, action: hide)
            }
            title()
            Spacer(minLength: 0)
            HStack(spacing: 0) {
                BellButton(id: "sidebar.bell")
                PlusButton(store: store)
            }
            if side == .right, let hide {
                SidebarButton(id: "sidebar.hide", shown: true, action: hide)
            }
        }
        .padding(.leading, leading)
        .padding(.trailing, theme.spacing.s)
        .frame(height: theme.pageHeader)
    }

    private var name: some View {
        Text(title)
            .font(theme.strong)
            .foregroundStyle(theme.foreground)
            .help(title)
    }

    private var leading: CGFloat {
        guard side == .left, hide != nil else { return lights ? WindowLights.inset : theme.gutter }
        return lights ? WindowLights.button : theme.spacing.s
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
        .accessibilityLabel(count > 0 ? "Notifications, \(count) need you" : "Notifications")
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
        app.notifications.hub.count()
    }

    private var shown: Binding<Bool> {
        Binding { windowID != nil && windows.inboxWindow == windowID } set: { shown in
            if !shown, windows.inboxWindow == windowID { windows.hideInbox() }
        }
    }
}

enum WindowLights {
    static let inset: CGFloat = 78
    static let button: CGFloat = 77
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
