import Foundation

import ClubmateProtocol

public enum AgentsColumn: String, Equatable, Sendable {
    case main
    case aside

    public var slot: String { self == .main ? AgentsSection.mainSlot : AgentsSection.asideSlot }

    public init?(slot: String?) {
        switch slot {
        case AgentsSection.mainSlot: self = .main
        case AgentsSection.asideSlot: self = .aside
        case let slot? where slot.hasPrefix(AgentsSection.sessionViewPrefix): self = .main
        default: return nil
        }
    }
}

public enum AgentsPlace: Equatable, Sendable {
    case tree
    case transcript(AgentsColumn)
    case composer(AgentsColumn)

    public var column: AgentsColumn? {
        switch self {
        case .tree: nil
        case .transcript(let column), .composer(let column): column
        }
    }
}

public enum AgentsChord: Equatable, Sendable {
    case stepOut
    case stop
    case tree
    case right
    case transcript
    case composer
    case column(Int)
    case keys

    public static func control(keyCode: UInt16, command: Bool, control: Bool, option: Bool, shift: Bool) -> Bool {
        guard control, !command, !option, !shift else { return false }
        switch resolve(keyCode: keyCode, command: command, control: control, option: option, shift: shift) {
        case .transcript, .composer, .column: return true
        default: return false
        }
    }

    public static func resolve(keyCode: UInt16, command: Bool, control: Bool, option: Bool, shift: Bool) -> AgentsChord? {
        if shift { return nil }
        switch (keyCode, command, control, option) {
        case (53, false, false, false), (33, false, true, false): return .stepOut
        case (47, true, false, false): return .stop
        case (44, true, false, false): return .keys
        case (123, true, false, true): return .tree
        case (124, true, false, true): return .right
        case (126, true, false, true), (40, false, true, false): return .transcript
        case (125, true, false, true), (38, false, true, false): return .composer
        case (4, false, true, false): return .column(-1)
        case (37, false, true, false): return .column(1)
        default: return nil
        }
    }
}

public enum TranscriptKey: Equatable, Sendable {
    case type
    case page(Int)
    case step(TranscriptStep)
    case leader
    case help
    case queue

    public static func resolve(keyCode: UInt16, characters: String?, command: Bool, control: Bool, option: Bool, shift: Bool) -> TranscriptKey? {
        if command || option { return nil }
        if control { return nil }
        if keyCode == 49 { return .page(shift ? -1 : 1) }
        if shift { return keyCode == 5 ? .step(.last) : characters == "?" ? .help : nil }
        switch keyCode {
        case 34, 0: return .type
        case 38, 125: return .step(.move(1))
        case 40, 126: return .step(.move(-1))
        case 37, 124: return .step(.unfold)
        case 4, 123: return .step(.fold)
        case 36, 76: return .step(.toggle)
        case TreeChord.leader: return .leader
        case 48: return .queue
        default: return nil
        }
    }
}

public enum TranscriptChord: Equatable, Sendable {
    case first
    case file
    case go(TreeChord)

    public static func resolve(_ keyCode: UInt16, shift: Bool) -> TranscriptChord? {
        if !shift, keyCode == TreeChord.leader { return .first }
        if !shift, keyCode == 3 { return .file }
        return TreeChord.resolve(keyCode, shift: shift, sessions: true).map(TranscriptChord.go)
    }

    public static let fileLabel = "gf"

    public static func whichKey(open: String?) -> String {
        "g → " + (open.map { $0.replacing("Open ", with: "f file ", maxReplacements: 1) + " · " } ?? "") + "g first · 1–9 session · l last · n needs you · t tree · i reply"
    }
}

public struct AgentsLayout: Equatable, Sendable {
    public var composers: Set<AgentsColumn>
    public var transcripts: Set<AgentsColumn>
    public var lastComposer: AgentsColumn?
    public var side: SidebarSide

