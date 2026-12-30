import Foundation
import XCTest

@testable import ClubmateClient

final class ScreenBehaviourTests: XCTestCase {
    private static let repo = URL(filePath: #filePath).pathComponents.prefix { $0 != "client" }.reduce(URL(filePath: "/")) { $0.appending(path: $1) }

    /// The Mac shows these in its own windows, so it says itself where they go: the pages of Settings, the review window and the terminals.
    private static let exceptions: Set = [
        "ScreenRoute.people", "ScreenRoute.folders", "ScreenRoute.processes", "ScreenRoute.process", "ScreenRoute.cronRun",
        "ScreenRoute.review", "ScreenRoute.trigger", "secrets.settings", "secrets.edit",
    ]

    private static let shared = [
        "ClubmateClient/Sources", "Clubmate/SDUI", "Clubmate/Windows/Workspace/Screens", "Clubmate/App/ClientHost.swift", "Clubmate/App/AppModel.swift",
        "Companion/SDUI", "Companion/App/ClientHost.swift", "CompanionKit/Sources/CompanionKit/SessionNodes.swift",
    ]

    func testSharedClientComparesNoRouteWithAName() throws {
        let compared = try Regex(#"(?:==|!=|\bcase\b|~=)[^"]*?\bScreenRoute\.(?!section|isList|list|id\b|filter)\w+|\bScreenRoute\.\w+\]?(?: ==| !=|\.contains|\])|route[^"]*(?:==|!=|hasPrefix\()\s*"[^"]+"|"[a-z-]+\.[a-z.-]+"[^\]]*\]\.contains\([^)]*route\)"#).wordBoundaryKind(.simple)
        let name = try Regex(#"\bScreenRoute\.\w+|"([a-z-]+\.[a-z.-]+)""#).wordBoundaryKind(.simple)
        var found: [String] = []
        for place in Self.shared {
            let root = Self.repo.appending(path: "client/" + place)
            let files = place.hasSuffix(".swift") ? [root] : (FileManager.default.enumerator(at: root, includingPropertiesForKeys: nil)?.compactMap { $0 as? URL } ?? []).filter { $0.pathExtension == "swift" }
            XCTAssertFalse(files.isEmpty, place)
            for file in files where file.lastPathComponent != "LegacyScreens.swift" {
                for (at, line) in try String(contentsOf: file, encoding: .utf8).split(separator: "\n", omittingEmptySubsequences: false).enumerated() where line.firstMatch(of: compared) != nil {
                    let names = line.matches(of: name).map { $0.output[1].substring.map(String.init) ?? String($0.output[0].substring ?? "") }
                    if !names.allSatisfy({ Self.exceptions.contains($0) || $0 == "ScreenRoute.section" || $0 == "ScreenRoute.id" }) { found.append("\(file.lastPathComponent):\(at + 1) \(line.trimmingCharacters(in: .whitespaces))") }
                }
            }
        }
        XCTAssertEqual(found, [], "The plugin says what a screen does: `behaves` in its manifest")
    }

    func testOlderComputerKeepsTheBehaviourOfItsScreens() throws {
        func routes(_ json: String) throws -> ClientRoutes { try ClientRoutes(JSONDecoder().decode([ClientRoutes.Route].self, from: Data(json.utf8))) }
        let old = try routes(#"[{"id":"agents.list","title":"Agents"},{"id":"docs.doc","title":"Document"},{"id":"backlog.new","title":"New Task","presentation":"sheet"}]"#)
        XCTAssertEqual(old.behaviour(of: "agents.list").layout, .sessions)
        XCTAssertTrue(old.behaviour(of: "docs.doc").panel)
        XCTAssertTrue(old.behaviour(of: "backlog.new").pushed)

        let new = try routes(#"[{"id":"agents.list","title":"Agents","behaves":{"layout":"later","searchHere":true}},{"id":"docs.doc","title":"Document"}]"#)
        XCTAssertNil(new.behaviour(of: "agents.list").layout, "a word of a later computer is no layout")
        XCTAssertTrue(new.behaviour(of: "agents.list").searchHere)
        XCTAssertFalse(new.behaviour(of: "docs.doc").panel, "the manifest wins over the old table")
    }
}
