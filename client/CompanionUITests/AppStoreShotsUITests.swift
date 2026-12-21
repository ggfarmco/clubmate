import UIKit
import XCTest

private final class Counter: @unchecked Sendable {
    var frame = CGRect.null
    var data: Data?
    var same = 0
}

@MainActor
final class AppStoreShotsUITests: XCTestCase {
    private static let fixtures = URL(filePath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "CompanionKit/Tests/CompanionKitTests/Fixtures")

    private var out = URL(filePath: "/dev/null")

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipUnless(ProcessInfo.processInfo.environment["APPSTORE_SHOTS"] != nil, "run with TEST_RUNNER_APPSTORE_SHOTS=<dir>")
        let dir = ProcessInfo.processInfo.environment["APPSTORE_SHOTS"] ?? ""
        out = URL(filePath: dir, directoryHint: .isDirectory)
        try FileManager.default.createDirectory(at: out, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws {
        XCUIDevice.shared.orientation = .portrait
    }

    func testShots() throws {
        let pad = UIDevice.current.userInterfaceIdiom == .pad
        XCUIDevice.shared.appearance = .light
        XCUIDevice.shared.orientation = pad ? .landscapeLeft : .portrait
        let app = XCUIApplication()
        app.launchArguments = ["-fixtures", Self.fixtures.path(), "-demoFixtures", try neutralFixtures(), "-fresh", "YES", "-storeShots", "YES"]
        app.launch()
        let tryDemo = app.buttons["demo.try"]
        XCTAssertTrue(tryDemo.waitForExistence(timeout: 20))
        tryDemo.tap()

        let session = app.staticTexts["Refactor the cart total into its own function"].firstMatch
        XCTAssertTrue(session.waitForExistence(timeout: 20))
        if pad {
            let unfold = app.buttons["Show 1 subagents"]
            XCTAssertTrue(unfold.waitForExistence(timeout: 10))
            unfold.tap()
            let child = app.staticTexts["Explain the checkout flow"].firstMatch
            XCTAssertTrue(child.waitForExistence(timeout: 5))
            child.tap()
            XCTAssertTrue(app.staticTexts["Agent is asking"].firstMatch.waitForExistence(timeout: 20))
        }
        still(session)
        shot("01-agents")

        open(app, "Backlog")
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Retry the charge step on 502")).firstMatch.waitForExistence(timeout: 10))
        if pad {
            app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Retry the charge step on 502")).firstMatch.tap()
            XCTAssertTrue(app.buttons["Take back"].waitForExistence(timeout: 10 * scale))
        }
        still(app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Retry the charge step on 502")).firstMatch)
        shot("03-backlog")

        open(app, "Agents")
        app.buttons["shop"].firstMatch.tap()
        let details = app.buttons["Mac Details"]
        XCTAssertTrue(details.waitForExistence(timeout: 10))
        details.tap()
        let keepAwake = app.staticTexts["Keep Awake"]
        XCTAssertTrue(keepAwake.waitForExistence(timeout: 10 * scale))
        still(keepAwake)
        shot("05-mac")
        open(app, "Agents")

        XCTAssertTrue(session.waitForExistence(timeout: 10))
        session.tap()
        let more = app.navigationBars.buttons["More"]
        XCTAssertTrue(more.waitForExistence(timeout: 20))
        let allow = app.buttons["Allow once"]
        XCTAssertTrue(allow.waitForExistence(timeout: 20 * scale))
        still(allow)
        shot("02-session")

        more.tap()
        let docs = app.buttons["Docs"]
        XCTAssertTrue(docs.waitForExistence(timeout: 5))
        docs.tap()
        let retries = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'checkout-retries.md'")).firstMatch
        XCTAssertTrue(retries.waitForExistence(timeout: 5))
        retries.tap()
        XCTAssertTrue(app.navigationBars["Checkout retries"].waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["release stock"].firstMatch.waitForExistence(timeout: 20 * scale))
        steady()
        shot("04-doc")
    }

    private func neutralFixtures() throws -> String {
        let copy = out.appending(path: "fixtures", directoryHint: .isDirectory)
        try? FileManager.default.removeItem(at: copy)
        try FileManager.default.copyItem(at: Self.fixtures, to: copy)
        for file in try FileManager.default.contentsOfDirectory(at: copy, includingPropertiesForKeys: nil) where file.pathExtension == "json" {
            let text = try String(contentsOf: file, encoding: .utf8)
            let neutral = text.replacingOccurrences(of: "Claude", with: "Agent").replacingOccurrences(of: "\"claude\"", with: "\"agent\"")
            if neutral != text { try neutral.write(to: file, atomically: true, encoding: .utf8) }
        }
        return copy.path()
    }

    private func open(_ app: XCUIApplication, _ name: String) {
        let tab = app.tabBars.buttons[name]
        if tab.exists {
            tab.tap()
            return
        }
        let item = app.buttons[name].exists ? app.buttons[name] : app.staticTexts[name]
        XCTAssertTrue(item.waitForExistence(timeout: 10))
        item.tap()
    }

    private var scale: Double {
        ProcessInfo.processInfo.environment["TEST_TIMEOUT_SCALE"].flatMap(Double.init).flatMap { $0 > 0 ? $0 : nil } ?? 3
    }

    private func waitUntil(_ what: String, _ condition: @escaping () -> Bool) {
        let predicate = NSPredicate { _, _ in condition() }
        XCTAssertEqual(XCTWaiter().wait(for: [XCTNSPredicateExpectation(predicate: predicate, object: nil)], timeout: 10 * scale), .completed, what)
    }

    private func still(_ element: XCUIElement) {
        let count = Counter()
        waitUntil("\(element) did not stop moving") {
            let frame = element.frame
            count.same = frame == count.frame && element.isHittable ? count.same + 1 : 0
            count.frame = frame
            return count.same >= 5
        }
    }

    private func steady() {
        let count = Counter()
        waitUntil("the screen did not stop changing") {
            let data = XCUIScreen.main.screenshot().pngRepresentation
            count.same = data == count.data ? count.same + 1 : 0
            count.data = data
            return count.same >= 5
        }
    }

    private func shot(_ name: String) {
        let screenshot = XCUIScreen.main.screenshot()
        let attachment = XCTAttachment(screenshot: screenshot)
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
        try? upright(screenshot).write(to: out.appending(path: name + ".png"))
    }

    private func upright(_ screenshot: XCUIScreenshot) -> Data {
        let image = screenshot.image
        guard XCUIDevice.shared.orientation.isLandscape, let space = CGColorSpace(name: CGColorSpace.sRGB),
              let context = CGContext(data: nil, width: Int(image.size.width * image.scale), height: Int(image.size.height * image.scale), bitsPerComponent: 8, bytesPerRow: 0, space: space, bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)
        else { return screenshot.pngRepresentation }
        context.translateBy(x: 0, y: CGFloat(context.height))
        context.scaleBy(x: image.scale, y: -image.scale)
        UIGraphicsPushContext(context)
        image.draw(at: .zero)
        UIGraphicsPopContext()
        return context.makeImage().flatMap { UIImage(cgImage: $0).pngData() } ?? screenshot.pngRepresentation
    }
}