    public init(composers: Set<AgentsColumn> = [], transcripts: Set<AgentsColumn> = [], lastComposer: AgentsColumn? = nil, side: SidebarSide = .left) {
        self.composers = composers
        self.transcripts = transcripts
        self.lastComposer = lastComposer
        self.side = side
    }

    public init(main: SDUINode?, aside: SDUINode?, lastComposer: String?, side: SidebarSide) {
        self.init(lastComposer: AgentsColumn(slot: lastComposer), side: side)
        for (column, tree) in [(AgentsColumn.main, main), (.aside, aside)] {
            guard let tree else { continue }
            if tree.hasComposer { composers.insert(column) }
            if tree.firstNode(type: "transcript")?.children.isEmpty == false { transcripts.insert(column) }
        }
    }

    var typing: AgentsColumn? {
        if let lastComposer, composers.contains(lastComposer) { return lastComposer }
        return composers.contains(.main) ? .main : composers.first
    }
}

public enum AgentsMove: Equatable, Sendable {
    case focus(AgentsPlace)
    case note(String)
    case stay
}

public enum AgentsKeys {
    public static let transcriptSuffix = ".transcript"
    public static let cardSuffix = ".card"
    public static let queueSuffix = ".queue"
    public static let noSession = "No session open · ↩ open · ⌘N new"
    public static let nothingRuns = "Nothing runs here"

    public static func isAgents(slot: String?) -> Bool {
        slot?.hasPrefix(AgentsSection.id + ".") == true
    }

    public static func move(_ chord: AgentsChord, from place: AgentsPlace?, in layout: AgentsLayout) -> AgentsMove {
        switch chord {
        case .stepOut: stepOut(from: place, in: layout)
        case .stop: .note(nothingRuns)
        case .keys: .stay
        case .tree: .focus(.tree)
        case .right: right(from: place, in: layout)
        case .transcript: layout.transcripts.contains(place?.column ?? .main) ? .focus(.transcript(place?.column ?? .main)) : .stay
        case .composer: compose(place?.column ?? layout.typing ?? .main, in: layout)
        case .column(let delta): place.map { column(delta, from: $0, in: layout) } ?? .stay
        }
    }

    public static func column(_ delta: Int, from place: AgentsPlace, in layout: AgentsLayout) -> AgentsMove {
        var columns: [AgentsPlace] = [.tree, .transcript(.main)]
        if layout.transcripts.contains(.aside) || layout.composers.contains(.aside) { columns.append(.transcript(.aside)) }
        if layout.side == .right { columns.append(columns.removeFirst()) }
        let at = columns.firstIndex { $0.column == place.column } ?? 0
        let next = at + delta
        guard columns.indices.contains(next) else { return .stay }
        let target = columns[next]
        if place == .tree { return layout.composers.contains(.main) || !layout.transcripts.contains(.main) ? compose(.main, in: layout) : .focus(.transcript(.main)) }
        if case .transcript(let column) = target, !layout.transcripts.contains(column) { return compose(column, in: layout) }
        return .focus(target)
    }

    private static func stepOut(from place: AgentsPlace?, in layout: AgentsLayout) -> AgentsMove {
        switch place {
        case .composer(let column):
            return .focus(layout.transcripts.contains(column) ? .transcript(column) : .tree)
        case .transcript(.aside):
            return .focus(layout.transcripts.contains(.main) ? .transcript(.main) : .tree)
        case .transcript(.main), nil:
            return .focus(.tree)
        case .tree:
            return layout.typing.map { .focus(.composer($0)) } ?? .note(noSession)
        }
    }

    private static func right(from place: AgentsPlace?, in layout: AgentsLayout) -> AgentsMove {
        guard let column = place?.column else { return compose(.main, in: layout) }
        return column == .main && layout.composers.contains(.aside) ? .focus(.composer(.aside)) : .stay
    }

    private static func compose(_ column: AgentsColumn, in layout: AgentsLayout) -> AgentsMove {
        layout.composers.contains(column) ? .focus(.composer(column)) : column == .main && layout.composers.isEmpty ? .note(noSession) : .stay
    }

