import CoreGraphics
import Foundation

public struct SDUIPathPick: Sendable, Equatable {
    public let card: String
    public let visit: Int

    public init(card: String, visit: Int) {
        self.card = card
        self.visit = visit
    }
}

public extension SDUICardPaths {
    func card(_ id: String) -> SDUIPathCard? { cards.first { $0.id == id } }

    func visit(_ pick: SDUIPathPick) -> SDUIPathVisit? {
        card(pick.card).flatMap { $0.visits.indices.contains(pick.visit) ? $0.visits[pick.visit] : nil }
    }

    func side(of pick: SDUIPathPick?) -> SDUIPathSide? { pick.flatMap { card($0.card)?.side } ?? side }

    var hasSide: Bool { side != nil || cards.contains { $0.side != nil } }

    func moved(_ pick: SDUIPathPick?, visits delta: Int) -> SDUIPathPick? {
        guard let pick, let card = card(pick.card) else {
            guard let card = delta > 0 ? cards.first(where: { !$0.visits.isEmpty }) : cards.last(where: { !$0.visits.isEmpty }) else { return nil }
            return SDUIPathPick(card: card.id, visit: delta > 0 ? 0 : card.visits.count - 1)
        }
        return SDUIPathPick(card: card.id, visit: min(max(pick.visit + delta, 0), card.visits.count - 1))
    }

    func moved(_ pick: SDUIPathPick?, rows delta: Int) -> SDUIPathPick? {
        guard let pick, let visit = visit(pick) else { return moved(nil, visits: delta) }
        let used = Set(cards.flatMap { $0.visits.map(\.row) }).sorted()
        guard let row = delta > 0 ? used.first(where: { $0 > visit.row }) : used.last(where: { $0 < visit.row }) else { return pick }
        return nearest(row: row, at: (visit.from + visit.to) / 2, preferring: pick.card)
    }

    func picked(card id: String, row: Int?) -> SDUIPathPick? {
        guard let card = card(id), !card.visits.isEmpty else { return nil }
        let index = card.visits.firstIndex { $0.row == row } ?? card.visits.indices.max { card.visits[$0].to - card.visits[$0].from < card.visits[$1].to - card.visits[$1].from }
        return index.map { SDUIPathPick(card: id, visit: $0) }
    }

    func nearest(row: Int, at share: Double, preferring card: String? = nil) -> SDUIPathPick? {
        let all = cards.flatMap { card in card.visits.enumerated().filter { $0.element.row == row }.map { (SDUIPathPick(card: card.id, visit: $0.offset), $0.element) } }
        let own = all.filter { $0.0.card == card }
        return (own.isEmpty ? all : own).min { Self.distance($0.1, share) < Self.distance($1.1, share) }?.0
    }

    private static func distance(_ visit: SDUIPathVisit, _ share: Double) -> Double {
        max(visit.from - share, share - visit.to, 0)
    }
}

public struct SDUIPathPlot {
    public enum Ink: Sendable, Equatable {
        case bar(SDUITimeShape), link, arrow, gap, slash, dot
    }

    public struct Mark: Sendable, Equatable {
        public let card: Int
        public let ink: Ink
        public let points: [CGPoint]
    }

    public struct Tag: Sendable, Equatable {
        public let card: Int
        public let text: String
        public let frame: CGRect
    }

    public struct Label: Sendable, Equatable {
        public let text: String
        public let x: CGFloat
        public let at: CGFloat
    }

    public static let leastBar: CGFloat = 3

    public let paths: SDUICardPaths
    public let width: CGFloat
    public let rowHeight: CGFloat
    public let k: CGFloat

    public init(paths: SDUICardPaths, width: CGFloat, rowHeight: CGFloat, k: CGFloat) {
        self.paths = paths
        self.width = width
        self.rowHeight = rowHeight
        self.k = k
    }

    public var height: CGFloat { rowHeight * CGFloat(paths.steps.count) }
    public var barHeight: CGFloat { 5 * k }

    public func x(_ share: Double) -> CGFloat { width * CGFloat(min(max(share, 0), 1)) }

    public func y(_ card: SDUIPathCard, row: Int) -> CGFloat {
        rowHeight * (CGFloat(row) + 0.5) + lane(card, apart: min(8 * k, rowHeight / CGFloat(card.lanes + 1)))
    }

