import Foundation

import ClubmateProtocol

public struct RecentThing: Codable, Hashable, Sendable {
    public var activity: String
    public var number: Int?
    public var title: String
    public var at: Date

    public init(activity: String, number: Int? = nil, title: String = "", at: Date) {
        self.activity = activity
        self.number = number
        self.title = title
        self.at = at
    }

    private enum CodingKeys: String, CodingKey {
        case activity, number, title, at
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        activity = try container.decode(String.self, forKey: .activity)
        number = try container.decodeIfPresent(Int.self, forKey: .number)
        title = try container.decodeIfPresent(String.self, forKey: .title) ?? ""
        at = Date(timeIntervalSince1970: try container.decode(Double.self, forKey: .at))
    }

    public func encode(to encoder: any Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(activity, forKey: .activity)
        try container.encodeIfPresent(number, forKey: .number)
        try container.encode(title, forKey: .title)
        try container.encode(at.timeIntervalSince1970, forKey: .at)
    }
}

public struct RecentThings: Equatable, Sendable {
    public static let limit = 30

    public private(set) var items: [RecentThing]

    public init(_ items: [RecentThing] = []) {
        self.items = Array(items.prefix(Self.limit))
    }

    public static func thing(of activity: String?) -> String? {
        guard let activity else { return nil }
        if activity.hasPrefix(gatePrefix), let card = activity.range(of: "?card=") {
            return cardPrefix + activity[card.upperBound...]
        }
        return PaletteKind(activity: activity) == nil ? nil : CardVisit.without(activity)
    }

    public mutating func stamp(_ thing: RecentThing) {
        var thing = thing
        if let old = items.first(where: { $0.activity == thing.activity }), !old.title.isEmpty {
            thing.title = old.title
            thing.number = old.number
        }
        items.removeAll { $0.activity == thing.activity }
        items = Array(([thing] + items).prefix(Self.limit))
    }

    public mutating func replace(_ old: String, with new: String) {
        guard old != new, items.contains(where: { $0.activity == old }) else { return }
        items.removeAll { $0.activity == new }
        items = items.map { item in
            var item = item
            if item.activity == old { item.activity = new }
            return item
        }
    }

    public mutating func remove(_ activity: String) {
        items.removeAll { $0.activity == activity }
    }

    public mutating func rename(_ things: [PaletteThing]) {
        let wanted = Set(items.map(\.activity))
        for thing in things where wanted.contains(thing.id) {
            guard let index = items.firstIndex(where: { $0.activity == thing.id }) else { continue }
            items[index].title = thing.title.drawn
            items[index].number = thing.number
        }
    }

    static let continued: [PaletteKind] = [.session, .task, .wiki]

    func continueRows(_ known: [PaletteKind: [PaletteThing]]) -> [PaletteThing] {
        Self.continued.compactMap { kind in
            let mine = items.lazy.filter { PaletteKind(activity: $0.activity) == kind }
            guard let things = known[kind] else {
                return mine.first { !$0.title.isEmpty }.map { PaletteThing(id: $0.activity, kind: kind, number: $0.number, title: $0.title) }
            }
            return mine.compactMap { item in things.first { $0.id == item.activity } }.first
        }
    }

    private static let gatePrefix = "factory:page/gate:"
    static let cardPrefix = FactorySection.id + ":" + CardVisit.page
}
