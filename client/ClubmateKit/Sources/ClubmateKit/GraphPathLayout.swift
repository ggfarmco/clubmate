import CoreGraphics
import Foundation

import ClubmateProtocol

public struct GraphPathLayout: Sendable {
    public enum Detail: Int, Sendable, Comparable {
        case all, noAlso, noCounts, names

        public static func < (a: Detail, b: Detail) -> Bool { a.rawValue < b.rawValue }
    }

    public struct Link: Sendable, Equatable {
        public let from: [String]
        public let to: [String]
        public let points: [CGPoint]
    }

    public struct Tray: Sendable, Equatable {
        public let tray: SDUIStepTray
        public let rect: CGRect
    }

    public struct Arrow: Sendable, Equatable {
        public let at: CGPoint
        public let toward: CGVector
    }

    public struct Tree: Sendable, Equatable {
        public let kind: SDUIStepGroup.Kind
        public let segments: [[CGPoint]]
        public let arrows: [Arrow]
    }

    public static let leastText: CGFloat = 10
    public static let readable: CGFloat = 0.8

    public let cards: [String: CGRect]
    public let trays: [Tray]
    public let links: [Link]
    public let order: [String]
    public let columns: Int
    public let size: CGSize
    public let scale: CGFloat
    public let text: CGFloat
    public let line: CGFloat
    public let trayRow: CGFloat
    public let large: Bool
    public let detail: Detail

    private let tops: [CGFloat]
    private let pad: CGFloat
    private let places: [String: Place]

    public init(graph: SDUIGraph, pane: CGSize, rest: CGSize? = nil, width: (String) -> CGFloat) {
        let board = Board(graph: graph, width: width)
        guard !board.main.isEmpty else {
            self.init()
            return
        }
        let fixed = rest.flatMap { $0 == pane ? nil : Self.choose(board, $0, columns: nil).plan.columns }
        self.init(board, Self.choose(board, pane, columns: fixed), pane: pane)
    }

    private init() {
        cards = [:]
        trays = []
        links = []
        order = []
        columns = 0
        size = .zero
        scale = 1
        text = 11
        line = 15
        trayRow = 22
        large = true
        detail = .all
        tops = []
        pad = 0
        places = [:]
    }

