import Foundation
import XCTest

import CompanionKit

@MainActor
final class AsidesTests: XCTestCase {

    func testPrefillMergesOnceAndKeepsLaterEdits() async throws {
        let runner = AsideRunner()
        let store = AgentsStore(workspace: "w", runner: runner)
        runner.prefill = #"{"elicitation":"e1","field":"question_0","value":"B","note":"too heavy"}"#
        await store.loadTranscript("p")
        var draft = store.elicitationDraft("p", request: "e1")
        XCTAssertEqual(draft.picks["question_0"], ["B"])
        XCTAssertEqual(draft.texts["question_0_custom"], "too heavy")
        XCTAssertEqual(draft.opened, ["question_0_custom"])

        draft.picks["question_0"] = ["C"]
        store.setElicitationDraft(draft, session: "p", request: "e1")
        await store.loadTranscript("p")
        XCTAssertEqual(store.elicitationDraft("p", request: "e1").picks["question_0"], ["C"])

        runner.prefill = #"{"elicitation":"e1","field":"question_0","value":"A"}"#
        await store.loadTranscript("p")
        XCTAssertEqual(store.elicitationDraft("p", request: "e1").picks["question_0"], ["A"])
    }

    func testComposerDraftApply() {
        let draft = ComposerDraft(text: "> q\n\nnote", rev: 2)
        XCTAssertEqual(draft.apply(local: "", seen: nil), "> q\n\nnote")
        XCTAssertNil(draft.apply(local: "typed", seen: nil))
        XCTAssertNil(draft.apply(local: "", seen: 2))
        XCTAssertEqual(draft.apply(local: "typed", seen: 1), "> q\n\nnote")
    }
}

@MainActor
private final class AsideRunner: CommandRunner {
    var prefill = ""
    var busy = false
    private(set) var sent: [(id: String, args: JSONValue?)] = []

    func command(_ id: String, workspace: String?, args: JSONValue?) async throws -> JSONValue {
        switch id {
        case AgentCommand.sessions:
            return .array([])
        case "agents.transcript":
            return try JSONDecoder().decode(JSONValue.self, from: Data("""
            {"session":{"id":"p","status":"waiting"},"entries":[{"kind":"elicitation","id":"e1","turn":1,"elicitation":{"mode":"form","message":"Which?","fields":[
              {"key":"question_0","type":"choice","title":"Store","options":[{"value":"A","label":"A"},{"value":"B","label":"B"},{"value":"C","label":"C"}]},
              {"key":"question_0_custom","type":"text","title":"Other"}]}}],
             "prefills":[\(prefill)]}
            """.utf8))
        case AsideCommand.ask:
            sent.append((id, args))
            return .object(["session": .string("a"), "reopened": .bool(false)])
        case AsideCommand.busy:
            return .object(["busy": .bool(busy), "message": .string("Close without sending?")])
        default:
            sent.append((id, args))
            return .null
        }
    }
}
