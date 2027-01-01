import Foundation

import ClubmateProtocol

public struct PaletteText: Hashable, Sendable {
    public let drawn: String
    let units: [UInt16]

    public init(_ text: String) {
        drawn = text.precomposedStringWithCanonicalMapping
        units = drawn.utf16.map(Self.fold)
    }

    static func fold(_ unit: UInt16) -> UInt16 {
        if unit < 0x80 { return (65...90).contains(unit) ? unit + 32 : unit }
        if unit == 0x401 || unit == 0x451 { return 0x435 }
        guard let scalar = Unicode.Scalar(unit) else { return unit }
        let lower = scalar.properties.lowercaseMapping.utf16
        return lower.count == 1 ? lower[lower.startIndex] : unit
    }

    static func words(_ units: [UInt16]) -> [UInt16] {
        var out: [UInt16] = []
        out.reserveCapacity(units.count)
        for unit in units {
            guard separators.contains(unit) else {
                out.append(unit)
                continue
            }
            if out.last != space { out.append(space) }
        }
        return out
    }

    static func isWord(_ unit: UInt16) -> Bool {
        guard let scalar = Unicode.Scalar(unit) else { return false }
        switch scalar.properties.generalCategory {
        case .uppercaseLetter, .lowercaseLetter, .titlecaseLetter, .modifierLetter, .otherLetter, .decimalNumber, .letterNumber, .otherNumber: return true
        default: return false
        }
    }

    static func isDigit(_ unit: UInt16) -> Bool { (48...57).contains(unit) }

    static let space: UInt16 = 32
    private static let separators = Set("/-_. ".utf16)
}

public enum PaletteKind: String, Sendable, CaseIterable {
    case session
    case card
    case task
    case wiki
    case doc

    public var command: String {
        switch self {
        case .session: "agents.names"
        case .card: "factory.names"
        case .task: "backlog.names"
        case .wiki: "wiki.names"
        case .doc: "docs.names"
        }
    }

    public var plugin: String { String(command.prefix { $0 != "." }) }
}

public struct PaletteThing: Hashable, Sendable, Identifiable {
    public let id: String
    public let kind: PaletteKind
    public let open: String?
    public let number: Int?
    public let title: PaletteText
    public let state: String
    public let at: Int64
    public let ended: Bool
    public let parked: Bool
    public let service: Bool
    public let path: String?
    let folders: [UInt16]

    public init(id: String, kind: PaletteKind, open: String? = nil, number: Int? = nil, title: String, state: String = "", at: Int64 = 0, ended: Bool = false, parked: Bool = false, service: Bool = false, path: String? = nil) {
        self.id = id
        self.kind = kind
        self.open = open
        self.number = number
        self.title = PaletteText(title)
        self.state = state
        self.at = at
        self.ended = ended
        self.parked = parked
        self.service = service
        self.path = path
        folders = kind == .doc ? [PaletteText.space] + PaletteText.words(PaletteText(state).units + "/".utf16 + self.title.units) : []
    }
}

public struct PaletteCommand: Hashable, Sendable, Identifiable {
    public let entry: PaletteEntry
    let title: PaletteText
    let plain: PaletteText?
    let shift: Int
    /// The worktree or folder that the command works in.
    let place: PaletteText?

    public var id: String { entry.id }

    public init(_ entry: PaletteEntry) {
        self.entry = entry
        title = PaletteText(entry.title)
        let prefix = ["Go to ", "Switch to "].first(where: entry.title.hasPrefix)
        plain = prefix.map { PaletteText(String(entry.title.dropFirst($0.count))) }
        shift = prefix?.utf16.count ?? 0
        place = if case .folder? = PaletteAction(entryID: entry.id) { PaletteText(entry.detail) } else { nil }
    }
}

struct PaletteHit: Hashable, Sendable {
    enum Subject: Hashable, Sendable {
        case thing(PaletteThing)
        case command(PaletteCommand)
    }

    let subject: Subject
    let tier: Double
    let start: Int?

    var id: String {
        switch subject {
        case .thing(let thing): thing.id
        case .command(let command): command.id
        }
    }

    var loose: Bool { tier == PaletteRank.loose }
}

enum PaletteRank {
    static let rows = 11
    static let commandRows = 12
    static let number = 0.0
    static let whole = 0.5
    static let first = 1.0
    static let word = 2.0
    static let inside = 3.0
    static let folder = 4.0
    static let loose = 5.0
    static let last = 6.0

