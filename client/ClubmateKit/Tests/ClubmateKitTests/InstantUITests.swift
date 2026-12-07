import Foundation
import XCTest

import ClubmateKit
import ClubmateProtocol

@MainActor
final class InstantUITests: XCTestCase {
    private var core: TestCore?

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    private func startCore() async throws -> CoreClient {
        let started = try await TestCore.start()
        core = started
        return try await CoreClient.connect(paths: started.paths)
    }

    func testTraceSplitsAnInteractionIntoCommitMarksAndStalls() {
        var trace = InteractionTrace()

        trace.begin("mouseUp", at: 10)
        trace.mark("container", at: 10.002)
        XCTAssertNil(trace.sleep(at: 10.004))
        trace.wake(at: 10.050)
        trace.mark("slot agents.view/session/agt_1", at: 10.051)
        XCTAssertNil(trace.sleep(at: 10.080))
        trace.wake(at: 10.100)
        XCTAssertNil(trace.sleep(at: 10.105))

        let sample = trace.take()[0]
        XCTAssertEqual(sample.commit, 4)
        XCTAssertEqual(sample.marks, [InteractionMark(name: "container", at: 2, shown: 4), InteractionMark(name: "slot agents.view/session/agt_1", at: 51, shown: 80)])
        XCTAssertEqual(sample.stalls, [InteractionStall(at: 50, ms: 30)])
        XCTAssertEqual(sample.worst, 30)
        XCTAssertTrue(trace.take().isEmpty)
    }

    func testNewSessionOpensItsPartBeforeAnyReplyAndClosesItWhenTheStartFails() async throws {
        let client = try await startCore()
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        let before = store.container

        let opening = store.openNewSession()

        let activity = ActivityID.session(opening.session)
        XCTAssertTrue(opening.session.hasPrefix("agt_"))
        XCTAssertEqual(opening.session.count, 20)
        XCTAssertEqual(store.container.active.keysPart?.activity, activity)
        XCTAssertEqual(store.title(of: activity), "New session")

        opening.done(false)

        XCTAssertEqual(store.container, before)
        XCTAssertFalse(store.pendingSessions.contains(opening.session))
        await store.stop()
        await client.close()
    }
}
