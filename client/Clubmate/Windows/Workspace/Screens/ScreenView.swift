import AppKit
import SwiftUI

import ClubmateClient
import ClubmateKit

struct ScreenView: View {
    let store: WorkspaceUIStore
    let bar: PageBar?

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
                        MainPane(store: store, bar: bar, width: main(width, fit))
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
    let bar: PageBar?
    let width: CGFloat

    @Environment(AppModel.self) private var app
    @Environment(\.paneGap) private var gap
    @Environment(\.theme) private var theme

    private var routed: WorkspaceScreens? {
        RoutedSlots.seat(store.mainFocus) == nil ? nil : app.client.screens(store.workspaceID)
    }

    private var asideColumn: CGFloat? {
        guard !store.chatShown, let side = FactorySection.asideWidth(main: Double(width), gap: Double(gap), saved: store.factoryChatWidth) else { return nil }
        return CGFloat(side) + gap
    }

    var body: some View {
        let activity = store.activity
        let session = activity.map { ActivityID.kind(of: $0) == .session } == true
        let keyed = store.place == .main
        let page = store.slot(store.mainFocus)
        let pinned = page?.tree.barHeader != nil
        let scrolled = pinned ? nil : page?.tree.leadingHeader
        VStack(spacing: 0) {
            if let bar, let page, let scrolled {
                SDUIView(node: scrolled, slot: store.mainFocus, workspaceID: store.workspaceID, rev: page.rev, drafts: routed?.seat(store.mainFocus).drafts ?? store.drafts) { [store] in await store.send($0) }
                    .environment(\.pageBar, bar.of(.top))
                    .screenFields(routed, store.mainFocus)
                    .frame(height: theme.pageHeader)
            } else if let bar, !pinned {
                PageHeader(bar: bar, title: title(activity)) { PageTitle(text: title(activity)) }
            }
            content(activity, keyed: keyed)
                .environment(\.pageBar, scrolled == nil ? bar : bar?.of(.below))
                .frame(maxWidth: .infinity, minHeight: 0, maxHeight: .infinity, alignment: session ? .bottom : .top)
        }
        .modifier(PaneEdge(keyed: keyed))
        .background { SectionSheet(screens: app.client.screens(store.workspaceID)) }
        .environment(\.chatColumnShown, store.chatShown)
        .environment(\.chatKeys, ChatKeys(store: store))
        .environment(\.asideColumn, asideColumn)
        .onChange(of: store.mainFocus) { old, slot in GraphViews.shared.moved(from: old, to: slot, in: store.workspaceID) }
        .testNode("screen.main", role: keyed ? "pane focused" : "pane", label: activity ?? "empty")
    }

    private func start(_ activity: String?) -> Bool {
        activity == AgentsSection.startActivity || activity == ActivityID.main(AgentsSection.id)
    }

    private func title(_ activity: String?) -> String {
        if start(activity) { return app.workspace(store.workspaceID)?.name ?? "" }
        if let activity, ActivityID.kind(of: activity) == .session { return store.title(of: activity) }
        return store.sections.first { $0.id == store.front }?.title ?? ""
    }

    @ViewBuilder private func content(_ activity: String?, keyed: Bool) -> some View {
        let slot = store.mainFocus
        switch activity.map(ActivityID.kind(of:)) {
        case .nvim:
            let root = activity.flatMap(ActivityID.nvimRoot(of:)) ?? ""
            NvimPane(store: store, root: root, slot: slot, keyed: keyed)
                .modifier(ScreenAppear(screens: app.client.screens(store.workspaceID), slot: SectionRoute.pane))
                .id(root)
        case .terminal:
            let id = activity.flatMap(ActivityID.terminalID(of:)) ?? ""
            TerminalPane(store: store, id: id, slot: slot)
                .modifier(ScreenAppear(screens: app.client.screens(store.workspaceID), slot: SectionRoute.terminal))
                .id(id)
        case .session:
            view(slot)
        case .page where start(activity):
            StartScreen(store: store, slot: slot) { view(slot) }
        case .page:
            view(slot)
        case nil:
            EmptyScreen(store: store, slot: slot)
        }
    }

    private func view(_ slot: String) -> some View {
        SlotPane(store: store, slot: slot)
            .environment(\.composerFocusSlot, slot)
            .environment(\.sduiInsetButtons, ShortcutCatalog.plugin(ofSlot: slot) == "factory")
            .background(PaneMarker(slot: slot))
            .modifier(MainFocus(store: store, slot: slot))
    }
}

private struct SectionSheet: View {
    let screens: WorkspaceScreens?

    @Environment(EventBanner.self) private var banner: EventBanner?
    @State private var slow: ScreenRef?

    private static let patience = Duration.milliseconds(400)

    private struct Failed: Equatable {
        let ref: ScreenRef
        let text: String?
    }

    var body: some View {
        let seat = screens?.seat(ScreenSlot.backlogSheet)
        let model = seat?.drawn
        ZStack {
            if let screens, let seat, let model, case let form = model.tree?.firstNode(type: "form"), form != nil || slow == model.ref {
                FormSheetHost(node: form, close: screens.closeSheet)
                    .id(model.ref)
                    .environment(\.sduiDispatch, SDUIDispatch(slot: ScreenSlot.backlogSheet, workspaceID: screens.ref.workspace, sink: { @MainActor [screens] event in
                        screens.send(event)
                        return .success(.null)
                    }, banner: banner))
                    .environment(\.composerDrafts, seat.drafts)
                    .screenFields(screens, ScreenSlot.backlogSheet)
            }
        }
        .task(id: model?.ref) {
            slow = nil
            guard let ref = model?.ref, (try? await Task.sleep(for: Self.patience)) != nil else { return }
            slow = ref
        }
        .onChange(of: model.flatMap(failed), initial: true) { _, failed in
            guard let failed else { return }
            if let text = failed.text { banner?.show(text) }
            screens?.closeSheet()
        }
    }

    private func failed(_ model: ScreenModel) -> Failed? {
        if model.status == .gone {
            guard !model.goneOnPress else { return Failed(ref: model.ref, text: nil) }
            return Failed(ref: model.ref, text: model.goneReason.flatMap { $0.isEmpty ? nil : $0.prefix(1).uppercased() + $0.dropFirst() } ?? "The task is gone")
        }
        guard model.tree == nil else { return nil }
        if let refusal = model.refusal { return Failed(ref: model.ref, text: "Can't open the form: \(refusal)") }
        switch model.status {
        case .missing: return Failed(ref: model.ref, text: ScreenRefusal.offline(action: "Open form").text(nil, on: LinkStatus(computer: ChannelWords.thisMac)))
        case .stopped(let stop): return Failed(ref: model.ref, text: stop.title("Backlog"))
        default: return nil
        }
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
        HStack(spacing: 0) {
            if side != nil { handle }
            pane
                .environment(\.pageBar, headed ? PageBar(store: store) : nil)
                .frame(width: side)
                .frame(maxWidth: side == nil ? .infinity : nil, maxHeight: .infinity)
                .modifier(PaneEdge(keyed: keyed))
                .testNode("screen.column", role: keyed ? "pane focused" : "pane", label: slot)
        }
    }

    private var headed: Bool {
        store.slot(slot)?.tree.barHeader?.bool("compact") == true
    }

    private var pane: some View {
        SlotPane(store: store, slot: slot)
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