    private init(_ board: Board, _ choice: Choice, pane: CGSize) {
        let form = choice.form, plan = choice.plan, detail = choice.detail
        let scale = max(plan.scale, choice.least)
        let gap = plan.columns > 1 ? min(form.gap.upperBound, form.gap.lowerBound + max(0, pane.width / scale - plan.width) / CGFloat(plan.columns - 1)) : 0
        let extra = plan.rows > 1 ? min(Self.rowStretch, max(0, pane.height / scale - plan.height) / CGFloat(plan.rows - 1)) : 0
        var tops = [form.pad]
        for r in 1..<max(plan.rows, 1) {
            tops.append(tops[r - 1] + plan.heights[r - 1] + plan.low[r - 1] + form.rowGap + extra)
        }
        let step = form.card + gap
        let size = CGSize(width: 2 * form.pad + CGFloat(plan.columns) * step - gap, height: tops[plan.rows - 1] + plan.heights[plan.rows - 1] + plan.low[plan.rows - 1] + form.pad)
        let main = board.main.indices.map { n in
            CGRect(x: form.pad + CGFloat(n % plan.columns) * step, y: tops[n / plan.columns], width: form.card, height: plan.heights[n / plan.columns])
        }

        var cards: [String: CGRect] = [:]
        var places: [String: Place] = [:]
        for (n, id) in board.main.enumerated() {
            cards[id] = main[n]
            places[id] = Place(row: n / plan.columns, tray: nil)
        }

        let lane = { (r: Int) in r < tops.count ? max(tops[r] - 33, 6) : size.height - form.pad + 14 }
        var links: [Link] = []
        for n in main.indices.dropLast() {
            let from = main[n], to = main[n + 1], ids = ([board.main[n]], [board.main[n + 1]])
            guard n / plan.columns != (n + 1) / plan.columns else {
                links.append(Link(from: ids.0, to: ids.1, points: [CGPoint(x: from.maxX, y: from.midY), CGPoint(x: to.minX - 3, y: to.midY)]))
                continue
            }
            let turn = tops[(n + 1) / plan.columns] - 42
            links.append(Link(from: ids.0, to: ids.1, points: [
                CGPoint(x: from.maxX, y: from.midY), CGPoint(x: from.maxX + 11, y: from.midY), CGPoint(x: from.maxX + 11, y: turn),
                CGPoint(x: to.minX - 13, y: turn), CGPoint(x: to.minX - 13, y: to.midY), CGPoint(x: to.minX - 3, y: to.midY),
            ]))
        }

        var trays: [Tray] = []
        var crossing: [Int: Int] = [:]
        let rects = board.trays.indices.map { i in
            let spot = plan.trays.spots[i], inset = CGFloat(min(spot.above, Self.mostInsets)) * Self.inset
            let left = form.pad + CGFloat(spot.span.lowerBound) * step, right = form.pad + CGFloat(spot.span.upperBound) * step + form.card
            return CGRect(x: left + inset, y: main[spot.anchor].maxY + plan.offsets[i], width: right - left - 2 * inset, height: form.height(board.trays[i], detail))
        }
        for (i, tray) in board.trays.enumerated() {
            let rect = rects[i], spot = plan.trays.spots[i]
            trays.append(Tray(tray: tray.tray, rect: rect))
            for (n, id) in tray.tray.steps.enumerated() {
                cards[id] = CGRect(x: rect.minX, y: rect.minY + 6 + CGFloat(n) * form.trayRow, width: rect.width, height: form.trayRow)
                places[id] = Place(row: spot.row, tray: i)
            }
            let covers = spot.under.map { rects[$0] }
            let port = { (card: CGRect, taken: CGFloat?) -> CGFloat in
                let spots = [card.midX, rect.maxX - 7, rect.minX + 7, card.maxX - 7, card.minX + 7, card.midX + 14]
                return spots.first { x in
                    x >= max(card.minX, rect.minX) && x <= min(card.maxX, rect.maxX) && taken.map { abs($0 - x) >= 10 } ?? true && !covers.contains { $0.minX <= x && x <= $0.maxX }
                } ?? card.midX
            }
            var entry: CGFloat?
            if let from = tray.from {
                let x = port(main[from], nil)
                entry = x
                links.append(Link(from: [board.main[from]], to: tray.tray.steps, points: [CGPoint(x: x, y: main[from].maxY), CGPoint(x: x, y: rect.minY - 3)]))
            }
            guard let to = tray.to else { continue }
            let target = main[to], row = to / plan.columns
            guard row != spot.row else {
                let x = port(target, entry)
                links.append(Link(from: tray.tray.steps, to: [board.main[to]], points: [CGPoint(x: x, y: rect.minY), CGPoint(x: x, y: target.maxY + 3)]))
                continue
            }
            let nth = crossing[spot.row, default: 0]
            crossing[spot.row] = nth + 1
            let start = CGPoint(x: min(rect.minX + 34 + CGFloat(nth % 6) * 8, rect.maxX - 10), y: rect.maxY)
            let end = CGPoint(x: target.midX - 20, y: target.minY - 3), outer = form.pad - 21
            var points = [start, CGPoint(x: start.x, y: lane(spot.row + 1))]
            if row != spot.row + 1 {
                points += [CGPoint(x: outer, y: lane(spot.row + 1)), CGPoint(x: outer, y: lane(row))]
            }
            points += [CGPoint(x: end.x, y: lane(row)), end]
            links.append(Link(from: tray.tray.steps, to: [board.main[to]], points: points))
        }

        self.cards = cards
        self.trays = trays
        self.links = links
        self.places = places
        self.tops = tops
        self.size = size
        self.scale = scale
        self.detail = detail
        columns = plan.columns
        pad = form.pad
        large = form.large
        text = max(Self.baseText, Self.leastText / scale)
        line = detail == .names ? max(Self.baseText, Self.leastText / scale) * 1.14 : form.line
        trayRow = form.trayRow
        order = board.main.enumerated().flatMap { n, id in
            [id] + board.trays.indices.filter { plan.trays.spots[$0].anchor == n }.flatMap { board.trays[$0].tray.steps }
        }
    }