    private static let endings = [".md", ".html", ".mmd"].map { Array($0.utf16) }

    static func at(_ name: [UInt16], _ query: [UInt16]) -> (tier: Double, start: Int)? {
        guard let head = query.first, let tail = query.last, name.count >= query.count else { return nil }
        var firstHit: Int?
        var wordHit: Int?
        name.withUnsafeBufferPointer { name in
            query.withUnsafeBufferPointer { query in
                for start in 0...(name.count - query.count) where name[start] == head {
                    var length = 1
                    while length < query.count, name[start + length] == query[length] { length += 1 }
                    guard length == query.count else { continue }
                    if PaletteText.isDigit(tail) {
                        let end = start + query.count
                        if end < name.count, PaletteText.isDigit(name[end]) { continue }
                        if PaletteText.isDigit(head), start > 0, PaletteText.isDigit(name[start - 1]) { continue }
                    }
                    if firstHit == nil { firstHit = start }
                    if start == 0 || !PaletteText.isWord(name[start - 1]) {
                        wordHit = start
                        return
                    }
                }
            }
        }
        guard let firstHit else { return nil }
        if firstHit == 0 { return (isWhole(name, query) ? whole : first, 0) }
        if let wordHit { return (word, wordHit) }
        return query.count > 2 ? (inside, firstHit) : nil
    }

    private static func isWhole(_ name: [UInt16], _ query: [UInt16]) -> Bool {
        name.count == query.count || endings.contains { name.count == query.count + $0.count && name.suffix($0.count).elementsEqual($0) }
    }

    private static func contains(_ text: [UInt16], _ part: [UInt16]) -> Bool {
        guard let head = part.first, text.count >= part.count else { return false }
        return (0...(text.count - part.count)).contains { start in
            text[start] == head && text[start..<(start + part.count)].elementsEqual(part)
        }
    }

    private static func isLoose(_ text: [UInt16], _ query: [UInt16]) -> Bool {
        var next = 0
        for unit in text where next < query.count && unit == query[next] { next += 1 }
        return next == query.count
    }

    private struct Found {
        let index: Int
        let tier: Double
        let start: Int?
        let effective: Double
        let recent: Int
        let weight: Int
    }

    static func number(in query: [UInt16]) -> Int? {
        let digits = query.first == 35 ? query.dropFirst() : query[...]
        guard !digits.isEmpty, digits.allSatisfy(PaletteText.isDigit) else { return nil }
        return Int(String(decoding: digits, as: UTF16.self))
    }

    static func things(_ all: [PaletteThing], _ query: [UInt16], recents: [String: Int]) -> [PaletteHit] {
        let number = number(in: query)
        let place = query.count > 2 ? [PaletteText.space] + PaletteText.words(query) : []
        var found: [Found] = []
        for (index, thing) in all.enumerated() {
            let match: (tier: Double, start: Int?)
            if let number, thing.number == number {
                match = (Self.number, nil)
            } else if let hit = at(thing.title.units, query) {
                match = (hit.tier, hit.start)
            } else if !place.isEmpty, thing.kind == .doc, contains(thing.folders, place) {
                match = (folder, nil)
            } else {
                continue
            }
            found.append(Found(
                index: index, tier: match.tier, start: match.start,
                effective: effective(match.tier, thing, recents),
                recent: recents[thing.id] ?? .max,
                weight: (thing.service ? 4 : 0) + (thing.kind == .doc ? 2 : 0) + (thing.ended ? 1 : 0)
            ))
        }
        found.sort { a, b in
            if a.effective != b.effective { return a.effective < b.effective }
            let left = all[a.index], right = all[b.index]
            if a.tier == Self.number {
                if left.ended != right.ended { return !left.ended }
                if left.kind != right.kind { return left.kind == .card }
            }
            if a.recent != b.recent { return a.recent < b.recent }
            if a.weight != b.weight { return a.weight < b.weight }
            if left.at != right.at { return left.at > right.at }
            return a.index < b.index
        }
        return found.map { PaletteHit(subject: .thing(all[$0.index]), tier: $0.tier, start: $0.start) }
    }

    private struct Name: Hashable {
        let kind: PaletteKind
        let title: String
    }

