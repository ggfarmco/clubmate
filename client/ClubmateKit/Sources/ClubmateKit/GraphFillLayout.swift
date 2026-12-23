import CoreGraphics
import Foundation

public struct GraphFillMetrics: Sendable, Equatable {
    public var card: CGSize
    public var gap: ClosedRange<CGFloat>
    public var rowGap: ClosedRange<CGFloat>
    public var rowStretch: CGFloat
    public var arc: CGFloat
    public var arcStep: CGFloat
    public var pad: CGFloat
    public var label: CGSize

    public init(card: CGSize = CGSize(width: 188, height: 92), gap: ClosedRange<CGFloat> = 32...72, rowGap: ClosedRange<CGFloat> = 96...210, rowStretch: CGFloat = 36, arc: CGFloat = 42, arcStep: CGFloat = 34, pad: CGFloat = 16, label: CGSize = CGSize(width: 104, height: 24)) {
        self.card = card
        self.gap = gap
        self.rowGap = rowGap
        self.rowStretch = rowStretch
        self.arc = arc
        self.arcStep = arcStep
        self.pad = pad
        self.label = label
    }
}

public struct GraphFillLayout: Sendable {
    public static let scaleRange: ClosedRange<CGFloat> = 0.6...1.5
    private static let fewerRows: CGFloat = 0.95
    private static let fillsMore: CGFloat = 1.3

    public let rows: [[String]]
    public let cards: [String: CGRect]
    public let routes: [GraphRoute]
    public let labels: [Int: CGPoint]
    public let size: CGSize
    public let scale: CGFloat

    public var order: [String] { rows.enumerated().flatMap { $0.offset % 2 == 0 ? $0.element : $0.element.reversed() } }

