import Foundation

import ClubmateProtocol

/// The route of each page. A page that this app still draws by itself has the address that the plugin gives it, so a push, a link and a kept stack open it also when the plugin draws it.
extension ScreenRoute {
    public static let agentsList = "agents.list"
    public static let session = "agents.session"
    public static let askDoc = "agents.askdoc"
    public static let beside = "agents.beside"
    public static let decide = "agents.decide"
    public static let openItems = "agents.open"
    public static let newSession = "agents.new"
    public static let inbox = "agents.inbox"
    public static let graphs = "agents.graphs.list"
    public static let run = "agents.graphs.page"
    public static let gate = "agents.gates.page"
    public static let gates = "agents.gates.list"
    public static let times = "agents.times.page"
    public static let away = "agents.away.page"
    public static let factoryHome = "factory.home"
    public static let factoryPage = "factory.page"
    public static let factoryGate = "factory.gate"
    public static let card = "factory.card"
    public static let needs = "factory.needs"
    public static let audit = "secrets.audit.list"
    /// Pages of the app itself: no plugin has them.
    static let mac = "app.mac"
    static let notice = "app.notice"
    static let section = "app.section"

    private static let own = "app."
    public static let auditSection = "secrets.audit"
    static let graphsSection = "agents.graphs"
    private static let awaySection = "agents.away"

    /// No plugin can draw this page.
    public static func isOwn(_ route: String) -> Bool { route.hasPrefix(own) }

    static func place(section: String, item: String?) -> ScreenPlace {
        func place(_ route: String, _ params: [String: String?] = [:]) -> ScreenPlace {
            ScreenPlace(route: route, params: params.compactMapValues(\.self))
        }
        if section == FactoryPluginInfo.id, let item, item.hasPrefix("gate:") {
            let parts = URLComponents(string: String(item.dropFirst("gate:".count)).replacingOccurrences(of: ":", with: "%3A"))
            let params = Dictionary((parts?.queryItems ?? []).map { ($0.name, $0.value) }) { $1 }
            if let request = parts?.path, !request.isEmpty, !request.contains(":"), params["card"]??.isEmpty == false {
                return place(factoryGate, params.merging(["request": request]) { $1 })
            }
        }
        if section == FactoryPluginInfo.id, let item, item.hasPrefix("epic:") {
            return place(FactoryEpics.page, ["card": item.dropFirst("epic:".count).split(separator: "?").first.map(String.init)])
        }
        return switch (section, item) {
        case (AgentsPluginInfo.newSession, _): place(newSession, ["root": item])
        case (AgentsPluginInfo.openQueue, _): place(openItems)
        case (InboxPluginInfo.id, _): place(notice, ["id": item])
        case (GateEntry.section, let gate?): place(self.gate, ["gate": gate])
        case (GateEntry.section, nil): place(gates)
        case (awaySection, nil): place(away)
        case (TimesEntry.section, let page?): place(times, ["session": TimesEntry.session(of: page)])
        case (auditSection, nil): place(audit)
        case (FactoryPluginInfo.id, nil): place(factoryHome)
        case (FactoryPluginInfo.id, "needs"): place(needs)
        case (FactoryPluginInfo.id, "epics"): place(FactoryEpics.list)
        case (FactoryPluginInfo.id, let page?):
            CardEntry.card(of: page).map { place(card, ["card": $0.card, "session": $0.session]) } ?? place(factoryPage, ["id": page])
        default: place(self.section, ["id": section, "item": item])
        }
    }

