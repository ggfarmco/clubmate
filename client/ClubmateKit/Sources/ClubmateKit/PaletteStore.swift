import Foundation

import ClubmateProtocol

extension WorkspaceUIStore {
    static let recentsKey = "recents"
    static let recentCommandsKey = "recentCommands"
    static let docShownTopic = "docs.shown"
    private static let docPopup = "docs.popup"
    private static let docNode = "doc"
    private static let keptCommands = 4

    func makePaletteNames() -> PaletteNames {
        let names = PaletteNames { [weak self] kind in
            guard let self else { throw CancellationError() }
            return try await self.names(kind)
        }
        names.renamed = { [weak self] in self?.recents.rename($0) }
        return names
    }

    func refreshPaletteNames() {
        paletteNames.refresh(paletteKinds)
    }

    func restoreRecents(from saved: [String: JSONValue]) {
        recents = RecentThings((try? saved[Self.recentsKey]?.decode([RecentThing].self)) ?? [])
        recentCommands = (saved[Self.recentCommandsKey]?.arrayValue ?? []).compactMap(\.stringValue)
    }

    func record(left: String?, came: String?) {
        let left = RecentThings.thing(of: left), came = RecentThings.thing(of: came)
        guard left != came else { return }
        var next = recents
        for activity in [left, came].compactMap(\.self) { next.stamp(recent(activity)) }
        recents = next
    }

    func docShown(_ payload: JSONValue) {
        guard userActed, payload["workspace"]?.stringValue == workspaceID, let path = payload["path"]?.stringValue else { return }
        recordDoc(path)
    }

    public func recordDoc(_ path: String) {
        recents.stamp(RecentThing(activity: PaletteThing.doc(at: path), title: URL(fileURLWithPath: path).lastPathComponent, at: Date()))
    }

    public func openDoc(_ path: String) async -> ClubmateError? {
        markUser()
        switch await run(CommandInvocation(id: DocsPicker.openCommand, args: .object(["path": .string(path)]))) {
        case .failure(let error): return error
        case .success(let reply):
            recordDoc(reply["path"]?.stringValue ?? path)
            return nil
        }
    }

    public func recordCommand(_ entry: String) {
        recentCommands = Array(([entry] + recentCommands.filter { $0 != entry }).prefix(Self.keptCommands))
    }

    public func paletteContext(_ commands: [PaletteEntry]) -> PaletteContext {
        let doc = slot(Self.docPopup)?.tree.firstNode(type: "document").flatMap { $0.id == Self.docNode ? $0.string("path") : nil }
        let onScreen = [RecentThings.thing(of: activity), doc.map(PaletteThing.doc)].compactMap(\.self)
        return PaletteContext(commands: commands, lastCommands: recentCommands, recents: recents, onScreen: Set(onScreen), kinds: paletteKinds)
    }

    public func show(_ thing: PaletteThing) {
        markUser()
        show(thing.open ?? thing.id)
        if let session = ActivityID.sessionID(of: thing.id) { send(select: session) }
    }

    public func searchSessions(_ text: String) async {
        markUser()
        pick(AgentsSection.id, focus: false)
        revealSidebar(AgentsSection.id)
        _ = await send(UIEvent(workspaceId: workspaceID, slot: AgentsSection.sidebarSlot, nodeId: "search", action: "search", value: .string(text)))
        screens.place = .sidebar
        focus(slot: AgentsSection.sidebarSlot, field: true)
    }

    private func recent(_ activity: String) -> RecentThing {
        let title: String
        if let known = activities[activity]?.title, !known.isEmpty {
            title = known
        } else {
            title = ActivityID.sessionID(of: activity) == nil ? "" : self.title(of: activity)
        }
        return RecentThing(activity: activity, title: title, at: Date())
    }
}
