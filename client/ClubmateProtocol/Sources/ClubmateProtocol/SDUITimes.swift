import CoreGraphics
import Foundation
import Observation

public enum SDUITimeShape: String, Sendable {
    case waited, work, limit, pause, unknown, back

    init(_ fields: [String: JSONValue]) {
        self = fields.text("kind") == Self.limit.rawValue ? .limit : fields.text("shape").flatMap(Self.init(rawValue:)) ?? .unknown
    }
}

public struct SDUITimeSegment: Sendable, Equatable {
    public let from: Double
    public let to: Double
    public let shape: SDUITimeShape

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let from = fields["from"]?.numberValue, let to = fields["to"]?.numberValue, to >= from else { return nil }
        self.from = from
        self.to = to
        shape = SDUITimeShape(fields)
    }
}

public struct SDUITimeBar: Sendable, Equatable {
    public let shape: SDUITimeShape
    public private(set) var from: CGFloat
    public private(set) var to: CGFloat

    public static func least(_ shape: SDUITimeShape) -> CGFloat { shape == .limit ? 3 : 1 }

    public static func strip(_ segments: [SDUITimeSegment], width: CGFloat) -> [SDUITimeBar] {
        fitted(segments.map { segment in
            let from = width * segment.from
            return SDUITimeBar(shape: segment.shape, from: from, to: max(width * segment.to, from + least(segment.shape)))
        }, to: width)
    }

    static func fitted(_ bars: [SDUITimeBar], to end: CGFloat) -> [SDUITimeBar] {
        var bars = bars
        var edge = -CGFloat.infinity
        for index in bars.indices {
            bars[index].from = max(bars[index].from, edge)
            bars[index].to = max(bars[index].to, bars[index].from)
            guard bars[index].shape == .limit else { continue }
            bars[index].to = max(bars[index].to, bars[index].from + least(.limit))
            edge = bars[index].to
        }
        edge = end
        for index in bars.indices.reversed() where bars[index].to > edge {
            let from = bars[index].from
            bars[index].to = edge
            bars[index].from = min(from, edge - least(bars[index].shape))
            guard bars[index].from < from else { break }
            edge = bars[index].from
        }
        return bars.filter { $0.to > $0.from }
    }
}

public enum SDUITimeHatch {
    public static let line: CGFloat = 1.3

    public static func lines(in box: CGRect, k: CGFloat = 1) -> [[CGPoint]] {
        let step = 3.6 * k * CGFloat(2).squareRoot()
        return stride(from: box.minX - box.height + step / 2, to: box.maxX, by: step).map { x in
            [CGPoint(x: x - 1, y: box.maxY + 1), CGPoint(x: x + box.height + 1, y: box.minY - 1)]
        }
    }
}

public struct SDUITimeRow: Sendable, Equatable {
    public let shape: SDUITimeShape
    public let label: String
    public let value: String?
    public let detail: String?
    public let bar: Double?
    public let amount: String?
    public let was: String?

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let label = fields["label"]?.stringValue else { return nil }
        shape = SDUITimeShape(fields)
        self.label = label
        self.value = fields.text("value")
        detail = fields.text("detail")
        bar = fields["bar"]?.numberValue
        amount = fields.text("amount")
        was = fields.text("was")
    }

    public var words: String { [label, value, amount, was, detail].compactMap(\.self).joined(separator: SDUIItem.separator) }
}

public struct SDUITimeLine: Sendable, Equatable {
    public let label: String
    public let value: String?
    public let spend: String?
    public let share: String?

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let label = fields["label"]?.stringValue else { return nil }
        self.label = label
        self.value = fields.text("value")
        spend = fields.text("spend")
        share = fields.text("share")
    }

    public var words: String { [label, value, spend.map { "$" + $0 }, share].compactMap(\.self).joined(separator: SDUIItem.separator) }
}

public struct SDUITimeVisit: Sendable, Equatable {
    public let span: String
    public let value: String?
    public let split: String?
    public let spend: String?
    public let share: String?
    public let times: String?
    public let opens: SDUIStepSessions

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let span = fields["span"]?.stringValue else { return nil }
        self.span = span
        self.value = fields.text("value")
        split = fields.text("split")
        spend = fields.text("spend")
        share = fields.text("share")
        times = fields.text("times")
        opens = SDUIStepSessions(fields)
    }
}

public struct SDUIStepLink: Sendable, Equatable {
    public let open: String?
    public let selected: Bool
    public let help: String?

