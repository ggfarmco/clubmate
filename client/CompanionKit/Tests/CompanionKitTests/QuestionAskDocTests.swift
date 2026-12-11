import Foundation
import XCTest

import CompanionKit

@MainActor
final class QuestionAskDocTests: XCTestCase {
    private static let card = #"{"kind":"elicitation","id":"elicitation-1","turn":1,"elicitation":{"mode":"form","message":"Two decisions","fields":[{"key":"question_0","type":"choice","title":"Backoff cap","options":[{"value":"30s","label":"30 s"},{"value":"2m","label":"2 min"}]},{"key":"question_0_custom","type":"text","title":"Other"},{"key":"question_1","type":"multi","title":"Backport","options":[{"value":"yes","label":"Yes"},{"value":"no","label":"No"}]},{"key":"question_1_custom","type":"text","title":"Other"}]"#

    private static func question(_ json: String) throws -> Elicitation {
        let entry = try JSONDecoder.clubmate.decode(TranscriptEntry.self, from: Data(json.utf8))
        guard case .elicitation(let question) = entry.content else { throw XCTSkip("\(entry.content)") }
        return question
    }

    func testAskDocShowsOnlyWhenTheMacSendsItAndItsHintNamesTheAnswers() throws {
        XCTAssertNil(try Self.question(Self.card + "}}").request.askDoc)
        let action = try XCTUnwrap(try Self.question(Self.card + #","askDoc":{"id":"askdoc","label":"Ask in a doc","glyph":"doc.text","key":"opt+d","help":"Claude asks these 2 again in a doc.","helpAnswered":"Your answer to {title} goes with it","helpAnsweredMany":"Your answers to {title} go with it"}}}"#).request.askDoc)
        XCTAssertEqual(action.label, "Ask in a doc")
        XCTAssertEqual(action.hint([]), "Claude asks these 2 again in a doc.")
        XCTAssertEqual(action.hint(["Backoff cap"]), "Claude asks these 2 again in a doc.\nYour answer to Backoff cap goes with it")
        XCTAssertEqual(action.answeredLine(["Backoff cap", "Backport"]), "Your answers to Backoff cap, Backport go with it")
    }

    func testPressSendsThePicksSoFarAndTheComposerAsTheCurrentOther() async throws {
        let question = try Self.question(Self.card + "}}")
        let runner = ScriptedRunner(replies: [])
        let store = AgentsStore(workspace: "w", runner: runner)
        try await store.askInDoc("s", question: question, composer: "  ")
        XCTAssertEqual(runner.sessionArgs.last { $0["action"] != nil }, .object(["session": .string("s"), "request": .string("elicitation-1"), "action": .string("askdoc")]))

        var draft = ElicitationDraft()
        draft.picks["question_0"] = ["30s"]
        draft.page = 1
        store.setElicitationDraft(draft, session: "s", request: "elicitation-1")
        try await store.askInDoc("s", question: question, composer: "only on 1.4")
        let answers: [JSONValue] = [["question_0", "30s"], ["question_1_custom", "only on 1.4"]].map { .object(["key": .string($0[0]), "value": .string($0[1])]) }
        XCTAssertEqual(runner.sessionArgs.last { $0["action"] != nil }, .object(["session": .string("s"), "request": .string("elicitation-1"), "action": .string("askdoc"), "answers": .array(answers)]))
        XCTAssertEqual(question.answeredTitles(question.askDocAnswers(draft, composer: "only on 1.4")), ["Backoff cap", "Backport"])
    }
}
