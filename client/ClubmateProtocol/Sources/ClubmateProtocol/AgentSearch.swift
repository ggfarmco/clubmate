import Foundation

/// The list of sessions is short, so the Mac that holds the sessions does the search.
public struct AgentSearch: Equatable {
    public var query = ""
    public var results: [JSONValue]?
    public init() {}

    public static func request(_ query: String) -> JSONValue { .object(["query": .string(query)]) }

    public func resultsTree() -> SDUINode? {
        guard let results else { return nil }
        let items = results.compactMap { result -> JSONValue? in
            guard let session = result["session"]?.stringValue, !session.isEmpty else { return nil }
            let title = result["title"]?.stringValue ?? ""
            let hit = result["hits"]?.arrayValue?.first?["snippet"] ?? result["worktree"] ?? .string("")
            return .object(["id": .string(session), "label": .string(title.isEmpty ? "New session" : title), "detail": hit])
        }
        if items.isEmpty { return SDUINode(type: "text", props: ["text": .string("No matching sessions")]) }
        return SDUINode(type: "tree", id: "searchResults", props: ["items": .array(items)])
    }
}
