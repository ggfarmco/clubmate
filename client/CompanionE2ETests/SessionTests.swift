import XCTest

final class SessionTests: E2ETestCase {

    func testAReopenedSessionKeepsUpdatingAndTakesItsAnswer() throws {
        let session = try mac.newSession("E2E stream")
        let app = try launch(open: "agents/\(session)")
        XCTAssertTrue(step(app, "Tick one").waitForExistence(timeout: 15))
        app.navigationBars.buttons.firstMatch.tap()
        let row = app.staticTexts["E2E stream"].firstMatch
        XCTAssertTrue(reveal(app, row))
        row.tap()
        XCTAssertTrue(step(app, "Tick one").waitForExistence(timeout: 5))
        try mac.signal("stream-1")
        XCTAssertTrue(step(app, "Tick two").waitForExistence(timeout: 10), "the reopened screen stopped refreshing its transcript (#282)")
        try mac.signal("stream-2")
        let card = app.otherElements["elicitation-card"]
        let redis = option("Redis", in: card)
        XCTAssertTrue(redis.waitForExistence(timeout: 10))
        XCTAssertTrue(wait(for: redis, "isEnabled == true"))
        redis.tap()
        eventually("the agent to get the answer") {
            try agentCalls("elicitation_response").contains { (($0["params"] as? [String: Any])?["content"] as? [String: Any])?["question_0"] as? String == "Redis" }
        }
        XCTAssertTrue(step(app, "After the answer").waitForExistence(timeout: 10))
        XCTAssertFalse(text(app, containing: "No longer pending").exists)
        XCTAssertTrue(text(app, containing: "Redis").exists)
    }
}
