import Foundation
import XCTest

import ClubmateProtocol
@testable import ClubmateClient

final class VectorTests: XCTestCase {
    private struct Side: Decodable {
        var tree: JSONValue
        var state: JSONValue?
        var meta: JSONValue?
        var start: Bool
        var end: Bool
        var fetch: [String: [String]]?
    }

    private struct Window: Decodable {
        var name: String
        var base: Side
        var ops: [ScreenOp]
        var next: Side
    }

    private func vectors(_ folder: String) throws -> [(name: String, data: Data)] {
        let root = (0..<6).reduce(URL(filePath: #filePath)) { url, _ in url.deletingLastPathComponent() }
        let files = try FileManager.default.contentsOfDirectory(at: root.appending(path: "pkg/sdui/testdata/\(folder)"), includingPropertiesForKeys: nil)
        XCTAssertFalse(files.isEmpty)
        return try files.filter { $0.pathExtension == "json" }.map { ($0.lastPathComponent, try Data(contentsOf: $0)) }
    }

    func testExpressions() throws {
        for file in try vectors("expr") {
            for vector in try JSONDecoder().decode([JSONValue].self, from: file.data) {
                guard let ast = vector.objectValue?["ast"] else { continue }
                let env = vector["env"]
                var scope = ExpressionScope(
                    state: vector["state"]?.objectValue ?? [:],
                    env: ScreenEnv(idiom: env?["idiom"]?.stringValue ?? "", width: env?["width"]?.stringValue ?? "", input: env?["input"]?.stringValue ?? ""),
                    item: vector["item"]?.objectValue ?? [:],
                    now: vector["now"]?.stringValue.flatMap(Date.parseRFC3339)
                )
                scope.fields = { vector["fields"]?[$0] }
                XCTAssertEqual(try XCTUnwrap(Expression(ast)).value(in: scope), vector["result"] ?? .null, "\(file.name): \(vector["name"]?.stringValue ?? "")")
            }
        }
    }

    func testPatches() throws {
        for file in try vectors("vectors") {
            let vector = try JSONDecoder().decode(JSONValue.self, from: file.data)
            func tree(_ key: String) throws -> ScreenTree {
                func named(_ value: JSONValue, _ auto: String) -> JSONValue {
                    guard case .object(var node) = value else { return value }
                    let id = node["id"]?.stringValue ?? auto
                    node["id"] = .string(id)
                    var seen: [String: Int] = [:]
                    node["children"] = node["children"]?.arrayValue.map { .array($0.map { child in
                        let type = child["type"]?.stringValue ?? ""
                        defer { seen[type, default: 0] += 1 }
                        return named(child, "\(id)/\(type)#\(seen[type] ?? 0)")
                    }) }
                    return .object(node)
                }
                return try ScreenTree(reset: .object(["tree": named(try XCTUnwrap(vector[key]), "$")]))
            }
            let base = try tree("base")
            try base.apply(try XCTUnwrap(vector["ops"]).decode([ScreenOp].self))
            XCTAssertEqual(base.root?.json, try tree("next").root?.json, file.name)
        }
    }

    func testWindows() throws {
        for file in try vectors("frames") {
            for vector in try JSONDecoder().decode([Window].self, from: file.data) {
                let tree = try ScreenTree(reset: .object(["tree": vector.base.tree, "state": vector.base.state ?? .null, "meta": vector.base.meta ?? .null]))
                let chat = try XCTUnwrap(tree.nodes["chat"])
                (chat.start, chat.end) = (vector.base.start, vector.base.end)
                try tree.apply(vector.ops)
                let next = try XCTUnwrap(tree.nodes["chat"])
                XCTAssertEqual(tree.root?.json, try ScreenNode(vector.next.tree).json, vector.name)
                XCTAssertEqual([next.start, next.end], [vector.next.start, vector.next.end], vector.name)
                XCTAssertEqual(Set(tree.fetch["chat"] ?? []), Set(vector.next.fetch?["chat"] ?? []), vector.name)
                XCTAssertEqual(tree.state ?? .null, vector.next.state ?? .null, vector.name)
                XCTAssertEqual(tree.meta ?? .null, vector.next.meta ?? .null, vector.name)
            }
        }
    }
}
