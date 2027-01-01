import Foundation

public struct SDUIStage: Sendable, Equatable, Identifiable {
    public enum State: String, Sendable {
        case passed
        case skipped
        case now
        case ahead
    }

    public let id: String
    public let title: String
    public let state: State
    public let round: Int?

    public init(id: String, title: String, state: State, round: Int? = nil) {
        self.id = id
        self.title = title
        self.state = state
        self.round = round
    }

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let title = fields["title"]?.stringValue else { return nil }
        self.init(
            id: id,
            title: title,
            state: fields["state"]?.stringValue.flatMap(State.init(rawValue:)) ?? .ahead,
            round: fields["round"]?.numberValue.flatMap { Int(exactly: $0) }.flatMap { $0 > 1 ? $0 : nil }
        )
    }

    public var roundWords: String? { round.map { "Round \($0)" } }

    public var spoken: String {
        let word = switch state {
        case .passed: "passed"
        case .skipped: "skipped"
        case .now: "now"
        case .ahead: "ahead"
        }
        return [title, word, roundWords].compactMap(\.self).joined(separator: ", ")
    }

    /// The fewest rows that hold the stages when one row has room for `fit`, split evenly.
    public static func rows(_ stages: [SDUIStage], fit: Int) -> [[SDUIStage]] {
        guard !stages.isEmpty else { return [] }
        let count = (stages.count + max(1, fit) - 1) / max(1, fit)
        let size = (stages.count + count - 1) / count
        return stride(from: 0, to: stages.count, by: size).map { Array(stages[$0 ..< min($0 + size, stages.count)]) }
    }
}

public struct SDUIFileRow: Sendable, Equatable, Identifiable {
    public let id: String
    public let name: String
    public let folder: String?
    public let status: String?
    public let help: String?
    public let added: Int
    public let removed: Int

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let name = fields["name"]?.stringValue else { return nil }
        let filled = { (key: String) in fields[key]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
        self.id = id
        self.name = name
        folder = filled("folder")
        status = filled("status")
        help = filled("help")
        added = fields["added"]?.numberValue.map(Int.init) ?? 0
        removed = fields["removed"]?.numberValue.map(Int.init) ?? 0
    }

    public var spoken: String {
        [name, folder, status, "\(added) added, \(removed) removed"].compactMap(\.self).joined(separator: ", ")
    }
}

public struct SDUIFileList: Sendable, Equatable {
    public let title: String?
    public let files: Int
    public let added: Int
    public let removed: Int
    public let rows: [SDUIFileRow]
    public let more: Int
    public let moreAction: String?
    public let rest: Int
    public let action: String?

    public var count: String { files == 1 ? "1 file" : "\(files) files" }
    public var spoken: String { "\(count), \(added) added, \(removed) removed" }
    public var showMore: String { "Show \(more) more files" }
    public var notListed: String { "\(rest) more files are not listed" }
}

extension SDUINode {
    public func stages() -> [SDUIStage] {
        props["items"]?.arrayValue?.compactMap(SDUIStage.init) ?? []
    }

    public func fileList() -> SDUIFileList {
        let number = { (key: String) in props[key]?.numberValue.map(Int.init) ?? 0 }
        return SDUIFileList(
            title: string("title"),
            files: number("files"),
            added: number("added"),
            removed: number("removed"),
            rows: props["rows"]?.arrayValue?.compactMap(SDUIFileRow.init) ?? [],
            more: number("more"),
            moreAction: string("moreAction"),
            rest: number("rest"),
            action: string("action")
        )
    }
}
