import XCTest

import ClubmateProtocol

@testable import ClubmateKit

@MainActor
final class QuickPromptTests: XCTestCase {
    private var started: [JSONValue?] = []
    private var revealed: [String] = []
    private var returned = false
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

    func testLateStartOpensTheSessionOnceAndEmptiesTheField() async throws {
        let prompt = quickPrompt(try defaults())
        prompt.text = "Fix the build"
        prompt.submit(commands: ["agents.new"])
        await wait { self.returned }
        XCTAssertEqual(prompt.text, "Fix the build")

        prompt.sendAgain(commands: ["agents.new"])
        await wait { !self.revealed.isEmpty }
        XCTAssertEqual(started, revealed.map { .string($0) })
        XCTAssertEqual(prompt.text, "")
        XCTAssertEqual(prompt.phase, .writing)
    }

    func testTextEditedAfterARestartStaysWhenTheSessionTurnsUp() async throws {
        delay = .seconds(5)
        let defaults = try defaults()
        let first = quickPrompt(defaults)
        first.text = "Fix the build"
        first.submit(commands: ["agents.new"])
        await wait { self.returned }

        quickPrompt(defaults).text = "Fix the build and the tests"
        let last = quickPrompt(defaults)
        found = started.compactMap { $0 }.map { .object(["id": $0]) }
        await last.refresh()
        XCTAssertEqual(revealed.count, 1)
        XCTAssertEqual(last.text, "Fix the build and the tests")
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

    private func quickPrompt(_ defaults: UserDefaults) -> QuickPrompt {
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
            returned: { _, _ in self.returned = true },
            reveal: { self.revealed.append($0) }
        ))
    }

    private func wait(_ done: () -> Bool) async {
        for _ in 0..<300 where !done() { try? await Task.sleep(for: .milliseconds(10)) }
    }
}