    public init(flow: SDUIFlow, pane: CGSize, rest: CGSize? = nil, metrics m: GraphFillMetrics = GraphFillMetrics()) {
        let chain = GraphLayout(flow: flow, metrics: GraphMetrics()).layers.flatMap { $0 }
        let index = Dictionary(uniqueKeysWithValues: chain.enumerated().map { ($0.element, $0.offset) })
        let links = flow.edges.enumerated().compactMap { i, edge -> Link? in
            guard let from = index[edge.from], let to = index[edge.to], from != to else { return nil }
            return Link(edge: i, from: from, to: to)
        }
        guard !chain.isEmpty else {
            rows = []
            cards = [:]
            routes = []
            labels = [:]
            size = .zero
            scale = 1
            return
        }

        let grids = stride(from: chain.count, to: 0, by: -1).map { Grid(count: chain.count, columns: $0, links: links, metrics: m) }
        let rest = rest ?? pane
        let readable = min(1, grids.map { $0.scale(in: rest) }.max() ?? 1)
        let fewest = grids.first { $0.scale(in: rest) >= readable * Self.fewerRows } ?? grids[0]
        let grid = grids.first { $0.rows > fewest.rows && $0.scale(in: rest) >= fewest.scale(in: rest) * Self.fillsMore } ?? fewest
        scale = max(grid.scale(in: pane), Self.scaleRange.lowerBound)
        let room = CGSize(width: pane.width / scale, height: pane.height / scale)
        let gap = grid.columns > 1 ? Self.stretch(m.gap, by: (room.width - grid.least.width) / CGFloat(grid.columns - 1)) : 0
        let gaps = grid.rowGaps
        let extra = gaps.isEmpty ? 0 : max(0, (room.height - grid.least.height) / CGFloat(gaps.count))
        let rowGaps = gaps.map { max($0, min($0 + min(extra, m.rowStretch), m.rowGap.upperBound)) }

        var tops: [CGFloat] = [m.pad + grid.room[0]]
        for row in 1..<max(grid.rows, 1) {
            tops.append(tops[row - 1] + m.card.height + rowGaps[row - 1])
        }
        func rect(_ i: Int) -> CGRect {
            let place = grid.place(i)
            return CGRect(origin: CGPoint(x: m.pad + CGFloat(place.column) * (m.card.width + gap), y: tops[place.row]), size: m.card)
        }

        rows = (0..<grid.rows).map { row in chain.indices.filter { grid.place($0).row == row }.sorted { grid.place($0).column < grid.place($1).column }.map { chain[$0] } }
        cards = Dictionary(uniqueKeysWithValues: chain.enumerated().map { ($0.element, rect($0.offset)) })
        size = CGSize(width: 2 * m.pad + CGFloat(grid.columns) * m.card.width + CGFloat(grid.columns - 1) * gap, height: (tops.last ?? 0) + m.card.height + m.pad)

        let slots = Slots(links: links, grid: grid, rect: rect)
        var routes: [GraphRoute] = []
        var labels: [Int: CGPoint] = [:]
        var lanes: [Int: Int] = [:]
        var spans: [(edge: Int, run: [CGPoint])] = []
        for link in links.sorted(by: { (rect($0.to).midX, $0.edge) < (rect($1.to).midX, $1.edge) }) {
            let from = rect(link.from), to = rect(link.to)
            let kind: GraphRoute.Kind = flow.edges[link.edge].state == .never ? .back : link.to == link.from + 1 ? .forward : .skip
            switch grid.shape(link) {
            case .hop:
                let right = to.midX > from.midX
                let a = CGPoint(x: right ? from.maxX : from.minX, y: from.midY), b = CGPoint(x: right ? to.minX : to.maxX, y: to.midY)
                routes.append(GraphRoute(edge: link.edge, points: Self.line(a, b), kind: kind))
            case .arc:
                let a = CGPoint(x: slots.x(link, .from), y: from.minY), b = CGPoint(x: slots.x(link, .to), y: to.minY)
                let y = from.minY - m.arc - m.arcStep * CGFloat(grid.levels[link.edge] ?? 0)
                let apex = CGPoint(x: (a.x + b.x) / 2, y: y)
                routes.append(GraphRoute(edge: link.edge, points: Self.quarter(a, apex) + Self.quarter(b, apex).reversed().dropFirst(), kind: kind))
                labels[link.edge] = apex
            case .cross:
                let up = to.minY < from.minY
                let a = CGPoint(x: slots.x(link, .from), y: up ? from.minY : from.maxY), b = CGPoint(x: slots.x(link, .to), y: up ? to.maxY : to.minY)
                var stops = [a]
                let first = grid.place(link.from).row, last = grid.place(link.to).row
                for row in stride(from: first + (up ? -1 : 1), to: last, by: up ? -1 : 1) {
                    let t = CGFloat(abs(row - first)) / CGFloat(abs(last - first))
                    let lane = lanes[row, default: 0]
                    lanes[row] = lane + 1
                    let x = Self.gutter(near: a.x + (b.x - a.x) * t, columns: grid.columns, step: m.card.width + gap, gap: gap, metrics: m) + CGFloat((lane + 1) / 2 * (lane % 2 == 0 ? 1 : -1)) * 5
                    let ends = [tops[row] + m.card.height + 6, tops[row] - 6]
                    stops += (up ? ends : ends.reversed()).map { CGPoint(x: x, y: $0) }
                }
                stops.append(b)
                var points = [a]
                for i in 1..<stops.count {
                    points += Self.bend(stops[i - 1], stops[i]).dropFirst()
                }
                routes.append(GraphRoute(edge: link.edge, points: points, kind: kind))
                let run = Array(points.suffix(4))
                spans.append((link.edge, run))
            }
        }
        let turns = routes.filter { $0.kind == .forward && $0.points.first?.x == $0.points.last?.x }.map { route in
            CGRect(x: route.points[0].x - 4, y: route.points[0].y, width: 8, height: route.points[route.points.count - 1].y - route.points[0].y)
        }
        var pills = labels.values.map { Self.pill($0, m) } + cards.values + turns
        for (edge, run) in spans where flow.edges[edge].label != nil {
            let on = Self.spots.map { Self.point(run, at: $0) }
            let beside = m.label.width / 2 - 8
            let spots = on + on.map { CGPoint(x: $0.x - beside, y: $0.y) } + on.map { CGPoint(x: $0.x + beside, y: $0.y) }
            let spot = spots.first { spot in !pills.contains { $0.intersects(Self.pill(spot, m)) } } ?? spots[0]
            labels[edge] = spot
            pills.append(Self.pill(spot, m))
        }
        self.routes = routes.sorted { $0.edge < $1.edge }
        self.labels = labels
    }

