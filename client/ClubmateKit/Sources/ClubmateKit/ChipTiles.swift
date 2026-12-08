import Foundation

public enum ChipTiles {
    public static func pick<T>(_ items: [T], limit: Int, lead: Int = 0, needsYou: (T) -> Bool) -> (tiles: [T], more: Int) {
        guard items.count > limit, limit > 0 else { return (items, 0) }
        guard limit > 1 else { return ([items.first(where: needsYou) ?? items[min(max(lead, 0), items.count - 1)]], items.count - 1) }
        var tiles = Array(items.prefix(limit))
        if !tiles.contains(where: needsYou), let waiting = items.dropFirst(limit).first(where: needsYou) { tiles[1] = waiting }
        return (tiles, items.count - limit)
    }
}

public enum ChipStep: Int, CaseIterable, Sendable {
    case full
    case shortTitles
    case noTitles
    case onePadTile
    case twoPartTiles
    case onePartTile
    case oneTile

    public var titleWidth: CGFloat? {
        switch self {
        case .full: 140
        case .shortTitles: 48
        default: nil
        }
    }

    public var partLimit: Int {
        switch self {
        case .full, .shortTitles, .noTitles, .onePadTile: Container.partLimit
        case .twoPartTiles: 2
        case .onePartTile, .oneTile: 1
        }
    }

    public var padLimit: Int {
        switch self {
        case .onePadTile, .twoPartTiles, .onePartTile: 1
        case .oneTile: 0
        default: 2
        }
    }
}