    init(_ fields: [String: JSONValue]) {
        open = fields.text("open")
        selected = fields["selected"]?.boolValue ?? false
        help = fields.text("help")
    }
}

public struct SDUIStepSession: Sendable, Equatable {
    public let label: String
    public let link: SDUIStepLink

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let label = fields["label"]?.stringValue else { return nil }
        self.label = label
        link = SDUIStepLink(fields)
    }
}

public struct SDUIStepSessions: Sendable, Equatable {
    public let link: SDUIStepLink
    public let sessions: [SDUIStepSession]

    init(_ fields: [String: JSONValue]) {
        link = SDUIStepLink(fields)
        sessions = fields["sessions"]?.arrayValue?.compactMap(SDUIStepSession.init) ?? []
    }

    public init(link: SDUIStepLink) {
        self.link = link
        sessions = []
    }

    public var several: Bool { !sessions.isEmpty }
    public var any: Bool { link.open != nil || several }
    public var selected: Bool { link.selected || sessions.contains { $0.link.selected } }
}

public struct SDUIPathVisit: Sendable, Equatable {
    public let row: Int
    public let from: Double
    public let to: Double
    public let parts: [SDUITimeSegment]
    public let back: Bool
    public let title: String
    public let span: String
    public let value: String
    public let split: String?
    public let spend: String?
    public let share: String?
    public let waited: String?

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let row = fields["row"]?.wholeValue, row >= 0, let from = fields["from"]?.numberValue, let to = fields["to"]?.numberValue, to >= from else { return nil }
        self.row = row
        self.from = from
        self.to = to
        parts = fields["parts"]?.arrayValue?.compactMap(SDUITimeSegment.init) ?? []
        back = fields["back"]?.boolValue ?? false
        title = fields["title"]?.stringValue ?? ""
        span = fields["span"]?.stringValue ?? ""
        self.value = fields["value"]?.stringValue ?? ""
        split = fields.text("split")
        spend = fields.text("spend")
        share = fields.text("share")
        waited = fields.text("waited")
    }

    public var breakdown: String? { parts.contains { $0.shape != .unknown } ? split : nil }
    public var detail: String { [span, value, spend == nil ? split : breakdown, spend.map { "$" + $0 }, share].compactMap(\.self).filter { !$0.isEmpty }.joined(separator: SDUIItem.separator) }
    public var lines: [String] { [detail, waited].compactMap(\.self) }
}

public struct SDUIPathCard: Sendable, Equatable, Identifiable {
    public struct Sum: Sendable, Equatable {
        public let row: Int
        public let value: String
        public let detail: String?
        public let spend: String?
        public let share: String?
        public let tail: [SDUITimeLine]
    }

    public struct End: Sendable, Equatable {
        public let row: Int
        public let at: Double
    }

    public let id: String
    public let tag: String
    public let title: String
    public let total: String
    public let detail: String?
    public let activity: String?
    public let lane: Int
    public let lanes: Int
    public let visits: [SDUIPathVisit]
    public let sums: [Sum]
    public let end: End?
    public let note: String?
    public let side: SDUIPathSide?

    init?(_ value: JSONValue, rows: Int) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let tag = fields["tag"]?.stringValue else { return nil }
        self.id = id
        self.tag = tag
        title = fields["title"]?.stringValue ?? ""
        total = fields["total"]?.stringValue ?? ""
        detail = fields.text("detail")
        activity = fields.text("activity")
        lane = max(0, fields["lane"]?.wholeValue ?? 0)
        lanes = max(lane + 1, fields["lanes"]?.wholeValue ?? 1)
        visits = (fields["visits"]?.arrayValue ?? []).compactMap(SDUIPathVisit.init).filter { $0.row < rows }
        sums = (fields["sums"]?.arrayValue ?? []).compactMap { value in
            guard let sum = value.objectValue, let row = sum["row"]?.wholeValue, let text = sum["value"]?.stringValue else { return nil }
            return Sum(row: row, value: text, detail: sum.text("detail"), spend: sum.text("spend"), share: sum.text("share"), tail: sum["tail"]?.arrayValue?.compactMap(SDUITimeLine.init) ?? [])
        }
        end = fields["end"]?.objectValue.flatMap { end in
            guard let row = end["row"]?.wholeValue, row >= 0, row < rows, let at = end["at"]?.numberValue else { return nil }
            return End(row: row, at: at)
        }
        note = fields.text("note")
        side = SDUIPathSide(fields["side"])
    }

    public func columns(in row: Int) -> SDUIRouteColumns? {
        guard let sum = sum(in: row), let spend = sum.spend else { return nil }
        let visits = visits(in: row)
        let texts: [[String?]] = [
            [sum.value] + visits.map(\.value) + sum.tail.map(\.value),
            [spend] + visits.map(\.spend) + sum.tail.map(\.spend),
            [sum.share] + visits.map(\.share) + sum.tail.map(\.share),
        ]
        return SDUIRouteColumns(texts: texts.map { $0.compactMap(\.self) }.filter { !$0.isEmpty })
    }

    public func visits(in row: Int) -> [SDUIPathVisit] { visits.filter { $0.row == row } }
    public func sum(in row: Int) -> Sum? { sums.first { $0.row == row } }
}

