import AppKit
import SwiftUI

import ClubmateKit

struct ScreenView: View {
    let store: WorkspaceUIStore

    @Environment(\.paneGap) private var gap
    @Environment(\.theme) private var theme
    @Environment(\.sduiClientAction) private var outer
    @Environment(\.voice) private var voice
    @Environment(\.openSettings) private var openSettings
    @Environment(\.focusRouter) private var router
    @Environment(AppModel.self) private var app

    static let space = "screen"

    var body: some View {
        GeometryReader { geo in
            let width = geo.size.width
            let voiceColumn = voiceShown(width)
            let column = voiceColumn ? nil : store.columnSlot
            let fit = voiceColumn ? ColumnFit.beside(ScreenRules.voiceColumnWidth) : column.map { ScreenRules.column($0, width: Double(width), gap: Double(gap), aside: store.asideWidth, chat: store.chatWidth, factory: store.factoryChatWidth, doc: store.askDocShown) }
            let layout = fit == .below ? AnyLayout(VStackLayout(spacing: gap)) : AnyLayout(HStackLayout(spacing: 0))
            ZStack(alignment: .trailing) {
                layout {
                    if fit != .alone {
                        MainPane(store: store, width: main(width, fit))
                    }
                    if voiceColumn, let voice, let conversation = voice.conversation {
                        VoiceColumnPane(voice: voice, conversation: conversation, need: need(conversation), openNeed: { [store] row in store.showNeedsRow(row.id) }, openSettings: showVoiceSettings)
                    } else if let column, let fit, !sheet(fit) {
                        ColumnPane(store: store, slot: column, fit: fit, width: width)
                            .id(column)
                    }
                }
                if let column, let fit, case .sheet(let side) = fit {
                    ColumnPane(store: store, slot: column, fit: fit, width: CGFloat(side))
                        .frame(width: CGFloat(side))
                        .compositingGroup()
                        .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
                        .transition(.move(edge: .trailing))
                }
            }
            .frame(width: width, height: geo.size.height)
            .clipShape(RoundedRectangle(cornerRadius: theme.radius.xl, style: .continuous))
            .animation(Motion.disclosure, value: store.sheetOpen)
            .coordinateSpace(.named(Self.space))
            .onChange(of: ColumnRoom(front: store.front, fits: fits(width)), initial: true) { [store] old, room in
                store.fitColumn(room.fits, resized: old.front == room.front && old.fits != room.fits)
            }
            .onChange(of: columnHold) { _, hold in keepKeys(hold) }
            .onChange(of: store.asideShown) { [store] _, shown in
                if !shown, store.askDocShown, store.screens.place == .column { store.focus(.main) }
            }
            .onChange(of: voiceColumn, initial: true) { [store] _, shown in store.voiceColumnShown = shown }
        }
        .environment(\.sduiClientAction, ClientAction(key: "screen/\(store.workspaceID)/\(outer?.key ?? "")") { [store, outer] action in
            switch action {
            case SDUIClientAction.hideSplit: store.hideAside()
            case SDUIClientAction.hideChat: store.hideChat()
            case SDUIClientAction.toggleChat: store.toggleChat()
            case SDUIClientAction.showChat: store.showChat()
            case SDUIClientAction.closeDecision: store.leaveDecisions()
            default: return outer?(action) ?? false
            }
            return true
        })
    }

    private var columnHold: ColumnHold? {
        guard store.front == FactorySection.id, let slot = store.columnSlot else { return nil }
        return ColumnHold(session: AgentsSection.shownSession(store.slot(slot)?.tree), beside: store.columnFits)
    }

    private func keepKeys(_ hold: ColumnHold?) {
        guard hold != nil, store.screens.place == .column, app.sessions.existing(store.workspaceID)?.overlay == nil else { return }
        router?.request(ChatColumn.slot(for: FactorySection.id))
    }

    private func voiceShown(_ width: CGFloat) -> Bool {
        voice?.ownsConversation == true && ScreenRules.voiceColumnFits(store.front, width: Double(width), gap: Double(gap))
    }

    private func need(_ conversation: VoiceConversation) -> NeedsRow? {
        StatusLine.needs(sidebar: store.slot(AgentsSection.sidebarSlot)?.tree).first { RowSplit.session($0.id) != conversation.session }
    }

    private func showVoiceSettings() {
        app.settingsNavigator.show(.voice)
        openSettings()
    }

    private func fits(_ width: CGFloat) -> Bool {
        ScreenRules.chatFits(store.front, width: Double(width), gap: Double(gap))
    }

    private func sheet(_ fit: ColumnFit) -> Bool {
        if case .sheet = fit { return true }
        return false
    }

