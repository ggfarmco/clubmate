import Foundation

import ClubmateClient
import ClubmateKit

struct SectionRoute: Equatable {
    static let sheets: Set<String> = ["backlog.new", "backlog.edit", "backlog.ask", "backlog.start", "backlog.discuss"]
    static let all = [
        SectionRoute(id: RoutedSlots.backlog, page: "backlog.task", param: "id", local: "task/"),
        SectionRoute(id: RoutedSlots.wiki, page: "wiki.page", param: "page", local: "page/"),
        SectionRoute(id: TerminalsSection.id, page: "terminals.terminal", param: "id"),
        SectionRoute(id: CodeSection.id, page: "editor-nvim.pane", param: "root"),
    ]
    static let panes = Set(all.filter { !$0.drawsPage }.map(\.page))
    static let lists = Set(all.map(\.sidebar))
    static let pane = CodeSection.id + RoutedSlots.main
    static let terminal = TerminalsSection.id + RoutedSlots.main

    let id: String
    let page: String
    let param: String
    var local = ""

    var list: String { id + ".list" }
    var sidebar: String { id + RoutedSlots.sidebar }
    var main: String { id + RoutedSlots.main }
    var drawsPage: Bool { !local.isEmpty }

    static func of(_ section: String) -> SectionRoute? {
        all.first { $0.id == section }
    }

    static func slot(_ slot: String, drawing ref: ScreenRef) -> String {
        guard let section = of(ScreenRoute.section(ref.route)), section.page == ref.route, slot != section.sidebar, let value = ref.params[section.param] else { return slot }
        return "\(section.id).view/\(section.local)\(value)"
    }

    func activity(_ value: String) -> String {
        id + ":" + local + value
    }

    func value(of activity: String?) -> String? {
        guard let activity, ActivityID.plugin(of: activity) == id, case let rest = ActivityID.local(of: activity), rest != ActivityID.mainLocal, rest.hasPrefix(local), rest.count > local.count else { return nil }
        return String(rest.dropFirst(local.count))
    }
}

extension WorkspaceScreens: RoutedSections {
    func attach() {
        if let store = store(), store.routed !== self { store.routed = self }
    }

    func view(_ slot: String) -> SlotView? {
        guard slot == RoutedSlots.status else { return seat(slot).view(ref.workspace, as: slot) }
        guard let pane = seat(slot).drawn, let line = pane.tree?.node("status") else { return nil }
        return SlotView(workspaceId: ref.workspace, slot: slot, owner: "", rev: pane.revision, tree: line)
    }