public struct SDUIPathSide: Sendable, Equatable {
    public struct Row: Sendable, Equatable {
        public let row: Int
        public let count: String?
        public let bar: Double
        public let value: String
        public let main: Bool
    }

    public let title: String
    public let rows: [Row]

    init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue, let title = fields["title"]?.stringValue else { return nil }
        self.title = title
        rows = (fields["rows"]?.arrayValue ?? []).compactMap { value in
            guard let row = value.objectValue, let index = row["row"]?.wholeValue, index >= 0, let text = row["value"]?.stringValue else { return nil }
            return Row(row: index, count: row.text("count"), bar: row["bar"]?.numberValue ?? 0, value: text, main: row["main"]?.boolValue ?? false)
        }
    }

    public func row(_ index: Int) -> Row? { rows.first { $0.row == index } }
}

public struct SDUIPathLine: Sendable, Equatable, Identifiable {
    public enum Kind: String, Sendable {
        case card, open, total, note
    }

    public let id: String
    public let kind: Kind
    public let tag: String?
    public let title: String
    public let time: String?
    public let waited: String?
    public let shares: [String]
    public let note: String?
    public let bar: Double?
    public let amount: String?
    public let detail: String?
    public let split: String?
    public let activity: String?
    public let early: Bool

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let title = fields["title"]?.stringValue else { return nil }
        self.id = id
        self.title = title
        kind = fields["kind"]?.stringValue.flatMap(Kind.init) ?? .note
        tag = fields.text("tag")
        time = fields.text("time")
        waited = fields.text("waited")
        shares = fields["shares"]?.arrayValue?.compactMap(\.stringValue) ?? []
        note = fields.text("note")
        bar = fields["bar"]?.numberValue
        amount = fields.text("amount")
        detail = fields.text("detail")
        split = fields.text("split")
        activity = fields.text("activity")
        early = fields["early"]?.boolValue ?? false
    }

    public var name: String { [tag, title].compactMap(\.self).joined(separator: " ") }
    public var isCard: Bool { kind == .card || kind == .open }
    public var spoken: String { [name, detail ?? time, split ?? note, amount].compactMap(\.self).joined(separator: SDUIItem.separator) }
}

public struct SDUIPathTable: Sendable, Equatable {
    public let columns: [String]
    public let lines: [SDUIPathLine]
    public let early: String?

    init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue else { return nil }
        columns = fields["columns"]?.arrayValue?.compactMap(\.stringValue) ?? []
        lines = fields["lines"]?.arrayValue?.compactMap(SDUIPathLine.init) ?? []
        early = fields.text("early")
    }

    public func shown(early open: Bool) -> [SDUIPathLine] { open || early == nil ? lines : lines.filter { !$0.early } }
}

public struct SDUIPathSummary: Sendable, Equatable {
    public let title: String
    public let span: String?
    public let note: String?
    public let rows: [SDUITimeRow]
    public let foot: SDUITimeLine?
    public let activity: String?

    init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue, let title = fields["title"]?.stringValue else { return nil }
        self.title = title
        activity = fields.text("activity")
        span = fields.text("span")
        note = fields.text("note")
        rows = fields["rows"]?.arrayValue?.compactMap(SDUITimeRow.init) ?? []
        foot = fields["foot"].flatMap(SDUITimeLine.init)
    }
}

public struct SDUIRouteColumns: Sendable, Equatable {
    public let heads: [String]
    public let texts: [[String]]

