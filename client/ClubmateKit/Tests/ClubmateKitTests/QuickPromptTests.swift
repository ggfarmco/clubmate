import XCTest

import ClubmateProtocol

@testable import ClubmateKit

@MainActor
final class QuickPromptTests: XCTestCase {
    private var started: [JSONValue?] = []
    private var revealed: [String] = []
    private var delay = Duration.milliseconds(600)
    private var found: [JSONValue] = []

    func testReturnedImagePathStaysLiteral() throws {
        let path = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString + ".png")
        try Data([1]).write(to: path)
        defer { try? FileManager.default.removeItem(at: path) }
        let editor = ComposerModel()
        XCTAssertTrue(editor.apply(draft: path.path, rev: 1))
        XCTAssertEqual(editor.text, path.path)
        XCTAssertTrue(editor.files.isEmpty)
    }

    func testOldDraftSendsAgainOnce() async throws {
        let prompt = quickPrompt(try oldDraft("Fix the build"))
        XCTAssertEqual(prompt.text, "Fix the build")
        prompt.sendAgain(commands: ["agents.new"])
        await wait { !self.revealed.isEmpty }
        XCTAssertEqual(started, revealed.map { .string($0) })
        XCTAssertEqual(prompt.text, "")
        XCTAssertEqual(prompt.phase, .writing)
    }

    func testOldDraftOpensItsSessionAndKeepsTheTextEditedSince() async throws {
        let defaults = try oldDraft("Fix the build")
        quickPrompt(defaults).text = "Fix the build and the tests"
        let last = quickPrompt(defaults)
        guard case .silent(let session) = last.phase else { return XCTFail("no old session") }
        found = [.object(["id": .string(session)])]
        await last.refresh()
        XCTAssertEqual(revealed, [session])
        XCTAssertTrue(started.isEmpty)
        XCTAssertEqual(last.text, "Fix the build and the tests")
    }

    func testRefusedTextReturnsOnceAlsoAfterAStopBeforeItsRowGoes() async throws {
        let defaults = try defaults()
        let thought = CaptureThought(text: "First", kind: .session)
        var rows = [try XCTUnwrap(QuickRefusal(id: QuickRefusal.request(thought), session: thought.session, text: "First", reason: "No room"))]
        await quickPrompt(defaults, QuickQueue(refused: { rows }, drop: { _ in throw CancellationError() })).reconcile()
        XCTAssertEqual(rows.count, 1)

        let next = quickPrompt(defaults, QuickQueue(refused: { rows }, drop: { id in rows.removeAll { $0.id == id } }))
        XCTAssertEqual(next.text, "First")
        XCTAssertEqual(next.trouble, "No room")
        await next.reconcile()
        XCTAssertTrue(rows.isEmpty)
        XCTAssertTrue(next.draft.held.isEmpty)
        XCTAssertNil(next.draft.returned)
    }

    func testQueueFailureAndTypingWhileStartingKeepTheDraft() async throws {
        let suite = try defaults()
        let prompt = quickPrompt(suite)
        prompt.text = "First"
        prompt.enqueue { _ in throw CancellationError() }
        await wait { !prompt.starting }
        XCTAssertEqual(quickPrompt(suite).text, "First")
        prompt.enqueue { thought in
            XCTAssertEqual(thought.text, "First")
            prompt.text = "Second"
            return { true }
        }
        await wait { !prompt.starting }
        XCTAssertEqual(quickPrompt(suite).text, "Second")
        prompt.enqueue { _ in { true } }
        await wait { !prompt.starting }
        XCTAssertEqual(quickPrompt(suite).text, "")
    }

    func testReadingPositionRestoresForOneWorkspaceUntilPinned() throws {
        let suite = try defaults()
        func reopen(_ key: String) -> TranscriptLayout {
            let layout = TranscriptLayout(id: "session/transcript")
            layout.restorePosition(key: key, defaults: suite)
            return layout
        }
        let position = TranscriptPosition(row: "turn/435", offset: 13.25, pinned: false)
        reopen("one").position = position
        XCTAssertNil(reopen("two").position)
        XCTAssertEqual(reopen("one").position, position)
        reopen("one").position = TranscriptPosition()
        XCTAssertNil(reopen("one").position)
    }

    func testUploadedFilesHaveLocalChipIDsAndSendOnlyTheReference() {
        let editor = ComposerModel()
        let file: JSONValue = .object(["name": .string("note.txt"), "ref": .string("blob:a"), "kind": .string("file")])
        var saved: JSONValue?
        editor.attach(file) { saved = $0 }
        XCTAssertEqual(saved?.arrayValue, editor.files)
        XCTAssertEqual(editor.chips.first?.label, "note.txt")
        XCTAssertEqual(editor.submittedFiles, [file])
    }

    func testEditorSelectionSurvivesDraftRoundTrip() throws {
        let selection: JSONValue = .object(["kind": .string("selection"), "path": .string("main.go"),
                                            "startLine": .number(2), "endLine": .number(2), "text": .string("work()")])
        let editor = ComposerDrafts().model(for: "sid/composer")
        var saved: JSONValue?
        editor.attach(selection) { saved = $0 }
        let draft = try XCTUnwrap(saved?.arrayValue)
        XCTAssertEqual(editor.submittedFiles, [selection])
        let reopened = ComposerModel()
        reopened.files = draft
        XCTAssertEqual(reopened.chips.first?.kind, "selection")
        XCTAssertEqual(reopened.submittedFiles, [selection])
    }

    private func defaults() throws -> UserDefaults {
        let suite = "quick-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        addTeardownBlock { UserDefaults().removePersistentDomain(forName: suite) }
        return defaults
    }

    /// What a build before the common queue left: the text went out, and no answer came.
    private func oldDraft(_ text: String) throws -> UserDefaults {
        let defaults = try defaults()
        var thought = CaptureThought(text: text, kind: .session), draft = CaptureDraft()
        thought.attempted = true
        draft.text = text
        draft.trouble = .unknown(thought)
        draft.queue = [thought]
        CaptureDraftStore(defaults: defaults, workspace: "w").save(draft)
        return defaults
    }

    private func quickPrompt(_ defaults: UserDefaults, _ queue: QuickQueue? = nil) -> QuickPrompt {
        let caller = CaptureCaller(run: { call in
            guard call.id == "agents.new" else { return .success(.array(self.found)) }
            self.started.append(call.args["session"])
            try? await Task.sleep(for: self.delay)
            return .success(.null)
        }, connected: { true }, worktree: { nil }, limit: .milliseconds(150))
        return QuickPrompt(store: CaptureDraftStore(defaults: defaults, workspace: "w"), caller: caller, screen: QuickPromptScreen(
            open: { _ in nil },
            shows: { _ in true },
            fieldShown: { true },
            returned: { _, _ in },
            reveal: { self.revealed.append($0) }
        ), queue: queue)
    }

    private func wait(_ done: () -> Bool) async {
        for _ in 0..<300 where !done() { try? await Task.sleep(for: .milliseconds(10)) }
    }
}
