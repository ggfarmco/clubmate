import Foundation
import JavaScriptCore
import XCTest

@testable import ClubmateDocument

final class ReviewAnchorTests: XCTestCase {
    private func find(_ quote: String, before: String = "", after: String = "", at place: [Int], in texts: [String], same: Bool = false) throws -> [Int]? {
        let context = try XCTUnwrap(JSContext())
        context.evaluateScript("var window = { clubmate: {} }")
        context.evaluateScript(try String(contentsOf: DocumentPage.web.appendingPathComponent("review-anchor.js"), encoding: .utf8))
        XCTAssertNil(context.exception)
        let arguments: [Any] = [["quote": quote, "before": before, "after": after, "first": place[0], "start": place[1], "last": place[2], "end": place[3]], texts, same]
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
    }
}
