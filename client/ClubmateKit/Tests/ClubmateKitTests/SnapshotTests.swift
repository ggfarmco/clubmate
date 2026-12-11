import Foundation
import XCTest

import ClubmateKit

@MainActor
final class SnapshotTests: XCTestCase {
    private var core: TestCore?

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    func testTestModeNeedsScratchDirs() {
        let defaults = ClubmatePaths(state: URL(filePath: "/Users/u/Library/Application Support/clubmate-dev"), runtime: URL(filePath: "/tmp/clubmate-dev-501"), flavor: "dev")
        let scratch = ClubmatePaths(state: URL(filePath: "/tmp/clubmate-test-a/state"), runtime: URL(filePath: "/tmp/clubmate-test-a/run"), flavor: "dev")
        let release = ClubmatePaths(state: scratch.state, runtime: scratch.runtime, flavor: "release")
        let on = ["CLUBMATE_TEST_MODE": "1"]
        XCTAssertTrue(TestMode.enabled(env: on, paths: scratch, defaults: defaults))
        XCTAssertFalse(TestMode.enabled(env: [:], paths: scratch, defaults: defaults))
        XCTAssertFalse(TestMode.enabled(env: on, paths: defaults, defaults: defaults))
        XCTAssertFalse(TestMode.enabled(env: on, paths: release, defaults: defaults))
        XCTAssertEqual(TestMode.suiteName(paths: scratch), "com.clubmate.app.dev.test.clubmate-test-a")
    }

    func testOnlySnapshotFilesAreSwept() {
        XCTAssertTrue(SnapshotFiles.owned("w8294.png"))
        XCTAssertTrue(SnapshotFiles.owned("w12.json"))
        XCTAssertFalse(SnapshotFiles.owned("wallpaper.png"))
        XCTAssertFalse(SnapshotFiles.owned("workflow.json"))
        XCTAssertFalse(SnapshotFiles.owned("w12.txt"))
    }

    func testKeyPressCarriesItsCaller() async throws {
        let core = try await TestCore.start()
        self.core = core
        let client = try await CoreClient.connect(paths: core.paths)
        try await client.register(handles: ["ui.key"])
        let workspace = try await client.createWorkspace(name: "demo")
        let pressed = PressedCallers()
        let press = {
            let said = try await client.uiEvent(UIEvent(workspaceId: workspace.id, slot: "echo.main", nodeId: "say", action: "say", value: .string("hi")))
            let ran = try await client.commandRun(id: "echo.say", workspaceID: workspace.id, args: .object(["text": .string("hi")]))
            return [said.objectValue?["caller"]?.stringValue, ran.objectValue?["caller"]?.stringValue]
        }
        try await waitUntil { (try? await press()) != nil }
        client.keyHandler = { _ in
            pressed.callers += try await Task { try await press() }.value
            return ["monitor"]
        }

        _ = try await client.call(method: "ui.key", params: .object(["keys": .array([.string("opt+1")]), "caller": .string("agt_1")]))
        _ = try await client.call(method: "ui.key", params: .object(["keys": .array([.string("opt+1")])]))
        let after = try await press()

        XCTAssertEqual(pressed.callers, ["agt_1", "agt_1", nil, nil])
        XCTAssertEqual(after, [nil, nil])
        await client.close()
    }

    private func element(_ id: String, source: String = "sdui", frame: Rect, parent: String? = nil, idealWidth: Double? = nil, lineHeight: Double? = nil, textHeight: Double? = nil) -> LayoutElement {
        LayoutElement(id: id, source: source, role: "group", label: id, frame: frame, parent: parent, text: nil, idealWidth: idealWidth, lineHeight: lineHeight, menu: nil, flags: [], textHeight: textHeight)
    }
}

@MainActor
private final class AskedSnapshots {
    var requests: [SnapshotRequest] = []
}

@MainActor
private final class PressedCallers {
    var callers: [String?] = []
}
