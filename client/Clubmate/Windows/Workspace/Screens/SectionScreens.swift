import Foundation

import ClubmateClient
import ClubmateKit

/// The list of a section and the page that a row of it opens.
struct SectionRoute: Equatable {
    static let all = [
        SectionRoute(id: AgentsSection.id, list: "agents.list", page: "agents.session", param: "session"),
        SectionRoute(id: FactorySection.id, list: "factory.home", page: "factory.board", param: "board"),
        SectionRoute(id: RoutedSlots.backlog, page: "backlog.task", param: "id", drawsNone: true),
        SectionRoute(id: RoutedSlots.wiki, page: "wiki.page", param: "page", drawsNone: true),
        SectionRoute(id: TerminalsSection.id, page: "terminals.terminal", param: "id"),
    ]
    static let settings = [
        SectionRoute(id: WorkspacePage.cron.section, page: ScreenRoute.cronJob, param: ScreenRoute.id, settings: .cron, takesRow: true),
        SectionRoute(id: WorkspacePage.graphs.section, page: "agents.graphs.page", param: "graph", settings: .graphs),
        SectionRoute(id: WorkspacePage.gates.section, page: "agents.gates.page", param: "gate", settings: .gates),
        SectionRoute(id: WorkspacePage.hooks.section, page: "hooks.edit", param: "hook", settings: .hooks),
    ]
    /// Pages that a surface of this Mac draws: they come to the front also when the user did not ask here.
    static let panes: Set = ["terminals.terminal"]
    static let ofCard: Set = ["factory.card", "factory.gate", "factory.doc"]
    /// Pages with no place of their own: Back leaves them for the page they were opened from, such as the board, Needs you or another card.
    /// The parameter is the object of the page, since a form or a view of it is the same page.
    private static let details = ["factory.card": "card", "factory.gate": "card", "factory.agent": "agent", FactoryEpics.page: "card"]
    /// A view of a page that is such a page, while the page itself is not: Time and cost shares the route of the History tab of a board.
    private static let detailViews = ["factory.history": (view: "spend", param: "board")]

    static func detail(_ ref: ScreenRef) -> String? {
        if let own = detailViews[ref.route], ref.params["view"] == own.view { return own.param }
        return details[ref.route]
    }
    static let lists = Set((all + settings).map(\.sidebar))
    static let terminal = TerminalsSection.id + RoutedSlots.main

    let id: String
    let list: String
    let page: String
    let param: String
    /// The page with no object says what the user can pick.
    let drawsNone: Bool
    let settings: WorkspacePage
    /// The id of a row in the list is the parameter of its page.
    let takesRow: Bool

    init(id: String, list: String? = nil, page: String, param: String, drawsNone: Bool = false, settings: WorkspacePage = .processes, takesRow: Bool = false) {
        self.id = id
        self.list = list ?? id + ".list"
        self.page = page
        self.param = param
        self.drawsNone = drawsNone
        self.settings = settings
        self.takesRow = takesRow
    }

    var sidebar: String { id + RoutedSlots.sidebar }
    var main: String { id + RoutedSlots.main }

    static func of(_ section: String) -> SectionRoute? { all.first { $0.id == section } }

    static func settings(_ section: String) -> SectionRoute? { settings.first { $0.id == section } }

    static func settings(_ page: WorkspacePage) -> SectionRoute? { settings(page.section) }

    static func slot(_ slot: String, drawing ref: ScreenRef) -> String {
        guard slot.hasSuffix(RoutedSlots.main), let section = of(String(slot.dropLast(RoutedSlots.main.count))), let activity = PageAddress.activity(of: PageRoute(ref.route, ref.params)), ActivityID.plugin(of: activity) == section.id else { return slot }
        return section.id + RoutedSlots.view + ActivityID.local(of: activity)
    }

    func value(of activity: String?) -> String? {
        guard let page = activity.flatMap(PageAddress.route(of:)), page.route == self.page else { return nil }
        return page.params[param]
    }

    /// The page that the list names as its first: a page by its name in Factory, else the object of the page.
    func first(_ named: String) -> String? {
        id == FactorySection.id ? id + ":page/" + named : PageAddress.activity(of: PageRoute(page, [param: named]))
    }

