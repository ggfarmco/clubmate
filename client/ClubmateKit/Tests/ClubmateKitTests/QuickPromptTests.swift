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
