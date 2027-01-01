import SwiftUI

import ClubmateKit

struct StartScreen<Page: View>: View {
    let store: WindowShell
    let slot: String
    @ViewBuilder let page: Page

    @Environment(AppModel.self) private var app

    var body: some View {
        if store.showsStart, let session = app.sessions.existing(store.workspaceID) {
            StartField(store: store, session: session, slot: slot)
        } else if let tree = store.startTree, let screens = app.hosts.screens(store.workspaceID) {
            ScreenPane(screens: screens, slot: AgentsSection.sidebarSlot, change: { _ in tree }) { page }
        } else {
            page
        }
    }
}

private struct StartField: View {
    let store: WindowShell
    let session: WorkspaceSession
    let slot: String

    @State private var focus = 0
    @State private var focused = false
    @State private var rows: [PaletteThing] = []
    @Environment(AppModel.self) private var app
    @Environment(\.focusRouter) private var router
    @Environment(\.theme) private var theme

    private static let width: CGFloat = 576

    private var tree: SDUINode? { store.startTree }

    var body: some View {
        GeometryReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: theme.spacing.section) {
                    title
                    if session.offersNew(.session, commands: app.commands(in: session.workspaceID)) {
                        QuickFieldView(session: session, focus: focus) { focused = $0 }
                    }
                    if !rows.isEmpty { recent }
                }
                .frame(maxWidth: Self.width)
                .padding(.horizontal, theme.spacing.xl)
                .padding(.vertical, theme.spacing.section)
                .frame(maxWidth: .infinity, minHeight: proxy.size.height)
            }
            .clipped()
        }
        .background(PaneMarker(slot: slot))
        .reportsFocus(.field, focused, slot: slot)
        .onFocusPending(router, initial: true) {
            if router?.take(slot) == true { focus += 1 }
        }
        .onDisappear {
            if session.overlay != .capture { session.capture.closed() }
        }
        .task(id: store.recents) { rows = await store.continueRows() }
        .testNode("start", role: "panel")
    }

    private var title: some View {
        VStack(spacing: theme.spacing.m) {
            Image(systemName: "sparkles")
                .font(theme.page)
                .foregroundStyle(theme.accentInk)
            Text("What’s next?")
                .font(theme.page)
                .foregroundStyle(theme.foreground)
            if let text = tree?.string("text"), !text.isEmpty { caption(text, theme.text2) }
            if let note = tree?.string("note") { caption(note, theme.tone(tree?.string("noteTone")) ?? theme.muted) }
        }
        .frame(maxWidth: .infinity)
    }

    private func caption(_ text: String, _ ink: Color) -> some View {
        Text(text)
            .font(theme.uiSmall)
            .foregroundStyle(ink)
            .multilineTextAlignment(.center)
            .fixedSize(horizontal: false, vertical: true)
    }

    private var recent: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("Continue")
                .font(theme.uiSmall)
                .foregroundStyle(theme.text2)
                .padding(.bottom, theme.spacing.m)
            ForEach(rows) { thing in
                theme.border.frame(height: 1)
                ContinueRow(thing: thing, icon: icon(thing.kind)) { store.show(thing) }
            }
        }
    }

    private func icon(_ kind: PaletteKind) -> String {
        let plugin = kind.plugin
        return store.allSections.first { $0.id == plugin }?.icon ?? "doc"
    }

}

private struct ContinueRow: View {
    let thing: PaletteThing
    let icon: String
    let open: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: open) {
            HStack(spacing: theme.spacing.l) {
                Image(systemName: SymbolName.resolve(icon))
                    .foregroundStyle(theme.muted)
                    .frame(width: theme.rowHeight)
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    Text(thing.title.drawn)
                        .font(theme.ui)
                        .foregroundStyle(theme.foreground)
                        .truncationMode(.tail)
                        .help(thing.title.drawn)
                    Text(words)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.text2)
                        .truncationMode(.label)
                }
                .lineLimit(1)
                Spacer(minLength: theme.spacing.m)
                Image(systemName: "chevron.right")
                    .imageScale(.small)
                    .foregroundStyle(theme.muted)
            }
            .padding(.vertical, theme.spacing.m)
            .rowHighlight(hovering ? theme.hover : .clear, text: 0)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .testNode("start.continue.\(thing.kind.rawValue)", role: "button", label: thing.title.drawn + " · " + words)
    }

    private var words: String {
        let kind = switch thing.kind {
        case .session: "Session"
        case .task: "Backlog"
        case .wiki: "Wiki"
        case .card: "Factory"
        case .doc: "Document"
        }
        return [kind, thing.number.map { "#\($0)" } ?? "", thing.kind == .task ? "" : thing.state].filter { !$0.isEmpty }.joined(separator: " · ")
    }
}
