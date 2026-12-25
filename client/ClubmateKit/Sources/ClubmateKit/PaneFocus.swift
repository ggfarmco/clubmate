import Foundation
import Observation

import ClubmateProtocol

public enum FocusedPane: Equatable, Sendable {
    case tree(field: Bool)
    case list
    case table
    case graph(history: Bool, edges: Bool = false, output: Bool = false, opens: Bool = true, full: Bool = false)
    case lanes(title: Bool)
    case runstrip(title: Bool)
    case board
    case composer(running: Bool, queues: Bool, steps: Bool = false)
    case transcript
    case openItems
    case connectCard
    case keys(String, entries: [SDUIKeyEntry] = [])
    case field
    case terminal

    public static let readingKeys = "? keys"
    public static let typingKeys = "⌘/ keys"

    public var partOfPage: Bool {
        switch self {
        case .tree, .list, .table, .graph, .lanes, .runstrip, .board, .field: true
        case .composer, .transcript, .openItems, .connectCard, .keys, .terminal: false
        }
    }

    public var hints: String? {
        switch self {
        case .tree(let field): field ? "j/k · ↩ open · gc field" : "j/k · ↩ open"
        case .list: "j/k · ↩ open"
        case .table: "j/k · h/l fold"
        case .graph(let history, let edges, let output, let opens, let full): (opens ? "j/k · ↩ open" : "j/k") + (edges ? " · tab edge" : "") + (output ? " · o output" : "") + (history ? " · h history" : "") + (full ? " · ⇧Z full screen" : "")
        case .lanes(let title): title ? "←/→ · ↩ open · h fold" : "←/→ · ↩ open"
        case .runstrip(let title): title ? "←/→ run · h fold" : "←/→ run"
        case .board: "j/k card · h/l column · ↩ open"
        case .composer(let running, let queues, _): queues ? "↩ queue · Esc stop" : running ? "↩ send · Esc stop" : "↩ send"
        case .transcript: FocusedPane.readingKeys
        case .openItems: "1–4 pick · L later · ⌘↩ send"
        case .connectCard: "⌥1 connect · space un-tick · ⌥3 don't"
        case .keys(let hints, _): hints
        case .field: "↩ submit"
        case .terminal: nil
        }
    }
}

@MainActor
@Observable
public final class PaneFocus {
    public private(set) var pane: FocusedPane?
    public private(set) var slot: String?
    @ObservationIgnored private var owner: String?
    @ObservationIgnored public private(set) var typedIn: String?

    public init() {}

    public private(set) var note: String?
    @ObservationIgnored private var noteSerial = 0

    public var whichKey: String?
    public var keysShown = false
    public var foldersShown = false
    @ObservationIgnored public var onSlot: (@MainActor (String) -> Void)?

    public var hints: String? { note ?? whichKey ?? agentsKeys ?? pane?.hints }

    private var agentsKeys: String? {
        guard AgentsKeys.isAgents(slot: slot) else { return nil }
        switch pane {
        case .tree, .transcript: return FocusedPane.readingKeys
        case nil: return nil
        default: return FocusedPane.typingKeys
        }
    }

    public var mode: String? {
        guard AgentsKeys.isAgents(slot: slot) else { return nil }
        switch pane {
        case .tree, .field: return "TREE"
        case .transcript: return "READ"
        case .composer: return "TYPE"
        default: return nil
        }
    }

    public func flash(_ text: String, for duration: Duration = StopHint.duration) {
        noteSerial += 1
        let serial = noteSerial
        note = text
        Task { [weak self] in
            try? await Task.sleep(for: duration)
            guard let self, self.noteSerial == serial else { return }
            self.note = nil
        }
    }

    public var fontSlot: String? {
        guard let pane, pane != .terminal, let slot else { return nil }
        return slot.hasSuffix(Self.fieldSuffix) ? String(slot.dropLast(Self.fieldSuffix.count)) : slot
    }

    private static let fieldSuffix = ".field"
    private static let sidebarSuffix = ".sidebar"

    public var inSidebar: Bool {
        guard pane != nil, let slot else { return false }
        return slot.hasSuffix(Self.sidebarSuffix) || slot.hasSuffix(Self.sidebarSuffix + Self.fieldSuffix)
    }

    public func report(_ pane: FocusedPane, from id: String, slot: String? = nil, focused: Bool) {
        if focused {
            if case .composer = pane { typedIn = slot }
            owner = id
            if self.pane != pane { self.pane = pane }
            if self.slot != slot { self.slot = slot }
            if let slot { onSlot?(slot) }
        } else if owner == id {
            owner = nil
            self.pane = nil
            self.slot = nil
        }
    }
}

public enum PaneFont {
    public static let chat = "chat"

    public static func key(slot: String, composer: Bool) -> String {
        composer ? chat : String(slot.prefix { $0 != "." })
    }

    public static func typeStep(slot: String) -> Double {
        slot == AgentsSection.sidebarSlot ? -1 : 0
    }
}
