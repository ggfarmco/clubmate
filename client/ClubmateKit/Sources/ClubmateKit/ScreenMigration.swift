import Foundation

import ClubmateProtocol

public struct SavedTabs: Decodable, Equatable, Sendable {
    private struct Part: Decodable {
        let id: String
        let activity: String?
    }

    private indirect enum Node: Decodable {
        case part(Part)
        case split(Node, Node)

        private enum CodingKeys: String, CodingKey {
            case part, first, second
        }

        init(from decoder: any Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            if let part = try values.decodeIfPresent(Part.self, forKey: .part) {
                self = .part(part)
            } else {
                self = .split(try values.decode(Node.self, forKey: .first), try values.decode(Node.self, forKey: .second))
            }
        }

        var parts: [Part] {
            switch self {
            case .part(let part): [part]
            case .split(let first, let second): first.parts + second.parts
            }
        }
    }

    private struct Layout: Decodable {
        let root: Node?
        let keys: String?

        var held: [String] { root?.parts.compactMap(\.activity) ?? [] }
        var keysActivity: String? { root?.parts.first { $0.id == keys }?.activity }
    }

    private struct Tab: Decodable {
        let layout: Layout
        let pad: Layout?
        let padShown: Bool?
    }

    private struct Saved: Decodable {
        let tabs: [Tab]?
        let front: Int?
        let pad: Layout?
        let padShown: Bool?
        let recent: [String]?
        let lastNvim: String?
    }

    public let keys: String?
    public let held: [String]
    public let lastNvim: String?

    public init(from decoder: any Decoder) throws {
        let saved = try Saved(from: decoder)
        let tabs = saved.tabs ?? []
        let index = min(max(saved.front ?? 0, 0), max(tabs.count - 1, 0))
        let front = tabs.indices.contains(index) ? tabs[index] : nil
        let pad = front?.pad ?? saved.pad
        let padShown = front?.padShown ?? saved.padShown ?? false
        let active = padShown ? pad : front?.layout
        let others = tabs.indices.filter { $0 != index }.map { tabs[$0] }
        let layouts = [active, front?.layout, pad].compactMap(\.self) + others.map(\.layout) + others.compactMap(\.pad)
        let all = layouts.flatMap(\.held)
        keys = active?.keysActivity
        held = [active?.keysActivity].compactMap(\.self) + (saved.recent ?? []).filter(all.contains) + all
        lastNvim = saved.lastNvim
    }
}

public enum ScreenMigration {
    static let retired = [ShellKeys.screen, ShellKeys.split, ShellKeys.splitWidth, ShellKeys.scratchRoot, ShellKeys.mainPlugin]

    public static func from(tabs: SavedTabs, hasTree: (String) -> Bool = { _ in true }) -> Screens {
        screens(keys: tabs.keys, held: tabs.held, lastNvim: tabs.lastNvim, hasTree: hasTree)
    }

    public static func from(shell old: [String: JSONValue], selected: String?, first: String = AgentsSection.id, hasTree: (String) -> Bool = { _ in true }) -> (Screens, deleteKeys: [String]) {
        let side = (try? old[ShellKeys.split]?.decode(SplitContent.self)).flatMap(activity)
        let main = old[ShellKeys.mainPlugin]?.stringValue ?? old["section"]?.stringValue
        let session = main == AgentsSection.id ? selected.map(ActivityID.session) : nil
        let keys = session ?? main.map(ActivityID.main)
        let held = [session, side].compactMap(\.self)
        let scratch = old.keys.filter { $0.hasPrefix(ShellKeys.scratchPrefix) }.sorted()
        return (screens(keys: keys, held: held, lastNvim: old[ShellKeys.scratchRoot]?.stringValue, first: first, hasTree: hasTree), retired.filter { old[$0] != nil } + scratch)
    }

    private static func screens(keys: String?, held: [String], lastNvim: String?, first: String = AgentsSection.id, hasTree: (String) -> Bool) -> Screens {
        var shown: [String: String] = [:]
        for activity in held where shown[ActivityID.plugin(of: activity)] == nil { shown[ActivityID.plugin(of: activity)] = activity }
        if shown[CodeSection.id] == nil, let lastNvim { shown[CodeSection.id] = ActivityID.nvim(root: lastNvim) }
        let front = keys.map(ActivityID.plugin(of:)) ?? first
        return Screens(front: front, tree: hasTree(front) ? front : AgentsSection.id, shown: shown)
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
