import Observation
import SwiftUI

import ClubmateKit

typealias UIEventSink = @Sendable (UIEvent) async -> Result<JSONValue, ClubmateError>

struct SDUIDispatch: Sendable, Equatable {
    var slot = ""
    var workspaceID = ""
    var sink: UIEventSink = { _ in .success(.null) }
    var banner: EventBanner?
    var menuClient: (@MainActor @Sendable (_ action: String, _ item: String) -> Bool)?
    var opens: (@MainActor @Sendable () -> OpeningSession)?
    var openPage: (@MainActor @Sendable (PageTarget) -> Void)?

    nonisolated static func == (lhs: SDUIDispatch, rhs: SDUIDispatch) -> Bool {
        lhs.slot == rhs.slot && lhs.workspaceID == rhs.workspaceID && lhs.banner === rhs.banner
    }

    @MainActor
    func callAsFunction(_ node: SDUINode, _ trigger: UIAction.Trigger, done: (@MainActor (Bool) -> Void)? = nil) {
        let event = UIAction.event(for: node, trigger: trigger, slot: slot, workspaceID: workspaceID, modifiers: HeldKeys.current(for: trigger))
        Task { [sink, banner] in
            let result = await sink(event)
            if case .failure(let error) = result {
                banner?.show(error.commandText)
            }
            if case .success(let reply) = result { done?(reply["kept"]?.boolValue != true) } else { done?(false) }
        }
    }

    /// The window that draws the node opens the form (`WorkspaceScreens.takes`); the core never gets this event.
    @MainActor
    func askPerson(_ node: SDUINode, quote: String?) {
        self(node, .named(SDUIAskPerson.action, SDUIAskPerson.value(quote)))
    }

    @MainActor
    func choose(_ entry: SDUIMenuEntry, item: String, in node: SDUINode) {
        let item = entry.item ?? item
        if entry.clientAction == FullLog.action { return FullLog.shared.toggle(item) }
        if let action = entry.clientAction, menuClient?(action, item) == true { return }
        guard let message = entry.confirm else { return self(node, .named(entry.action, .string(item))) }
        Task {
            if await Confirmation.ask(message, action: entry.label, destructive: true) { self(node, .named(entry.action, .string(item))) }
        }
    }
}

@MainActor
enum HeldKeys {
    static func current(for trigger: UIAction.Trigger) -> [String]? {
        switch trigger {
        case .click, .named: break
        default: return nil
        }
        guard let event = NSApp.currentEvent, ButtonNodeView.mouseEvents.contains(event.type) else { return nil }
        return names(event.modifierFlags)
    }

    static var option: Bool {
        guard let event = NSApp.currentEvent, ButtonNodeView.mouseEvents.contains(event.type) else { return false }
        return event.modifierFlags.contains(.option)
    }

    static func names(_ flags: NSEvent.ModifierFlags) -> [String]? {
        let held: [(NSEvent.ModifierFlags, String)] = [(.option, "opt"), (.command, "cmd"), (.shift, "shift"), (.control, "ctrl")]
        let out = held.filter { flags.contains($0.0) }.map(\.1)
        return out.isEmpty ? nil : out
    }
}

private struct SDUIDispatchKey: EnvironmentKey {
    static let defaultValue = SDUIDispatch()
}

extension EnvironmentValues {
    var sduiDispatch: SDUIDispatch {
        get { self[SDUIDispatchKey.self] }
        set { self[SDUIDispatchKey.self] = newValue }
    }
}

private struct ComposerDraftsKey: EnvironmentKey {
    static let defaultValue: ComposerDrafts? = nil
}

extension EnvironmentValues {
    var composerDrafts: ComposerDrafts? {
        get { self[ComposerDraftsKey.self] }
        set { self[ComposerDraftsKey.self] = newValue }
    }
}

extension View {
    func onFocusPending(_ router: FocusRouter?, initial: Bool = false, perform: @escaping @MainActor () -> Void) -> some View {
        background(FocusPendingWatch(router: router, initial: initial, perform: perform))
    }
}

private struct FocusPendingWatch: View {
    let router: FocusRouter?
    let initial: Bool
    let perform: @MainActor () -> Void

    var body: some View {
        Color.clear.onChange(of: router?.pending, initial: initial) { perform() }
    }
}

struct SidebarRowPick: Equatable {
    let store: WindowShell
    let plugin: String?

    nonisolated static func == (lhs: SidebarRowPick, rhs: SidebarRowPick) -> Bool {
        lhs.store === rhs.store && lhs.plugin == rhs.plugin
    }

    @MainActor
    func callAsFunction(_ row: String, _ activity: String?, step: Bool = false) {
        if let plugin { store.pickRow(row, in: plugin, activity: activity, step: step) }
    }