    static func share(_ hits: [PaletteHit], _ count: Int) -> [PaletteHit] {
        var kinds: [PaletteKind: Int] = [:]
        var names: [Name: Int] = [:]
        var taken = Set<Int>()
        func pass(_ allowed: (PaletteHit, PaletteThing) -> Bool) {
            for (index, hit) in hits.enumerated() {
                guard taken.count < count else { return }
                guard !taken.contains(index), case .thing(let thing) = hit.subject, allowed(hit, thing) else { continue }
                taken.insert(index)
                kinds[thing.kind, default: 0] += 1
                names[Name(kind: thing.kind, title: thing.title.drawn), default: 0] += 1
            }
        }
        func fresh(_ thing: PaletteThing) -> Bool { names[Name(kind: thing.kind, title: thing.title.drawn), default: 0] < 3 }
        pass { hit, thing in hit.tier <= word && kinds[thing.kind, default: 0] < (thing.kind == .doc ? 3 : 4) && fresh(thing) }
        pass { _, thing in thing.kind != .doc && fresh(thing) }
        pass { _, thing in fresh(thing) }
        pass { _, _ in true }
        return taken.sorted().map { hits[$0] }
    }

    static func commands(_ all: [PaletteCommand], _ query: [UInt16]) -> [PaletteHit] {
        guard !query.isEmpty else { return all.map { PaletteHit(subject: .command($0), tier: loose, start: nil) } }
        var found: [(order: Double, index: Int, hit: PaletteHit)] = []
        for (index, command) in all.enumerated() {
            if let plain = command.plain, let hit = at(plain.units, query), hit.tier <= first {
                found.append((first, index, PaletteHit(subject: .command(command), tier: hit.tier, start: command.shift)))
            } else if let hit = at(command.title.units, query) {
                let tier = command.entry.last ? last : hit.tier
                found.append((tier, index, PaletteHit(subject: .command(command), tier: tier, start: hit.start)))
            } else if let order = placed(command, query) {
                found.append((order, index, PaletteHit(subject: .command(command), tier: folder, start: nil)))
            } else if isLoose(command.title.units, query) {
                let tier = command.entry.last ? last : loose
                found.append((tier, index, PaletteHit(subject: .command(command), tier: tier, start: nil)))
            }
        }
        return found.sorted { ($0.order, $0.index) < ($1.order, $1.index) }.map(\.hit)
    }

    /// Every word of the text is in the title or in the place, and at least one in the place: "open in editor wt". A place that ends with the text comes first, then one with a word that starts with it.
    private static func placed(_ command: PaletteCommand, _ query: [UInt16]) -> Double? {
        guard let place = command.place?.units else { return nil }
        let words = query.split(separator: PaletteText.space).map(Array.init)
        var named = false
        var inner = false
        for word in words {
            let hit = at(place, word)
            named = named || hit != nil
            guard at(command.title.units, word) == nil else { continue }
            guard let hit else { return nil }
            inner = inner || hit.tier > Self.word
        }
        guard named, let end = words.last else { return nil }
        let before = place.count - end.count - 1
        if place.suffix(end.count).elementsEqual(end), before < 0 || !PaletteText.isWord(place[before]) { return folder }
        return folder + (inner ? 0.5 : 0.25)
    }

    static func pick(_ things: [PaletteThing], commands all: [PaletteCommand], query: [UInt16], recents: [String: Int]) -> [PaletteHit] {
        let commands = commands(all, query)
        let near = commands.filter { $0.tier < folder }
        let hits = self.things(things, query, recents: recents)
        let heads = near.count { $0.tier <= first }
        let kept = max(min(heads, 8), min(near.count, 4))
        let count = min(hits.count, rows - kept)
        let rows = commands.prefix(rows - count) + share(hits, count)
        return rows.enumerated().sorted { a, b in
            let left = effective(a.element, recents), right = effective(b.element, recents)
            if left != right { return left < right }
            let leads = (isCommand(a.element), isCommand(b.element))
            return leads.0 != leads.1 ? leads.0 : a.offset < b.offset
        }.map(\.element)
    }

    private static func isCommand(_ hit: PaletteHit) -> Bool {
        if case .command = hit.subject { true } else { false }
    }

    private static func effective(_ hit: PaletteHit, _ recents: [String: Int]) -> Double {
        guard case .thing(let thing) = hit.subject else { return hit.tier }
        return effective(hit.tier, thing, recents)
    }

    private static func effective(_ tier: Double, _ thing: PaletteThing, _ recents: [String: Int]) -> Double {
        guard thing.ended, tier > whole, recents[thing.id] == nil else { return tier }
        return tier + (thing.parked ? 3 : 1.5)
    }
}
