import XCTest

private final class Frames: @unchecked Sendable {
    var last: Data?
    var same = 0
}

@MainActor
final class GitHubShotsUITests: XCTestCase {
    private var out = URL(filePath: "/dev/null")
    private var env: [String: String] { ProcessInfo.processInfo.environment }

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipUnless(env["GITHUB_SHOTS"] != nil, "run with TEST_RUNNER_GITHUB_SHOTS=<dir> (design/github-brief/shots/shoot.sh)")
        out = URL(filePath: env["GITHUB_SHOTS"] ?? "", directoryHint: .isDirectory)
        try FileManager.default.createDirectory(at: out, withIntermediateDirectories: true)
    }

    func testShots() throws {
        let link = try XCTUnwrap(env["GITHUB_PAIR"])
        let workspace = try XCTUnwrap(env["GITHUB_WORKSPACE"])
        let title = try XCTUnwrap(env["GITHUB_SESSION_TITLE"])
        XCUIDevice.shared.appearance = .dark
        let app = XCUIApplication()
        app.launchArguments = ["-autoConfirmPairing", "YES", "-pair", link, "-storeShots", "YES", "-workspace", workspace, "-open", "agents"]
        app.launch()
        let allow = XCUIApplication(bundleIdentifier: "com.apple.springboard").buttons["Allow"]
        if allow.waitForExistence(timeout: 15) {
            allow.tap()
        }

        let row = app.staticTexts[title].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 30 * scale))
        steady()
        if env["GITHUB_ROW"] != nil {
            shot("readme-phone-agents")
            app.staticTexts["Morning brief"].firstMatch.tap()
            let reply = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Today I would fix")).firstMatch
            XCTAssertTrue(reply.waitForExistence(timeout: 20 * scale))
            steady()
            shot("readme-phone-brief")
            return
        }
        let answering = env["GITHUB_ANSWER"] != nil
        if !answering {
            shot("phone-agents")
        }

        row.tap()
        let open = app.buttons["askdoc.card.open"].firstMatch
        XCTAssertTrue(open.waitForExistence(timeout: 20 * scale))
        steady()
        if !answering {
            shot("phone-ask")
        }

        open.tap()
        XCTAssertTrue(app.buttons["askdoc.answer.send"].waitForExistence(timeout: 20 * scale))
        let choice = app.webViews.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "Never count")).firstMatch
        if !choice.waitForExistence(timeout: 20 * scale) {
            try? app.debugDescription.write(to: out.appending(path: "phone-askdoc-tree.txt"), atomically: true, encoding: .utf8)
        }
        XCTAssertTrue(choice.exists)
        steady()
        guard answering else {
            shot("phone-askdoc")
            return
        }
        for _ in 0..<12 where choice.frame.maxY > app.frame.height * 0.75 {
            app.webViews.firstMatch.swipeUp(velocity: .slow)
        }
        XCTAssertLessThan(choice.frame.maxY, app.frame.height * 0.75)
        choice.tap()
        let send = app.buttons["askdoc.answer.send"].firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 20 * scale))
        XCTAssertTrue(send.wait(for: \.isEnabled, toEqual: true, timeout: 20 * scale))
        send.tap()
        XCTAssertTrue(send.waitForNonExistence(timeout: 20 * scale))
        let back = app.buttons["askdoc.answer.back"].firstMatch
        if back.waitForExistence(timeout: 5 * scale) {
            back.tap()
        }
        let passed = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "waits for the land gate")).firstMatch
        if !passed.waitForExistence(timeout: 30 * scale) {
            shot("phone-fail")
            try? app.debugDescription.write(to: out.appending(path: "phone-fail-tree.txt"), atomically: true, encoding: .utf8)
        }
        XCTAssertTrue(passed.exists)
        steady()
        shot("phone-answered")
    }

    private var scale: Double {
        env["TEST_TIMEOUT_SCALE"].flatMap(Double.init).flatMap { $0 > 0 ? $0 : nil } ?? 3
    }

    private func steady() {
        let frames = Frames()
        let predicate = NSPredicate { _, _ in
            let data = XCUIScreen.main.screenshot().pngRepresentation
            frames.same = data == frames.last ? frames.same + 1 : 0
            frames.last = data
            return frames.same >= 5
        }
        _ = XCTWaiter().wait(for: [XCTNSPredicateExpectation(predicate: predicate, object: nil)], timeout: 5 * scale)
    }

    private func shot(_ name: String) {
        let screenshot = XCUIScreen.main.screenshot()
        let attachment = XCTAttachment(screenshot: screenshot)
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
        try? screenshot.pngRepresentation.write(to: out.appending(path: name + ".png"))
    }
}