    func hasView(_ slot: String) -> Bool {
        seat(slot).drawn?.tree != nil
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

    func appear(_ slot: String) {
        if let ref = seat(slot).ref { client.appear(ref) }
    }

    private var chatPage: ChatPage? {
        guard let id = place.current?.chatPage else { return nil }
        let shown = seat(RoutedSlots.wiki + RoutedSlots.main).drawn
        let title = shown?.ref.params["page"] == id ? shown?.title : nil
        return ChatPage(id: id, title: title ?? (id.split(separator: "/").last.map(String.init) ?? id).replacing(".md", with: ""))
    }

    func chat(_ view: SlotView) -> SlotView {
        guard let page = chatPage else { return view }
        return SlotView(workspaceId: view.workspaceId, slot: view.slot, owner: view.owner, rev: view.rev, tree: page.added(to: view.tree))
    }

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

    func chatSent() {
        place.chatSent()
    }

    func sectionRefs() -> [String: ScreenRef] {
        guard place.current != nil, let store = store() else { return [:] }
        var wanted: [String: ScreenRef] = [:]
        for section in SectionRoute.all where [store.screens.front, store.screens.tree].contains(section.id) {
            let list = list(section)
            wanted[section.sidebar] = list
            let listed = seat(section.sidebar).drawn
            let picked = section.value(of: store.screens.shown[section.id]) ?? listed?.defaultParam.flatMap { $0.isEmpty ? nil : $0 }
            if picked != nil || listed?.tree != nil { settle(section, on: picked, store) }
            if seat(section.sidebar).picked != picked { seat(section.sidebar).picked = picked }
            guard store.screens.front == section.id else { continue }
            let steps = steps(section.id)
            if let last = steps.last, SectionRoute.sheets.contains(last.route) { wanted[ScreenSlot.backlogSheet] = last }
            let page = steps.last { $0.route != section.list && !SectionRoute.sheets.contains($0.route) }
            wanted[section.main] = page ?? (section.drawsPage && picked == nil && listed?.tree != nil ? screen(section.page) : nil)
        }
        return wanted
    }

    private func list(_ section: SectionRoute) -> ScreenRef {
        steps(section.id).first { $0.route == section.list } ?? screen(section.list)
    }

    private func base(_ section: SectionRoute) -> ScreenRef? {
        steps(section.id).first { $0.route == section.page }
    }

    private func settle(_ section: SectionRoute, on value: String?, _ store: WorkspaceUIStore) {
        let typed = section.id == RoutedSlots.wiki ? list(section).params["search"] ?? "" : ""
        guard base(section)?.params[section.param] != value else {
            if typed.isEmpty, base(section)?.params["find"] != nil, let value {
                rebuild(section, page: screen(section.page, [section.param: value]), over: steps(section.id).filter { ![section.list, section.page].contains($0.route) })
            }
            return
        }
        var params = value.map { [section.param: $0] }
        if !typed.isEmpty, store.screens.place == .sidebar { params?["find"] = typed }
        rebuild(section, page: params.map { screen(section.page, $0) }, over: steps(section.id).filter { SectionRoute.sheets.contains($0.route) })
    }

    private func rebuild(_ section: SectionRoute, page: ScreenRef?, over steps: [ScreenRef] = []) {
        let list = list(section)
        place.pop(in: section.id, to: 1)
        place.replace(list, in: section.id)
        for ref in [page].compactMap(\.self) + steps { place.push(ref, in: section.id) }
    }

    func open(_ ref: ScreenRef, in section: SectionRoute, from slot: String?) {
        guard let store = store() else { return }
        if slot == section.sidebar, section.id == CodeSection.id { return }
        edit { [self] place in
            switch ref.route {
            case section.list:
                let rest = steps(section.id).filter { $0.route != section.list }
                place.pop(in: section.id, to: 1)
                place.replace(ref, in: section.id)
                rest.forEach { place.push($0, in: section.id) }
            case section.page:
                rebuild(section, page: ref)
            case _ where SectionRoute.sheets.contains(ref.route):
                rebuild(section, page: base(section), over: steps(section.id).filter { ![section.list, section.page].contains($0.route) && !SectionRoute.sheets.contains($0.route) } + [ref])
            default:
                let page = base(section).flatMap { $0.params[section.param] == ref.params[section.param] ? $0 : nil }
                rebuild(section, page: page ?? screen(section.page, ref.params.filter { $0.key == section.param }), over: [ref])
            }
            bring(ref, in: section, from: slot, store)
        }
    }

    private func bring(_ ref: ScreenRef, in section: SectionRoute, from slot: String?, _ store: WorkspaceUIStore) {
        if ref.route == section.list {
            if slot == nil { store.pick(section.id) }
        } else if SectionRoute.sheets.contains(ref.route) {
            if store.front != section.id { store.pick(section.id) }
        } else if let value = ref.params[section.param] {
            show(value, in: section, store, stays: slot == section.sidebar && section.drawsPage)
        }
    }

    private func show(_ value: String, in section: SectionRoute, _ store: WorkspaceUIStore, stays: Bool) {
        if section.id == TerminalsSection.id { return store.showTerminal(value) }
        if section.id == CodeSection.id { return store.openNvim(value) }
        store.change(ScreenRules.show(store.screens, activity: section.activity(value), at: stays ? store.place : .main), focus: !stays)
    }

    func leave(_ ref: ScreenRef, in section: SectionRoute) {
        edit { [store] place in
            place.pop(in: section.id)
            guard ref.route == section.page, let store = store(), let shown = store.screens.shown[section.id], section.value(of: shown) == ref.params[section.param] else { return }
            store.change(ScreenRules.gone(store.screens, shown), focus: false)
        }
    }

    func closeSheet() {
        guard let sheet = seat(ScreenSlot.backlogSheet).ref else { return }
        client.discard(sheet)
        leave(sheet)
    }

    func takes(_ event: UIEvent, from slot: String) -> Bool {
        if slot == ScreenSlot.backlogSheet, event.action == FormSheetHost.cancelAction {
            closeSheet()
            return true
        }
        guard SectionRoute.lists.contains(slot), let row = event.value.stringValue else { return false }
        if event.action == "select", row.hasPrefix(ListDressing.more) {
            seat(slot).more(String(row.dropFirst(ListDressing.more.count)))
            return true
        }
        if event.action == "collapse" { seat(slot).fold(row) }
        return false
    }

    func defaulted(_ section: String) {
        guard section == RoutedSlots.backlog, let store = store(), let route = SectionRoute.of(section), let list = seat(route.sidebar).drawn, list.tree != nil else { return sync() }
        let typed = list.ref.params["search"] ?? "", before = searched
        searched = typed
        guard before != nil, before != typed, store.userActed, let task = list.defaultParam, !task.isEmpty else { return sync() }
        show(task, in: route, store, stays: true)
    }
}
