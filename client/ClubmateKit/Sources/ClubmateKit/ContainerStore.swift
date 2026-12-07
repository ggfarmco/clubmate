import Foundation

import ClubmateProtocol

public enum ContainerMigration {
    static let retired = [ShellKeys.screen, ShellKeys.split, ShellKeys.splitWidth, ShellKeys.scratchRoot, ShellKeys.mainPlugin]

    public static func from(old: [String: JSONValue], selected: String? = nil) -> (Container, deleteKeys: [String]) {
        var container = Container()
        let mainPlugin = old[ShellKeys.mainPlugin]?.stringValue ?? old["section"]?.stringValue
        let main = mainPlugin == AgentsSection.id ? selected.map(ActivityID.session) : nil
        let side = (try? old[ShellKeys.split]?.decode(SplitContent.self)).flatMap(activity)
        let first = container.active.keys!
        if let main { container = ContainerRules.fill(container, activity: main, in: first).0 }
        if let side, side != main {
            container = ContainerRules.split(container, .right).0
            container = ContainerRules.fill(container, activity: side, in: container.active.keys ?? first).0
            container = ContainerRules.focus(container, part: first).0
        }
        container.lastNvim = old[ShellKeys.scratchRoot]?.stringValue ?? container.lastNvim
        let scratch = old.keys.filter { $0.hasPrefix(ShellKeys.scratchPrefix) }.sorted()
        return (container, retired.filter { old[$0] != nil } + scratch)
    }

    private static func activity(_ content: SplitContent) -> String? {
        switch content {
        case .session(let id): ActivityID.session(id)
        case .terminal(let id): ActivityID.terminal(id)
        case .nvim(let root): ActivityID.nvim(root: root)
        case .aside, .tour, .askPage, .page: nil
        }
    }
}

extension WorkspaceUIStore {
    static let containerKey = "container"

    func restoreContainer(from saved: [String: JSONValue]) {
        if let value = saved[Self.containerKey], let decoded = try? value.decode(Container.self) {
            container = decoded
        } else {
            let selected = AgentsSection.selected(sidebar: slot(AgentsSection.sidebarSlot)?.tree)
            let (migrated, retired) = ContainerMigration.from(old: saved, selected: selected)
            container = migrated
            if migrated != Container() { updateState(Self.containerKey, (try? JSONValue.encoding(migrated)) ?? .null) }
            for key in retired { updateState(key, .null) }
        }
        place = .part(container.active.keys ?? "")
    }

    func saveContainer() {
        updateState(Self.containerKey, (try? JSONValue.encoding(container)) ?? .null)
    }

    public func focus(place focused: Place) {
        if case .part(let id) = focused, container.active.keys != id { container = ContainerRules.focus(container, part: id).0 }
        if place != focused { place = focused }
    }
}
