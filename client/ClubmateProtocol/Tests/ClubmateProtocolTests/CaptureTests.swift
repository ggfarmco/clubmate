import Foundation
import XCTest

@testable import ClubmateProtocol

@MainActor
final class CaptureTests: XCTestCase {
    private let card = CaptureRow(kind: .card, label: "Send to board", icon: "rectangle.split.3x1", words: "Analyst on Main · starts now", board: "fb_1", boards: [
        CaptureBoard(id: "fb_1", title: "Main", before: "Analyst on", after: "· starts now"),
        CaptureBoard(id: "fb_2", title: "Notes", before: "Writer on", after: "· starts when free"),
    ])
    private let task = CaptureRow(kind: .task, label: "Add to backlog", icon: "checklist", words: "Waits in Todo")
    private let session = CaptureRow(kind: .session, label: "Start agent", icon: "play.fill", words: "Claude in main · starts now", worktree: "/repo")

    private var look: CaptureLook?
    private var saved = CaptureDraft()
    private var asked: [String] = []
    private var delivered: [CaptureThought] = []
    private var answers: [String: CaptureOutcome] = [:]
    private var gate: CheckedContinuation<Void, Never>?
    private var holds = false

    private func model(_ draft: CaptureDraft = CaptureDraft(), delivers: Bool = true) -> CaptureModel {
        let deliver: @MainActor (CaptureThought) async -> CaptureOutcome = { thought in
            self.delivered.append(thought)
            await Task.yield()
            return self.answers[thought.text] ?? .sent(.object(["number": .number(7), "id": .string("fc_7")]))
        }
        let propose: @MainActor (String, [CaptureKind]) async -> CaptureKind? = { text, kinds in
            self.asked.append(text)
            if self.holds { await withCheckedContinuation { self.gate = $0 } }
            let kind: CaptureKind = text.hasSuffix("?") ? .session : .card
            return kinds.contains(kind) ? kind : kinds.first
        }
        return CaptureModel(draft: draft, save: { self.saved = $0 }, propose: propose, look: { _ in self.look }, deliver: delivers ? deliver : nil)
    }

    private func opened(_ model: CaptureModel) async {
        look = look ?? CaptureLook(rows: [card, task, session])
        model.opened()
        await model.refresh()
    }

    private func until(_ what: String, _ done: () -> Bool) async {
        for _ in 0..<2000 where !done() { await Task.yield() }
        XCTAssertTrue(done(), what)
    }

    func testTitleIsTheFirstLineCutLikeTheMacCutsIt() {
        XCTAssertEqual(CaptureText.title("\n\nFix it\nmore"), "Fix it")
        XCTAssertEqual(CaptureText.title("   \n  Fix it  \r\nmore"), "Fix it")
        XCTAssertEqual(CaptureText.title(String(repeating: "я", count: 201)), String(repeating: "я", count: 200))
        let family = "👨‍👩‍👧"
        XCTAssertEqual(CaptureText.title(String(repeating: "a", count: 198) + family), String(repeating: "a", count: 198))
    }