    public func trees(for step: String, edges: [SDUIFlow.Edge]) -> [Tree] {
        guard let own = cards[step], let place = places[step] else { return [] }
        let drawn = Set(links.flatMap { link in link.from.flatMap { from in link.to.map { Hop(from: from, to: $0) } } })
        let left = own.midX < size.width / 2
        let covered = trays.enumerated().contains { i, tray in
            trayRowOf(i) == place.row && tray.rect.minX < own.midX + 40 && tray.rect.maxX > own.midX - 40
        }
        let free = place.tray == nil && !covered
        var out: [Tree] = []
        for (nth, kind) in [SDUIStepGroup.Kind.next, .back, .returns, .from].enumerated() {
            let shift = (CGFloat(nth) - 1.5) * 17
            var ends: [End] = []
            for edge in edges where (edge.state == .never) == kind.dashed && (kind.out ? edge.from : edge.to) == step {
                if !kind.dashed, drawn.contains(Hop(from: edge.from, to: edge.to)) { continue }
                let other = kind.out ? edge.to : edge.from
                guard let card = cards[other], let at = places[other] else { continue }
                if let tray = at.tray {
                    guard tray != place.tray else { continue }
                    let rect = trays[tray].rect
                    ends.append(End(x: rect.midX + shift, y: rect.maxY, row: at.row + 1, below: true))
                } else {
                    ends.append(End(x: card.midX + shift, y: card.minY, row: at.row, below: false))
                }
            }
            ends = ends.reduce(into: []) { if !$0.contains($1) { $0.append($1) } }
            guard !ends.isEmpty else { continue }

            let lane = out.count
            let gutter = CGFloat(lane) * min(5.5, (pad - 18) / 3)
            let side = left ? pad - 16 - gutter : size.width - pad + 16 + gutter
            let tray = place.tray.map { trays[$0].rect }
            let row = tray == nil ? place.row : place.row + 1
            let start: CGPoint
            if let tray {
                start = CGPoint(x: left ? tray.minX - 8 - CGFloat(lane) * 5 : tray.maxX + 8 + CGFloat(lane) * 5, y: own.midY)
            } else {
                start = CGPoint(x: own.midX + shift, y: own.minY - (kind.out ? 0 : 3))
            }
            let low = free && ends.allSatisfy { $0.row == row && !$0.below || $0.below && $0.row == place.row + 1 }
            var segments: [[CGPoint]] = [], arrows: [Arrow] = []
            var above = false
            for end in ends {
                let tip = CGPoint(x: end.x, y: end.y + (kind.out ? (end.below ? 3 : -3) : 0))
                if kind.out { arrows.append(Arrow(at: tip, toward: CGVector(dx: 0, dy: end.below ? -1 : 1))) }
                if low, end.below {
                    let y = level(end.row, lane), foot = own.maxY + (kind.out ? 0 : 3)
                    segments.append([CGPoint(x: start.x, y: foot), CGPoint(x: start.x, y: y), CGPoint(x: end.x, y: y), tip])
                    if !kind.out { arrows.append(Arrow(at: CGPoint(x: start.x, y: foot), toward: CGVector(dx: 0, dy: -1))) }
                    continue
                }
                above = true
                var points = tray.map { [CGPoint(x: left ? $0.minX : $0.maxX, y: start.y)] } ?? []
                points += [start, CGPoint(x: start.x, y: level(row, lane))]
                if end.row != row {
                    points += [CGPoint(x: side, y: level(row, lane)), CGPoint(x: side, y: level(end.row, lane))]
                }
                segments.append(points + [CGPoint(x: end.x, y: level(end.row, lane)), tip])
            }
            if !kind.out, above {
                if let tray {
                    arrows.append(Arrow(at: CGPoint(x: left ? tray.minX - 1 : tray.maxX + 1, y: start.y), toward: CGVector(dx: left ? 1 : -1, dy: 0)))
                } else {
                    arrows.append(Arrow(at: start, toward: CGVector(dx: 0, dy: 1)))
                }
            }
            out.append(Tree(kind: kind, segments: segments, arrows: arrows.reduce(into: []) { if !$0.contains($1) { $0.append($1) } }))
        }
        return out
    }

    private func trayRowOf(_ i: Int) -> Int? { trays[i].tray.steps.first.flatMap { places[$0]?.row } }

    private func level(_ row: Int, _ lane: Int) -> CGFloat {
        guard row < tops.count else { return size.height - pad + 22 - CGFloat(lane) * 6 }
        return tops[row] - 14 - CGFloat(lane) * (row == 0 ? min(6, (pad - 17) / 3) : 6)
    }

    private static let baseText: CGFloat = 11
    private static let rowStretch: CGFloat = 26
    private static let inset: CGFloat = 14
    private static let mostInsets = 3
    private static let turnPrice: CGFloat = 0.85

    private struct Hop: Hashable {
        let from: String
        let to: String
    }

    private struct Place: Sendable {
        let row: Int
        let tray: Int?
    }

    private struct End: Equatable {
        let x: CGFloat
        let y: CGFloat
        let row: Int
        let below: Bool
    }

