import Foundation
import JavaScriptCore
import XCTest

@testable import ClubmateDocument

final class ReviewAnchorTests: XCTestCase {
    private func find(_ quote: String, before: String = "", after: String = "", at place: [Int], in texts: [String], same: Bool = false, marks: [String] = []) throws -> [Int]? {
        let context = try XCTUnwrap(JSContext())
        context.evaluateScript("var window = { clubmate: {} }")
        context.evaluateScript(try String(contentsOf: DocumentPage.web.appendingPathComponent("review-anchor.js"), encoding: .utf8))
        XCTAssertNil(context.exception)
        let marked = Dictionary(uniqueKeysWithValues: marks.map { ($0, true as Any) })
        let arguments: [Any] = [["quote": quote, "before": before, "after": after, "first": place[0], "start": place[1], "last": place[2], "end": place[3]].merging(marked) { _, new in new }, texts, same]
        let found = context.objectForKeyedSubscript("window").objectForKeyedSubscript("clubmate").objectForKeyedSubscript("reviewParts").invokeMethod("find", withArguments: arguments)
        XCTAssertNil(context.exception)
        guard let found, !found.isNull else { return nil }
        return ["first", "start", "last", "end"].map { Int(found.objectForKeyedSubscript($0).toInt32()) }
    }

    func testPassageIsFoundOnlyWhereItSurelyIs() throws {
        let old = ["Plan", "Keep the spinner. It hides.", "Fade in."]
        let place = [1, 0, 1, 17]
        XCTAssertEqual(try find("Keep the spinner.", after: " It hides.", at: place, in: old, same: true), place)
        // The sum is right and the offset is not: the words decide.
        XCTAssertEqual(try find("Keep the spinner.", at: [1, 3, 1, 20], in: old, same: true), place)

        XCTAssertEqual(try find("Keep the spinner.", at: place, in: ["Plan", "New.", "Now: Keep the\nspinner. It hides."]), [2, 5, 2, 22], "one")
        let two = ["Keep the spinner. It hides.", "Keep the spinner. It stays."]
        XCTAssertEqual(try find("Keep the spinner.", after: " It stays.", at: place, in: two), [1, 0, 1, 17], "two, and the words around tell them apart")
        XCTAssertNil(try find("Keep the spinner.", at: place, in: two), "two")
        XCTAssertNil(try find("Keep the spinner.", at: place, in: ["Plan", "Drop the spinner."]), "none")
        XCTAssertEqual(try find("It hides.\nFade", at: [1, 18, 2, 4], in: old), [1, 18, 2, 4], "over two blocks, after the file went back")

        // The passage stood more than once in its own version, so the one that is left can be another passage.
        XCTAssertNil(try find("save", before: "can ", after: " the", at: [1, 0, 1, 4], in: ["Plan", "We save it."], marks: ["many"]), "another word")
        XCTAssertEqual(try find("save", before: "can ", after: " the", at: [1, 0, 1, 4], in: ["You can save the logs."], marks: ["many"]), [0, 8, 0, 12], "its own neighbours")
        XCTAssertNil(try find("Pending", before: "Status: ", at: [1, 8, 1, 15], in: ["Plan", "Status: Pending"], marks: ["many", "twin"]), "its neighbours stood twice too")
    }

    /// A change takes the old words away. The place that the core gives for the new version has the card then, and not "Place changed".
    func testPassageFollowsTheChangeOfItsWords() throws {
        let context = try XCTUnwrap(JSContext())
        context.evaluateScript("var window = { clubmate: {} }")
        context.evaluateScript(try String(contentsOf: DocumentPage.web.appendingPathComponent("review-anchor.js"), encoding: .utf8))
        let places: [[String: Any]] = [
            ["sum": "old", "place": ["quote": "It hides.", "first": 1, "last": 1, "start": 18, "end": 27]],
            ["sum": "new", "place": ["quote": "It stays.", "first": 2, "last": 2, "start": 0, "end": 0]],
        ]
        let parts = try XCTUnwrap(context.objectForKeyedSubscript("window").objectForKeyedSubscript("clubmate").objectForKeyedSubscript("reviewParts"))
        func find(_ texts: [String], _ sum: String) -> [Int]? {
            guard let found = parts.invokeMethod("findAny", withArguments: [places, texts, sum]), !found.isNull else { return nil }
            return ["first", "start"].map { Int(found.objectForKeyedSubscript($0).toInt32()) }
        }
        XCTAssertEqual(find(["Plan", "Keep the spinner. It hides.", "It stays."], "old"), [1, 18], "the held version")
        XCTAssertEqual(find(["Plan", "It stays.", "Keep the spinner. It stays."], "new"), [2, 18], "the same words stand twice")
        XCTAssertEqual(find(["It stays.", "Plan"], "later"), [0, 0], "a version that the core does not know")
        XCTAssertNil(find(["Plan"], "later"))
        XCTAssertNil(context.exception)
    }
}