    /// The row of the list that stands for a page.
    func row(of page: PageRoute) -> String? {
        if let value = page.params[param] { return value }
        let local = PageAddress.activity(of: page).map(ActivityID.local(of:))
        // A run is a row of its own in Agents.
        return id == AgentsSection.id ? local.map { $0.hasPrefix("page/") ? String($0.dropFirst("page/".count)) : $0 } : local
    }
}

extension ScreenRef {
    var address: String? { PageAddress.activity(of: PageRoute(route, params)) }
}

extension SDUINode {
    /// The first screen in this page that `takes` accepts.
    func embedded(in workspace: WorkspaceRef, where takes: (ScreenRef) -> Bool) -> ScreenRef? {
        if type == ScreenNodeView.type, let ref = screenRef(in: workspace), takes(ref) { return ref }
        for child in children {
            if let ref = child.embedded(in: workspace, where: takes) { return ref }
        }
        return nil
    }

    /// The label of the list row that opens this address.
    func rowLabel(_ address: String) -> String? {
        items().first { $0.activity == address }?.label ?? children.lazy.compactMap { $0.rowLabel(address) }.first
    }

    func screenRef(in workspace: WorkspaceRef) -> ScreenRef? {
        string("route").map { ScreenRef(workspace: workspace, route: $0, params: (props["params"]?.objectValue ?? [:]).compactMapValues(\.stringValue)) }
    }
}

extension WorkspaceScreens: RoutedSections {
    func attach() {
        guard let store = store() else { return }
        if store.routed !== self { store.routed = self }
        guard let place = place.current else { return }
        store.recall(place.shell.flatMap { try? $0.decode(ShellState.self) })
    }

    func remember(_ state: ShellState) {
        do {
            place.keep(shell: try JSONValue.encoding(state))
        } catch {
            clientLog.error("cannot keep the place of the window: \(error)")
        }
    }

    func view(_ slot: String) -> SlotView? { seat(slot).view(key, as: slot) }

    func hasView(_ slot: String) -> Bool { seat(slot).drawn?.tree != nil }

    func facts(_ slot: String) -> SlotFacts { seat(slot).facts }

    func first(of section: String) -> String? {
        guard let route = SectionRoute.of(section), let first = seat(route.sidebar).drawn?.defaultParam, !first.isEmpty else { return nil }
        return route.first(first)
    }

    func isForm(_ activity: String) -> Bool {
        PageAddress.route(of: activity).map { isSheet($0.route) } ?? false
    }

    func present(_ activity: String) {
        guard let page = PageAddress.route(of: activity) else { return }
        _ = openForm(page.route, page.params)
    }

    func screensChanged() {
        sync()
    }

    func send(_ event: UIEvent) {
        send(event, from: event.slot)
    }

    func retry(_ slot: String) {
        guard let ref = seat(slot).ref else { return }
        client.retry(ref)
    }

    /// The page of a new session opens before its session exists, so its first answer can be "gone" or still on the way.
    func made(_ session: String) {
        let ref = screen("agents.session", ["session": session])
        guard let section = SectionRoute.of(AgentsSection.id), seat(section.main).ref == ref else { return }
        if let model = seat(section.main).drawn, model.ref == ref, model.status == .live { return }
        client.retry(ref)
    }

    func appear(_ slot: String) {
        if let ref = seat(slot).ref { client.appear(ref) }
    }

    // MARK: The column

    /// What the user put beside the page in front, or else the screen that the page itself names.
    var column: ScreenRef? {
        guard let store = store(), let activity = store.activity else { return nil }
        let chosen = besideKey(activity).flatMap { place.current?.besides?[$0] }
        if let terminal = ActivityID.terminalID(of: activity) {
            guard routes.contains(ScreenRoute.beside), let root = store.terminal(terminal)?.workRoot, !root.isEmpty else { return nil }
            return terminalChat(root, session: chosen?.params["session"])
        }
        if let chosen { return chosen }
        guard let section = SectionRoute.of(store.front) else { return nil }
        let main = seat(section.main)
        if let embedded = main.column { return embedded }
        guard let page = main.ref, page.address == activity else { return nil }
        guard let id = behaviour(page).chat.flatMap({ page.params[$0] }), !id.isEmpty else { return nil }
        return screen(ScreenRoute.beside, ["owner": section.id, "ref": id])
    }

