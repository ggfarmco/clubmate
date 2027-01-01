import Foundation
import Observation

public struct PaletteRow: Identifiable, Equatable, Sendable {
    public enum Icon: Hashable, Sendable {
        case thing(PaletteKind)
        case command
        case search
    }

    public let id: String
    public let icon: Icon
    public let number: Int?
    public let numberMatches: Bool
    public let title: String
    public let match: Range<Int>?
    public var side: String
    public let ended: Bool
    public var ruled = false
}

public enum PaletteChoice: Equatable, Sendable {
    case thing(PaletteThing)
    case command(PaletteEntry)
    case search(String)
}

public struct PaletteContext: Sendable {
    public var commands: [PaletteEntry]
    public var lastCommands: [String]
    public var recents: RecentThings
    public var onScreen: Set<String>
    public var kinds: Set<PaletteKind>
    /// The person may search the sessions of this workspace.
    public var searches: Bool

    public init(commands: [PaletteEntry], lastCommands: [String] = [], recents: RecentThings = RecentThings(), onScreen: Set<String> = [], kinds: Set<PaletteKind>, searches: Bool = false) {
        self.commands = commands
        self.lastCommands = lastCommands
        self.recents = recents
        self.onScreen = onScreen
        self.kinds = kinds
        self.searches = searches
    }
}

@MainActor
@Observable
public final class PaletteModel {
    public static let placeholder = "Find a session, task, card, doc or command"
    public static let hint = "> commands only"
    static let searchID = "search"
    static let recentRows = 8
    static let firstCommands = [PaletteAction.command("terminals.new"), .newWorktree, .command("backlog.new"), .openDoc].map(\.entryID)

    public private(set) var text = ""
    public private(set) var rows: [PaletteRow] = []
    public private(set) var selection: String?
    public private(set) var note: String?

    @ObservationIgnored public var chosen: ((PaletteChoice) -> Void)?
    @ObservationIgnored private let names: PaletteNames
    @ObservationIgnored private let context: PaletteContext
    @ObservationIgnored private let commands: [PaletteCommand]
    @ObservationIgnored private let now: () -> Date
    @ObservationIgnored private var pool: [PaletteThing] = []
    @ObservationIgnored private var recents: [PaletteThing] = []
    @ObservationIgnored private var missing: Set<String> = []
    @ObservationIgnored private var drawn: String?
    @ObservationIgnored private var hits: [PaletteHit] = []
    @ObservationIgnored private var waits = false
    @ObservationIgnored private var timer: Task<Void, Never>?

    public init(names: PaletteNames, context: PaletteContext, now: @escaping () -> Date = Date.init, exists: @escaping @Sendable (String) -> Bool = { FileManager.default.fileExists(atPath: $0) }) {
        self.names = names
        self.context = context
        self.now = now
        commands = context.commands.compactMap(Self.placed).map(PaletteCommand.init)
        names.changed = { [weak self] in self?.reload() }
        names.refresh(context.kinds)
        gather()
        draw()
        let paths = context.recents.items.compactMap { PaletteThing.file($0.activity) }
        guard !paths.isEmpty else { return }
        Task { [weak self] in
            let missing = await Self.missing(paths, exists)
            guard let self, !missing.isEmpty else { return }
            self.missing = missing
            self.reload()
        }
    }

    private static func placed(_ entry: PaletteEntry) -> PaletteEntry? {
        guard case .section(let section)? = PaletteAction(entryID: entry.id), let place = MovedPlaces.place(of: section) else { return entry }
        return place == .agents ? nil : PaletteEntry(id: entry.id, title: entry.title, detail: "Settings")
    }

    @concurrent private static func missing(_ paths: [String], _ exists: @Sendable (String) -> Bool) async -> Set<String> {
        Set(paths.filter { !exists($0) })
    }

    public var bare: Bool {
        !rows.isEmpty && rows.allSatisfy { $0.icon == .command }
    }

    public func update(_ text: String) {
        guard text != self.text else { return }
        self.text = text
        waits = false
        draw()
    }

