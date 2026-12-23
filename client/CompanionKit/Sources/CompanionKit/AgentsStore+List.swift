import Foundation

import ClubmateProtocol

public struct ShownSection: Sendable, Equatable, Identifiable {
    public let section: ListSection
    public let rows: [ListRow]
    public var lines: [ClosedLine] = []
    public var open = true
    public var words: String?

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
        let folds = listFolds
        let words = foldWords
        return sections(hold.shown ?? content).map { section in
            let open = folds.open(section)
            return ShownSection(
                section: section,
                rows: section.rows(folds).map { $0.restyled(latest) },
                lines: section.lines(folds, words: words),
                open: open,
                words: open ? nil : words[section.groupKey ?? section.id]
            )
        }
    }

    public var foldedRows: Set<String> {
        Set(folds.keys.filter { $0.hasPrefix(ListFolds.rowPrefix) }.map { String($0.dropFirst(ListFolds.rowPrefix.count)) })
    }

    var listFolds: ListFolds {
        let shut = Set(folds.keys)
        return ListFolds(expanded: expanded, folded: foldedRows, unfolded: unfoldedSections, shut: shut, headed: shut.union(headed))
    }

    private var foldWords: [String: String] {
        let sent = listGroups.map { ($0.key, $0.words) } + closed.groups.flatMap { group in [(group.key, group.words)] + (group.rows ?? []).map { ($0.key, $0.words) } }
        return Dictionary(sent.compactMap { key, words in words.map { (key, $0) } }, uniquingKeysWith: { $1 })
    }

    private func sections(_ content: ListContent) -> [ListSection] {
        AgentsTree.sections(content.sessions, closed: pageable(content.closed), rows: closedRows, groups: listGroups, headed: listFolds.headed)
    }

    public func toggle(_ section: ListSection) {
        guard !section.startsFolded else { return toggleSection(section.id) }
        headed.insert(section.fold)
        folds.set(!folds.contains(section.fold), for: section.fold)
    }

    func fold(_ on: Bool, row: String) {
        folds.set(on, for: ListFolds.rowPrefix + row)
    }

    func unfoldRows(over id: String) {
        guard !sections(hold.shown ?? content).contains(where: { $0.rows(listFolds).contains { $0.session == id || $0.selects == id } }) else { return }
        for section in sections(content) where !section.mirrors {
            guard let path = section.path(to: id) else { continue }
            if section.startsFolded {
                unfoldedSections.insert(section.id)
            } else if folds.contains(section.fold) {
                headed.insert(section.fold)
                folds.set(false, for: section.fold)
            }
            for row in path {
                fold(false, row: row)
                expanded.insert(row)
            }
            return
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
        let folds = listFolds
        hold.offer(content, layout: { content in
            let sections = sections(content)
            return (sections, AgentsTree.layout(sections, folds: folds))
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
