import Foundation

import ClubmateProtocol

extension AgentsStore {
    public var closedShown: Bool {
        !pageable(closed).groups.isEmpty
    }

    func pageable(_ closed: ClosedGroups) -> ClosedGroups {
        guard runner?.supports(AgentCommand.sessionsOlder) != true else { return closed }
        var local = closed
        local.groups = closed.groups.filter { $0.kind == .closed }
        return local
    }

    private var shownClosed: ClosedGroups {
        hold.shown?.closed ?? closed
    }

    public func toggleSection(_ key: String) {
        if unfoldedSections.remove(key) == nil {
            unfoldedSections.insert(key)
            if pageKind(key) != nil { Task { await fillClosed(key) } }
            return
        }
        closedRows.more[key] = nil
        if let kind = pageKind(key) { closedRows.pages[key]?.fold(to: ClosedRows.first(kind, sent: shownClosed.sent)) }
    }

    public func showMore(_ key: String) async {
        guard pageKind(key) != nil else {
            closedRows.more[key, default: 0] += ClosedRows.batch
            return
        }
        if closedRows.pages[key]?.error == nil { closedRows.pages[key]?.want(shownClosed.sent ? ClosedRows.batch : AgentsTree.olderPage) }
        await fillClosed(key)
    }

    public func reveal(_ id: String, unfolds: Bool = false) async {
        revealing = id
        await Task { await unfold(to: id, unfolds: unfolds) }.value
    }

    private func unfold(to id: String, unfolds: Bool) async {
        if !fetched { await refresh() }
        if unfolds, revealing == id { unfoldRows(over: id) }
        guard closed.sent, let root = await closedRoot(id), revealing == id, root.isClosed, let key = root.closedRow, let group = closed.group(of: key) else { return }
        closedRows.picked = ClosedRows.Picked(id: root.id, row: key)
        if unfolds {
            unfoldedSections.formUnion([group.key, key])
            if group.kind == .jobs, root.closedTime != nil, let run = root.run?.id { unfoldedSections.insert(ClosedRows.runPrefix + run) }
        }
        guard group.kind != .closed else { return }
        await fillClosed(key)
        guard closedRows.pages[key]?.rows.contains(where: { $0.id == root.id }) != true, let rows = await entry(of: root, in: key, kind: group.kind) else { return }
        guard closedRows.picked?.id == root.id else { return }
        closedRows.picked?.rows = rows
    }

    func touchOlder(removed: Set<String>, listed: Set<String>, full: Bool) {
        let older = closed.groups.filter { $0.kind == .older }.flatMap { closedRows.pages[$0.key]?.rows ?? [] }
        olderTouched = olderTouched || full || !removed.isDisjoint(with: listed) || older.contains { removed.contains($0.id) }
    }

    func syncClosedRows() {
        let groups = shownClosed.groups
        let touched = olderTouched
        olderTouched = false
        let stamps = Dictionary(groups.flatMap { group in group.pageKeys.map { ($0, (stamp: group.stamp($0), stale: group.kind == .older && touched)) } }, uniquingKeysWith: { $1 })
        for (key, page) in closedRows.pages {
            guard let (stamp, stale) = stamps[key] else {
                closedRows.pages[key] = nil
                continue
            }
            guard stale || stamp != page.stamp else { continue }
            closedRows.pages[key]?.reload(stamp)
            if unfoldedSections.contains(key) { Task { await fillClosed(key) } }
        }
    }

    func updateClosed(_ row: AgentSession) {
        for key in closedRows.pages.keys { closedRows.pages[key]?.update(row) }
    }

    private func pageKind(_ key: String) -> ClosedGroup.Kind? {
        shownClosed.groups.first { $0.pageKeys.contains(key) }?.kind
    }

    private func fillClosed(_ key: String) async {
        if closedRows.pages[key] == nil, let group = shownClosed.groups.first(where: { $0.pageKeys.contains(key) }) {
            closedRows.pages[key] = ClosedPage(wanted: ClosedRows.first(group.kind, sent: shownClosed.sent), stamp: group.stamp(key))
        }
        guard closedRows.pages[key]?.begin() == true else { return }
        while let request = closedRows.pages[key]?.request() {
            do {
                let page = try await olderPage(key, before: request.before, limit: request.limit)
                closedRows.pages[key]?.take(page.rows, next: page.next, count: page.count, for: request)
            } catch {
                closedRows.pages[key]?.end((error as? RemoteError)?.message ?? error.localizedDescription)
                return
            }
        }
        closedRows.pages[key]?.end()
    }

    private func olderPage(_ key: String, before: String?, limit: Int) async throws -> (rows: [AgentSession], next: String?, count: Int?) {
        guard let runner else { throw RemoteError.badResponse }
        var args: [String: JSONValue] = ["limit": .number(Double(limit))]
        if closed.sent { args["row"] = .string(key) }
        if let before { args["before"] = .string(before) }
        let reply = try await runner.command(AgentCommand.sessionsOlder, workspace: workspace, args: .object(args))
        let rows = try (reply["sessions"]?.arrayValue ?? []).map { try $0.decode(AgentSession.self) }
        return (rows, reply["next"]?.stringValue, reply["count"]?.numberValue.map { Int($0) })
    }

    private func closedRoot(_ id: String) async -> AgentSession? {
        var id = id
        var seen: Set<String> = []
        while seen.insert(id).inserted {
            guard let session = await closedSession(id) else { return nil }
            guard session.closedRow == nil, let up = session.rowUnder ?? session.parentSession else { return session }
            id = up
        }
        return nil
    }

    private func closedSession(_ id: String) async -> AgentSession? {
        if let known = sessions.first(where: { $0.id == id }) ?? closedRows.session(id) { return known }
        return try? await sessionRows(id).lazy.map { try $0.decode(AgentSession.self) }.first { $0.id == id }
    }

    private func entry(of root: AgentSession, in key: String, kind: ClosedGroup.Kind) async -> [AgentSession]? {
        var before: String?
        repeat {
            guard let page = try? await olderPage(key, before: before, limit: ClosedPage.most) else { return nil }
            if page.rows.contains(where: { $0.id == root.id }) {
                let entry = ClosedEntry.list(AgentSession.trees(page.rows), kind: kind).first { $0.nodes.contains { $0.id == root.id } }
                return entry?.nodes.flatMap(\.sessions)
            }
            before = page.next
        } while before != nil
        return nil
    }
}

extension SessionNode {
    var sessions: [AgentSession] {
        [session] + children.flatMap(\.sessions)
    }
}
