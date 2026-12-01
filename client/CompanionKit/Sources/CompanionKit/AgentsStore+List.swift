import Foundation

import ClubmateProtocol

public struct ShownSection: Sendable, Equatable, Identifiable {
    public let section: ListSection
    public let rows: [ListRow]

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
        AgentsTree.supported(sessions) || olderShown
    }

    var olderRows: [AgentSession] {
        departed + older.filter { row in !departed.contains { $0.id == row.id } }
    }

    public var shownSections: [ShownSection] {
        let latest = Dictionary(sessions.map { ($0.id, $0) }, uniquingKeysWith: { $1 })
        return AgentsTree.sections(hold.shown ?? sessions, older: olderRows, olderCount: olderShown ? olderCount : 0).map { section in
            ShownSection(section: section, rows: section.rows(expanded: expanded, folded: foldedTasks, unfolded: unfoldedSections).map { $0.restyled(latest) })
        }
    }

    public func landList() {
        if hold.held || hold.shown != sessions { hold.land(sessions) }
        pruneDeparted()
    }

    @discardableResult
    func landAwaited() -> Bool {
        guard let awaited, sessions.contains(where: { $0.id == awaited }) else { return false }
        self.awaited = nil
        hold.land(sessions)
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
        if changed { hold.land(sessions) }
        return changed
    }

    func offerList() {
        if landAwaited() || landActed() { return }
        guard treeMode, fetched else { return hold.land(sessions) }
        let older = olderRows
        let olderCount = olderShown ? olderCount : 0
        hold.offer(sessions, layout: { [expanded, foldedTasks, unfoldedSections] sessions in
            let sections = AgentsTree.sections(sessions, older: older, olderCount: olderCount)
            return (sections, AgentsTree.layout(sections, expanded: expanded, folded: foldedTasks, unfolded: unfoldedSections))
        }, visible: visibleRows, onScreen: listOnScreen)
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
