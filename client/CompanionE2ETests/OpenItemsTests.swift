import XCTest

final class OpenItemsTests: E2ETestCase {
    override func setUp() async throws {
        try await super.setUp()
        for entry in try mac.run("agents.open-queue") as? [[String: Any]] ?? [] {
            if let session = entry["session"] as? String {
                _ = try mac.run("agents.open-no", ["session": session])
            }
        }
    }

    private func decision(_ header: String, _ question: String, _ options: [String]) -> [String: Any] {
        ["kind": "decision", "header": header, "question": question, "options": options, "descriptions": options.map { "Pick \($0)" }, "quote": question]
    }

    private func offer(_ label: String) -> [String: Any] {
        ["kind": "offer", "label": label, "description": "One line about it", "quote": label]
    }

    private func sessionWithItems(_ prompt: String, _ items: [[String: Any]]) throws -> String {
        let session = try mac.newSession(prompt)
        eventually("the turn to end") { try status(session) == "done" }
        _ = try mac.run("agents.open-items", ["session": session, "items": items])
        eventually("the Mac to count the items") { try openCount(session) == items.count }
        return session
    }

    private func openCount(_ session: String) throws -> Int? {
        try mac.session(session)?["openCount"] as? Int ?? 0
    }

    private func prompted(_ text: String) throws -> Bool {
        try agentCalls("session/prompt").contains { call in
            ((call["params"] as? [String: Any])?["prompt"] as? [[String: Any]] ?? []).contains { ($0["text"] as? String ?? "").contains(text) }
        }
    }

    private func answerAll(_ app: XCUIApplication) -> XCUIElement {
        let all = app.buttons["Answer all"]
        XCTAssertTrue(all.waitForExistence(timeout: 15))
        all.tap()
        let step = app.otherElements["open-step"]
        XCTAssertTrue(step.waitForExistence(timeout: 10))
        return step
    }

    private func stepBar(_ app: XCUIApplication, _ title: String) -> XCUIElement? {
        let row = app.buttons["Later"].frame.midY
        return app.buttons.matching(identifier: title).allElementsBoundByIndex.first { abs($0.frame.midY - row) < 4 }
    }

    func testAnOfferOfASessionClosedMeanwhileLeavesThePassForTheBacklog() throws {
        let session = try sessionWithItems("E2E open closed", [offer("Write the release notes")])
        let app = try launch(open: "agents")
        let step = answerAll(app)
        let take = option("Do this", in: step)
        XCTAssertTrue(take.waitForExistence(timeout: 10))
        _ = try mac.run("agents.close", ["session": session])
        eventually("the offer to move to the Mac's backlog") {
            String(decoding: try JSONSerialization.data(withJSONObject: try mac.run("backlog.list")), as: UTF8.self).contains("Write the release notes")
        }
        XCTAssertTrue(wait(for: take, "exists == false"), "the filed offer stays in the phone's pass")
        XCTAssertEqual(try openCount(session), 0)
    }
}
