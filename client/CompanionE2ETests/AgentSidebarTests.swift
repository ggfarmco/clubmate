import XCTest

final class AgentSidebarTests: E2ETestCase {
    func testDocumentSectionsOffline() throws {
        try mac.setRemote(true)
        addTeardownBlock { [mac] in try mac?.setRemote(true) }
        let root = try XCTUnwrap(mac.folders().first)
        let session = try mac.newSession("Offline sections")
        let app = try launch(open: "push:session/" + session)
        let gap = (1...55).map { "Paragraph " + String($0) }.joined(separator: "\n\n")
        var links = ["# Plum"]
        for file in ["Date", "Fig"] {
            let body = "# \(file)\n\nStart of \(file)\n\n\(gap)\n\n## Result\n\nYellow \(file)\n\n\(gap)\n\n## More\n\nBlue \(file)\n\n\(gap)"
            try mac.write(root + "/" + file + ".md", body)
            links += ["[Read \(file)](\(file).md)", "[Result \(file)](\(file).md#result)", "[More \(file)](\(file).md#more)"]
        }
        try mac.write(root + "/Plum.md", links.joined(separator: "\n\n"))
        _ = try mac.run("docs.present", ["path": root + "/Plum.md"], caller: session, agent: true)
        let plum = app.buttons["Open Plum"].firstMatch
        XCTAssertTrue(plum.waitForExistence(timeout: 20))
        plum.tap()
        let back = app.buttons.matching(NSPredicate(format: "identifier == 'back.chip' OR identifier == 'BackButton'")).firstMatch
        func follow(_ label: String, _ marker: String) {
            let link = app.links[label].firstMatch
            XCTAssertTrue(link.waitForExistence(timeout: 10))
            link.tap()
            let line = text(app, containing: marker)
            XCTAssertTrue(wait(for: line, "exists == true AND hittable == true", timeout: 12), marker)
            screenshot(app, label)
        }
        follow("Read Date", "Start of Date")
        back.tap()
        follow("Result Fig", "Yellow Fig")
        try mac.setRemote(false)
        let offline = text(app, containing: "Offline ·")
        XCTAssertTrue(offline.waitForExistence(timeout: 30))
        app.terminate()
        app.launchArguments = ["-workspace", try mac.workspace()]
        app.launch()
        XCTAssertTrue(offline.waitForExistence(timeout: 20))
        for file in ["Fig", "Date"] {
            for (label, marker) in [("Read", "Start of"), ("More", "Blue"), ("Result", "Yellow")] {
                back.tap()
                follow(label + " " + file, marker + " " + file)
                XCTAssertTrue(offline.waitForExistence(timeout: 5))
            }
        }
        try mac.setRemote(true)
        XCTAssertTrue(wait(for: offline, "exists == false", timeout: 40))
        XCTAssertTrue(text(app, containing: "Yellow Date").isHittable)
    }