    @MainActor var page: String? { plugin.flatMap { store.screens.shown[$0] ?? store.routed?.first(of: $0) } }

    @MainActor
    func shown(in items: [SDUIItem]) -> String? {
        guard let activity = page else { return nil }
        return items.first { $0.activity == activity }?.id
    }
}

struct FocusTarget: Equatable {
    let slot: String
    let serial: Int
    var node: String?
}

@MainActor
@Observable
final class FocusRouter {
    private(set) var pending: FocusTarget?
    @ObservationIgnored private var serial = 0
    @ObservationIgnored var main: String?
    @ObservationIgnored var mainSlot: (() -> String?)?

    static let nodeWait = Duration.milliseconds(1500)

    func request(_ slot: String, node: String? = nil) {
        serial += 1
        pending = FocusTarget(slot: slot, serial: serial, node: node)
        guard node != nil else { return }
        let serial = serial
        Task { [weak self] in
            try? await Task.sleep(for: Self.nodeWait)
            guard let self, let pending = self.pending, pending.serial == serial else { return }
            self.pending = FocusTarget(slot: pending.slot, serial: serial)
        }
    }

    func requestMain(from slot: String) {
        guard let main = mainSlot?() ?? main else { return }
        request(main)
    }

    func take(_ slot: String, node: String? = nil) -> Bool {
        guard let target = pending, target.slot == slot, FocusRequest.matches(node, target: target.node) else { return false }
        pending = nil
        return true
    }
}

private struct FocusRouterKey: EnvironmentKey {
    static let defaultValue: FocusRouter? = nil
}

extension EnvironmentValues {
    var focusRouter: FocusRouter? {
        get { self[FocusRouterKey.self] }
        set { self[FocusRouterKey.self] = newValue }
    }
}

private struct PaneFocusKey: EnvironmentKey {
    static let defaultValue: PaneFocus? = nil
}

extension EnvironmentValues {
    var paneFocus: PaneFocus? {
        get { self[PaneFocusKey.self] }
        set { self[PaneFocusKey.self] = newValue }
    }
}

private struct PaneFocusOwnerKey: EnvironmentKey {
    static let defaultValue: String? = nil
}

extension EnvironmentValues {
    var paneFocusOwner: String? {
        get { self[PaneFocusOwnerKey.self] }
        set { self[PaneFocusOwnerKey.self] = newValue }
    }
}

private struct PaneFocusReport: ViewModifier {
    let pane: FocusedPane
    let focused: Bool
    let slot: String?

    @State private var id = UUID().uuidString
    @Environment(\.paneFocus) private var panes
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.quietKeys) private var quietKeys
    @Environment(\.keysPane) private var keysPane

    private var shown: FocusedPane {
        guard quietKeys, slot == nil, pane.partOfPage, let keysPane else { return pane }
        return keysPane
    }

    func body(content: Content) -> some View {
        content
            .onChange(of: focused, initial: true) { report(focused) }
            .onChange(of: shown) { report(focused) }
            .onDisappear { report(false) }
    }

    private func report(_ focused: Bool) {
        panes?.report(shown, from: id, slot: slot ?? dispatch.slot, focused: focused)
    }
}

extension View {
    func reportsFocus(_ pane: FocusedPane, _ focused: Bool, slot: String? = nil) -> some View {
        modifier(PaneFocusReport(pane: pane, focused: focused, slot: slot))
    }
}

private struct SidebarSideKey: EnvironmentKey {
    static let defaultValue = SidebarSide.left
}

extension EnvironmentValues {
    var sidebarSide: SidebarSide {
        get { self[SidebarSideKey.self] }
        set { self[SidebarSideKey.self] = newValue }
    }
}

enum SidebarField {
    static let suffix = ".field"
    static let key = "/"
}

private struct SidebarFieldKey: EnvironmentKey {
    static let defaultValue: String? = nil
}

extension EnvironmentValues {
    var sidebarField: String? {
        get { self[SidebarFieldKey.self] }
        set { self[SidebarFieldKey.self] = newValue }
    }

    var sidebarHasField: Bool { sidebarField != nil }
}

private struct SidebarTabsKey: EnvironmentKey {
    static let defaultValue: SDUINode? = nil
}

extension EnvironmentValues {
    var sidebarTabs: SDUINode? {
        get { self[SidebarTabsKey.self] }
        set { self[SidebarTabsKey.self] = newValue }
    }
}

private struct SidebarSlotKey: EnvironmentKey {
    static let defaultValue: String? = nil
}

extension EnvironmentValues {
    var sidebarSlot: String? {
        get { self[SidebarSlotKey.self] }
        set { self[SidebarSlotKey.self] = newValue }
    }

