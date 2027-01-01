import Foundation

import ClubmateProtocol

struct ScreenCopy {
    private static let version: Double = 1

    var tree: ScreenTree
    var marks = Fingerprints()
    /// The build of the core that wrote the words on this page.
    var build: String?

    init(reset: JSONValue, marks: ScreenMarks?) throws {
        tree = try ScreenTree(reset: reset)
        self.marks.learn(marks)
    }

    init(body: JSONValue) throws {
        guard body["v"]?.numberValue == Self.version, let screen = body["screen"] else { throw PatchProblem("a stored screen of another version") }
        tree = try ScreenTree(reset: screen)
        build = body["build"]?.stringValue
        marks.parts = Self.texts(body["parts"])
        marks.rows = (body["rows"]?.objectValue ?? [:]).mapValues(Self.texts)
        for (id, edge) in body["edges"]?.objectValue ?? [:] {
            guard let list = tree.nodes[id] else { continue }
            list.start = edge["start"]?.boolValue ?? false
            list.end = edge["end"]?.boolValue ?? false
        }
        for (list, ids) in body["fetch"]?.objectValue ?? [:] {
            for id in ids.arrayValue?.compactMap(\.stringValue) ?? [] {
                tree.want(list, id)
                if let row = tree.nodes[id], row.type == "text", row.props.isEmpty { row.missing = true }
            }
        }
    }

    private static func texts(_ value: JSONValue?) -> [String: String] {
        (value?.objectValue ?? [:]).compactMapValues(\.stringValue)
    }

    var body: JSONValue {
        var screen: [String: JSONValue] = ["tree": tree.root?.json ?? .null]
        screen["state"] = tree.state
        screen["meta"] = tree.meta
        var edges: [String: JSONValue] = [:]
        for (id, node) in tree.nodes where node.isTranscript { edges[id] = .object(["start": .bool(node.start), "end": .bool(node.end)]) }
        var body: [String: JSONValue] = [
            "v": .number(Self.version), "screen": .object(screen), "edges": .object(edges),
            "parts": .object(marks.parts.mapValues(JSONValue.string)),
            "rows": .object(marks.rows.mapValues { .object($0.mapValues(JSONValue.string)) }),
            "fetch": .object(tree.fetch.mapValues { .array($0.map(JSONValue.string)) }),
        ]
        body["build"] = build.map(JSONValue.string)
        return .object(body)
    }

    static let gone = JSONValue.object(["v": .number(version), "gone": .bool(true)])

    init(_ opened: ScreenOpened, over held: ScreenCopy?, build: String) throws {
        if let reset = opened.reset {
            try self.init(reset: reset, marks: opened.marks)
        } else if let held {
            self = held
            try apply(opened.ops ?? [], opened.marks)
        } else {
            throw PatchProblem("a patch for a screen that is not here")
        }
        self.build = build
    }

    var have: ScreenHave? { marks.have(tree) }

    mutating func apply(_ ops: [ScreenOp], _ marks: ScreenMarks?) throws {
        try tree.apply(ops)
        self.marks.learn(marks)
        prune()
    }

    mutating func prune() {
        tree.pruneFetch()
        marks.prune(tree)
    }
}

public enum ScreenFold {
    public static let fold: FrameFold = { stored, frames in
        var out = stored
        var copy = try ScreenCopy(body: stored.body)
        for frame in frames {
            guard frame.epoch == out.epoch, frame.base == out.rev else { throw PatchProblem("the frames do not follow the stored screen") }
            try copy.apply(frame.ops, frame.marks)
            out.rev = frame.rev
        }
        out.body = copy.body
        return out
    }
}
