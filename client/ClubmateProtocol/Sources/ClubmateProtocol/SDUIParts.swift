import Foundation

public struct SDUIPartAct: Sendable, Equatable, Identifiable {
    public let id: String
    public let label: String
    public let confirm: String?
    public let message: String?
    public let variant: String?
    public let icon: String?
    public let key: String?

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        self.id = id
        self.label = label
        confirm = fields.text("confirm")
        message = fields.text("message")
        variant = fields.text("variant")
        icon = fields.text("icon")
        key = fields.text("key")
    }

    public var confirmTitle: String { label.hasSuffix("…") ? String(label.dropLast()) : label }
}

public struct SDUIPartRow: Sendable, Equatable, Identifiable {
    public enum Kind: String, Sendable {
        case part, finished, left
    }

    public enum Tone: String, Sendable {
        case done, work, wait, ask, bad, stop, drop, agree, remarks, against, queue, missing

        public var symbol: String {
            switch self {
            case .done: "checkmark.circle.fill"
            case .work: "play.circle"
            case .wait: "circle"
            case .ask: "questionmark.bubble"
            case .bad: "exclamationmark.triangle"
            case .stop: "stop.circle"
            case .drop: "minus.circle"
            case .agree: "checkmark"
            case .remarks: "text.bubble"
            case .against: "xmark.circle.fill"
            case .queue: "clock"
            case .missing: "circle.dashed"
            }
        }
    }

    public let id: String
    public let kind: Kind
    public let number: String?
    public let title: String
    public let state: String?
    public let tone: Tone
    public let planned: String?
    public let written: String?
    public let from: String?
    public let detail: String?
    public let cut: Int?
    public let change: String?
    public let way: String?
    public let over: Bool
    public let opened: Bool
    public let acts: [SDUIPartAct]
    public let rows: [SDUIPartRow]

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue else { return nil }
        self.id = id
        kind = fields.text("kind").flatMap(Kind.init) ?? .part
        number = fields.text("number")
        title = fields["title"]?.stringValue ?? ""
        state = fields.text("state")
        tone = fields.text("tone").flatMap(Tone.init) ?? .wait
        planned = fields.text("planned")
        written = fields.text("written")
        from = fields.text("from")
        detail = fields.text("detail")
        cut = fields["cut"]?.numberValue.flatMap { $0 >= 1 ? Int($0) : nil }
        change = fields.text("change")
        way = fields.text("way")
        over = fields["over"]?.boolValue ?? false
        opened = fields["opened"]?.boolValue ?? false
        acts = fields["acts"]?.arrayValue?.compactMap(SDUIPartAct.init) ?? []
        rows = fields["rows"]?.arrayValue?.compactMap(SDUIPartRow.init) ?? []
    }

    public var spoke: Bool { tone == .agree || tone == .remarks || tone == .against }

    public var asksForYou: Bool { tone == .ask || tone == .bad }

    public var paragraphs: [String] {
        let all = detail?.split(separator: "\n").map(String.init) ?? []
        return cut == nil || all.isEmpty ? all : [all.joined(separator: " ")]
    }

    public var spoken: String {
        ([[number, title].compactMap(\.self).joined(separator: " "), state, planned.map { "planned \($0) lines" }, written.map { "written \($0)" }, detail, change.map { "change: \($0)" }, way])
            .compactMap(\.self).joined(separator: ", ")
    }
}

public struct SDUIPartRail: Sendable, Equatable {
    public let row: SDUIPartRow
    public var lane = 0
    public var up: Set<Int> = []
    public var down: Set<Int> = []
    public var elbow: Int?
    public var lanes = 0

    static func rails(_ rows: [SDUIPartRow]) -> [SDUIPartRail] {
        var index: [String: Int] = [:]
        var parents: [Int?] = []
        var children = [Int](repeating: 0, count: rows.count)
        for (at, row) in rows.enumerated() {
            let parent = row.from.flatMap { index[$0] }
            parents.append(parent)
            if let parent { children[parent] += 1 }
            index[row.id] = at
        }
        var rails = rows.map { SDUIPartRail(row: $0) }
        for (at, parent) in parents.enumerated() {
            guard let parent else { continue }
            let lane = rails[parent].lane
            rails[at].lane = children[parent] == 1 ? lane : min(lane + 1, 3)
            rails[parent].down.insert(lane)
            for between in (parent + 1) ..< at {
                rails[between].up.insert(lane)
                rails[between].down.insert(lane)
            }
            rails[at].up.insert(lane)
            if rails[at].lane != lane { rails[at].elbow = lane }
        }
        let widest = rails.map(\.lane).max() ?? 0
        for at in rails.indices { rails[at].lanes = widest }
        return rails
    }
}

public enum SDUIPartLine: Sendable, Equatable, Identifiable {
    case row(SDUIPartRail, nested: Bool)
    case foot(String)

    public var id: String {
        switch self {
        case .row(let rail, _): rail.row.id
        case .foot: "foot"
        }
    }

    public var rail: SDUIPartRail? {
        guard case .row(let rail, _) = self else { return nil }
        return rail
    }
}

public struct SDUIParts: Sendable, Equatable {
    public let title: String
    public let summary: String?
    public let note: String?
    public let foot: String?
    public let selected: String?
    public let open: String?
    public let act: String?
    public let columns: [String]
    public let folded: Bool
    public let stateRight: Bool
    public let acts: [SDUIPartAct]
    public let rows: [SDUIPartRow]

    public func head(_ column: Int) -> String { columns.indices.contains(column) ? columns[column] : "" }

    public var narrowHead: String { columns.count > 2 ? head(2) : head(columns.count > 1 && !head(1).isEmpty ? 1 : 0) }

    public var plannedWord: String? { head(3).isEmpty ? nil : head(3) }

    public var lines: [SDUIPartLine] {
        var lines: [SDUIPartLine] = []
        var footed = false
        for rail in SDUIPartRail.rails(rows) {
            lines.append(.row(rail, nested: false))
            guard rail.row.opened else { continue }
            lines += SDUIPartRail.rails(rail.row.rows).map { .row($0, nested: true) }
            if let foot { lines.append(.foot(foot)) }
            footed = true
        }
        if !footed, let foot { lines.append(.foot(foot)) }
        return lines
    }

    public func actValue(row: String, act: String) -> JSONValue {
        .object(["part": .string(row), "act": .string(act)])
    }
}

extension SDUINode {
    public func parts() -> SDUIParts {
        let text = props.text
        return SDUIParts(
            title: text("title") ?? "",
            summary: text("summary"),
            note: text("note"),
            foot: text("foot"),
            selected: text("selected"),
            open: text("open"),
            act: text("act"),
            columns: props["columns"]?.arrayValue?.map { $0.stringValue ?? "" } ?? [],
            folded: props["folded"]?.boolValue ?? false,
            stateRight: props["stateRight"]?.boolValue ?? false,
            acts: props["acts"]?.arrayValue?.compactMap(SDUIPartAct.init) ?? [],
            rows: props["rows"]?.arrayValue?.compactMap(SDUIPartRow.init) ?? []
        )
    }
}