    public func move(_ delta: Int) {
        guard !rows.isEmpty else { return }
        waits = false
        guard let index = rows.firstIndex(where: { $0.id == selection }) else {
            selection = (delta > 0 ? rows.first : rows.last)?.id
            return
        }
        selection = rows[(index + delta + rows.count) % rows.count].id
    }

    public func submit() {
        guard drawn == text, let selection else {
            waits = true
            return
        }
        choose(selection)
    }

    public func choose(_ id: String) {
        waits = false
        if id == Self.searchID {
            chosen?(.search(trimmed))
        } else if let hit = hits.first(where: { $0.id == id }) {
            switch hit.subject {
            case .thing(let thing): chosen?(.thing(thing))
            case .command(let command): chosen?(.command(command.entry))
            }
        }
    }

    public func close() {
        timer?.cancel()
        waits = false
        names.changed = nil
        chosen = nil
    }

    private var trimmed: String { text.trimmingCharacters(in: .whitespacesAndNewlines) }

    private func reload() {
        gather()
        draw()
    }

    private func gather() {
        pool = names.things(context.kinds)
        let wanted = context.recents.items.map { item in
            (item, PaletteThing.file(item.activity).flatMap { context.kinds.contains(.wiki) ? names.page(at: $0) : nil } ?? item.activity)
        }
        let known = found(Set(wanted.map(\.1)))
        var seen = Set<String>()
        var extra: [PaletteThing] = []
        recents = wanted.compactMap { item, id in
            guard let kind = PaletteKind(activity: id), context.kinds.contains(kind), seen.insert(id).inserted else { return nil }
            if let thing = known[id] { return thing }
            guard let thing = stored(item, kind) else { return nil }
            extra.append(thing)
            return thing
        }
        pool += extra
    }

    private func found(_ ids: Set<String>) -> [String: PaletteThing] {
        guard !ids.isEmpty else { return [:] }
        return Dictionary(pool.filter { ids.contains($0.id) }.map { ($0.id, $0) }) { first, _ in first }
    }

    private func stored(_ item: RecentThing, _ kind: PaletteKind) -> PaletteThing? {
        if let path = PaletteThing.file(item.activity) {
            guard !missing.contains(path) else { return nil }
            let url = URL(fileURLWithPath: path)
            return PaletteThing(id: item.activity, kind: .doc, title: url.lastPathComponent, state: String(url.deletingLastPathComponent().path.dropFirst()), at: Int64(item.at.timeIntervalSince1970), path: path)
        }
        if let asked = names.answered(kind), item.at < asked { return nil }
        guard !item.title.isEmpty else { return nil }
        return PaletteThing(id: item.activity, kind: kind, number: item.number, title: item.title, at: Int64(item.at.timeIntervalSince1970))
    }

    private func draw() {
        timer?.cancel()
        timer = nil
        let raw = trimmed
        let fresh = drawn != text
        let awaits = !names.awaited(context.kinds).isEmpty
        var query: [UInt16] = []
        var search = false
        note = nil
        if raw.hasPrefix(">") {
            query = PaletteText(raw.dropFirst().trimmingCharacters(in: .whitespaces)).units
            if fresh { hits = Array(PaletteRank.commands(commands, query).prefix(PaletteRank.commandRows)) }
            if hits.isEmpty { note = "No command with this name" }
        } else if raw.isEmpty {
            hits = fresh ? opening() : kept()
        } else {
            if fresh, awaits, let deadline = names.deadline(context.kinds), ContinuousClock.now < deadline {
                timer = Task { [weak self] in
                    guard (try? await Task.sleep(until: deadline)) != nil else { return }
                    self?.draw()
                }
                return
            }
            query = PaletteText(raw.split(whereSeparator: \.isWhitespace).joined(separator: " ")).units
            let order = Dictionary(uniqueKeysWithValues: recents.enumerated().map { ($1.id, $0) })
            let ranked = PaletteRank.pick(pool, commands: commands, query: query, recents: order).filter { !awaits || !$0.loose }
            let stays = fresh ? [] : kept(query)
            let ids = Set(stays.map(\.id))
            hits = Array((stays + ranked.filter { !ids.contains($0.id) }).prefix(PaletteRank.rows))
            search = context.searches
            if hits.isEmpty, !awaits { note = "Nothing with this name" }
        }
        let before = rows.firstIndex { $0.id == selection }
        rows = lines(query.count, search: search ? raw : nil)
        drawn = text
        let ends = search && !awaits
        if fresh || selection == nil {
            selection = hits.first?.id ?? (ends ? Self.searchID : nil)
        } else if !rows.contains(where: { $0.id == selection }) {
            selection = rows.isEmpty ? nil : rows[min(before ?? 0, rows.count - 1)].id
        }
        if waits, let selection { choose(selection) }
    }

