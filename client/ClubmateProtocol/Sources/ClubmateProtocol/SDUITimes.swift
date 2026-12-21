import Foundation
import Observation

public enum SDUITimeShape: String, Sendable {
    case waited, work, pause, unknown, back

    init(_ value: JSONValue?) {
        self = value?.stringValue.flatMap(Self.init(rawValue:)) ?? .unknown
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
        shape = SDUITimeShape(fields["shape"])
    }
}

public struct SDUITimeRow: Sendable, Equatable {
    public let shape: SDUITimeShape
    public let label: String
    public let value: String?
    public let detail: String?

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let label = fields["label"]?.stringValue else { return nil }
        shape = SDUITimeShape(fields["shape"])
        self.label = label
        self.value = fields.text("value")
        detail = fields.text("detail")
    }
}

public struct SDUITimeLine: Sendable, Equatable {
    public let label: String
    public let value: String?

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let label = fields["label"]?.stringValue else { return nil }
        self.label = label
        self.value = fields.text("value")
    }
}

public struct SDUITimeVisit: Sendable, Equatable {
    public let span: String
    public let value: String?
    public let split: String?

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let span = fields["span"]?.stringValue else { return nil }
        self.span = span
        self.value = fields.text("value")
        split = fields.text("split")
    }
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
    }

    public var breakdown: String? { parts.contains { $0.shape != .unknown } ? split : nil }
    public var detail: String { [span, value, split].compactMap(\.self).filter { !$0.isEmpty }.joined(separator: SDUIItem.separator) }
}

public struct SDUIPathCard: Sendable, Equatable, Identifiable {
    public struct Sum: Sendable, Equatable {
        public let row: Int
        public let value: String
        public let detail: String?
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
            return Sum(row: row, value: text, detail: sum.text("detail"))
        }
        end = fields["end"]?.objectValue.flatMap { end in
            guard let row = end["row"]?.wholeValue, row >= 0, row < rows, let at = end["at"]?.numberValue else { return nil }
            return End(row: row, at: at)
        }
    }

    public func visits(in row: Int) -> [SDUIPathVisit] { visits.filter { $0.row == row } }
    public func sum(in row: Int) -> Sum? { sums.first { $0.row == row } }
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
            return Key(shape: SDUITimeShape(fields["shape"]), label: label)
        }
        cards = (props["cards"]?.arrayValue ?? []).compactMap { SDUIPathCard($0, rows: steps.count) }
    }
}

public extension SDUINode {
    func timeSegments() -> [SDUITimeSegment] { props["segments"]?.arrayValue?.compactMap(SDUITimeSegment.init) ?? [] }
    func timeRows() -> [SDUITimeRow] { props["rows"]?.arrayValue?.compactMap(SDUITimeRow.init) ?? [] }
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
}

@MainActor @Observable public final class SDUITimeViews {
    public static let shared = SDUITimeViews()
    public static let visitPage = 5
    public static let visitMore = 25

    private var toggled: [String: Bool] = [:]
    private var limits: [String: Int] = [:]
    private var picks: [String: SDUIPathPick] = [:]

    public init() {}

    public func isOpen(_ key: String, default initial: Bool = false) -> Bool { toggled[key] ?? initial }
    public func toggle(_ key: String, default initial: Bool = false) { toggled[key] = !isOpen(key, default: initial) }

    public func limit(_ key: String) -> Int { limits[key] ?? Self.visitPage }
    public func showMore(_ key: String) { limits[key] = limit(key) + Self.visitMore }

    public func pick(_ id: String, in paths: SDUICardPaths) -> SDUIPathPick? {
        picks[id].flatMap { paths.visit($0) == nil ? nil : $0 }
    }

    public func setPick(_ id: String, _ pick: SDUIPathPick?) { picks[id] = pick }
}

extension [String: JSONValue] {
    func text(_ key: String) -> String? { self[key]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
}

private extension JSONValue {
    var wholeValue: Int? { numberValue.flatMap { Int(exactly: $0) } }
}
