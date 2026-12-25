import Foundation

public struct SDUIStepRef: Sendable, Equatable {
    public let id: String?
    public let label: String?
    public let note: String?
    public let detail: String?

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue else { return nil }
        id = fields.text("id")
        label = fields.text("label")
        note = fields.text("note")
        detail = fields.text("detail")
        if id == nil, label == nil { return nil }
    }
}

public struct SDUIStepGroup: Sendable, Equatable {
    public enum Kind: String, Sendable, CaseIterable {
        case next, back, from, returns

        public var out: Bool { self == .next || self == .back }
        public var dashed: Bool { self == .back || self == .returns }
    }

    public let kind: Kind?
    public let vacant: Bool
    public let title: String
    public let note: String?
    public let steps: [SDUIStepRef]

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let title = fields.text("title") else { return nil }
        self.title = title
        kind = fields.text("kind").flatMap(Kind.init)
        vacant = fields.text("kind") == "vacant"
        note = fields.text("note")
        steps = fields["steps"]?.arrayValue?.compactMap(SDUIStepRef.init) ?? []
    }
}

public struct SDUIStepPick: Sendable, Equatable {
    public let who: String
    public let lines: [String]
    public let open: String?
    public let groups: [SDUIStepGroup]

    init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue else { return nil }
        who = fields.text("who") ?? ""
        lines = fields["lines"]?.arrayValue?.compactMap(\.stringValue) ?? []
        open = fields.text("open")
        groups = fields["groups"]?.arrayValue?.compactMap(SDUIStepGroup.init) ?? []
    }

    public var moves: [(kind: SDUIStepGroup.Kind, step: SDUIStepRef)] {
        groups.flatMap { group in group.kind.map { kind in group.steps.map { (kind, $0) } } ?? [] }
    }
}

public struct SDUIStepTray: Sendable, Equatable {
    public let steps: [String]
    public let from: String?
    public let to: String?
    public let also: String?
    public let title: String?
    public let note: String?

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let steps = fields["steps"]?.arrayValue?.compactMap(\.stringValue), !steps.isEmpty else { return nil }
        self.steps = steps
        from = fields.text("from")
        to = fields.text("to")
        also = fields.text("also")
        title = fields.text("title")
        note = fields.text("note")
    }
}

public struct SDUIStepMarks: Sendable, Equatable {
    public let no: Int?
    public let short: String?
    public let vacant: Bool
    public let decides: String?
    public let also: String?
    public let counts: String?
    public let pick: SDUIStepPick?

    public init(_ value: JSONValue? = nil) {
        let fields = value?.objectValue ?? [:]
        no = fields["no"]?.numberValue.flatMap { Int(exactly: $0) }.flatMap { $0 > 0 ? $0 : nil }
        short = fields.text("short")
        vacant = fields["vacant"]?.boolValue ?? false
        decides = fields.text("decides")
        also = fields.text("also")
        counts = fields.text("counts")
        pick = SDUIStepPick(fields["pick"])
    }

    public var isEmpty: Bool { no == nil && short == nil && decides == nil && also == nil && counts == nil && pick == nil }
}

public enum SDUIRoutePlanRow: Sendable, Equatable, Identifiable {
    case step(SDUIRouteStep)
    case tray(SDUIStepTray, [SDUIRouteStep])

    public var id: String {
        switch self {
        case .step(let step): step.id
        case .tray(let tray, _): "tray/" + (tray.steps.first ?? "")
        }
    }
}

public struct SDUIGraphPath: Sendable, Equatable {
    public let main: [String]
    public let trays: [SDUIStepTray]

    public init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue, let main = fields["main"]?.arrayValue?.compactMap(\.stringValue), !main.isEmpty else { return nil }
        self.main = main
        trays = fields["trays"]?.arrayValue?.compactMap(SDUIStepTray.init) ?? []
    }
}

public struct SDUIHeaderPick: Sendable, Equatable {
    public let node: String
    public let hints: String
    public let entries: [SDUIKeyEntry]
    public let keys: String?
    public let keysShort: String?

    init?(_ value: JSONValue?) {
        guard let fields = value?.objectValue, let node = fields.text("node") else { return nil }
        self.node = node
        keys = fields.text("keys")
        hints = fields.text("hints") ?? keys ?? ""
        entries = fields["entries"]?.arrayValue?.compactMap(SDUIKeyEntry.init) ?? []
        keysShort = fields.text("keysShort")
    }
}

extension SDUINode {
    public var headerPick: SDUIHeaderPick? { SDUIHeaderPick(props["pick"]) }

    public func stepGroups(_ key: String) -> [SDUIStepGroup] {
        props[key]?.arrayValue?.compactMap(SDUIStepGroup.init) ?? []
    }

    public func stepTrays() -> [SDUIStepTray] {
        props["trays"]?.arrayValue?.compactMap(SDUIStepTray.init) ?? []
    }

    public func routePlan() -> [SDUIRoutePlanRow]? {
        let steps = routeSteps(), trays = stepTrays()
        guard !trays.isEmpty || steps.contains(where: { !$0.marks.isEmpty }) else { return nil }
        let beside = Set(trays.flatMap(\.steps))
        let byID = Dictionary(steps.map { ($0.id, $0) }) { first, _ in first }
        let path = steps.filter { !beside.contains($0.id) }
        var under: [String: [SDUIRoutePlanRow]] = [:]
        for tray in trays {
            let at = [tray.from, tray.to].compactMap(\.self).first { id in path.contains { $0.id == id } } ?? path.last?.id ?? ""
            under[at, default: []].append(.tray(tray, tray.steps.compactMap { byID[$0] }))
        }
        return path.flatMap { [.step($0)] + (under[$0.id] ?? []) } + (under[""] ?? [])
    }
}