    @Entry var sidebarRowPicked: SidebarRowPick?
    @Entry var openPage: (@MainActor @Sendable (PageTarget) -> Void)?
    @Entry var openActivity: (@MainActor (String) -> Void)?
    @Entry var pageBar: PageBar?
}

struct SDUIView: View, Equatable {
    let node: SDUINode
    let slot: String
    let workspaceID: String
    var rev: Int64 = 0
    var drafts = ComposerDrafts()
    var opens: (@MainActor @Sendable () -> OpeningSession)?
    let send: UIEventSink

    nonisolated static func == (lhs: SDUIView, rhs: SDUIView) -> Bool {
        lhs.rev == rhs.rev && lhs.drafts === rhs.drafts && lhs.slot == rhs.slot && lhs.workspaceID == rhs.workspaceID && lhs.node == rhs.node
    }

    @Environment(EventBanner.self) private var banner: EventBanner?
    @Environment(\.sduiMenuClientAction) private var menuClient
    @Environment(\.openPage) private var openPage
    @Environment(\.pageBar) private var pageBar
    @Environment(\.theme) private var theme

    @State private var height: CGFloat = 0

    private var topInset: CGFloat {
        guard slot.hasSuffix(".main"), node.type != "surface" else { return 0 }
        if pageBar != nil, node.barHeader != nil { return 0 }
        return node.leadingHeader?.bool("compact") == true ? 0 : theme.gutter
    }

    var body: some View {
        let sheet = node.rootSheet
        let dispatch = SDUIDispatch(slot: slot, workspaceID: workspaceID, sink: send, banner: banner, menuClient: menuClient, opens: opens, openPage: openPage)
        SDUINodeView(node: sheet == nil ? node : node.withoutSheets)
            .padding(.top, topInset)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
            .environment(\.paneHeight, height)
            .environment(\.sduiDispatch, dispatch)
            .environment(\.composerDrafts, drafts)
            .environment(\.sduiParent, slot)
            .environment(\.paneFocusOwner, node.paneFocusOwner ?? "")
            .environment(\.sduiPageHeader, SDUIPageHeader(node.leadingHeader))
            .sheet(item: .constant(sheet)) { sheet in
                SheetNodeView(node: sheet.node, presented: true)
                    .environment(\.theme, theme)
                    .environment(\.sduiDispatch, dispatch)
                    .environment(\.sduiParent, slot)
            }
    }
}

struct SDUINodeView: View, Equatable {
    static let types = Dictionary(uniqueKeysWithValues: [
        "stack", "split", "asideFold", "scroll", "tabs", "list", "tree", "table", "sparkline", "text", "badge", "icon", "markdown", "document",
        "button", "textField", "toggle", "radio", "progress", "select", "choice", "form", "decision", "keys", "transcript", "message", "plan",
        "toolCard", "card", "sheet", "permissionCard", "offer", "toolOffer", "request.connectRepo", "request.land", "repos", "impact", "composer",
        "surface", "empty", "header", "crumb", "graph", "route", "timebar", "timedays", "cardpaths", "parts", "flow", "lanes", "runstrip", "board",
        "spacer", "divider", "shots", "diffLines", "waiting", "waitingRow", "stages", "fileList", ScreenNodeView.type,
    ].map { ($0, 1) })

    let node: SDUINode

    init(node: SDUINode) {
        self.node = node
    }

    nonisolated static func == (lhs: SDUINodeView, rhs: SDUINodeView) -> Bool {
        lhs.node == rhs.node
    }

    @Environment(\.sduiGutter) private var gutter
    @Environment(\.treeHold) private var treeHold

    var body: some View {
        if TestMode.current, TestMode.nodeProbes || node.type == "tree" {
            inset.modifier(SDUIProbe(node: node))
        } else {
            inset
        }
    }

    @ViewBuilder
    private var inset: some View {
        if gutter, SDUIGutter.pads(node) {
            content.modifier(GutterInset())
        } else {
            content
        }
    }