    func testAKindTheClientDoesNotKnowIsSkipped() throws {
        let look = try JSONDecoder().decode(CaptureLook.self, from: Data(#"{"rows":[{"kind":"wish","label":"W","icon":"w"},{"kind":"task","label":"T","icon":"t"}],"silent":["wish","card"]}"#.utf8))
        XCTAssertEqual(look.rows.map(\.kind), [.task])
        XCTAssertEqual(look.silent, [.card])
    }

    func testTheRuleFollowsTheTextUntilTheUserPicks() async {
        let model = model()
        await opened(model)
        XCTAssertEqual(model.kind, .card)
        XCTAssertFalse(model.ready)
        model.text = "why?"
        await until("the question proposes a session") { model.kind == .session }
        XCTAssertEqual(model.next, .card)
        model.move(1)
        model.move(1)
        XCTAssertEqual(model.kind, .task)
        let before = asked.count
        model.text = "why not?"
        await Task.yield()
        XCTAssertEqual(asked.count, before)
        XCTAssertEqual(model.kind, .task)
        model.submit()
        model.text = "plain"
        await until("after the send the rule proposes again") { model.kind == .card }
    }

    func testALateAnswerNeverChangesWhatTheRowSaid() async {
        let model = model()
        await opened(model)
        holds = true
        model.text = "why?"
        await until("the rule is asked") { self.gate != nil }
        XCTAssertEqual(model.submit()?.kind, .card)
        holds = false
        gate?.resume()
        model.text = "plain"
        await until("the next text is asked") { self.asked.last == "plain" }
        XCTAssertEqual(model.kind, .card)
    }

    func testSixThoughtsGoOneByOneInOrderAndARefusedOneDoesNotHoldTheRest() async {
        let model = model()
        await opened(model)
        answers["3"] = .refused("unknown command: \"factory.idea\"")
        for number in 1...6 {
            model.text = "\(number)"
            XCTAssertNotNil(model.submit())
            XCTAssertNil(model.submit())
        }
        model.text = "begun"
        await until("all six are answered") { model.draft.queue.isEmpty && self.delivered.count == 6 }
        XCTAssertEqual(delivered.map(\.text), ["1", "2", "3", "4", "5", "6"])
        XCTAssertEqual(model.sent.map(\.title), ["6", "5", "4", "2", "1"])
        XCTAssertEqual(model.sent.first?.number, 7)
        XCTAssertEqual(model.text, "begun")
        XCTAssertEqual(model.draft.held.map(\.trouble?.text), ["Not sent: Factory is off"])
        let id = model.draft.held[0].id
        model.putBack(id)
        XCTAssertEqual(model.text, "3")
        XCTAssertEqual(model.draft.trouble?.text, "Not sent: Factory is off")
        XCTAssertEqual(model.kind, .card)
        XCTAssertEqual(model.draft.held.map(\.text), ["begun"])
        XCTAssertNil(model.draft.held[0].trouble)
    }

    func testNoAnswerGivesTheTextBackAndSaysWhereToLook() async {
        let model = model()
        await opened(model)
        answers["lost"] = .unknown
        model.choose(board: "fb_2")
        model.text = "lost"
        model.submit()
        await until("the text is back") { model.text == "lost" }
        XCTAssertEqual(delivered[0].args["board"], .string("fb_2"))
        XCTAssertEqual(model.draft.trouble?.text, "Factory did not answer. The card may be on the board already.")
        XCTAssertEqual(model.draft.trouble?.open, CaptureOpen(kind: .card, id: "fb_2", place: true, label: "Open Notes"))
        model.text = ""
        XCTAssertNil(model.draft.trouble)
    }

    func testAKilledAppNeverSendsAgainByItself() async {
        let first = model(delivers: true)
        await opened(first)
        holds = false
        first.text = "one"
        first.submit()
        first.text = "two"
        first.submit()
        await until("the first is on its way") { self.saved.queue.first?.attempted == true }
        var killed = saved
        killed.held = []
        killed.queue = [saved.queue[0], CaptureThought(text: "two", kind: .task)]
        delivered = []
        let second = model(killed)
        XCTAssertEqual(second.text, "one")
        XCTAssertEqual(second.draft.trouble?.short, "Factory did not answer")
        XCTAssertEqual(second.draft.held.map(\.text), ["two"])
        XCTAssertEqual(second.draft.held.first?.trouble, .unsent)
        await opened(second)
        XCTAssertTrue(delivered.isEmpty)
    }

    func testASourceThatStopsAnsweringKeepsItsRowAndAnAnswerRemovesIt() async {
        let model = model()
        look = CaptureLook(rows: [task, session], silent: [.card])
        await opened(model)
        XCTAssertEqual(model.rows.map(\.kind), [.task, .session])
        look = CaptureLook(rows: [card, task, session])
        await model.refresh()
        model.pick(.card)
        look = CaptureLook(rows: [task, CaptureRow(kind: .session, label: "Start agent", icon: "play.fill")], silent: [.card, .session])
        await model.refresh()
        XCTAssertEqual(model.rows, [card, task, session])
        XCTAssertEqual(model.kind, .card)
        model.text = "begun"
        look = CaptureLook(rows: [task, session])
        await model.refresh()
        XCTAssertNil(model.draft.picked)
        XCTAssertEqual(model.kind, .task)
    }

    func testAQueuedThoughtKeepsItsKindWhenTheRowGoes() async {
        let model = model()
        await opened(model)
        holds = false
        for text in ["a", "b"] {
            model.text = text
            model.submit()
        }
        look = CaptureLook(rows: [task, session])
        await model.refresh()
        await until("both are sent") { self.delivered.count == 2 }
        XCTAssertEqual(delivered.map(\.kind), [.card, .card])
    }

    func testTheDraftAndThePickSurviveACloseAndARestart() async {
        let model = model()
        await opened(model)
        model.text = "half a thought"
        model.pick(.session)
        model.closed()
        let again = self.model(saved)
        again.opened(picking: .task)
        XCTAssertEqual(again.text, "half a thought")
        XCTAssertEqual(again.kind, .session)
        XCTAssertNil(again.rows.first?.words)
    }

    func testAPickGoesWithAnEmptyCloseAndWithTheTextAnotherScreenSent() async {
        let model = model()
        look = CaptureLook(rows: [card, task, session])
        model.opened(picking: .task)
        await model.refresh()
        model.text = "why?"
        XCTAssertEqual(model.kind, .task)
        model.text = ""
        XCTAssertNil(self.model(saved).draft.picked)
        model.closed()
        await opened(model)
        XCTAssertEqual(model.kind, .card)
        model.text = "sent from Options"
        model.pick(.task)
        model.closed()
        model.clear("sent from Options")
        await opened(model)
        XCTAssertEqual(model.kind, .card)
    }

    func testOfflinePicksTheTaskAndTurnsTheCardOff() async {
        let model = model(delivers: false)
        await opened(model)
        model.pick(.card)
        model.offline = true
        model.text = "why?"
        XCTAssertEqual(model.kind, .task)
        model.pick(.card)
        XCTAssertEqual(model.kind, .task)
        model.move(1)
        XCTAssertEqual(model.kind, .session)
        XCTAssertEqual(model.submit()?.kind, .session)
        XCTAssertTrue(model.draft.queue.isEmpty)
        XCTAssertTrue(asked.isEmpty)
    }

    func testEachKindSendsItsOwnCommand() {
        let task = CaptureThought(text: " First\nSecond ", kind: .task)
        XCTAssertEqual(task.args, ["title": .string("First"), "description": .string("First\nSecond")])
        let session = CaptureThought(id: "ABCDEF01-2345-6789-ABCD-EF0123456789", text: "go", kind: .session, worktree: "/repo")
        XCTAssertEqual(session.session, "agt_abcdef0123456789")
        XCTAssertEqual(session.args, ["prompt": .string("go"), "background": .bool(true), "worktree": .string("/repo")])
        XCTAssertEqual(CaptureThought(text: "go", kind: .card, board: "fb_1").args, ["text": .string("go"), "talk": .bool(false), "board": .string("fb_1")])
    }
}
