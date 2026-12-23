import CoreGraphics

public struct ShotRows: Equatable, Sendable {
    public struct Tile: Equatable, Sendable {
        public let x: CGFloat
        public let row: Int
        public let width: CGFloat
    }

    public let height: CGFloat
    public let tiles: [Tile]

    public static let tallest: CGFloat = 160
    public static let shortest: CGFloat = 104
    public static let inner: CGFloat = 4
    public static let outer: CGFloat = 17

    public var rows: Int { (tiles.last?.row ?? -1) + 1 }

    public init(groups: [[Double]], width: CGFloat) {
        let groups = groups.map { $0.map { CGFloat(min(max($0, 0.3), 4)) } }
        guard width > 0, let widest = groups.map({ Self.height($0, filling: width) }).min() else {
            height = 0
            tiles = []
            return
        }
        let tallest = min(Self.tallest, widest)
        var chosen = min(Self.shortest, tallest)
        for rows in 1...groups.count {
            let height = Self.height(groups, width: width, rows: rows, upTo: tallest)
            guard height >= chosen else { continue }
            chosen = height
            break
        }
        height = chosen
        tiles = Self.tiles(groups, width: width, height: chosen)
    }

    private static func height(_ group: [CGFloat], filling width: CGFloat) -> CGFloat {
        (width - inner * CGFloat(max(0, group.count - 1))) / max(group.reduce(0, +), 0.01)
    }

    private static func height(_ groups: [[CGFloat]], width: CGFloat, rows: Int, upTo tallest: CGFloat) -> CGFloat {
        var low: CGFloat = 0
        var high = tallest
        if (tiles(groups, width: width, height: high).last?.row ?? 0) < rows { return high }
        for _ in 0..<16 {
            let middle = (low + high) / 2
            if (tiles(groups, width: width, height: middle).last?.row ?? 0) < rows { low = middle } else { high = middle }
        }
        return low.rounded(.down)
    }

    private static func tiles(_ groups: [[CGFloat]], width: CGFloat, height: CGFloat) -> [Tile] {
        var tiles: [Tile] = []
        var x: CGFloat = 0
        var row = 0
        for group in groups {
            let widths = group.map { $0 * height }
            let total = widths.reduce(0, +) + inner * CGFloat(max(0, group.count - 1))
            if x > 0, x + total > width + 0.5 {
                x = 0
                row += 1
            }
            for (index, tile) in widths.enumerated() {
                tiles.append(Tile(x: x, row: row, width: tile))
                x += tile + (index < widths.count - 1 ? inner : 0)
            }
            x += outer
        }
        return tiles
    }
}
