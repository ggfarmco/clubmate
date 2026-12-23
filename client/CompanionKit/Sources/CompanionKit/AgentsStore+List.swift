import Foundation

import ClubmateProtocol

public struct ShownSection: Sendable, Equatable, Identifiable {
    public let section: ListSection
    public let rows: [ListRow]
    public var lines: [ClosedLine] = []

    public var id: String { section.id }
}

struct ActedOn {
    var row: AgentSession
    var inFlight: Int
    var until: Date?

    func live(at now: Date) -> Bool {
        inFlight > 0 || until.map { now < $0 } ?? false
    }
}

extension AgentsStore {
    public var treeMode: Bool {
        AgentsTree.supported(sessions) || closedShown
    }

    public var shownSections: [ShownSection] {
        let latest = Dictionary(sessions.map { ($0.id, $0) }, uniquingKeysWith: { $1 })
        return AgentsTree.sections(hold.shown?.sessions ?? sessions, closed: pageable(hold.shown?.closed ?? closed), rows: closedRows).map { section in
            ShownSection(
                section: section,
                rows: section.rows(expanded: expanded, folded: foldedTasks, unfolded: unfoldedSections).map { $0.restyled(latest) },
                lines: section.lines(expanded: expanded, folded: foldedTasks, unfolded: unfoldedSections)
            )
        }
    }

    private var content: ListContent {
        ListContent(sessions: sessions, closed: closed)
    }

    private func land() {
        hold.land(content)
        syncClosedRows()
    }

    public func landList() {
        if hold.held || hold.shown != content { land() }
    }

    @discardableResult
    func landAwaited() -> Bool {
        guard let awaited, sessions.contains(where: { $0.id == awaited }) else { return false }
        self.awaited = nil
        land()
        return true
    }

    func acting(on id: String) {
        if let acted = actedOn[id], acted.live(at: .now) {
            actedOn[id]?.inFlight += 1
        } else if let row = sessions.first(where: { $0.id == id }) {
            actedOn[id] = ActedOn(row: row, inFlight: 1, until: nil)
        } else {
            actedOn[id] = nil
        }
    }

    func acted(on id: String) {
        guard let acted = actedOn[id] else { return }
        actedOn[id]?.inFlight = max(acted.inFlight - 1, 0)
        if acted.inFlight <= 1 { actedOn[id]?.until = .now.addingTimeInterval(actedLands) }
    }

    func notActed(on id: String) {
        guard let acted = actedOn[id] else { return }
        if acted.inFlight <= 1, acted.until == nil {
            actedOn[id] = nil
        } else {
            actedOn[id]?.inFlight = max(acted.inFlight - 1, 0)
        }
    }

    func landedAction(_ item: QueuedAction) {
        guard let id = item.args?["session"]?.stringValue else { return }
        acting(on: id)
        acted(on: id)
        landList()
    }

    @discardableResult
    func landActed() -> Bool {
        let now = Date.now
        actedOn = actedOn.filter { $0.value.live(at: now) }
        var changed = false
        for (id, acted) in actedOn {
            let row = sessions.first { $0.id == id }
            guard row != acted.row else { continue }
            changed = true
            if let row { actedOn[id]?.row = row } else { actedOn[id] = nil }
        }
        if changed { land() }
        return changed
    }

    func offerList() {
        if landAwaited() || landActed() { return }
        guard treeMode, fetched else { return land() }
        let rows = closedRows
        hold.offer(content, layout: { [expanded, foldedTasks, unfoldedSections] content in
            let sections = AgentsTree.sections(content.sessions, closed: pageable(content.closed), rows: rows)
            return (sections, AgentsTree.layout(sections, expanded: expanded, folded: foldedTasks, unfolded: unfoldedSections))
        }, visible: visibleRows, onScreen: listOnScreen)
        if !hold.held { syncClosedRows() }
    }
}

extension ListRow {
    func restyled(_ latest: [String: AgentSession]) -> ListRow {
        var row = self
        var item = SessionRowItem(node: item.node.restyled(latest), depth: item.depth, expanded: item.expanded, hidden: item.hidden, repo: item.repo)
        item.taskRow = self.item.taskRow
        row.item = item
        return row
    }
}