    static func native(_ route: String, _ params: [String: String]) -> Destination? {
        func factory(_ page: String?) -> Destination { .section(id: FactoryPluginInfo.id, item: page) }
        switch route {
        case backlogTask: return params["id"].flatMap(Int.init).map(Destination.task)
        case session: return (params["session"] ?? params["id"]).map(Destination.session)
        case askDoc: return params["session"].flatMap { session in params["doc"].map { .askDoc(session: session, request: $0) } }
        case decide: return .decide
        case openItems: return .section(id: AgentsPluginInfo.openQueue, item: nil)
        case newSession: return .section(id: AgentsPluginInfo.newSession, item: params["root"])
        case inbox: return .inbox
        case run: return params["run"].map(Destination.run)
        case gate: return .section(id: GateEntry.section, item: params["gate"])
        case gates: return .section(id: GateEntry.section, item: nil)
        case times: return TimesEntry.destination(session: params["session"])
        case away: return .section(id: awaySection, item: nil)
        case audit: return .section(id: auditSection, item: nil)
        case factoryHome: return factory(nil)
        case factoryPage: return factory(params["id"])
        case needs: return factory("needs")
        case card: return params["card"].map { factory(CardEntry.page(of: $0, session: params["session"])) }
        case mac: return params["computer"].map(Destination.macDetails)
        case notice: return .section(id: InboxPluginInfo.id, item: params["id"])
        case section: return params["id"].map { .section(id: $0, item: params["item"]) }
        default: return nil
        }
    }
}

extension CompanionTab {
    /// More is a list of the app itself.
    public var route: String? {
        switch self {
        case .agents: ScreenRoute.agentsList
        case .factory: ScreenRoute.factoryHome
        case .backlog: ScreenRoute.backlogList
        case .wiki: ScreenRoute.wikiList
        case .more: nil
        }
    }
}

extension Destination {
    public init(_ place: ScreenPlace) {
        self.init(route: place.route, params: place.params)
    }

    public init(route: String, params: [String: String]) {
        // A native page can stand in for a route only if it keeps the complete address.
        if let page = ScreenRoute.native(route, params), page.place == ScreenPlace(route: route, params: params) {
            self = page
        } else {
            self = .screen(route: route, params: params)
        }
    }

    public var place: ScreenPlace {
        switch self {
        case .session(let id): ScreenPlace(route: ScreenRoute.session, params: ["session": id])
        case .run(let id): ScreenPlace(route: ScreenRoute.run, params: ["run": id])
        case .task(let id): ScreenPlace(route: ScreenRoute.backlogTask, params: ["id": String(id)])
        case .screen(let route, let params): ScreenPlace(route: route, params: params)
        case .inbox: ScreenPlace(route: ScreenRoute.inbox, params: [:])
        case .section(let id, let item): ScreenRoute.place(section: id, item: item)
        case .macDetails(let computer): ScreenPlace(route: ScreenRoute.mac, params: ["computer": computer])
        case .askDoc(let session, let request): ScreenPlace(route: ScreenRoute.askDoc, params: ["session": session, "doc": request])
        case .decide: ScreenPlace(route: ScreenRoute.decide, params: ["client": "phone"])
        }
    }

    /// An open form is a part of the address, and the plugin gives the address of a page that the app knows by another name.
    public func isSamePage(as other: Destination) -> Bool {
        let (one, two) = (place, other.place)
        return one.route == two.route && one.params.filter { $0.key != "form" } == two.params.filter { $0.key != "form" }
    }
}

extension CardEntry {
    private static let session = "session"

    static func page(of card: String, session: String?) -> String {
        guard let session else { return page(of: card) }
        var query = URLComponents()
        query.queryItems = [URLQueryItem(name: Self.session, value: session)]
        return page(of: card) + "?" + (query.percentEncodedQuery ?? "")
    }

    /// Nil for a page with more in its address than the card and a session: such a page keeps its own address.
    static func card(of page: String) -> (card: String, session: String?)? {
        guard page.hasPrefix(Self.page) else { return nil }
        let parts = page.dropFirst(Self.page.count).split(separator: "?", maxSplits: 1)
        guard let card = parts.first, !card.isEmpty else { return nil }
        guard parts.count > 1 else { return (String(card), nil) }
        guard let query = URLComponents(string: "?" + parts[1]) else { return nil }
        guard let items = query.queryItems, items.count == 1, items[0].name == session, let value = items[0].value else { return nil }
        return (String(card), value)
    }
}

extension TimesEntry {
    static func session(of page: String) -> String? {
        page.hasPrefix(self.page + ":") ? String(page.dropFirst(self.page.count + 1)) : nil
    }
}