    private func lane(_ card: SDUIPathCard, apart: CGFloat) -> CGFloat {
        (CGFloat(card.lane) - CGFloat(card.lanes - 1) / 2) * apart
    }

    public func frame(_ card: SDUIPathCard, _ visit: SDUIPathVisit) -> CGRect {
        let from = x(visit.from), to = max(x(visit.to), from + Self.leastBar)
        let left = min(from, width - (to - from))
        return CGRect(x: left, y: y(card, row: visit.row) - barHeight / 2, width: to - from, height: barHeight)
    }

    public func marks() -> [Mark] {
        paths.cards.indices.flatMap { index in links(index) + bars(index) + slashes(index) }
    }

    private func links(_ index: Int) -> [Mark] {
        let card = paths.cards[index]
        var out: [Mark] = []
        for (last, next) in zip(card.visits, card.visits.dropFirst()) {
            let at = frame(card, next).minX, from = y(card, row: last.row), to = y(card, row: next.row)
            out.append(Mark(card: index, ink: .link, points: [CGPoint(x: at, y: from), CGPoint(x: at, y: to)]))
            guard next.back else { continue }
            let tip = to + barHeight / 2 + 3 * k, side = 3 * k
            out.append(Mark(card: index, ink: .arrow, points: [CGPoint(x: at - side, y: tip + side), CGPoint(x: at, y: tip), CGPoint(x: at + side, y: tip + side)]))
        }
        if let end = card.end, let last = card.visits.last {
            let at = x(end.at), stop = y(card, row: end.row)
            out.append(Mark(card: index, ink: .link, points: [CGPoint(x: at, y: y(card, row: last.row)), CGPoint(x: at, y: stop)]))
            out.append(Mark(card: index, ink: .dot, points: [CGPoint(x: at, y: stop)]))
        }
        return out
    }

    private func bars(_ index: Int) -> [Mark] {
        let card = paths.cards[index]
        return card.visits.flatMap { visit in
            let box = frame(card, visit)
            let longest = visit.parts.max { $0.to - $0.from < $1.to - $1.from }
            guard let longest, box.width > Self.leastBar else {
                return [Mark(card: index, ink: .bar(longest?.shape ?? .unknown), points: Self.corners(box))]
            }
            let parts = visit.parts.filter { $0.shape == .limit || $0 == longest || x($0.to) - x($0.from) >= Self.leastBar }
            let bars = parts.enumerated().map { offset, part in
                SDUITimeBar(shape: part.shape, from: offset == 0 ? box.minX : x(part.from), to: offset + 1 < parts.count ? x(parts[offset + 1].from) : box.maxX)
            }
            return SDUITimeBar.fitted(bars, to: box.maxX).map { bar in
                Mark(card: index, ink: .bar(bar.shape), points: Self.corners(CGRect(x: bar.from, y: box.minY, width: bar.to - bar.from, height: box.height)))
            }
        }
    }

    private func slashes(_ index: Int) -> [Mark] {
        let card = paths.cards[index]
        return paths.cuts.flatMap { cut -> [Mark] in
            guard let visit = card.visits.first(where: { $0.from <= cut.from && $0.to >= cut.to }) else { return [] }
            let at = x(cut.middle), mid = y(card, row: visit.row), half = 4.5 * k
            let limit = visit.parts.first { $0.shape == .limit && $0.from <= cut.middle && $0.to >= cut.middle }
            let room = limit.map { max(min(at - x($0.from), x($0.to) - at) - Self.leastBar, 0) } ?? half
            let clear = min(half, room)
            let gap = Mark(card: index, ink: .gap, points: Self.corners(CGRect(x: at - clear, y: mid - barHeight / 2 - 1, width: clear * 2, height: barHeight + 2)))
            return [gap] + [-2.5 * k, 2.5 * k].map { shift in
                Mark(card: index, ink: .slash, points: [CGPoint(x: at + shift - 2 * k, y: mid + half), CGPoint(x: at + shift + 2 * k, y: mid - half)])
            }
        }
    }

    private static func corners(_ box: CGRect) -> [CGPoint] {
        [CGPoint(x: box.minX, y: box.minY), CGPoint(x: box.maxX, y: box.maxY)]
    }