    @ViewBuilder
    private var content: some View {
        switch node.type {
        case "stack": StackNodeView(node: node)
        case "split": SplitNodeView(node: node)
        case "asideFold": AsideFoldView(node: node)
        case "scroll": ScrollNodeView(node: node)
        case "tabs": TabsNodeView(node: node)
        case "list": OwnScroll { ListNodeView(node: node) }
        case "tree":
            if let treeHold {
                HeldTree(node: node, hold: treeHold) { TreeNodeHost(node: $0) }
            } else {
                TreeNodeHost(node: node)
            }
        case "table": TableNodeView(node: node)
        case "sparkline": SparklineNodeView(node: node)
        case "text":
            if node.props["timer"] != nil { TimedTextView(node: node) } else { TextNodeView(node: node) }
        case "badge": BadgeNodeView(node: node)
        case "icon": IconNodeView(node: node)
        case "markdown": MarkdownNodeView(node: node)
        case "document": DocumentNodeView(node: node)
        case "button" where node.string("clientAction") == FullLog.action: FullLogButton(node: node)
        case "button": ButtonNodeView(node: node)
        case "textField": TextFieldNodeView(node: node)
        case "toggle": ToggleNodeView(node: node)
        case "radio": RadioNodeView(node: node)
        case "progress": ProgressNodeView(node: node)
        case "select": SelectNodeView(node: node)
        case "choice": ChoiceNodeView(node: node)
        case "form" where node.bool("sheet") == true: FormSheetHost(node: node)
        case "form": FormNodeView(node: node).id(node.id)
        case "decision": DecisionNodeView(node: node)
        case "keys": KeysNodeView(node: node)
        case "transcript": TranscriptNodeView(node: node)
        case "message": MessageNodeView(node: node).equatable()
        case "plan": PlanNodeView(node: node)
        case "toolCard": ToolCardNodeView(node: node)
        case "card": CardNodeView(node: node)
        case "sheet": SheetNodeView(node: node)
        case "permissionCard": PermissionCardNodeView(node: node)
        case "offer": OfferNodeView(node: node)
        case "toolOffer": ToolOfferCard(node: node)
        case "request.connectRepo": ConnectRepoCardView(node: node)
        case "request.land": LandRequestCardView(node: node)
        case "repos": ReposCardView(node: node)
        case "impact": ImpactNodeView(node: node)
        case "composer": ComposerNodeView(node: node)
        case "surface": SurfaceHost(sessionID: node.string("sessionId") ?? "")
        case "empty": EmptyNodeView(node: node)
        case "header": HeaderNodeView(node: node)
        case "crumb": CrumbNodeView(node: node)
        case "graph" where node.bool("fill") == true: GraphFillNodeView(node: node)
        case "graph": GraphNodeView(node: node)
        case "route": RouteNodeView(node: node)
        case "timebar": TimebarNodeView(node: node)
        case "timedays": TimeDaysNodeView(node: node)
        case "cardpaths": CardPathsNodeView(node: node)
        case "parts": PartsNodeView(node: node)
        case "flow": FlowNodeView(node: node)
        case "lanes": LanesNodeView(node: node)
        case "runstrip": RunstripNodeView(node: node)
        case "board": BoardNodeView(node: node)
        case "spacer": Spacer(minLength: 0)
        case "divider": DividerNodeView()
        case "shots": ShotsNodeView(node: node)
        case "diffLines": DiffLinesNodeView(node: node)
        case "waiting": WaitingNodeView(node: node)
        case "stages": StagesNodeView(node: node)
        case "fileList": FileListNodeView(node: node)
        case ScreenNodeView.type: ScreenNodeView(node: node)
        default: UnsupportedNodeView(type: node.type)
        }
    }
}

private struct TreeNodeHost: View {
    let node: SDUINode

    var body: some View {
        if node.treeDock().isEmpty {
            OwnScroll { TreeNodeView(node: node) }
        } else {
            TreeNodeView(node: node)
        }
    }
}

struct SDUIChildren: View {
    let node: SDUINode

    var body: some View {
        ForEach(node.identifiedChildren) { child in
            SDUINodeView(node: child.node)
                .equatable()
                .layoutPriority(child.node.bool("dock") == true ? 1 : 0)
        }
    }
}

enum SDUIGutter {
    static func pads(_ node: SDUINode) -> Bool {
        switch node.type {
        case "stack", "split", "scroll", "asideFold", "spacer", "form", "sheet", "card", "keys", "decision", "timedays":
            false
        case "list", "tree", "table", "header", "crumb", "empty", "graph", "lanes", "runstrip", "board", "composer", "surface", ScreenNodeView.type:
            false
        case "transcript", "message", "plan", "toolCard", "permissionCard", "offer", "toolOffer", "request.connectRepo", "request.land", "repos", "waiting":
            false
        case "button", "progress", "radio":
            false
        case "document":
            node.string("size") == "fit"
        default:
            true
        }
    }
}

private struct GutterInset: ViewModifier {
    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        content.padding(.horizontal, theme.gutter)
    }
}

extension EnvironmentValues {
    @Entry var sduiGutter = true
    @Entry var sduiInsetButtons = false
    @Entry var sduiPage = false
    @Entry var sduiFocusSlot: String?
    @Entry var sduiHang: CGFloat = 0
    @Entry var sduiFlush = false
    @Entry var sduiUnderRow = false
    @Entry var sduiWholeLabel = false
    @Entry var sduiQuote = false
}