    init?(heads: [String], steps: [SDUIRouteStep]) {
        guard !heads.isEmpty else { return nil }
        self.heads = heads
        var texts = heads.map { _ in [String]() }
        for step in steps {
            let rows = [[step.time, step.spend, step.share]] + step.visits.map { [$0.value, $0.spend, $0.share] } + (step.parts + step.tail).map { [$0.value, $0.spend, $0.share] }
            for row in rows {
                for (column, text) in zip(heads.indices, row) {
                    if let text { texts[column].append(text) }
                }
            }
        }
        self.texts = texts.map { Array(Set($0)).sorted() }
    }

    init(texts: [[String]]) {
        heads = texts.map { _ in "" }
        self.texts = texts.map { Array(Set($0)).sorted() }
    }

    public func widths(head: (String) -> CGFloat, text: (String) -> CGFloat) -> [CGFloat] {
        zip(heads, texts).map { max(head($0), $1.map(text).max() ?? 0) }
    }
}

public struct SDUIPathAgents: Sendable, Equatable {
    public struct Row: Sendable, Equatable {
        public let label: String
        public let count: String?
        public let bar: Double
        public let value: String
    }

    public let title: String
    public let line: String?
    public let head: String?
    public let rows: [Row]

    public func note(open: Bool) -> String? { open ? head.map { $0.replacing(title + SDUIItem.separator, with: "", maxReplacements: 1) } : line }

    init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue, let title = fields["title"]?.stringValue else { return nil }
        self.title = title
        line = fields.text("line")
        head = fields.text("head")
        rows = (fields["rows"]?.arrayValue ?? []).compactMap { value in
            guard let row = value.objectValue, let label = row["label"]?.stringValue, let text = row["value"]?.stringValue else { return nil }
            return Row(label: label, count: row.text("count"), bar: row["bar"]?.numberValue ?? 0, value: text)
        }
    }
}

public struct SDUIPathPeriod: Sendable, Equatable {
    public struct Choice: Sendable, Equatable, Identifiable {
        public let id: String
        public let label: String
    }

    public let value: String
    public let options: [Choice]
    public let action: String

    init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue, let picked = fields["value"]?.stringValue, let action = fields["action"]?.stringValue else { return nil }
        self.value = picked
        self.action = action
        options = (fields["options"]?.arrayValue ?? []).compactMap { value in
            guard let option = value.objectValue, let id = option["value"]?.stringValue else { return nil }
            return Choice(id: id, label: option["label"]?.stringValue ?? id)
        }
    }

    public var label: String { options.first { $0.id == value }?.label ?? value }
}

public struct SDUICardPaths: Sendable, Equatable {
    public struct Step: Sendable, Equatable, Identifiable {
        public let id: String
        public let label: String
    }

    public struct Tick: Sendable, Equatable {
        public let at: Double
        public let label: String
        public let main: Bool
    }

    public struct Cut: Sendable, Equatable {
        public let from: Double
        public let to: Double
        public let value: String
        public let span: String?
        public let note: String?

        public var middle: Double { (from + to) / 2 }
    }

    public struct Key: Sendable, Equatable {
        public let shape: SDUITimeShape
        public let label: String
    }

    public let title: String
    public let count: String?
    public let span: String?
    public let steps: [Step]
    public let ticks: [Tick]
    public let cuts: [Cut]
    public let legend: [Key]
    public let cards: [SDUIPathCard]
    public let period: SDUIPathPeriod?
    public let week: String?
    public let summary: SDUIPathSummary?
    public let table: SDUIPathTable?
    public let notes: [String]
    public let repeats: String?
    public let largest: String?
    public let agents: SDUIPathAgents?
    public let caption: SDUITimeLine?
    public let side: SDUIPathSide?
    public let tail: String?