    func offers(_ slot: String) -> Bool {
        guard let front = store()?.front, slot == (front == AgentsSection.id ? AgentsSection.asideSlot : ChatColumn.slot(for: front)) else { return false }
        return column != nil
    }

    var columnSession: String? {
        guard let store = store(), let column else { return nil }
        let slot = store.front == AgentsSection.id ? AgentsSection.asideSlot : ChatColumn.slot(for: store.front)
        guard let tree = seat(slot).drawn?.tree else { return store.front == AgentsSection.id ? nil : column.params["session"] }
        return AgentsSection.shownSession(tree)
    }

    /// The chat follows the worktree where the terminal works now. Only the session is the choice of this window.
    private func terminalChat(_ root: String, session: String?) -> ScreenRef {
        var params = ["owner": TerminalsSection.id, "root": root, "ref": root]
        params["session"] = session
        return screen(ScreenRoute.beside, params)
    }

    private static let besideRoot = TerminalsSection.id + "/root:"

    /// What keeps the choice beside a page: a terminal has the one of its worktree, so it outlives the terminal. Nil while the worktree is not known.
    private func besideKey(_ activity: String, root known: String? = nil) -> String? {
        guard let terminal = ActivityID.terminalID(of: activity) else { return activity }
        guard let root = [store()?.terminal(terminal)?.workRoot, known].compactMap(\.self).first(where: { !$0.isEmpty }) else { return nil }
        return Self.besideRoot + TerminalInstances.path(root)
    }

    private func keepBeside(_ ref: ScreenRef, of activity: String, root: String? = nil) {
        guard let key = besideKey(activity, root: root) else { return }
        edit { place in
            // Older builds kept the choice per terminal.
            for old in (place.current?.besides ?? [:]).keys where ActivityID.terminalID(of: old) != nil { place.setBeside(nil, of: old) }
            place.setBeside(ref, of: key)
        }
    }

    func beside(_ session: String, of activity: String, root: String?) {
        let ref = ActivityID.terminalID(of: activity).map { terminalChat(store()?.terminal($0)?.works ?? root ?? "", session: session) } ?? screen("agents.session", ["session": session])
        keepBeside(ref, of: activity, root: root)
    }

    func leaveColumn(_ ref: ScreenRef) {
        var pages = Set((place.current?.besides ?? [:]).filter { $0.value == ref }.keys)
        // What the plugin opened beside a terminal can have other parameters than what the column draws.
        if let activity = store()?.activity, ActivityID.kind(of: activity) == .terminal, column == ref, let key = besideKey(activity) { pages.insert(key) }
        if !pages.isEmpty { edit { place in pages.forEach { place.setBeside(nil, of: $0) } } }
    }

    private var chatPage: ChatPage? {
        guard let id = place.current?.chatPage else { return nil }
        let shown = seat(RoutedSlots.wiki + RoutedSlots.main).drawn
        let title = shown?.ref.params["page"] == id ? shown?.title : nil
        return ChatPage(id: id, title: title ?? (id.split(separator: "/").last.map(String.init) ?? id).replacing(".md", with: ""))
    }

    /// The chat beside the wiki carries the page on screen.
    func chat(_ tree: SDUINode) -> SDUINode { chatPage?.added(to: tree) ?? tree }

    func chat(_ event: UIEvent) -> UIEvent? {
        switch event.action {
        case "context" where event.value.stringValue == ChatPage.chip: return nil
        case "detach" where event.value["id"]?.stringValue == ChatPage.chip:
            place.removeChatPage()
            return nil
        case "send":
            guard let page = chatPage, case .object(let fields) = event.value else { return event }
            return UIEvent(workspaceId: event.workspaceId, slot: event.slot, nodeId: event.nodeId, action: event.action, value: .object(page.added(to: fields)))
        default: return event
        }
    }

    // MARK: The pages of a section

