import CoreGraphics
import Foundation

public struct SDUITimeDays: Sendable, Equatable {
    public struct Span: Sendable, Equatable {
        public let from: Double
        public let to: Double

        init?(_ value: JSONValue) {
            guard let fields = value.objectValue, let from = fields["from"]?.numberValue, let to = fields["to"]?.numberValue, to >= from else { return nil }
            self.from = from
            self.to = to
        }
    }

    public struct Day: Sendable, Equatable {
        public let label: String
        public let long: String?
        public let main: Bool
        public let title: String
        public let work: String
        public let stopped: String
        public let workSpans: [Span]
        public let stopSpans: [Span]

        init?(_ value: JSONValue) {
            guard let fields = value.objectValue, let label = fields["label"]?.stringValue, let title = fields["title"]?.stringValue else { return nil }
            self.label = label
            self.title = title
            long = fields.text("long")
            main = fields["main"]?.boolValue ?? false
            work = fields["work"]?.stringValue ?? ""
            stopped = fields["stopped"]?.stringValue ?? ""
            workSpans = fields["workSpans"]?.arrayValue?.compactMap(Span.init) ?? []
            stopSpans = fields["stopSpans"]?.arrayValue?.compactMap(Span.init) ?? []
        }
    }

    public struct Stop: Sendable, Equatable, Identifiable {
        public struct Member: Sendable, Equatable {
            public let id: String
            public let title: String
            public let detail: String?
            public let gone: Bool
        }

        public let id: String
        public let title: String
        public let value: String
        public let lines: [String]
        public let expanded: Bool
        public let note: String?
        public let facts: [SDUITimeLine]
        public let members: [Member]

        init?(_ value: JSONValue) {
            guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let title = fields["title"]?.stringValue else { return nil }
            self.id = id
            self.title = title
            self.value = fields["value"]?.stringValue ?? ""
            lines = fields["lines"]?.arrayValue?.compactMap(\.stringValue) ?? []
            expanded = fields["expanded"]?.boolValue ?? false
            note = fields.text("note")
            facts = fields["facts"]?.arrayValue?.compactMap(SDUITimeLine.init) ?? []
            members = (fields["members"]?.arrayValue ?? []).compactMap { value in
                guard let member = value.objectValue, let id = member["id"]?.stringValue, let title = member["title"]?.stringValue else { return nil }
                return Member(id: id, title: title, detail: member.text("detail"), gone: member["gone"]?.boolValue ?? false)
            }
        }
    }

    public struct More: Sendable, Equatable {
        public let id: String
        public let label: String
        public let expanded: Bool

        init?(_ value: JSONValue?) {
            guard let fields = value?.objectValue, let id = fields["id"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
            self.id = id
            self.label = label
            expanded = fields["expanded"]?.boolValue ?? false
        }
    }

    public let title: String
    public let lines: [String]
    public let hints: [String]
    public let month: String?
    public let workLabel: String
    public let stopLabel: String
    public let days: [Day]
    public let stops: [Stop]
    public let more: More?
    public let open: String?

    init(_ props: [String: JSONValue]) {
        title = props["title"]?.stringValue ?? ""
        lines = props["lines"]?.arrayValue?.compactMap(\.stringValue) ?? []
        hints = props["hints"]?.arrayValue?.compactMap(\.stringValue) ?? []
        month = props.text("month")
        workLabel = props["workLabel"]?.stringValue ?? ""
        stopLabel = props["stopLabel"]?.stringValue ?? ""
        days = props["days"]?.arrayValue?.compactMap(Day.init) ?? []
        stops = props["stops"]?.arrayValue?.compactMap(Stop.init) ?? []
        more = More(props["more"])
        open = props.text("open")
    }

    public func index(of picked: String?) -> Int? {
        days.firstIndex { $0.title == picked } ?? days.lastIndex { !$0.stopSpans.isEmpty } ?? days.indices.last
    }

    public func moved(_ picked: String?, by delta: Int) -> String? {
        index(of: picked).map { days[min(max($0 + delta, 0), days.count - 1)].title }
    }

