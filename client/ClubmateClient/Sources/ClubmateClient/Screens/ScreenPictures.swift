import Foundation
import Observation

import ClubmateProtocol

@MainActor
@Observable
public final class ScreenPictures {
    private var loaded: [String: String] = [:]

    public init() {}

    public var count: Int { loaded.count }

    public func fill(_ tree: SDUINode) -> SDUINode {
        guard !loaded.isEmpty else { return tree }
        return tree.replacingFirst("document") { document in
            guard let html = document.string("html") else { return document }
            let found = Self.blobs(in: html).filter { loaded[$0] != nil }
            guard !found.isEmpty else { return document }
            var document = document
            document.props["html"] = .string(found.reduce(html) { $0.replacingOccurrences(of: $1, with: loaded[$1] ?? $1) })
            document.props["rev"] = .number((document.props["rev"]?.numberValue ?? 0) + Double(found.count) * 1e9)
            return document
        }
    }

    public func load(for model: ScreenModel, from client: ClientWorkspace, warn: (String) -> Void) async {
        guard model.status == .live, let html = model.tree?.firstNode(type: "document")?.string("html") else { return }
        var new: [String: String] = [:]
        for blob in Self.blobs(in: html) where loaded[blob] == nil {
            do {
                let (data, type) = try await client.blob(blob, of: model.ref)
                new[blob] = "data:\(type.flatMap { $0.isEmpty ? nil : $0 } ?? Self.type(of: data));base64,\(data.base64EncodedString())"
            } catch {
                warn("no picture \(blob.prefix(12)): \(error)")
            }
        }
        if !new.isEmpty { loaded.merge(new) { $1 } }
    }

    private static func blobs(in html: String) -> Set<String> {
        guard html.contains("blob:") else { return [] }
        return Set(html.matches(of: /blob:[0-9a-f]{64}/).map { String($0.output) })
    }

    private static func type(of data: Data) -> String {
        String(decoding: data.prefix(1024), as: UTF8.self).contains("<svg") ? "image/svg+xml" : "image/png"
    }
}

extension SDUINode {
    public func replacingFirst(_ type: String, _ change: (SDUINode) -> SDUINode) -> SDUINode {
        if self.type == type { return change(self) }
        guard let index = children.firstIndex(where: { $0.firstNode(type: type) != nil }) else { return self }
        var node = self
        node.children[index] = children[index].replacingFirst(type, change)
        return node
    }

    public func node(_ id: String) -> SDUINode? {
        self.id == id ? self : children.lazy.compactMap { $0.node(id) }.first
    }

    public func freeField(_ id: String) -> SDUINode? {
        if self.id == id, UIForm.fieldTypes.contains(type) { return self }
        return type == "form" ? nil : children.lazy.compactMap { $0.freeField(id) }.first
    }
}
