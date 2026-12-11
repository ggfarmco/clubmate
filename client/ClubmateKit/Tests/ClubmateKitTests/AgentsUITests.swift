import XCTest

import ClubmateKit

@MainActor
final class AgentsUITests: XCTestCase {
    func testDictatedTextGoesInAtTheCaretWithSpaces() {
        let model = ComposerModel()
        model.text = "fix the test"
        model.caret = 3

        model.insert("flaky")
        model.insert("voice")

        XCTAssertEqual(model.text, "fix flaky voice the test")
        model.caret = nil
        model.insert("now")
        XCTAssertEqual(model.text, "fix flaky voice the test now")
    }

    func testDroppedImagePathBecomesAnAttachment() {
        let shot = "/var/folders/T/NSIRD_screencaptureui_x/Screenshot 2026-11-16 at 17.14.03.png"
        let files: Set<String> = [shot, "/tmp/a.jpg", "/tmp/notes.txt"]
        let isFile = { files.contains($0) }
        let model = ComposerModel()

        model.text = "look \(shot) here"
        XCTAssertEqual(model.takePastedImages(after: "look  here", isFile: isFile), [shot])
        XCTAssertEqual(model.text, "look  here")
        XCTAssertEqual(model.caret, 5)

        model.text = "'/tmp/a.jpg'\n/var/folders/T/NSIRD_screencaptureui_x/Screenshot\\ 2026-11-16\\ at\\ 17.14.03.png"
        XCTAssertEqual(model.takePastedImages(after: "", isFile: isFile), ["/tmp/a.jpg", shot])
        XCTAssertEqual(model.text, "")

        model.text = "/tmp/a.jpg"
        XCTAssertEqual(model.takePastedImages(after: "a long draft replaced by the drop", isFile: isFile), ["/tmp/a.jpg"])
        XCTAssertEqual(model.text, "")

        for typed in ["/tmp/notes.txt", "/tmp/gone.png", "see /tmp/a.jpg"] {
            model.text = typed
            XCTAssertEqual(model.takePastedImages(after: "", isFile: isFile), [], typed)
            XCTAssertEqual(model.text, typed)
        }
    }

    func testTabPutsTheSuggestedPromptInAnEmptyFieldOnly() {
        let model = ComposerModel()
        XCTAssertNil(model.handle(.accept))
        model.prompt = "Find one small bug"

        XCTAssertEqual(model.handle(.accept), .handled)
        XCTAssertEqual(model.text, "Find one small bug")
        XCTAssertNil(model.handle(.accept))
    }

    func testComposerKeys() throws {
        let model = ComposerModel()
        model.commands = ["review", "compact", "context"].map { ComposerCommand(name: $0, description: "", hint: "") }
        let send = try XCTUnwrap(ComposerKey(keyCode: 36, characters: "\r", command: true, control: false, option: false, shift: false))
        let escape = try XCTUnwrap(ComposerKey(keyCode: 53, characters: "\u{1b}", command: false, control: false, option: false, shift: false))
        let down = try XCTUnwrap(ComposerKey(keyCode: 125, characters: nil, command: false, control: false, option: false, shift: false))
        let enter = try XCTUnwrap(ComposerKey(keyCode: 36, characters: "\r", command: false, control: false, option: false, shift: false))
        XCTAssertNil(ComposerKey(keyCode: 36, characters: "\r", command: false, control: false, option: false, shift: true))
        XCTAssertNil(ComposerKey(keyCode: 36, characters: "\r", command: false, control: false, option: true, shift: false))

        model.text = "  fix it \n"
        XCTAssertEqual(model.handle(send), .send("fix it"))
        XCTAssertEqual(model.handle(enter), .send("fix it"))
        XCTAssertNil(model.handle(escape))
        model.running = true
        XCTAssertEqual(model.handle(escape), .stop)
        model.stepsOut = true
        XCTAssertNil(model.handle(escape), "in Agents Esc steps out and never stops the turn")
        XCTAssertEqual(model.handle(send), .send("fix it"))

        model.text = "/co"
        XCTAssertEqual(model.handle(escape), .handled)
        XCTAssertEqual(model.suggestions, [], "Esc closes the command list first")
        model.text = "/c"
        model.text = "/co"
        XCTAssertEqual(model.suggestions.map(\.name), ["compact", "context"])
        XCTAssertEqual(model.handle(down), .handled)
        XCTAssertEqual(model.handle(enter), .handled)
        XCTAssertEqual(model.text, "/context ")
        XCTAssertEqual(model.suggestions, [])
        XCTAssertEqual(model.handle(enter), .send("/context"))
    }