    func sectionRefs() -> [String: ScreenRef] {
        guard place.current != nil, let store = store() else { return [:] }
        var wanted: [String: ScreenRef] = [:]
        for section in SectionRoute.all where [store.screens.front, store.screens.tree].contains(section.id) {
            wanted[section.sidebar] = list(section)
            let list = seat(section.sidebar)
            let shown = store.screens.shown[section.id].flatMap { $0 == ActivityID.main(section.id) ? nil : $0 } ?? first(of: section.id)
            let page = shown.flatMap(PageAddress.route(of:))
            if page != nil || list.drawn?.tree != nil { settle(section, on: page, store) }
            let picked = page.flatMap { row(of: $0, in: section, now: list.picked) }
            if page.flatMap({ routes.behaviour(of: $0.route).answers }) == nil {
                if list.picked != picked { list.picked = picked }
                list.unfold(jumped: section.id == AgentsSection.id && shown.map(store.takeJump) == true)
            }
            guard store.screens.front == section.id else { continue }
            wanted[ScreenSlot.sheet] = sheet(over: section.id).flatMap { $0 == foldersSheet ? nil : $0 }
            wanted[section.main] = pages(section).last ?? (section.drawsNone && list.drawn?.tree != nil ? screen(section.page) : nil)
        }
        if let slot = store.columnSlot { wanted[slot] = column }
        return wanted
    }

    /// A card has no board in its address, so the board that it was opened from keeps its mark.
    private func row(of page: PageRoute, in section: SectionRoute, now: String?) -> String? {
        if section.id == FactorySection.id, let epics = FactoryEpics.row(over: pages(section).map(\.route)) { return epics }
        guard section.id == FactorySection.id, SectionRoute.ofCard.contains(page.route) else { return section.row(of: page) }
        return pages(section).last { $0.params[section.param] != nil }?.params[section.param] ?? now ?? section.row(of: page)
    }

    private func list(_ section: SectionRoute) -> ScreenRef {
        steps(section.id).first { $0.route == section.list } ?? screen(section.list)
    }

    /// The pages over the list, the sheets left out.
    private func pages(_ section: SectionRoute) -> [ScreenRef] {
        steps(section.id).filter { $0.route != section.list && !isSheet($0.route) }
    }

    /// A page with no address of its own, such as the changes of a card. It lies over the page that opened it.
    func laid(over front: String) -> (page: ScreenModel, under: String)? {
        guard let section = SectionRoute.of(front), let model = seat(section.main).drawn, model.ref.address == nil else { return nil }
        guard let under = pages(section).dropLast().last?.route.split(separator: ".").last else { return nil }
        return (model, under.capitalized)
    }

    private static let backNode = "page.back"

    /// The page in front with the way back in its header. Only the window knows what lies under a page, so the plugin does not send it.
    func withBack(_ tree: SDUINode, on slot: String) -> SDUINode {
        let main = RoutedSlots.seat(slot)
        guard main.hasSuffix(RoutedSlots.main), let section = SectionRoute.of(String(main.dropLast(RoutedSlots.main.count))),
              let ref = seat(section.main).drawn?.ref, SectionRoute.detail(ref) != nil,
              let header = tree.barHeader ?? tree.leadingHeader, header.type == "header", header.headerBack == nil,
              let label = under(ref, in: section) else { return tree }
        return tree.replacingFirst("header") { header in
            var header = header
            var label = label
            if overItself(ref, in: section), let number = header.string("number") {
                label = number
                header.props["number"] = nil
            }
            header.props["back"] = .object(["id": .string(Self.backNode), "label": .string(label), "action": .string("back")])
            return header
        }
    }

    /// Details over its card: Back says the number of the card, and the title says what the page is.
    private func overItself(_ ref: ScreenRef, in section: SectionRoute) -> Bool {
        guard SectionRoute.ofCard.contains(ref.route), let card = ref.params["card"] else { return false }
        return pages(section).prefix { $0 != ref }.last { $0.address != nil }.map { SectionRoute.ofCard.contains($0.route) && $0.params["card"] == card } ?? false
    }