    private func opening() -> [PaletteHit] {
        let things = recents.filter { thing in
            !context.onScreen.contains(thing.id) && thing.path.map { context.onScreen.contains(PaletteThing.doc(at: $0)) } != true
        }.prefix(Self.recentRows)
        let known = Dictionary(commands.map { ($0.id, $0) }) { first, _ in first }
        var seen = Set<String>()
        let first = (context.lastCommands + Self.firstCommands).filter { known[$0] != nil && seen.insert($0).inserted }.prefix(4)
        let leading = Set(first)
        let ordered = first.compactMap { known[$0] } + commands.filter { !leading.contains($0.id) }
        let count = things.isEmpty ? PaletteRank.rows : PaletteRank.commandRows - things.count
        return things.map { PaletteHit(subject: .thing($0), tier: PaletteRank.loose, start: nil) }
            + ordered.prefix(count).map { PaletteHit(subject: .command($0), tier: PaletteRank.loose, start: nil) }
    }

    private func kept(_ query: [UInt16]? = nil) -> [PaletteHit] {
        let known = found(Set(hits.map(\.id)))
        return hits.compactMap { hit in
            guard case .thing(let old) = hit.subject else { return hit }
            guard let thing = known[old.id] else { return query == nil ? nil : hit }
            guard thing != old else { return hit }
            return PaletteHit(subject: .thing(thing), tier: hit.tier, start: hit.start == nil ? nil : query.flatMap { PaletteRank.at(thing.title.units, $0)?.start })
        }
    }

    private struct Twin: Hashable {
        let kind: PaletteKind
        let title: String
    }

    private func lines(_ length: Int, search: String?) -> [PaletteRow] {
        let now = now()
        var groups: [Twin: [String]] = [:]
        for case .thing(let thing) in hits.map(\.subject) where thing.kind == .session || thing.kind == .doc {
            groups[Twin(kind: thing.kind, title: thing.title.drawn), default: []].append(PaletteSide.text(thing, exact: false, now: now))
        }
        let twins = Set(groups.filter { Set($1).count < $1.count }.keys)
        var lines = hits.map { hit in
            let match = hit.start.map { $0..<($0 + length) }
            switch hit.subject {
            case .thing(let thing):
                let exact = twins.contains(Twin(kind: thing.kind, title: thing.title.drawn))
                return PaletteRow(id: thing.id, icon: .thing(thing.kind), number: thing.number, numberMatches: hit.tier == PaletteRank.number, title: thing.title.drawn, match: match, side: PaletteSide.text(thing, exact: exact, now: now), ended: thing.ended)
            case .command(let command):
                return PaletteRow(id: command.id, icon: .command, number: nil, numberMatches: false, title: command.entry.title, match: match, side: command.entry.detail, ended: false)
            }
        }
        if let search {
            lines.append(PaletteRow(id: Self.searchID, icon: .search, number: nil, numberMatches: false, title: "Search sessions for “\(search)”", match: nil, side: "in messages too", ended: false, ruled: !lines.isEmpty))
        } else if case .thing = lines.first?.icon, let index = lines.firstIndex(where: { $0.icon == .command }) {
            lines[index].ruled = true
        }
        return lines
    }
}