    func testControlJAndKMoveTheCommandListAndPassWithoutIt() throws {
        let model = ComposerModel()
        model.commands = ["compact", "context"].map { ComposerCommand(name: $0, description: "", hint: "") }
        let down = try XCTUnwrap(ComposerKey(keyCode: 38, characters: "\n", command: false, control: true, option: false, shift: false))
        let up = try XCTUnwrap(ComposerKey(keyCode: 40, characters: "\u{0b}", command: false, control: true, option: false, shift: false))
        XCTAssertNil(model.handle(up), "with no list ⌃K goes on to the Agents pane keys")
        model.text = "/co"
        XCTAssertEqual(model.handle(down), .handled)
        XCTAssertEqual(model.handle(down), .handled)
        XCTAssertEqual(model.handle(up), .handled)
        XCTAssertEqual(model.highlighted, 1)
    }

    func testComposerDraftsSurviveRecreation() {
        let drafts = ComposerDrafts()
        drafts.model(for: "a/composer/0").text = "draft a"
        drafts.model(for: "b/composer/0").text = "draft b"
        XCTAssertEqual(drafts.model(for: "a/composer/0").text, "draft a")
        XCTAssertEqual(drafts.model(for: "b/composer/0").text, "draft b")
    }

    func testSentPromptEchoesUntilTheComposerAfterItShows() {
        let drafts = ComposerDrafts()
        drafts.shown("a/composer/3")
        drafts.model(for: "a/composer/3").text = "first "
        _ = drafts.send("a/composer/3", text: "first")
        drafts.model(for: "a/composer/3").text = "second"
        _ = drafts.send("a/composer/3", text: "second")
        drafts.model(for: "a/composer/3").text = "typing"
        XCTAssertEqual(drafts.echoes.echoes(session: "a").map(\.text), ["first", "second"])
        XCTAssertEqual(drafts.echoes.echoes(session: "b"), [])

        drafts.shown("a/composer/4")
        XCTAssertEqual(drafts.echoes.echoes(session: "a").map(\.text), ["second"])
        XCTAssertEqual(drafts.model(for: "a/composer/4").text, "typing")
        XCTAssertEqual(drafts.model(for: "a/composer/3").text, "")

        drafts.shown("a/composer/0")
        XCTAssertEqual(drafts.echoes.echoes(session: "a"), [])
    }

    func testFailedSendPutsTheTextBackAndLaterEchoesWaitOneComposerLess() {
        let drafts = ComposerDrafts()
        drafts.shown("a/composer/0")
        let first = drafts.send("a/composer/0", text: "first")
        _ = drafts.send("a/composer/0", text: "second")
        drafts.model(for: "a/composer/0").text = "typing"

        drafts.failed(first, text: "first", composer: "a/composer/0")

        XCTAssertEqual(drafts.model(for: "a/composer/0").text, "first\n\ntyping")
        XCTAssertEqual(drafts.echoes.echoes(session: "a").map(\.text), ["second"])
        drafts.shown("a/composer/1")
        XCTAssertEqual(drafts.echoes.echoes(session: "a"), [])
    }

    func testUnsentFormAnswersSurviveLeavingUntilSent() {
        let drafts = ComposerDrafts()
        let form = drafts.form(for: "a/elicitation/1")
        form.values["a/elicitation/1/f/0"] = .string("default")
        form.values["a/elicitation/1/f/1"] = .string("typed")
        form.touch("a/elicitation/1/f/1")
        drafts.left(form: "a/elicitation/1")
        let back = drafts.form(for: "a/elicitation/1")
        XCTAssertNil(back.draft("a/elicitation/1/f/0"))
        XCTAssertEqual(back.draft("a/elicitation/1/f/1"), .string("typed"))
        back.sent()
        drafts.left(form: "a/elicitation/1")
        XCTAssertNil(drafts.form(for: "a/elicitation/1").draft("a/elicitation/1/f/1"))
    }