    public static func stopsHere(button slot: String?, focused: String?) -> Bool {
        guard let slot, isAgents(slot: slot) else { return true }
        return (slot == AgentsSection.asideSlot) == (focused == AgentsSection.asideSlot)
    }
}

@MainActor
public final class StopHint {
    public static let text = StopNote.text
    public static let maxShows = StopNote.shows
    public static let duration = Duration.seconds(StopNote.seconds)

    private let defaults: UserDefaults

    public init(defaults: UserDefaults = TestMode.defaults) {
        self.defaults = defaults
    }

    public func show() -> Bool {
        let shows = defaults.integer(forKey: Self.key)
        guard shows < Self.maxShows else { return false }
        defaults.set(shows + 1, forKey: Self.key)
        return true
    }

    private static let key = "stopHintShows"
}

extension AgentsKeys {
    static func cycle(_ ids: [String], from id: String?, by delta: Int) -> String? {
        guard !ids.isEmpty, delta != 0 else { return nil }
        guard let id, let index = ids.firstIndex(of: id) else { return delta < 0 ? ids.last : ids.first }
        return ids[(index + delta % ids.count + ids.count) % ids.count]
    }

    public static func visible(_ items: [SDUITreeItem]) -> [SDUITreeItem] {
        items.flatMap { [$0] + visible($0.shownChildren) }
    }
}

extension WindowShell {
    /// Menu commands, the palette and the tree use the same local selection.
    @discardableResult
    public func navigateAgents(_ command: CommandInvocation) -> Bool {
        let agents = AgentsSection.id
        let shown = screens.shown[agents] ?? routed?.first(of: agents)
        let current = chatHoldsKeys ? columnSession : shown.flatMap(ActivityID.sessionID(of:))
        let by = command.args["by"]?.numberValue.flatMap(Int.init(exactly:)) ?? 1
        switch command.id {
        case "agents.graph-start": openMoved?(.settings(.graphs, row: nil), false)
        case "agents.gates-open": openMoved?(.settings(.gates, row: nil), false)
        case AgentsSection.awayCommand: show(AgentsSection.awayActivity)
        case "agents.times-open":
            var params: [String: String] = [:]
            params["session"] = command.args["session"]?.stringValue
            if let turn = command.args["turn"]?.numberValue.flatMap(Int.init(exactly:)) { params["turn"] = String(turn) }
            if let page = PageAddress.activity(of: PageRoute("agents.times.page", params)) { show(page) }
        case AgentsSection.decideCommand: decide()
        case AgentsSection.openToggleCommand:
            let page = "agents:page/open"
            if activity == page {
                if let last = recents.items.first(where: { $0.activity.hasPrefix(ActivityID.sessionPrefix) }) {
                    show(last.activity)
                } else { change(ScreenRules.gone(screens, page)) }
            } else { show(page) }
        case AgentsSection.lastCommand:
            if let last = recents.items.first(where: { $0.activity != shown && $0.activity.hasPrefix(ActivityID.sessionPrefix) }) {
                show(last.activity)
            } else { onNote?("No previous session") }
        case AgentsSection.needsCommand:
            let rows = waitingRows?() ?? []
            let here = rows.first { row in
                let session = row.row.session
                return session.id == current || (current != nil && session.talk?.session == current)
                    || row.row.target?.activity == activity && activity != nil
                    || row.row.passage != nil && row.row.passage == passageShown?()
                    || activity == "agents:page/run:" + session.id
                    || activity.flatMap(PageAddress.route(of:)).flatMap(DecisionEntry.card(of:)) == session.id
            }
            guard let next = AgentsKeys.cycle(rows.map(\.id), from: here?.id, by: by),
                  let row = rows.first(where: { $0.id == next }) else {
                onNote?("Nothing needs you")
                return true
            }
            if let talk = row.row.session.talk, !talk.session.isEmpty { showNeed(talk.session, jump: true) }
            else if let page = row.row.answerPage ?? row.row.target { showPage(page) }
            else {
                let id = row.row.session.id
                switch HubReveal(session: id, owner: nil) {
                case .session(let id): showNeed(id, jump: true)
                case .page(let page): showPage(page)
                case .secrets: openPluginSettings?("secrets")
                default: break
                }
            }
        case AgentsSection.stepCommand, AgentsSection.jumpCommand:
            let list = AgentsSection.tree(slot(AgentsSection.sidebarSlot)?.tree)
            let rows = AgentsKeys.visible(list?.treeItems() ?? [])
            if command.id == AgentsSection.jumpCommand {
                guard let number = command.args["n"]?.numberValue.flatMap(Int.init(exactly:)),
                      let row = rows.first(where: { $0.number == number }) else { return true }
                if let activity = row.item.activity { show(activity) } else { showAgentsRow(row.target) }
            } else if let id = AgentsKeys.cycle(rows.map(\.id).filter(AgentsSection.isSession), from: current, by: by) {
                showSession(id)
            }
        default: return false
        }
        return true
    }
}

