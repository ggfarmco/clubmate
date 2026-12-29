#if DEBUG
import Foundation

import ClubmateClient
import CompanionKit

/// The pages of a card and its gates as the Factory plugin drew them: `-factoryChanges <file>`, written by its own test.
enum FactoryChangesFixture {
    static let pages: JSONValue? = FixtureFlags.string(forKey: "factoryChanges").map { FixtureBook.load(URL(filePath: $0)) }

    private static let documents = ["/Users/me/src/shop/one.md", "/Users/me/src/shop/two.md"]

    static func body(_ route: String, _ params: JSONValue?) -> JSONValue? {
        guard let pages else { return nil }
        switch route {
        case "factory.gate": return pages[params?["request"]?.stringValue == "final" ? "finalGate" : route]
        case "factory.changes": return pages[FixtureFlags.bool(forKey: "factoryTruncated") ? "truncated" : "changes"]
        case "docs.doc":
            guard let path = params?["path"]?.stringValue, documents.contains(path) else { return nil }
            let name = URL(filePath: path).lastPathComponent
            let tree = JSONValue.object(["type": .string("scroll"), "id": .string("$"), "children": .array([.object(["type": .string("text"), "id": .string("text"), "props": .object(["text": .string("Text of " + name)])])])])
            return .object(["tree": tree, "meta": .object(["title": .string(name)])])
        default: return pages[route]
        }
    }

    static func acted(_ press: JSONValue) -> JSONValue? {
        guard let pages else { return nil }
        switch press["action"]?.stringValue {
        case "changes":
            return pages["factory.card-touch"]?["Nav"].map { .object(["ok": .bool(true), "nav": $0]) }
        case "stepDoc":
            let row = press["value"]?.stringValue ?? press["node"]?.stringValue?.split(separator: "/").last.map(String.init)
            guard let index = row.flatMap(Int.init), documents.indices.contains(index) else { return nil }
            FixtureLog.add("document \(index)")
            // The list of documents changed after the page was drawn.
            if FixtureFlags.bool(forKey: "factoryStale") { return .object(["ok": .bool(false), "code": .string("stale"), "message": .string("The documents changed")]) }
            return .object(["ok": .bool(true), "nav": .object(["push": .object(["route": .string("docs.doc"), "params": .object(["path": .string(documents[index])])])])])
        default: return nil
        }
    }
}

/// What the app asked of the sample Mac, one line each: `-callLog <file>`.
enum FixtureLog {
    static func add(_ line: String) {
        guard let path = FixtureFlags.string(forKey: "callLog") else { return }
        let old = (try? String(contentsOfFile: path, encoding: .utf8)) ?? ""
        try? (old + line + "\n").write(toFile: path, atomically: true, encoding: .utf8)
    }
}
#endif
