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

}