    public func tags(size: (String) -> CGSize) -> [Tag] {
        var out: [Tag] = []
        let free = { (box: CGRect) in !out.contains { $0.frame.intersects(box) } }
        for (index, card) in paths.cards.enumerated() {
            guard let first = card.visits.first, let last = card.visits.last else { continue }
            let size = size(card.tag), gap = 4 * k
            let place = { (x: CGFloat, y: CGFloat) in CGRect(x: x, y: y - size.height / 2, width: size.width, height: size.height) }
            let start = frame(card, first)
            let at = rowHeight * (CGFloat(first.row) + 0.5) + lane(card, apart: size.height)
            out.append(Tag(card: index, text: card.tag, frame: place(start.minX - gap - size.width, at)))
            let point = card.end.map { CGPoint(x: x($0.at), y: y(card, row: $0.row)) } ?? CGPoint(x: frame(card, last).maxX, y: rowHeight * (CGFloat(last.row) + 0.5) + lane(card, apart: size.height))
            let right = place(point.x + gap + (card.end == nil ? 0 : 3 * k), point.y)
            let left = place(point.x - gap - 3 * k - size.width, point.y)
            let crowded = card.end != nil && paths.cards.contains { other in
                other.id != card.id && other.end.map { abs(x($0.at) - point.x - size.width / 2) < size.width && x($0.at) > point.x } ?? false
            }
            let choices = crowded ? [left, right] : [right, left]
            if let box = choices.first(where: free) { out.append(Tag(card: index, text: card.tag, frame: box)) }
        }
        return out
    }

    public func tickLabels(gap: CGFloat, end: Bool = true, width measure: (String) -> CGFloat) -> [Label] {
        let ticks = paths.ticks.filter { end || $0.at < 1 }
        let ends = ticks.filter { $0.at <= 0 || $0.at >= 1 }
        let edges = ticks.filter { $0.main && $0.at > 0 && $0.at < 1 }
        let hours = ticks.filter { !$0.main && $0.at > 0 && $0.at < 1 }
        let label = { (tick: SDUICardPaths.Tick) in Wanted(text: tick.label, at: x(tick.at), before: before(tick.at)) }
        return fitted(ends.map(label) + edges.map(label) + paths.cuts.map { Wanted(text: "//", at: x($0.middle)) } + hours.map(label), gap: gap, width: measure)
    }

    public func cutLabels(gap: CGFloat, width measure: (String) -> CGFloat) -> [Label] {
        fitted(paths.cuts.map { Wanted(text: "// " + $0.value, at: x($0.middle)) }, gap: gap, width: measure)
    }

    private struct Wanted {
        let text: String
        let at: CGFloat
        var before: CGFloat = 0.5
    }

    private func before(_ at: Double) -> CGFloat {
        if paths.cuts.contains(where: { abs($0.from - at) < 0.0001 }) { return 1 }
        return paths.cuts.contains { abs($0.to - at) < 0.0001 } ? 0 : 0.5
    }

    private func fitted(_ labels: [Wanted], gap: CGFloat, width measure: (String) -> CGFloat) -> [Label] {
        var taken: [ClosedRange<CGFloat>] = []
        var out: [Label] = []
        for label in labels {
            let size = measure(label.text)
            guard size <= width else { continue }
            let left = min(max(label.at - size * label.before, 0), width - size)
            let span = left - gap...left + size + gap
            guard !taken.contains(where: { $0.overlaps(span) }) else { continue }
            taken.append(left...left + size)
            out.append(Label(text: label.text, x: left, at: label.at))
        }
        return out
    }

    public func pick(at point: CGPoint, reach: CGFloat = .infinity) -> SDUIPathPick? {
        let row = Int((point.y / rowHeight).rounded(.down))
        guard width > 0, paths.steps.indices.contains(row) else { return nil }
        let all = paths.cards.flatMap { card in
            card.visits.enumerated().filter { $0.element.row == row }.map { offset, visit -> (SDUIPathPick, CGFloat) in
                let box = frame(card, visit)
                let aside = max(box.minX - point.x, point.x - box.maxX, 0)
                return (SDUIPathPick(card: card.id, visit: offset), aside * 4 + abs(point.y - box.midY))
            }
        }
        guard let best = all.min(by: { $0.1 < $1.1 }), best.1 <= max(reach * 4, rowHeight) || reach == .infinity else { return nil }
        return best.0
    }
}