    private func main(_ width: CGFloat, _ fit: ColumnFit?) -> CGFloat {
        guard case .beside(let column) = fit else { return width }
        return width - gap - CGFloat(column)
    }
}

private struct ColumnRoom: Equatable {
    let front: String
    let fits: Bool
}

private struct ColumnHold: Equatable {
    let session: String?
    let beside: Bool
}

struct ChatKeys: Equatable {
    let store: WorkspaceUIStore

    @MainActor var held: Bool { store.chatHoldsKeys }

    nonisolated static func == (lhs: ChatKeys, rhs: ChatKeys) -> Bool { lhs.store === rhs.store }
}

extension EnvironmentValues {
    @Entry var chatKeys: ChatKeys?
}

private struct PaneEdge: ViewModifier {
    let keyed: Bool

    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        let shape = RoundedRectangle(cornerRadius: theme.radius.xl, style: .continuous)
        content
            .background(theme.background, ignoresSafeAreaEdges: [])
            .clipShape(shape)
            .overlay {
                shape
                    .strokeBorder(keyed ? theme.toneBorder(theme.accent) : theme.border, lineWidth: keyed ? 1.5 : 1)
                    .allowsHitTesting(false)
            }
    }
}

private struct MainPane: View {
    let store: WorkspaceUIStore
    let width: CGFloat

    @State private var tagWidth: CGFloat = 0
    @Environment(\.paneGap) private var gap

    private var asideColumn: CGFloat? {
        guard !store.chatShown, let side = FactorySection.asideWidth(main: Double(width), gap: Double(gap), saved: store.factoryChatWidth) else { return nil }
        return CGFloat(side) + gap
    }

    var body: some View {
        let activity = store.activity
        let session = activity.map { ActivityID.kind(of: $0) == .session } == true
        let keyed = store.place == .main
        content(activity, keyed: keyed)
            .environment(\.headerTrailingInset, session ? tagWidth + NameTag.inset : 0)
            .frame(maxWidth: .infinity, minHeight: 0, maxHeight: .infinity, alignment: session ? .bottom : .top)
            .modifier(PaneEdge(keyed: keyed))
            .overlay(alignment: .topTrailing) {
                if session, let activity {
                    NameTag(store: store, kind: .session(activity), slot: store.mainFocus, keyed: keyed, width: width) { tagWidth = $0 }
                        .id(activity)
                }
            }
            .environment(\.chatColumnShown, store.chatShown)
            .environment(\.chatKeys, ChatKeys(store: store))
            .environment(\.asideColumn, asideColumn)
            .onChange(of: store.mainFocus) { old, slot in GraphViews.shared.moved(from: old, to: slot, in: store.workspaceID) }
            .testNode("screen.main", role: keyed ? "pane focused" : "pane", label: activity ?? "empty")
    }

    @ViewBuilder private func content(_ activity: String?, keyed: Bool) -> some View {
        let slot = store.mainFocus
        switch activity.map(ActivityID.kind(of:)) {
        case .nvim:
            let root = activity.flatMap(ActivityID.nvimRoot(of:)) ?? ""
            NvimPane(store: store, root: root, slot: slot, keyed: keyed)
                .id(root)
        case .terminal:
            let id = activity.flatMap(ActivityID.terminalID(of:)) ?? ""
            TerminalPane(store: store, id: id, slot: slot)
                .id(id)
        case .session:
            view(slot, hoisted: TagHeader(slot: slot, in: store) != nil)
        case .page:
            view(slot, hoisted: false)
        case nil:
            EmptyScreen(store: store, slot: slot)
        }
    }

    private func view(_ slot: String, hoisted: Bool) -> some View {
        SlotPane(store: store, slot: slot)
            .environment(\.sduiHeaderPlace, hoisted ? .hoisted : .inline)
            .environment(\.composerFocusSlot, slot)
            .environment(\.sduiInsetButtons, ShortcutCatalog.plugin(ofSlot: slot) == "factory")
            .background(PaneMarker(slot: slot))
            .modifier(MainFocus(store: store, slot: slot))
    }
}

private struct VoiceColumnPane: View {
    let voice: VoiceController
    let conversation: VoiceConversation
    let need: NeedsRow?
    let openNeed: (NeedsRow) -> Void
    let openSettings: () -> Void

    @Environment(\.paneGap) private var gap

    var body: some View {
        HStack(spacing: 0) {
            Color.clear.frame(width: gap)
            VoiceColumn(voice: voice, conversation: conversation, need: need, openNeed: openNeed, openSettings: openSettings)
                .frame(width: CGFloat(ScreenRules.voiceColumnWidth))
                .frame(maxHeight: .infinity)
                .modifier(PaneEdge(keyed: false))
                .testNode("screen.voice", role: "pane", label: conversation.title ?? "voice")
        }
    }
}