    func testDocumentLinksOffline() throws {
        try mac.setRemote(true)
        addTeardownBlock { [mac] in try mac?.setRemote(true) }
        let root = try XCTUnwrap(mac.folders().first)
        let session = try mac.newSession("Offline links")
        let app = try launch(open: "push:session/" + session)
        try mac.write(root + "/Date.md", "# Date\n\nBody of Date")
        try mac.write(root + "/Plum.md", "# Plum\n\n[Read Date](Date.md)")
        _ = try mac.run("docs.present", ["path": root + "/Plum.md"], caller: session, agent: true)
        let plum = app.buttons["Open Plum"].firstMatch
        XCTAssertTrue(plum.waitForExistence(timeout: 20))
        plum.tap()
        let link = app.links["Read Date"].firstMatch
        let date = text(app, containing: "Body of Date")
        let back = app.buttons.matching(NSPredicate(format: "identifier == 'back.chip' OR identifier == 'BackButton'")).firstMatch
        let offline = text(app, containing: "Offline ·")
        let retry = app.buttons["Try Again"].firstMatch
        XCTAssertTrue(link.waitForExistence(timeout: 10))
        try mac.setRemote(false)
        XCTAssertTrue(offline.waitForExistence(timeout: 30))
        link.tap()
        XCTAssertTrue(retry.waitForExistence(timeout: 8))
        screenshot(app, "missing")
        back.tap()
        XCTAssertTrue(link.waitForExistence(timeout: 5))
        try mac.setRemote(true)
        XCTAssertTrue(wait(for: offline, "exists == false", timeout: 40))
        XCTAssertTrue(link.exists)
        try mac.setRemote(false)
        XCTAssertTrue(offline.waitForExistence(timeout: 30))
        link.tap()
        XCTAssertTrue(retry.waitForExistence(timeout: 8))
        try mac.setRemote(true)
        XCTAssertTrue(date.waitForExistence(timeout: 40))
        back.tap()
        XCTAssertTrue(link.waitForExistence(timeout: 5))
        link.tap()
        XCTAssertTrue(date.waitForExistence(timeout: 10))
        try mac.setRemote(false)
        XCTAssertTrue(offline.waitForExistence(timeout: 30))
        app.terminate()
        app.launchArguments = ["-workspace", try mac.workspace()]
        app.launch()
        XCTAssertTrue(date.waitForExistence(timeout: 20))
        for _ in 0..<2 {
            back.tap()
            XCTAssertTrue(link.waitForExistence(timeout: 8))
            link.tap()
            XCTAssertTrue(date.waitForExistence(timeout: 8))
            XCTAssertTrue(offline.waitForExistence(timeout: 8))
        }
        screenshot(app, "saved")
    }

    func testMaterialOffers() throws {
        try mac.setRemote(true)
        let root = try XCTUnwrap(mac.folders().first)
        let session = try mac.newSession("Reports only")
        let app = try launch(open: "push:session/" + session)
        let materials = app.buttons["Materials"].firstMatch
        XCTAssertTrue(materials.waitForExistence(timeout: 20))
        for (command, name) in [("docs.present", "Berry"), ("docs.open", "Plum")] {
            let path = root + "/" + name + ".md"
            try mac.write(path, "# " + name + "\n\nDocument body")
            _ = try mac.run(command, ["path": path], caller: session, agent: true)
        }
        XCTAssertTrue(app.buttons["Open Plum"].firstMatch.waitForExistence(timeout: 10))
        XCTAssertTrue(app.buttons["Open Berry"].firstMatch.waitForExistence(timeout: 10))
        materials.tap()
        XCTAssertTrue(text(app, containing: "Needs you").waitForExistence(timeout: 5))
        XCTAssertTrue(text(app, containing: "Documents").exists)
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Plum'")).firstMatch.tap()
        XCTAssertTrue(text(app, containing: "Document body").waitForExistence(timeout: 8))
        app.buttons["back.chip"].firstMatch.tap()
        XCTAssertTrue(materials.waitForExistence(timeout: 8))
        materials.tap()
        XCTAssertTrue(text(app, containing: "Documents · 2").waitForExistence(timeout: 8))
        XCTAssertFalse(text(app, containing: "Needs you").exists)
        XCTAssertTrue(text(app, containing: "Documents").exists)
    }

    func testPaneKeysKeepDraft() throws {
        try XCTSkipUnless(UIDevice.current.userInterfaceIdiom == .pad, "Requires the split view")
        try mac.setRemote(true)
        let session = try mac.newSession("Check the draft after changing panes")
        let app = try launch(open: "push:session/" + session)
        let editor = app.textViews["composer"].firstMatch
        XCTAssertTrue(editor.waitForExistence(timeout: 20))
        editor.tap()
        app.typeText("green grape")
        app.typeKey("h", modifierFlags: .control)
        XCTAssertTrue(app.descendants(matching: .any)["list.focus"].firstMatch.waitForExistence(timeout: 5))
        app.typeKey("l", modifierFlags: .control)
        app.typeKey(.leftArrow, modifierFlags: .command)
        app.typeKey("k", modifierFlags: .control)
        XCTAssertTrue(app.descendants(matching: .any)["transcript.focus"].firstMatch.waitForExistence(timeout: 5))
        app.typeKey("j", modifierFlags: .control)
        XCTAssertEqual(editor.value as? String, "green grape")
        app.typeText("X")
        XCTAssertEqual(editor.value as? String, "Xgreen grape")
    }