    private struct Form {
        var large: Bool
        var card: CGFloat
        var gap: ClosedRange<CGFloat>
        var rowGap: CGFloat
        var pad: CGFloat
        var trayRow: CGFloat
        var least: CGFloat
        var most: CGFloat
        var line: CGFloat
        var top: CGFloat

        static let full = Form(large: true, card: 188, gap: 30...64, rowGap: 66, pad: 36, trayRow: 22, least: 0.8, most: 1.2, line: 15, top: 19)
        static let compact = Form(large: false, card: 148, gap: 22...40, rowGap: 60, pad: 32, trayRow: 20, least: 0.5, most: 1.15, line: 14.5, top: 11)

        static func names(fixed: Bool) -> Form {
            var form = compact
            form.card = fixed ? 172 : 140
            form.pad = 28
            form.rowGap = 54
            return form
        }

        func height(_ tray: BoardTray, _ detail: Detail) -> CGFloat {
            CGFloat(tray.tray.steps.count) * trayRow + 12 + (tray.tray.also != nil && detail == .all ? trayRow : 0)
        }
    }

    private struct BoardTray {
        let tray: SDUIStepTray
        let from: Int?
        let to: Int?
    }

    private struct Name {
        let words: [CGFloat]
        let taken: CGFloat
        let number: CGFloat

        func lines(in width: CGFloat, space: CGFloat) -> Int {
            var lines = 1, used: CGFloat = 0
            for word in words {
                if used > 0, used + space + word > width {
                    lines += 1
                    used = word
                } else {
                    used += (used > 0 ? space : 0) + word
                }
                if word > width { return 2 }
            }
            return min(lines, 2)
        }

        func least(space: CGFloat) -> CGFloat {
            let all = words.reduce(0, +) + space * CGFloat(max(words.count - 1, 0))
            var first: CGFloat = 0, best = all
            for word in words {
                first += (first > 0 ? space : 0) + word
                best = min(best, max(first, all - first - space))
            }
            return best
        }
    }

    private struct Board {
        let main: [String]
        let trays: [BoardTray]
        let steps: [SDUIFlow.Card]
        let names: [Name]
        let space: CGFloat

        init(graph: SDUIGraph, width: (String) -> CGFloat) {
            let nodes = Dictionary(graph.nodes.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
            var seen = Set<String>()
            let main = graph.path?.main.filter { nodes[$0] != nil && seen.insert($0).inserted } ?? []
            let index = Dictionary(uniqueKeysWithValues: main.enumerated().map { ($0.element, $0.offset) })
            self.main = main
            trays = graph.path?.trays.map { BoardTray(tray: $0, from: $0.from.flatMap { index[$0] }, to: $0.to.flatMap { index[$0] }) } ?? []
            steps = main.compactMap { nodes[$0] }
            space = width(" ")
            let digit = width("0")
            names = steps.map { step in
                let number = step.marks.no.map { digit * CGFloat(String($0).count) } ?? 0
                return Name(words: step.label.split(separator: " ").map { width(String($0)) }, taken: step.tag.map { width($0) + 18 } ?? 0, number: number)
            }
        }

        func least(card: CGFloat) -> CGFloat {
            let small = GraphPathLayout.leastText / 12
            let most = names.map { ($0.least(space: space) + $0.number) * small / (card - 12) }.max() ?? 0
            return min(max(most, 0.5), GraphPathLayout.readable)
        }

        func heights(_ form: Form, _ detail: Detail, text: CGFloat) -> [CGFloat] {
            guard detail != .names else { return main.map { _ in 46 } }
            let size = (text + (form.large ? 1 : 0)) / 12
            let inner = form.card - (form.large ? 29 : 24)
            return steps.indices.map { i in
                let marks = steps[i].marks, name = names[i]
                var lines = name.lines(in: (inner - name.taken) / size - name.number, space: space)
                if form.large || marks.vacant { lines += 1 }
                if marks.decides != nil { lines += 1 }
                if marks.also != nil, detail == .all { lines += 1 }
                if marks.counts != nil, detail < .noCounts { lines += 1 }
                return form.top + form.line * CGFloat(lines)
            }
        }
    }

    private struct Spot {
        let anchor: Int
        let row: Int
        let span: ClosedRange<Int>
        var under: [Int] = []
        var above = 0
    }

    private struct TrayPlan {
        var spots: [Spot]
        var order: [Int]
        var turns: Int