    public func edge(at point: CGPoint, tolerance: CGFloat) -> Int? {
        routes.map { ($0.edge, $0.distance(to: point)) }.filter { $0.1 <= tolerance }.min { $0.1 < $1.1 }?.0
    }

    private static let spots: [CGFloat] = [0.5, 0.65, 0.35, 0.75, 0.25, 0.85, 0.15]

    private static func pill(_ center: CGPoint, _ m: GraphFillMetrics) -> CGRect {
        CGRect(x: center.x - m.label.width / 2 - 4, y: center.y - m.label.height / 2 - 4, width: m.label.width + 8, height: m.label.height + 8)
    }

    private static func stretch(_ range: ClosedRange<CGFloat>, by extra: CGFloat) -> CGFloat {
        min(max(range.lowerBound, range.lowerBound + extra), range.upperBound)
    }

    private static func line(_ a: CGPoint, _ b: CGPoint) -> [CGPoint] {
        [a, CGPoint(x: a.x + (b.x - a.x) / 3, y: a.y + (b.y - a.y) / 3), CGPoint(x: a.x + 2 * (b.x - a.x) / 3, y: a.y + 2 * (b.y - a.y) / 3), b]
    }

    private static func quarter(_ foot: CGPoint, _ apex: CGPoint) -> [CGPoint] {
        [foot, CGPoint(x: foot.x, y: foot.y + (apex.y - foot.y) * 0.55), CGPoint(x: apex.x + (foot.x - apex.x) * 0.45, y: apex.y), apex]
    }

    private static func bend(_ a: CGPoint, _ b: CGPoint) -> [CGPoint] {
        let mid = (a.y + b.y) / 2
        return [a, CGPoint(x: a.x, y: mid), CGPoint(x: b.x, y: mid), b]
    }

    private static func gutter(near x: CGFloat, columns: Int, step: CGFloat, gap: CGFloat, metrics m: GraphFillMetrics) -> CGFloat {
        let inner = (1..<max(columns, 1)).map { m.pad + CGFloat($0) * step - gap / 2 }
        let outer = [m.pad / 2, m.pad * 1.5 + CGFloat(columns) * step - gap]
        return (inner.isEmpty ? outer : inner).min { abs($0 - x) < abs($1 - x) } ?? x
    }

    private static func point(_ p: [CGPoint], at t: CGFloat) -> CGPoint {
        let u = 1 - t
        let blend = { (a: CGFloat, b: CGFloat, c: CGFloat, d: CGFloat) in u * u * u * a + 3 * u * u * t * b + 3 * u * t * t * c + t * t * t * d }
        return CGPoint(x: blend(p[0].x, p[1].x, p[2].x, p[3].x), y: blend(p[0].y, p[1].y, p[2].y, p[3].y))
    }

    private struct Link {
        let edge: Int
        let from: Int
        let to: Int
    }

    private enum Shape {
        case hop
        case arc
        case cross
    }

    private enum End {
        case from
        case to
    }

    private struct Grid {
        let columns: Int
        let rows: Int
        let levels: [Int: Int]
        let room: [CGFloat]
        let rowGaps: [CGFloat]
        let least: CGSize