extension OpenAnswers {
    public func target(_ row: Row, key: String, option: Int = 0) -> JSONValue {
        let all = ["l", "b", "shift+delete"].contains(key)
        let items: [String]
        if all {
            items = rows.filter { $0.session == row.session }.flatMap(\.items)
        } else if row.field.hasSuffix("/next") {
            items = row.items.indices.contains(option) ? [row.items[option]] : []
        } else {
            // A decision has one item ID regardless of which answer is selected.
            items = row.items
        }
        return .object(["session": .string(row.session), "items": .array(items.map(JSONValue.string)), "key": .string(key)])
    }
}

/// A selection belongs to the reviewed plan. Never carry it to a new snapshot.
public struct ImpactSelection {
    private let seen: String
    private var values: [String: JSONValue] = [:]
    private let cleanup: [String: JSONValue]

    public init?(_ tree: SDUINode) {
        guard let page = tree.children.first, let seen = page.string("seen"), !seen.isEmpty else { return nil }
        self.seen = seen
        var rows: [String: JSONValue] = [:]
        for row in page.props["plan"]?["rows"]?.arrayValue ?? [] {
            if let path = row["path"]?.stringValue { rows[path] = row }
        }
        cleanup = rows
    }

    private func path(_ node: SDUINode) -> String? {
        guard let id = node.id, node.bool("disabled") != true, node.type == "toggle",
              let marker = id.range(of: node.string("action") == "archiveFolder" ? "/folder/" : "/tick/") else { return nil }
        return String(id[marker.upperBound...])
    }

    private func boxes(_ node: SDUINode) -> [SDUINode] {
        if path(node) != nil { return [node] }
        return node.children.flatMap(boxes)
    }

    private func members(_ group: SDUINode, in tree: SDUINode) -> [SDUINode] {
        let all = boxes(tree)
        if group.string("action") == "addReposAll" { return all }
        guard let id = group.id?.components(separatedBy: "/group/").last else { return [] }
        return all.filter { box in
            guard let row = path(box).flatMap({ cleanup[$0] }) else { return false }
            return row["group"]?.stringValue == id && (row["closes"]?.arrayValue ?? []).isEmpty
        }
    }

    public mutating func change(_ node: SDUINode, to value: JSONValue, in tree: SDUINode) {
        guard let id = node.id, node.bool("disabled") != true else { return }
        if ["cleanupGroup", "addReposAll"].contains(node.string("action") ?? "") {
            for box in members(node, in: draw(tree)) {
                if let key = box.id { values[key] = value }
            }
        } else { values[id] = value }
    }

    public func matches(_ tree: SDUINode) -> Bool { tree.children.first?.string("seen") == seen }