    public func spoken(_ index: Int?) -> String {
        guard let index, days.indices.contains(index) else { return "" }
        let day = days[index]
        return "\(day.title), \(workLabel) \(day.work), \(stopLabel) \(day.stopped)"
    }
}

public extension SDUINode {
    func timeDays() -> SDUITimeDays { SDUITimeDays(props) }
}

public struct SDUITimeDaysPlot {
    public struct Bar: Sendable, Equatable {
        public let shape: SDUITimeShape
        public let frame: CGRect
    }

    public struct Label: Sendable, Equatable {
        public let day: Int
        public let text: String
        public let x: CGFloat
    }

    public static let axis = ["00:00", "12:00", "24:00"]
    private static let steps = [2, 5, 10]

    public let days: [SDUITimeDays.Day]
    public let width: CGFloat
    public let height: CGFloat
    public let lane: CGFloat
    public let gap: CGFloat
    public let k: CGFloat

    public init(days: [SDUITimeDays.Day], width: CGFloat, height: CGFloat, lane: CGFloat, gap: CGFloat, k: CGFloat = 1) {
        self.days = days
        self.width = width
        self.height = height
        self.lane = lane
        self.gap = gap
        self.k = k
    }

    public var column: CGFloat { width / CGFloat(max(days.count, 1)) }

    public func day(at x: CGFloat) -> Int? {
        let index = Int((x / column).rounded(.down))
        return width > 0 && days.indices.contains(index) ? index : nil
    }

    public func bars() -> [Bar] {
        let wide = min(column * lane, 22 * k)
        return days.enumerated().flatMap { index, day in
            let left = column * (CGFloat(index) + 0.5) - wide - gap / 2
            return day.workSpans.map { bar(.work, $0, x: left, width: wide) } + joined(day.stopSpans.map { bar(.limit, $0, x: left + wide + gap, width: wide) })
        }
    }

    private func joined(_ bars: [Bar]) -> [Bar] {
        bars.sorted { $0.frame.minY < $1.frame.minY }.reduce(into: []) { out, bar in
            guard let last = out.last, last.frame.intersects(bar.frame) else { return out.append(bar) }
            out[out.count - 1] = Bar(shape: bar.shape, frame: last.frame.union(bar.frame))
        }
    }

    private func bar(_ shape: SDUITimeShape, _ span: SDUITimeDays.Span, x: CGFloat, width: CGFloat) -> Bar {
        let from = CGFloat(min(max(span.from, 0), 1)), to = CGFloat(min(max(span.to, 0), 1))
        let tall = max((to - from) * height, SDUITimeBar.least(shape))
        return Bar(shape: shape, frame: CGRect(x: x, y: min(from * height, height - tall), width: width, height: tall))
    }

    public func long(width measure: (String) -> CGFloat) -> Bool {
        !days.isEmpty && days.allSatisfy { day in day.long.map { measure($0) + 4 * k <= column } ?? false }
    }

    public func labels(width measure: (String) -> CGFloat) -> [Label] {
        if long(width: measure) { return days.enumerated().map { label($0, $1.long ?? $1.label, measure) } }
        let room = days.filter { !$0.main }.map { measure($0.label) }.max() ?? 0
        let step = column >= room + 8 * k ? 1 : Self.steps.first { CGFloat($0) * column >= max(room + 8 * k, 40 * k) } ?? 10
        let main = days.indices.filter { days[$0].main }.map { label($0, days[$0].label, measure) }
        let rest = days.indices.compactMap { index -> Label? in
            let day = days[index]
            guard !day.main, step == 1 || Int(day.label).map({ $0 % step == 0 }) == true else { return nil }
            let next = label(index, day.label, measure)
            return main.contains { abs($0.x - next.x) < (measure($0.text) + measure(next.text)) / 2 + 3 * k } ? nil : next
        }
        return (main + rest).sorted { $0.day < $1.day }
    }

    private func label(_ index: Int, _ text: String, _ measure: (String) -> CGFloat) -> Label {
        Label(day: index, text: text, x: min(column * (CGFloat(index) + 0.5), width - measure(text) / 2))
    }
}
