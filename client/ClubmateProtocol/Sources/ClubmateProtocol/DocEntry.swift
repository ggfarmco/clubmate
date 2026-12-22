import Foundation

public struct DocEntry: Decodable, Equatable, Sendable, Identifiable {
    public let path: String
    public let rel: String
    public let kind: String
    public let modified: Date?
    public let agent: Bool

    public var id: String { path }

    public var isArtifact: Bool {
        kind == "artifact"
    }

    public var name: String {
        URL(filePath: rel).lastPathComponent
    }

    public var folder: String? {
        let parent = (rel as NSString).deletingLastPathComponent
        return parent.isEmpty ? nil : parent
    }

    public init(path: String, rel: String, kind: String, modified: Date?, agent: Bool) {
        self.path = path
        self.rel = rel
        self.kind = kind
        self.modified = modified
        self.agent = agent
    }

    private enum CodingKeys: String, CodingKey {
        case path, rel, kind, modified, agent
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decode(String.self, forKey: .path)
        rel = try c.decodeIfPresent(String.self, forKey: .rel) ?? path
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? "markdown"
        modified = (try? c.decodeIfPresent(String.self, forKey: .modified)).flatMap { $0.flatMap(Date.parseRFC3339) }
        agent = try c.decodeIfPresent(Bool.self, forKey: .agent) ?? false
    }
}
