import XCTest

import ClubmateKit
import ClubmateProtocol

final class EmptyPartModelTests: XCTestCase {
    private let known: [String: Activity] = [
        "agents:session/a": Activity(id: "agents:session/a", kind: .session, title: "Fix the cart", root: "/r", state: .needsYou, word: "session"),
        "agents:session/b": Activity(id: "agents:session/b", kind: .session, title: "Bump Go", root: "/r2", word: "session"),
        "editor-nvim:/r": Activity(id: "editor-nvim:/r", kind: .nvim, title: "nvim", root: "/r", state: .notStarted, word: "nvim"),
        "terminals:t1": Activity(id: "terminals:t1", kind: .terminal, title: "zsh", root: "/r", state: .exited, word: "terminal"),
        "wiki:page/x": Activity(id: "wiki:page/x", kind: .page, title: "Review flow", word: "page"),
    ]

    private func model(held: [String] = []) -> EmptyPartModel {
        EmptyPartModel(
            suggestion: ActivitySuggestion(suggested: ["agents:session/a", "editor-nvim:/r", "gone:x"], recent: ["agents:session/b", "agents:session/a"]),
            known: known,
            held: held,
            worktrees: ["/r": "main", "/r2": "fix"]
        )
    }

    func testSuggestedThenRecentThenAllWithoutDuplicatesOrHeld() {
        let model = model(held: ["editor-nvim:/r"])

        XCTAssertEqual(model.rows.map(\.id), ["agents:session/a", "agents:session/b"])
        XCTAssertEqual(model.rows.map(\.group), [.suggested, .recent])
        XCTAssertEqual([model.header(at: 0), model.header(at: 1)], ["Suggested", "Recent"])
        XCTAssertEqual(model.count, 3)
        XCTAssertEqual(model.rows.first?.worktree, "main")
    }

    func testFilterReachesActivitiesOutsideTheListsAndLeavesOutHeld() {
        var model = model(held: ["agents:session/b"])
        model.type("rev")

        XCTAssertEqual(model.rows.map(\.id), ["wiki:page/x"])
        XCTAssertNil(model.header(at: 0))
        XCTAssertFalse(model.showsAll)
    }

    func testArrowsWrapAndAllIsTheLastRow() {
        var model = model()
        model.move(-1)
        XCTAssertEqual(model.choice, .all)
        model.move(1)
        XCTAssertEqual(model.choice, .show("agents:session/a"))
        model.move(1)
        XCTAssertEqual(model.choice, .start("editor-nvim:/r"))
    }

    func testReturnStartsAnActivityThatIsNotRunning() {
        var model = model()
        model.type("zsh")
        XCTAssertEqual(model.choice, .start("terminals:t1"))
    }

    func testEscapeClearsTheFilterOnce() {
        var model = model()
        model.type("cart")
        model.move(1)

        XCTAssertTrue(model.escape())
        XCTAssertEqual(model.query, "")
        XCTAssertEqual(model.cursor, 0)
        XCTAssertFalse(model.escape())
    }

    func testCursorFollowsItsRowWhenTheListChanges() {
        var model = model()
        model.select(1)
        XCTAssertEqual(model.current?.id, "editor-nvim:/r")

        model.update(suggestion: ActivitySuggestion(suggested: ["agents:session/b", "editor-nvim:/r"]), known: known, held: [], worktrees: [:])

        XCTAssertEqual(model.current?.id, "editor-nvim:/r")
        XCTAssertEqual(model.cursor, 1)
    }

    func testUntouchedCursorStaysOnTheFirstRowWhenTheListGrows() {
        var model = model()

        model.update(suggestion: ActivitySuggestion(suggested: ["agents:session/b", "agents:session/a"]), known: known, held: [], worktrees: [:])

        XCTAssertEqual(model.current?.id, "agents:session/b")
    }
}

final class ActivityPickerTests: XCTestCase {
    func testRowsAreWordTitleWorktreeAndLeaveOutWhatTheTabHolds() {
        let items = ActivityPicker.items(
            [
                Activity(id: "agents:session/a", kind: .session, title: "Fix the cart", root: "/r", word: "session"),
                Activity(id: "editor-nvim:/r", kind: .nvim, title: "nvim", root: "/r", state: .notStarted, word: "nvim"),
                Activity(id: "wiki:page/x", kind: .page, title: "Review flow", word: "page"),
            ],
            held: ["wiki:page/x"],
            worktrees: ["/r": "main"]
        )

        XCTAssertEqual(items.map(\.label), ["session · Fix the cart", "nvim · nvim"])
        XCTAssertEqual(items.map(\.detail), ["main", "main · ↩ Start"])
    }
}