        init(_ board: Board, columns: Int) {
            turns = 0
            var spots: [Spot] = []
            for tray in board.trays {
                let anchor = tray.from ?? tray.to ?? board.main.count - 1
                let row = anchor / columns, at = anchor % columns
                if let from = tray.from, let to = tray.to, to != from, to / columns == row {
                    spots.append(Spot(anchor: anchor, row: row, span: min(at, to % columns)...max(at, to % columns)))
                    continue
                }
                if let from = tray.from, let to = tray.to, from / columns != to / columns { turns += 1 }
                let next = at > 0 ? at - 1 : min(at + 1, columns - 1)
                spots.append(Spot(anchor: anchor, row: row, span: min(at, next)...max(at, next)))
            }
            order = spots.indices.sorted { (spots[$0].row, spots[$0].span.count, spots[$0].span.lowerBound, $0) < (spots[$1].row, spots[$1].span.count, spots[$1].span.lowerBound, $1) }
            for (n, i) in order.enumerated() {
                spots[i].under = order[..<n].filter { spots[$0].row == spots[i].row && spots[$0].span.overlaps(spots[i].span) }
            }
            for i in order.reversed() {
                for upper in spots[i].under { spots[upper].above = max(spots[upper].above, spots[i].above + 1) }
            }
            self.spots = spots
        }
    }

    private struct Plan {
        let columns: Int
        let rows: Int
        let heights: [CGFloat]
        let low: [CGFloat]
        let offsets: [CGFloat]
        let trays: TrayPlan
        let width: CGFloat
        let height: CGFloat
        let scale: CGFloat

        var score: CGFloat { scale * pow(GraphPathLayout.turnPrice, CGFloat(trays.turns)) }

        init(_ board: Board, _ form: Form, _ detail: Detail, trays: TrayPlan, columns: Int, cards: [CGFloat], pane: CGSize) {
            self.columns = columns
            self.trays = trays
            let rows = (board.main.count + columns - 1) / columns
            self.rows = rows
            heights = (0..<rows).map { cards[($0 * columns)..<min(($0 + 1) * columns, cards.count)].max() ?? 0 }
            var offsets = Array(repeating: CGFloat(0), count: board.trays.count), low = Array(repeating: CGFloat(0), count: rows)
            for i in trays.order {
                let height = { (n: Int) in form.height(board.trays[n], detail) }
                offsets[i] = 28 + (trays.spots[i].under.map { offsets[$0] + height($0) }.max() ?? 0)
                low[trays.spots[i].row] = max(low[trays.spots[i].row], offsets[i] + height(i))
            }
            self.offsets = offsets
            self.low = low
            width = 2 * form.pad + CGFloat(columns) * form.card + CGFloat(columns - 1) * form.gap.lowerBound
            height = 2 * form.pad + heights.reduce(0, +) + low.reduce(0, +) + CGFloat(rows - 1) * form.rowGap
            scale = pane.width > 0 && pane.height > 0 ? min(pane.width / width, pane.height / height, form.most) : 1
        }
    }

    private struct Choice {
        let form: Form
        let plan: Plan
        let detail: Detail
        let least: CGFloat
    }

    private static func choose(_ board: Board, _ pane: CGSize, columns fixed: Int?) -> Choice {
        let counts = fixed.map { [min($0, board.main.count)] } ?? Array(stride(from: board.main.count, to: 0, by: -1))
        let trays = counts.map { TrayPlan(board, columns: $0) }
        func pick(_ form: Form, _ detail: Detail) -> Choice {
            let plain = board.heights(form, detail, text: baseText)
            let grown = board.heights(form, detail, text: leastText / readable)
            let plans = counts.indices.map { i in
                let plan = Plan(board, form, detail, trays: trays[i], columns: counts[i], cards: plain, pane: pane)
                guard detail != .names, plan.scale * baseText < leastText else { return plan }
                return Plan(board, form, detail, trays: trays[i], columns: counts[i], cards: grown, pane: pane)
            }
            var best = plans[0]
            for plan in plans.dropFirst() where plan.score > best.score { best = plan }
            guard detail == .names else { return Choice(form: form, plan: best, detail: detail, least: form.least) }
            let least = board.least(card: form.card)
            if best.scale < least {
                best = plans.filter { pane.width / $0.width >= least }.min { $0.height < $1.height } ?? plans[plans.count - 1]
            }
            return Choice(form: form, plan: best, detail: detail, least: least)
        }
        let full = pick(.full, .all)
        if full.plan.scale >= full.form.least { return full }
        for detail in [Detail.all, .noAlso, .noCounts] {
            let choice = pick(.compact, detail)
            if choice.plan.scale >= readable { return choice }
        }
        return pick(.names(fixed: fixed != nil), .names)
    }
}