    public func draw(_ tree: SDUINode) -> SDUINode {
        guard matches(tree) else { return tree }
        var filter = "", folder = ""
        for (id, value) in values {
            if id.hasSuffix("/filter") { filter = value.stringValue ?? "" }
            if id.hasSuffix("/folder") { folder = value.stringValue ?? "" }
        }
        func lay(_ node: SDUINode) -> SDUINode? {
            var n = node
            if let id = n.id, let value = values[id] { n.props["value"] = value }
            if let box = n.children.first, let path = path(box) {
                let row = cleanup[path]
                if !folder.isEmpty, row?["repo"]?.stringValue != folder { return nil }
                let words = [path, box.string("label"), row?["branch"]?.stringValue, row?["task"]?.stringValue].compactMap { $0 }
                if !filter.isEmpty, !words.joined(separator: " ").localizedCaseInsensitiveContains(filter) { return nil }
            }
            n.children = n.children.compactMap(lay)
            return n
        }
        let visible = lay(tree) ?? tree
        let count = boxes(visible).filter { $0.bool("value") == true }.count
        func mark(_ node: SDUINode) -> SDUINode {
            var n = node
            switch node.string("action") {
            case "cleanupGroup", "addReposAll":
                let group = members(node, in: visible)
                n.props["value"] = .bool(!group.isEmpty && group.allSatisfy { $0.bool("value") == true })
            case "cleanupConfirm", "addReposConfirm": n.props["disabled"] = .bool(count == 0)
                if let label = node.string("label"), let digits = label.range(of: #"[0-9]+"#, options: .regularExpression) {
                    n.props["label"] = .string(label.replacingCharacters(in: digits, with: String(count)))
                }
            default: break
            }
            n.children = node.children.map(mark)
            return n
        }
        return mark(visible)
    }

    public func submission(_ tree: SDUINode, closeOnly: Bool) -> JSONValue? {
        guard matches(tree) else { return nil }
        var paths: [JSONValue] = [], folders: [JSONValue] = []
        if !closeOnly {
            for box in boxes(draw(tree)) where box.bool("value") == true {
                guard let path = path(box) else { continue }
                if box.string("action") == "archiveFolder" { folders.append(.string(path)) }
                else { paths.append(.string(path)) }
            }
        }
        return .object(["seen": .string(seen), "paths": .array(paths), "folders": .array(folders), "closeOnly": .bool(closeOnly)])
    }
}

/// A place of the keyboard cursor in the queue above the composer: a row, or one of its buttons.
public struct WaitingStop: Equatable, Sendable {
    public let row: String
    public let button: String?
    /// False: a row with nothing to open. Tab passes it, but the cursor rests there when its message went.
    public let lands: Bool

    public init(row: String, button: String? = nil, lands: Bool = true) {
        self.row = row
        self.button = button
        self.lands = lands
    }

    /// Nil: the step leaves the queue.
    public static func step(_ delta: Int, from cursor: WaitingStop?, in stops: [WaitingStop]) -> WaitingStop? {
        let at = cursor.flatMap(stops.firstIndex(of:)) ?? (delta > 0 ? -1 : stops.count)
        return delta > 0 ? stops.dropFirst(at + 1).first(where: \.lands) : stops.prefix(max(at, 0)).last(where: \.lands)
    }

    /// The cursor never moves to a button by itself: ↩ would then act on a message that the user did not choose.
    public static func follow(_ cursor: WaitingStop?, from old: [WaitingStop], to new: [WaitingStop]) -> WaitingStop? {
        guard let cursor else { return nil }
        if new.contains(where: { $0.row == cursor.row && $0.button == cursor.button }) || new.isEmpty {
            return new.first { $0.row == cursor.row && $0.button == cursor.button }
        }
        let rows = new.filter { $0.button == nil }
        if let same = rows.first(where: { $0.row == cursor.row }) { return same }
        let at = old.filter { $0.button == nil }.firstIndex { $0.row == cursor.row } ?? 0
        return rows[min(at, rows.count - 1)]
    }
}
