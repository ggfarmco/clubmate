/// What the screens of a computer do whose manifests have no `behaves` yet. The table is closed: a new screen or a new behaviour goes to the manifest of its plugin.
enum LegacyScreens {
    static func behaviour(of route: String) -> ScreenBehaviour { table[route] ?? ScreenBehaviour() }

    private static let table: [String: ScreenBehaviour] = [
        "agents.list": .init { $0.layout = .sessions; $0.searchHere = true; $0.queue = .section },
        "agents.session": .init { $0.layout = .chat; $0.submits = true; $0.answered = true; $0.once = ["row"] },
        "agents.context": .init { $0.layout = .chat },
        "agents.askdoc": .init { $0.layout = .chat; $0.backLeaves = true },
        "agents.decide": .init { $0.layout = .decision },
        "agents.open": .init { $0.answers = "openQueue" },
        "agents.aside": .init { $0.layout = .chat; $0.beside = true },
        "agents.discuss": .init { $0.layout = .chat; $0.beside = true },
        "agents.beside": .init { $0.layout = .chat; $0.beside = true },
        "agents.new": .init { $0.layout = .start; $0.submits = true; $0.after = .tab },
        "agents.folders": .init { $0.picks = true },
        "agents.archive": .init { $0.picks = true },
        "agents.cleanup": .init { $0.picks = true },
        "agents.repos": .init { $0.picks = true },
        "agents.ask-form": .init { $0.after = .front },
        "agents.graphs.page": .init { $0.within = "agents" },
        "factory.home": .init { $0.layout = .home },
        "factory.idea": .init { $0.layout = .card; $0.after = .over },
        "factory.card": .init { $0.layout = .card; $0.focus = true; $0.keeps = ["form"] },
        "factory.gate": .init { $0.layout = .card; $0.keeps = ["form"] },
        "factory.needs": .init { $0.layout = .card; $0.keeps = ["form"] },
        "factory.doc": .init { $0.layout = .card; $0.backLeaves = true; $0.keeps = ["form"] },
        "docs.doc": .init { $0.panel = true; $0.copies = true },
        "docs.asked": .init { $0.panel = true },
        "wiki.list": .init { $0.layout = .rows; $0.typed = ["search"] },
        "wiki.page": .init { $0.chat = "page"; $0.typed = ["find"]; $0.once = ["find"]; $0.gone = .init("Page Not Found", icon: "book", text: "It was deleted or moved on the Mac.") },
        "backlog.list": .init { $0.layout = .tasks; $0.queue = .section; $0.typed = ["search", "tag"] },
        "backlog.task": .init { $0.layout = .task; $0.queue = .object; $0.gone = .init("Task Not Found", icon: "checklist", text: "It was deleted or moved out of this workspace.") },
        "backlog.new": .init { $0.pushed = true; $0.after = .tab },
        "backlog.ask": .init { $0.short = true; $0.gone = .init("Not Possible Now", icon: "checklist", text: "The task moved on or was deleted.", why: true) },
        "processes.list": .init { $0.typed = ["filter"] },
        "processes.process": .init { $0.gone = .init("Process Ended", icon: "cpu") },
    ].merging(cards.map { ($0, .init { $0.layout = .card }) }) { own, _ in own }

    private static let cards = [
        "factory.board", "factory.journal", "factory.history", "factory.team", "factory.workflow",
        "factory.council", "factory.changes", "factory.agent", "factory.day", "factory.howto",
    ]
}