    /// The name of the page that Back shows. With nothing under the page the section shows its first page.
    private func under(_ ref: ScreenRef, in section: SectionRoute) -> String? {
        let before = pages(section).prefix { $0 != ref }.last { $0.address != nil }
        guard let page = before.map({ PageRoute($0.route, $0.params) }) ?? first(of: section.id).flatMap(PageAddress.route(of:)) else { return nil }
        if let address = PageAddress.activity(of: page), let name = seat(section.sidebar).drawn?.tree?.rowLabel(address) { return name }
        return page.route.split(separator: ".").last?.capitalized
    }

    private func settle(_ section: SectionRoute, on page: PageRoute?, _ store: WindowShell) {
        let typed = section.id == RoutedSlots.wiki ? list(section).params["search"] ?? "" : ""
        let pages = pages(section), top = pages.last { $0.address != nil }
        let sheets = steps(section.id).filter { isSheet($0.route) }
        guard let page else {
            if top != nil { rebuild(section, sheets) }
            return
        }
        if let top, PageAddress.same(PageRoute(top.route, top.params), page, but: behaviour(top).once) {
            guard typed.isEmpty, top.params["find"] != nil else { return }
            return rebuild(section, pages.map { $0 == top ? screen(page.route, page.params.filter { $0.key != "find" }) : $0 } + sheets)
        }
        var params = page.params
        if !typed.isEmpty, store.screens.place == .sidebar { params["find"] = typed }
        rebuild(section, over(screen(page.route, params), in: section) + sheets)
    }

    /// A page with the page that it lies over. A question to a person and the request of a card lie over what they read before it, so Back returns there.
    private func over(_ ref: ScreenRef, in section: SectionRoute) -> [ScreenRef] {
        let read = pages(section)
        if let param = SectionRoute.detail(ref), !read.isEmpty {
            // A page that is already in the history comes to the front again, and what lay over it goes.
            // The Timeline, the Description and the steps of a card are pages over the card.
            return read.prefix { $0.route != ref.route || $0.params[param] != ref.params[param] || $0.params["view"] != ref.params["view"] } + [ref]
        }
        let before = ref.route == QuestionEntry.route || DecisionEntry.card(of: PageRoute(ref.route, ref.params)) != nil ? read.last { $0.address != nil && $0.route != ref.route } : nil
        return [before ?? routes.page(under: ref), ref].compactMap(\.self)
    }

    private func rebuild(_ section: SectionRoute, _ steps: [ScreenRef]) {
        let list = list(section)
        place.pop(in: section.id, to: 1)
        place.replace(list, in: section.id)
        for ref in steps { place.push(ref, in: section.id) }
    }

    func open(_ ref: ScreenRef, in section: SectionRoute, from slot: String?) {
        guard let store = store() else { return }
        if behaviour(ref).beside { return openColumn(ref, store) }
        edit { [self] place in
            let pages = pages(section)
            if ref.route == section.list {
                let rest = steps(section.id).filter { $0.route != section.list }
                place.pop(in: section.id, to: 1)
                place.replace(ref, in: section.id)
                rest.forEach { place.push($0, in: section.id) }
            } else if isSheet(ref.route) {
                rebuild(section, pages + [ref])
            } else if ref.address != nil {
                let under = routes.page(under: ref)
                rebuild(section, under != nil && pages.last == under ? pages + [ref] : over(ref, in: section))
            } else {
                let under = routes.page(under: ref)
                let base = pages.last { $0.address != nil }
                let same = base?.route == under?.route && base?.params[section.param] == ref.params[section.param]
                // The gate of a card is not the parent of its changes, but Back must find the gate.
                let own = under.map { under in !under.params.isEmpty && under.params.allSatisfy { base?.params[$0.key] == $0.value } } ?? false
                rebuild(section, [same || own ? base : under, ref].compactMap(\.self))
            }
            bring(ref, in: section, from: slot, store)
        }
    }