    func testALeavingViewKeepsAFormAnotherViewStillShows() {
        let drafts = ComposerDrafts()
        let gone = UUID(), shown = UUID()
        let form = drafts.form(for: "agents.main|a/elicitation/1")
        form.mount(gone)
        form.mount(shown)
        form.unmount(gone)
        drafts.left(form: "agents.main|a/elicitation/1")
        XCTAssertTrue(drafts.form(for: "agents.main|a/elicitation/1") === form)
    }

    func testAFormViewThatComesBackGetsTheFormItStillHolds() {
        let drafts = ComposerDrafts()
        var held: FormState? = drafts.form(for: "a/open")
        held?.values["a/open/oi-1"] = .string("Fast")
        drafts.left(form: "a/open")
        XCTAssertTrue(drafts.form(for: "a/open") === held)
        drafts.left(form: "a/open")
        held = nil
        XCTAssertEqual(drafts.form(for: "a/open").values, [:])
    }

    func testOnlyTheNewestViewOfASharedFormSendsIt() {
        let drafts = ComposerDrafts()
        let dismissed = UUID(), reopened = UUID()
        drafts.form(for: "editor-nvim.review|review/sendSheet/1").mount(dismissed)
        let form = drafts.form(for: "editor-nvim.review|review/sendSheet/1")
        form.mount(reopened)
        form.submit()
        XCTAssertEqual([dismissed, reopened].filter(form.sends), [reopened])
        form.unmount(reopened)
        XCTAssertTrue(form.sends(dismissed))
    }

    func testFocusedEmptyComposerIsPerSession() {
        let drafts = ComposerDrafts()
        XCTAssertFalse(drafts.focusedEmpty(session: "a"))
        drafts.focus("a/composer/1", true)
        XCTAssertFalse(drafts.focusedEmpty(session: "a"))
        _ = drafts.model(for: "a/composer/1")
        XCTAssertTrue(drafts.focusedEmpty(session: "a"))
        XCTAssertFalse(drafts.focusedEmpty(session: "b"))
        drafts.model(for: "a/composer/1").text = " "
        XCTAssertFalse(drafts.focusedEmpty(session: "a"))
        drafts.focus("a/composer/1", false)
        drafts.model(for: "a/composer/1").text = ""
        XCTAssertFalse(drafts.focusedEmpty(session: "a"))
    }

    func testDocCardGridFallsBackToIdealWidthWhenProposedInfinity() {
        let grid = DocCardGrid(count: 4, proposed: .infinity, spacing: 8, minWidth: 200, maxWidth: 270)
        XCTAssertEqual(grid.columns, 4)
        XCTAssertEqual(grid.width, 1080)
        XCTAssertEqual(grid.cardWidth, 264)
        XCTAssertEqual(DocCardGrid(count: 4, proposed: 500, spacing: 8, minWidth: 200, maxWidth: 270).cardWidth, 246)
    }

    func testAComposerDraftReplacesTheTextOnlyWhenItsRevGrows() {
        let model = ComposerModel()
        XCTAssertTrue(model.apply(draft: "> quote\n\nnote", rev: 1))
        XCTAssertEqual(model.text, "> quote\n\nnote")
        model.text = "edited"
        XCTAssertFalse(model.apply(draft: "> quote\n\nnote", rev: 1))
        XCTAssertEqual(model.text, "edited")
        model.apply(draft: "second", rev: 2)
        XCTAssertEqual(model.text, "second")
        XCTAssertEqual(model.caret, 6)
    }

    func testTheChatColumnShowsTheSessionOfItsPrompt() {
        let hide = SDUINode(type: "button", id: "chat/hide", props: ["corner": .bool(true)])
        let column = SDUINode(type: "stack", children: [SDUINode(type: "header", children: [hide]), SDUINode(type: "composer", id: "agt_1/composer/0")])

        XCTAssertEqual(AgentsSection.shownSession(column), "agt_1")
    }
}