    func testTranscriptKeysAndSend() throws {
        try XCTSkipUnless(UIDevice.current.userInterfaceIdiom == .pad, "Requires iPad keyboard commands")
        try mac.setRemote(true)
        let session = try mac.newSession("Read the last reply")
        let app = try launch(open: "push:session/" + session)
        let editor = app.textViews["composer"].firstMatch
        XCTAssertTrue(editor.waitForExistence(timeout: 20))
        editor.tap()
        app.typeText("pear")
        app.typeKey("k", modifierFlags: .control)
        let marker = app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH 'transcript.bar.'")).firstMatch
        XCTAssertTrue(marker.waitForExistence(timeout: 5))
        let last = marker.identifier
        app.typeKey("k", modifierFlags: [])
        XCTAssertNotEqual(marker.identifier, last)
        app.typeKey("/", modifierFlags: .command)
        XCTAssertTrue(app.descendants(matching: .any)["transcript.keys"].firstMatch.waitForExistence(timeout: 5))
        app.buttons["Done"].firstMatch.tap()
        app.typeKey("i", modifierFlags: [])
        app.typeText("s")
        XCTAssertEqual(editor.value as? String, "pears")
        // XCTest sends HID Return (40) for LF on the iPad simulator.
        app.typeKey("\n", modifierFlags: .command)
        XCTAssertTrue(text(app, containing: "pears").waitForExistence(timeout: 10))
        XCTAssertNotEqual(editor.value as? String, "pears")
    }

    func testFirstBlockAcrossHistoryPages() throws {
        try XCTSkipUnless(UIDevice.current.userInterfaceIdiom == .pad, "Requires iPad keyboard commands")
        try mac.setRemote(true)
        let first = "First orchard prompt"
        // Keep the title distinct so the row query cannot match the header.
        let created = try mac.run("agents.new", ["prompt": first, "title": "Orchard"]) as? [String: Any]
        let session = try XCTUnwrap(created?["session"] as? String)
        // 120 rows exceed the 60-row tail plus one 50-row page.
        for turn in 2...60 {
            eventually("previous turn finished") { try self.status(session) == "done" }
            _ = try mac.run("agents.prompt", ["session": session, "text": "orchard \(turn)"])
        }
        eventually("last turn finished") { try self.status(session) == "done" }
        let app = try launch(open: "push:session/" + session)
        XCTAssertTrue(app.buttons["Show earlier messages"].firstMatch.waitForExistence(timeout: 20))
        app.textViews["composer"].firstMatch.tap()
        app.typeKey("k", modifierFlags: .control)
        let marker = app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH 'transcript.bar.'")).firstMatch
        XCTAssertTrue(marker.waitForExistence(timeout: 5))
        app.typeKey("g", modifierFlags: [])
        app.typeKey("g", modifierFlags: [])
        let prompt = app.staticTexts[first].firstMatch
        eventually("first prompt visible and selected") {
            prompt.exists && prompt.isHittable && marker.exists && prompt.frame.minY <= marker.frame.midY
                && marker.frame.midY <= prompt.frame.maxY
        }
    }

    func testFirstChatAfterGraphBack() throws {
        try XCTSkipUnless(UIDevice.current.userInterfaceIdiom == .pad, "Requires the split view")
        try mac.setRemote(true)
        let session = try mac.newSession("Open this chat after graph navigation")
        let app = try launch(open: "tab:agents")

        func tap(_ button: XCUIElement) {
            XCTAssertTrue(button.waitForExistence(timeout: 15))
            button.tap()
        }

        for label in ["Graphs,", "Opus review,", "Reviewer,"] {
            tap(app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", label)).firstMatch)
        }
        let close = app.buttons["xmark"].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 10))
        tap(app.navigationBars.buttons["BackButton"].firstMatch)
        XCTAssertTrue(close.waitForNonExistence(timeout: 10))
        tap(app.navigationBars.buttons["Show Sidebar"].firstMatch)
        tap(app.buttons["agents.row." + session])
        XCTAssertTrue(app.textViews["composer"].waitForExistence(timeout: 15))
        XCTAssertTrue(text(app, containing: "Open this chat after graph navigation").exists)
    }
}