        init(count: Int, columns: Int, links: [Link], metrics m: GraphFillMetrics) {
            self.columns = columns
            rows = (count + columns - 1) / columns
            let place = { (i: Int) in Self.place(i, columns: columns) }
            var levels: [Int: Int] = [:]
            var taken: [Int: [[ClosedRange<Int>]]] = [:]
            var room = Array(repeating: CGFloat(0), count: rows)
            let arcs = links.filter { Self.shape($0, columns: columns) == .arc }.sorted { (abs($0.from - $0.to), $0.edge) < (abs($1.from - $1.to), $1.edge) }
            for link in arcs {
                let row = place(link.from).row
                let ends = [place(link.from).column, place(link.to).column].sorted()
                let span = ends[0]...ends[1]
                var used = taken[row] ?? []
                let level = used.firstIndex { $0.allSatisfy { $0.upperBound <= span.lowerBound || $0.lowerBound >= span.upperBound } } ?? used.count
                if level == used.count { used.append([]) }
                used[level].append(span)
                taken[row] = used
                levels[link.edge] = level
                room[row] = max(room[row], m.arc + m.arcStep * CGFloat(level) + m.arcStep / 2)
            }
            self.levels = levels
            self.room = room
            rowGaps = room.dropFirst().map { max(m.rowGap.lowerBound, $0 + 48) }
            least = CGSize(
                width: 2 * m.pad + CGFloat(columns) * m.card.width + CGFloat(columns - 1) * m.gap.lowerBound,
                height: 2 * m.pad + room[0] + CGFloat(rows) * m.card.height + rowGaps.reduce(0, +)
            )
        }

        func scale(in pane: CGSize) -> CGFloat {
            guard pane.width > 0, pane.height > 0 else { return 1 }
            return min(pane.width / least.width, pane.height / least.height, GraphFillLayout.scaleRange.upperBound)
        }

        func place(_ i: Int) -> (row: Int, column: Int) { Self.place(i, columns: columns) }

        func shape(_ link: Link) -> Shape { Self.shape(link, columns: columns) }

        private static func place(_ i: Int, columns: Int) -> (row: Int, column: Int) {
            let row = i / columns, column = i % columns
            return (row, row % 2 == 0 ? column : columns - 1 - column)
        }

        private static func shape(_ link: Link, columns: Int) -> Shape {
            guard place(link.from, columns: columns).row == place(link.to, columns: columns).row else { return .cross }
            return link.to == link.from + 1 ? .hop : .arc
        }
    }

    private struct Slots {
        private var xs: [String: CGFloat] = [:]

        init(links: [Link], grid: Grid, rect: (Int) -> CGRect) {
            struct Stop {
                let key: String
                let card: Int
                let top: Bool
                let group: Int
                let order: CGFloat
                let turn: Bool
            }
            var stops: [Stop] = []
            for link in links {
                for (end, card, other) in [(End.from, link.from, link.to), (End.to, link.to, link.from)] {
                    let x = rect(other).midX, own = rect(card).midX
                    switch grid.shape(link) {
                    case .hop: break
                    case .arc: stops.append(Stop(key: Self.key(link, end), card: card, top: true, group: x < own ? 0 : 2, order: -x, turn: false))
                    case .cross: stops.append(Stop(key: Self.key(link, end), card: card, top: grid.place(other).row < grid.place(card).row, group: 1, order: x, turn: link.to == link.from + 1))
                    }
                }
            }
            for side in Dictionary(grouping: stops, by: { "\($0.card)/\($0.top)" }).values {
                let sorted = side.sorted { ($0.group, $0.order, $0.turn ? 1 : 0, $0.key) < ($1.group, $1.order, $1.turn ? 1 : 0, $1.key) }
                let card = rect(sorted[0].card)
                if let turn = sorted.firstIndex(where: \.turn) {
                    xs[sorted[turn].key] = card.midX
                    Self.spread(sorted[..<turn].map(\.key), card.minX...card.midX, into: &xs)
                    Self.spread(sorted[(turn + 1)...].map(\.key), card.midX...card.maxX, into: &xs)
                } else {
                    Self.spread(sorted.map(\.key), card.minX...card.maxX, into: &xs)
                }
            }
        }

        func x(_ link: Link, _ end: End) -> CGFloat { xs[Self.key(link, end)] ?? 0 }

        private static func key(_ link: Link, _ end: End) -> String { "\(link.edge)/\(end)" }

        private static func spread(_ keys: [String], _ range: ClosedRange<CGFloat>, into xs: inout [String: CGFloat]) {
            for (i, key) in keys.enumerated() {
                xs[key] = range.lowerBound + (range.upperBound - range.lowerBound) * CGFloat(i + 1) / CGFloat(keys.count + 1)
            }
        }
    }
}
