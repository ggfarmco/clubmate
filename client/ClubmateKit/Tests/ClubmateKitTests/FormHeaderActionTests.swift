import XCTest

import ClubmateKit

final class FormHeaderActionTests: XCTestCase {
    private let action: JSONValue = .object([
        "id": .string("s/elicitation/e/askdoc"), "label": .string("Ask in a doc"), "glyph": .string("doc.text"), "key": .string("opt+d"),
        "help": .string("Claude asks these 2 again in a doc."), "helpAnswered": .string("Your answer to {title} goes with it"),
        "helpAnsweredMany": .string("Your answers to {title} go with it"), "action": .string("elicitationAskDoc"),
    ])

    private func card(_ header: JSONValue?) -> SDUINode {
        SDUINode(type: "form", id: "s/elicitation/e", props: header.map { ["headerAction": $0] } ?? [:], children: [
            SDUINode(type: "choice", id: "e/0", props: ["title": .string("Backoff cap"), "text": .string("What cap?")]),
            SDUINode(type: "choice", id: "e/1", props: ["text": .string("Backport?"), "other": .object(["id": .string("e/1_custom"), "label": .string("Other")])]),
        ])
    }

    func testTheActionIsOfferedWithNoAnswersAndTheTooltipNamesTheAnsweredQuestions() throws {
        let form = card(action)
        let header = try XCTUnwrap(FormHeaderAction(form: form))
        XCTAssertEqual(header.combo?.label, "⌥D")
        XCTAssertNil(FormHeaderAction(form: card(nil)))
        XCTAssertEqual(header.tooltip(answered: FormHeaderAction.answered(in: form, values: [:])), "Claude asks these 2 again in a doc. · ⌥D")

        let answered = FormHeaderAction.answered(in: form, values: ["e/0": .string("30 s"), "e/1_custom": .string("yes")])
        XCTAssertEqual(answered, ["Backoff cap", "Backport?"])
        XCTAssertEqual(header.tooltip(answered: ["Backoff cap"]), "Claude asks these 2 again in a doc.\nYour answer to Backoff cap goes with it · ⌥D")
    }

    func testTheRunningCounterShowsMinutesAndSeconds() {
        XCTAssertEqual(ElapsedClock.text(since: 1_000_000, now: Date(timeIntervalSince1970: 1_000 + 18)), "0:18")
        XCTAssertEqual(ElapsedClock.text(since: 1_000_000, now: Date(timeIntervalSince1970: 1_000 + 75)), "1:15")
    }
}