private struct ColumnPane: View {
    let store: WorkspaceUIStore
    let slot: String
    let fit: ColumnFit
    let width: CGFloat

    @State private var tagWidth: CGFloat = 0
    @State private var dragStart: CGFloat?
    @State private var dragWidth: CGFloat?
    @State private var hovering = false
    @Environment(\.paneGap) private var gap
    @Environment(\.focusRouter) private var router

    private var aside: Bool {
        slot == AgentsSection.asideSlot
    }

    private var factory: Bool {
        slot == ChatColumn.slot(for: FactorySection.id)
    }

    private var side: CGFloat? {
        guard case .beside(let side) = fit else { return nil }
        return dragWidth ?? CGFloat(side)
    }

    var body: some View {
        let keyed = store.place == .column
        let header = TagHeader(slot: slot, in: store)
        HStack(spacing: 0) {
            if side != nil { handle }
            pane(hoisted: header != nil)
                .environment(\.headerTrailingInset, header == nil ? 0 : tagWidth + NameTag.inset)
                .frame(width: side)
                .frame(maxWidth: side == nil ? .infinity : nil, maxHeight: .infinity)
                .modifier(PaneEdge(keyed: keyed))
                .overlay(alignment: .topTrailing) {
                    if header != nil {
                        NameTag(store: store, kind: aside ? .aside : .chat, slot: slot, keyed: keyed, width: side ?? width) { tagWidth = $0 }
                    }
                }
                .testNode("screen.column", role: keyed ? "pane focused" : "pane", label: slot)
        }
    }

    private func pane(hoisted: Bool) -> some View {
        SlotPane(store: store, slot: slot)
            .environment(\.sduiHeaderPlace, hoisted ? .hoisted : .inline)
            .environment(\.composerFocusSlot, slot)
            .environment(\.sduiInsetButtons, !aside)
            .environment(\.barNote, hint)
            .background(PaneMarker(slot: slot))
            .focusedValue(\.focusedPane, slot)
    }

    private var hint: BarNote? {
        guard store.chatHintShown, slot == ChatColumn.slot(for: ChatHint.section) else { return nil }
        return BarNote(text: ChatHint.text, action: ChatHint.dismiss) { [store, slot, router] in
            store.dismissChatHint()
            router?.request(slot)
        }
    }

    @ViewBuilder private var handle: some View {
        if aside || factory {
            Color.clear
                .frame(width: gap)
                .contentShape(Rectangle())
                .onHover(perform: hover)
                .gesture(resize)
                .onDisappear { hover(false) }
                .testNode(slot + "/resize", role: "divider")
        } else {
            Color.clear.frame(width: gap)
        }
    }

    private var resize: some Gesture {
        DragGesture(minimumDistance: 1, coordinateSpace: .named(ScreenView.space))
            .onChanged { drag in
                let start = dragStart ?? side ?? 0
                dragStart = start
                let wanted = Double(start - drag.translation.width)
                let next = ScreenRules.column(slot, width: Double(width), gap: Double(gap), aside: wanted, factory: wanted, doc: store.askDocShown)
                guard case .beside(let column) = next else { return }
                dragWidth = CGFloat(column)
            }
            .onEnded { [store, factory, width, gap] _ in
                if let dragWidth {
                    if factory { store.factoryChatWidth = Double(dragWidth) } else { store.asideWidth = Double(dragWidth) }
                }
                dragStart = nil
                dragWidth = nil
            }
    }

    private func hover(_ inside: Bool) {
        guard inside != hovering else { return }
        hovering = inside
        if inside { NSCursor.resizeLeftRight.push() } else { NSCursor.pop() }
    }
}

private struct EmptyScreen: View {
    let store: WorkspaceUIStore
    let slot: String

    @FocusState private var focused: Bool
    @Environment(\.focusRouter) private var router

    var body: some View {
        PaneStateView(icon: icon, text: text, keyed: false) {}
            .focusable()
            .focusEffectDisabled()
            .focused($focused)
            .reportsFocus(.keys(""), focused, slot: slot)
            .simultaneousGesture(TapGesture().onEnded { focused = true })
            .background(PaneMarker(slot: slot))
            .onFocusPending(router, initial: true) {
                if router?.take(slot) == true { focused = true }
            }
    }

    private var icon: String? {
        store.allSections.first { $0.id == store.front }?.icon
    }

    private var text: String {
        switch store.front {
        case CodeSection.id: "Pick a worktree to open its nvim"
        case TerminalsSection.id: store.terminals.isEmpty ? "No terminals" : "Pick a terminal"
        default: ""
        }
    }
}