    private func openColumn(_ ref: ScreenRef, _ store: WindowShell) {
        guard let activity = store.activity else { return }
        keepBeside(ref, of: activity)
        if store.front == AgentsSection.id { store.revealAside() } else { store.revealChat(store.front) }
        sync()
        // The old composer can still be mounted while the picker loads. Only the list may take this request.
        if ref.params["owner"] != nil, ref.params["session"] == nil, let slot = store.chatSlot {
            store.focus(slot: slot, node: "chat/sessions")
        } else if let id = ref.params["aside"], ref.params["form"] == nil {
            store.focus(slot: AgentsSection.asideSlot, node: id + "/composer")
        }
    }

    private func bring(_ ref: ScreenRef, in section: SectionRoute, from slot: String?, _ store: WindowShell) {
        if ref.route == section.list {
            if slot == nil { store.pick(section.id) }
        } else if isSheet(ref.route) {
            if store.front != section.id { store.pick(section.id) }
        } else if let activity = pages(section).last(where: { $0.address != nil })?.address {
            show(activity, store, stays: slot == section.sidebar, jump: slot == nil || slot == section.main)
            // A past session of a card stands beside it, so the column opens with the page.
            if CardVisit.shown(in: activity) { store.revealChat(store.front) }
        }
    }

    private func show(_ activity: String, _ store: WindowShell, stays: Bool, jump: Bool = false) {
        if let terminal = ActivityID.terminalID(of: activity) { return store.showTerminal(terminal) }
        let stays = stays && ActivityID.kind(of: activity) == .page
        store.change(ScreenRules.show(store.screens, activity: activity, at: stays ? store.place : .main), focus: !stays, jump: jump)
    }

    func leave(_ ref: ScreenRef, in section: SectionRoute) {
        /// The core makes a new session after its page is open.
        if let session = ref.params["session"], store()?.pendingSessions.contains(session) == true { return }
        edit { [self] place in
            place.pop(in: section.id)
            guard !isSheet(ref.route), let store = store(), let shown = store.screens.shown[section.id], shown == ref.address else { return }
            if let under = pages(section).last(where: { $0.address != nil })?.address {
                store.change(ScreenRules.show(store.screens, activity: under, at: store.place), focus: false)
            } else {
                store.change(ScreenRules.gone(store.screens, shown), focus: false)
            }
            store.leaveHiddenSection()
        }
    }

    /// Back of a page that draws its own header.
    func leaveFront() {
        guard let store = store(), let section = SectionRoute.of(store.front), let ref = seat(section.main).ref else { return }
        leave(ref, in: section)
        store.focus(.main)
    }

    func closeSheet(_ slot: String) {
        guard let sheet = seat(slot).ref else { return }
        if sheet == foldersSheet { foldersSheet = nil }
        dismissForm(sheet)
    }

    /// The form lies over the page that the user reads, also when that page is of another section.
    private func askPerson(_ ref: ScreenRef) {
        guard let store = store(), let section = SectionRoute.of(store.screens.front) else { return push(ref) }
        edit { [self] _ in rebuild(section, pages(section) + [ref]) }
    }

    func takes(_ event: UIEvent, from slot: String) -> Bool {
        if event.nodeId == Self.backNode {
            leaveFront()
            return true
        }
        if event.action == SDUIAskPerson.action, let ask = seat(slot).drawn?.tree?.node(event.nodeId)?.askPerson {
            askPerson(screen(SDUIAskPerson.route, ask.params(event.value)))
            return true
        }
        if slot == ScreenSlot.sheet || slot == ScreenSlot.settingsSheet, event.action == FormSheetHost.cancelAction {
            closeSheet(slot)
            return true
        }
        guard SectionRoute.lists.contains(slot), let row = event.value.stringValue else { return false }
        if event.action == "select", let group = SDUITreeMore.key(row), group.hasPrefix(ListDressing.paged) {
            seat(slot).more(group)
            return true
        }
        if event.action == "collapse" { seat(slot).fold(row) }
        return false
    }

    func defaulted(_ section: String) {
        guard section == RoutedSlots.backlog, let store = store(), let route = SectionRoute.of(section), let list = seat(route.sidebar).drawn, list.tree != nil else { return sync() }
        let typed = list.ref.params["search"] ?? "", before = searched
        searched = typed
        guard before != nil, before != typed, store.userActed, let task = first(of: section) else { return sync() }
        show(task, store, stays: true)
    }
}