    init(_ props: [String: JSONValue]) {
        title = props["title"]?.stringValue ?? ""
        count = props.text("count")
        span = props.text("span")
        let steps: [Step] = (props["steps"]?.arrayValue ?? []).compactMap { value in
            guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
            return Step(id: id, label: label)
        }
        self.steps = steps
        ticks = (props["ticks"]?.arrayValue ?? []).compactMap { value in
            guard let fields = value.objectValue, let at = fields["at"]?.numberValue, let label = fields["label"]?.stringValue else { return nil }
            return Tick(at: at, label: label, main: fields["main"]?.boolValue ?? false)
        }
        cuts = (props["cuts"]?.arrayValue ?? []).compactMap { value in
            guard let fields = value.objectValue, let from = fields["from"]?.numberValue, let to = fields["to"]?.numberValue, let text = fields["value"]?.stringValue else { return nil }
            return Cut(from: from, to: to, value: text, span: fields.text("span"), note: fields.text("note"))
        }
        legend = (props["legend"]?.arrayValue ?? []).compactMap { value in
            guard let fields = value.objectValue, let label = fields["label"]?.stringValue else { return nil }
            return Key(shape: SDUITimeShape(fields), label: label)
        }
        cards = (props["cards"]?.arrayValue ?? []).compactMap { SDUIPathCard($0, rows: steps.count) }
        period = SDUIPathPeriod(props["period"])
        week = props.text("week")
        summary = SDUIPathSummary(props["summary"])
        table = SDUIPathTable(props["table"])
        notes = props["notes"]?.arrayValue?.compactMap(\.stringValue) ?? []
        repeats = props.text("repeat")
        largest = props.text("largest")
        agents = SDUIPathAgents(props["agents"])
        caption = props["caption"].flatMap(SDUITimeLine.init)
        side = SDUIPathSide(props["side"])
        tail = props.text("tail")
    }
}

public extension SDUINode {
    func timeSegments() -> [SDUITimeSegment] { props["segments"]?.arrayValue?.compactMap(SDUITimeSegment.init) ?? [] }
    func timeRows() -> [SDUITimeRow] { props["rows"]?.arrayValue?.compactMap(SDUITimeRow.init) ?? [] }
    var timeValues: Bool { string("style") == "values" }
    var timeParts: Bool { string("style") == "parts" }
    func timeHeads() -> [String] { props["heads"]?.arrayValue?.compactMap(\.stringValue) ?? [] }
    func timeFoot() -> SDUITimeLine? { props["foot"].flatMap(SDUITimeLine.init) }
    func routeColumns() -> SDUIRouteColumns? { SDUIRouteColumns(heads: props["columns"]?.arrayValue?.compactMap(\.stringValue) ?? [], steps: routeSteps()) }
    func cardPaths() -> SDUICardPaths { SDUICardPaths(props) }

    func routeRows(isOpen: (String) -> Bool) -> [SDUIRouteRow] {
        var rows: [SDUIRouteRow] = []
        let steps = routeSteps()
        var index = 0
        while index < steps.count {
            guard let fold = steps[index].fold else {
                rows.append(.step(steps[index]))
                index += 1
                continue
            }
            let run = steps[index...].prefix { $0.fold == fold }
            let key = "\(id ?? "")/fold/\(steps[index].id)"
            rows.append(.fold(key: key, label: fold))
            if isOpen(key) { rows += run.map(SDUIRouteRow.step) }
            index = run.endIndex
        }
        return rows
    }
}

public enum SDUIRouteRow: Sendable, Equatable, Identifiable {
    case step(SDUIRouteStep)
    case fold(key: String, label: String)

    public var id: String {
        switch self {
        case .step(let step): step.id
        case .fold(let key, _): key
        }
    }

    public var plain: Bool {
        if case .step(let step) = self { return step.plain }
        return false
    }
}

@MainActor @Observable public final class SDUITimeViews {
    public static let shared = SDUITimeViews()
    public static let visitPage = 5
    public static let visitMore = 25

    private var toggled: [String: Bool] = [:]
    private var limits: [String: Int] = [:]
    private var picks: [String: SDUIPathPick] = [:]
    private var days: [String: String] = [:]

    public init() {}

    public func isOpen(_ key: String, default initial: Bool = false) -> Bool { toggled[key] ?? initial }
    public func open(_ key: String) { toggled[key] = true }
    public func toggle(_ key: String, default initial: Bool = false) { toggled[key] = !isOpen(key, default: initial) }

    public func limit(_ key: String) -> Int { limits[key] ?? Self.visitPage }
    public func showMore(_ key: String) { limits[key] = limit(key) + Self.visitMore }

    public func pick(_ id: String, in paths: SDUICardPaths) -> SDUIPathPick? {
        picks[id].flatMap { paths.visit($0) == nil ? nil : $0 }
    }

    public func setPick(_ id: String, _ pick: SDUIPathPick?) { picks[id] = pick }

    public func day(_ id: String) -> String? { days[id] }
    public func setDay(_ id: String, _ day: String?) { days[id] = day }
}

extension [String: JSONValue] {
    func text(_ key: String) -> String? { self[key]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
}

private extension JSONValue {
    var wholeValue: Int? { numberValue.flatMap { Int(exactly: $0) } }
}
