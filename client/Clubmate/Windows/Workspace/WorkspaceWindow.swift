import AppKit
import SwiftUI

import ClubmateKit

struct WorkspaceWindow: View {
    @Binding var windowID: String?

    @Environment(AppModel.self) var app
    @Environment(WindowRouter.self) var windows
    @Environment(\.theme) var theme
    @Environment(\.openWindow) private var openWindow
    @State var fullScreen = false

    var body: some View {
        WindowMinimum(size: CGSize(width: 800, height: 500)) { content }
            .environment(\.paneCovered, windowID != nil && windows.switcherWindow == windowID)
            .background { GlassGround(tint: theme.background).ignoresSafeArea() }
            .background(FullScreenLights(tint: theme.background, sidebar: fullScreen ? fullScreenSidebar : nil))
            .navigationTitle(title)
            .toolbar(removing: .title)
            .toolbarBackgroundVisibility(.hidden, for: .windowToolbar)
            .overlay {
                if let windowID, windows.switcherWindow == windowID {
                    SwitcherGridView(windowID: windowID)
                }
            }
            .modifier(WorkspacePresenters(windowID: $windowID))
            .focusedSceneValue(\.workspaceWindowID, windowID)
            .background(WindowObserver { [app, windowID] in
                if let windowID { windows.windowBecameKey(windowID) }
            } onAttach: { [app, windowID, dark = theme.isDark] window in
                window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
                WindowGround.apply(window)
                window.contentView?.additionalSafeAreaInsets.top = window.contentLayoutRect.height - window.frame.height
                if let windowID { windows.windowAttached(windowID, window) }
            } onClose: { [app, windowID] in
                if let windowID { windows.windowClosed(windowID) }
            } onMoved: { window in
                fullScreen = window.styleMask.contains(.fullScreen)
            })
            .onReceive(NotificationCenter.default.publisher(for: NSWindow.didEnterFullScreenNotification)) { note in
                if note.object as? NSWindow === windowID.flatMap(windows.host) { fullScreen = true }
            }
            .onReceive(NotificationCenter.default.publisher(for: NSWindow.willExitFullScreenNotification)) { note in
                if note.object as? NSWindow === windowID.flatMap(windows.host) { fullScreen = false }
            }
            .onAppear {
                if let windowID, windows.window(windowID) != nil {
                    windows.windowShown(windowID)
                } else {
                    windowID = windows.claimWindow()
                }
                app.launch(openWindow)
            }
    }

    var active: String? {
        windowID.flatMap { windows.window($0)?.active }
    }

    var fullScreenSidebar: FullScreenSidebar? {
        guard let active, let store = app.sessions.existing(active)?.store, store.togglesSidebar else { return nil }
        return FullScreenSidebar(shown: store.sidebarSlot != nil) { Motion.disclose { store.toggleSidebar() } }
    }

    var title: String {
        guard let active else { return "Clubmate" }
        return app.sessions.existing(active)?.worktrees.title(workspaceName) ?? workspaceName
    }

    var workspaceName: String {
        active.flatMap { app.workspace($0)?.name ?? app.launchCache.record($0)?.name } ?? "Clubmate"
    }

    @ViewBuilder private var content: some View {
        if let windowID, let active, let session = app.sessions.existing(active) {
            WorkspaceView(session: session, windowID: windowID)
                .id(ObjectIdentifier(session))
                .environment(\.workspaceWindow, windowID)
                .environment(\.windowFullScreen, fullScreen)
                .ignoresSafeArea(.container, edges: .top)
        } else {
            WelcomeView(windowID: windowID)
                .onChange(of: windowID, initial: true) { if windowID != nil { Speed.launch?.showsNothing() } }
        }
    }
}

private struct WindowMinimum: Layout {
    let size: CGSize

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        if let width = proposal.width, let height = proposal.height {
            return CGSize(width: max(width, size.width), height: max(height, size.height))
        }
        let fitted = subviews.first?.sizeThatFits(proposal) ?? .zero
        return CGSize(width: max(proposal.width ?? fitted.width, size.width), height: max(proposal.height ?? fitted.height, size.height))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for subview in subviews {
            subview.place(at: CGPoint(x: bounds.midX, y: bounds.midY), anchor: .center, proposal: ProposedViewSize(bounds.size))
        }
    }

    func explicitAlignment(of guide: HorizontalAlignment, in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGFloat? {
        nil
    }

    func explicitAlignment(of guide: VerticalAlignment, in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGFloat? {
        nil
    }
}
