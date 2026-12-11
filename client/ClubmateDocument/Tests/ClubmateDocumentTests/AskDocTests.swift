import Foundation
import WebKit
import XCTest

@testable import ClubmateDocument

@MainActor
final class AskDocTests: XCTestCase {
    private final class Events {
        var all: [[String: Any]] = []
        var json: [String] = []
    }

    private func fixture(_ name: String, _ ext: String) throws -> String {
        try String(contentsOf: XCTUnwrap(Bundle.module.url(forResource: name, withExtension: ext, subdirectory: "Fixtures")), encoding: .utf8)
    }

    private func state(_ mutate: (inout [String: Any]) -> Void = { _ in }) throws -> String {
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(fixture("askdoc-state", "json").utf8)) as? [String: Any])
        mutate(&object)
        return String(decoding: try JSONSerialization.data(withJSONObject: object), as: UTF8.self)
    }

    private static func withoutReject(_ object: inout [String: Any]) {
        object["reject"] = nil
        object["menu"] = [["op": "dismiss", "label": "Dismiss…", "tone": "danger"], ["op": "skipRest", "label": "Skip the rest"]]
    }

    private func open(width: CGFloat = 1100, height: CGFloat = 700, dock: Bool = false, nativeChrome: Bool = false, nativeZoom: Bool = false, inset: Double? = nil, body: String? = nil, mutate: (inout [String: Any]) -> Void = { _ in }) async throws -> (DocumentController, Events) {
        let page = DocumentController(kind: .ask)
        let events = Events()
        page.onAsk = { json in
            events.json.append(json)
            if let object = try? JSONSerialization.jsonObject(with: Data(json.utf8)) as? [String: Any] { events.all.append(object) }
        }
        page.webView.frame = CGRect(x: 0, y: 0, width: width, height: height)
        var theme = DocumentTheme.mate(dark: true)
        theme.dock = dock
        theme.nativeChrome = nativeChrome
        theme.nativeZoom = nativeZoom
        theme.inset = inset
        let html = try body ?? fixture("askdoc-body", "html")
        page.show(DocumentContent(path: "ask:ask-3", html: html, rev: 1, kind: .ask, ask: try state(mutate)), theme: theme, size: .fill)
        await page.settled()
        return (page, events)
    }

    private func run(_ page: DocumentController, _ script: String) async throws -> Any? {
        try await page.webView.callAsyncJavaScript(script, contentWorld: .page)
    }

    private func key(_ page: DocumentController, _ key: String, meta: Bool = false) async throws {
        _ = try await run(page, "document.dispatchEvent(new KeyboardEvent('keydown', { key: \(jsString(key)), metaKey: \(meta), bubbles: true }))")
    }

    private func submit(_ page: DocumentController, _ field: String, _ text: String) async throws {
        _ = try await run(page, "const ta = document.querySelector(\(jsString(field))); ta.value = \(jsString(text)); ta.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))")
    }

    private func jsString(_ s: String) -> String {
        String(decoding: (try? JSONEncoder().encode(s)) ?? Data(), as: UTF8.self)
    }

    private func expectEvent(_ events: Events, _ expected: [String: String], after count: Int, file: StaticString = #filePath, line: UInt = #line) async throws {
        try await waitUntil { events.all.count > count }
        let got = events.all[count].compactMapValues { $0 as? String }
        XCTAssertEqual(got, expected, file: file, line: line)
    }

    func testUpdatePicksSetAskForANewStateOfTheSameBody() {
        let a = DocumentContent(path: "ask:1", html: "<p>1</p>", rev: 1, kind: .ask, ask: "{\"rev\":1}")
        let b = DocumentContent(path: "ask:1", html: "<p>1</p>", rev: 1, kind: .ask, ask: "{\"rev\":2}")
        let c = DocumentContent(path: "ask:1", html: "<p>2</p>", rev: 2, kind: .ask, ask: "{\"rev\":2}")
        XCTAssertEqual(DocumentPage.update(old: a, new: b), .setAsk)
        XCTAssertEqual(DocumentPage.update(old: a, new: a), .none)
        XCTAssertEqual(DocumentPage.update(old: b, new: c), .replaceBody)
    }

    func testAFigureNoHostHoldsTakesNoSnapshot() async throws {
        let (page, _) = try await open(width: 390, height: 800, nativeChrome: true, nativeZoom: true)
        weak var dropped: DocumentFigure?
        page.onEnlarge = { dropped = $0 }
        _ = try await run(page, """
            const lb = window.clubmate.lightbox;
            const measure = lb.measure;
            window.measured = 0;
            lb.measure = () => { window.measured += 1; return measure(); };
            document.querySelector('figure[data-fig="f2"] .fh .enlarge').click();
            """)
        try await waitUntil { try await self.run(page, "return document.querySelector('.lightbox-stage').childElementCount === 0") as? Bool == true }
        XCTAssertNil(dropped)
        let state = try await run(page, "return [window.measured, document.querySelector('.lightbox').hidden]") as? [Any]
        XCTAssertEqual(state?[0] as? Int, 0)
        XCTAssertEqual(state?[1] as? Bool, true)
    }

    func testSetAskKeepsAnOpenFieldItsTextAndTheScroll() async throws {
        let (page, _) = try await open(height: 360)
        _ = try await run(page, "return window.clubmate.askFocus('b1', false)")
        try await key(page, "c")
        _ = try await run(page, "const ta = document.querySelector('.cm-comment.edit textarea'); ta.value = 'half a thought'; ta.dataset.same = '1'; window.scrollTo(0, 240)")
        let before = try await run(page, "return window.scrollY") as? Double
        let next = try state { object in
            object["rev"] = 13
            object["title"] = "PR #212 · renamed"
        }
        page.show(DocumentContent(path: "ask:ask-3", html: try fixture("askdoc-body", "html"), rev: 1, kind: .ask, ask: next), theme: .mate(dark: true), size: .fill)
        await page.settled()
        let kept = try await run(page, """
            const ta = document.querySelector('.cm-comment.edit textarea')
            return [document.querySelector('.ask-title').textContent, ta?.dataset.same, ta?.value, document.activeElement === ta, window.scrollY]
            """) as? [Any]
        XCTAssertEqual(kept?[0] as? String, "PR #212 · renamed")
        XCTAssertEqual(kept?[1] as? String, "1")
        XCTAssertEqual(kept?[2] as? String, "half a thought")
        XCTAssertEqual(kept?[3] as? Bool, true)
        XCTAssertEqual(kept?[4] as? Double, before)
    }

    func testChangeCopyMarksTheChangeAndEscCancelsIt() async throws {
        let (page, events) = try await open(dock: true) { object in
            object["change"] = ["badge": "changing", "banner": "Changing your answers. Claude already has the first ones; only changes are sent.", "cancel": "Cancel", "cancelKey": "⎋"]
            var questions = object["questions"] as! [[String: Any]]
            questions[0]["changed"] = "changed · was Hold"
            questions[3]["changed"] = "changed · was 0.9.4, 0.8 LTS"
            object["questions"] = questions
            var footer = object["footer"] as! [String: Any]
            footer["count"] = "1 change"
            footer["comments"] = ""
            footer["next"] = NSNull()
            footer["left"] = ""
            footer["all"] = "All 5 answered"
            footer["send"] = ["label": "Send changes", "ready": true, "a11y": "Send changes"]
            object["footer"] = footer
        }
        let drawn = try await run(page, """
            const text = (s) => document.querySelector(s)?.textContent
            return [
                text('.ask-badge'), text('.ask-banner b'), text('.ask-banner span'),
                text('section.is-folded[data-q="approve"] .cq-changed'), text('section[data-q="backport"] .cq-head .cq-changed'),
                text('#ask-footer .cnt'), text('#ask-footer .left'), text('#ask-footer .cancel'), text('#ask-footer .btn.primary'),
                String(document.querySelectorAll('#ask-footer .skip, #ask-footer .bars').length),
            ]
            """) as? [String]
        XCTAssertEqual(drawn, ["changing", "Changing your answers.", "Changing your answers. Claude already has the first ones; only changes are sent.", "changed · was Hold", "changed · was 0.9.4, 0.8 LTS", "1 change", "", "Cancel⎋", "Send changes⌘↩", "0"])
        _ = try await run(page, """
            document.querySelector('figure[data-fig="f2"] .fh .enlarge').click()
            document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
            """)
        try await key(page, "Enter", meta: true)
        try await expectEvent(events, ["op": "send"], after: 0)
        try await key(page, "Escape")
        try await expectEvent(events, ["op": "cancelChange"], after: 1)
        _ = try await run(page, "document.querySelector('#ask-footer .cancel').click()")
        try await expectEvent(events, ["op": "cancelChange"], after: 2)
    }

    func testClickOnAnOptionSurvivesTheBlurOfAnOpenField() async throws {
        let (page, events) = try await open()
        _ = try await run(page, "document.querySelector('section[data-q=\"backport\"] .cq-opt.other').click()")
        let survived = try await run(page, """
            const ta = document.querySelector('section[data-q="backport"] textarea')
            ta.value = 'Both'
            const option = document.querySelector('section[data-q="backport"] .cq-opt[data-value="1"]')
            option.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
            ta.dispatchEvent(new FocusEvent('blur'))
            const same = option.isConnected
            option.click()
            document.dispatchEvent(new MouseEvent('mouseup', { bubbles: true }))
            return same
            """) as? Bool
        XCTAssertEqual(survived, true)
        try await expectEvent(events, ["op": "other", "q": "backport", "text": "Both"], after: 0)
        try await expectEvent(events, ["op": "pick", "q": "backport", "value": "1"], after: 1)
    }

    private func picked(_ page: DocumentController) async throws -> [String]? {
        try await run(page, "return [...document.querySelectorAll('section[data-q=\"backport\"] .cq-opt.picked')].map((o) => o.dataset.value)") as? [String]
    }

    private func pick(_ page: DocumentController, _ value: String) async throws {
        _ = try await run(page, "document.querySelector('section[data-q=\"backport\"] .cq-opt[data-value=\"\(value)\"]').click()")
    }

    func testAPickShowsAndSendsBeforeThePluginAnswers() async throws {
        let onlyBackportOpen: (inout [String: Any]) -> Void = { object in
            object["questions"] = (object["questions"] as! [[String: Any]]).filter { $0["id"] as? String != "release-note" }
        }
        let (page, events) = try await open(mutate: onlyBackportOpen)
        try await pick(page, "1")
        var shown = try await picked(page)
        XCTAssertEqual(shown, ["1"])
        _ = try await run(page, "window.clubmate.setAsk(\(jsString(state(onlyBackportOpen))))")
        shown = try await picked(page)
        XCTAssertEqual(shown, ["1"], "a state from before the pick keeps it")
        try await key(page, "Enter", meta: true)
        try await expectEvent(events, ["op": "send"], after: 1)
        _ = try await run(page, "window.clubmate.setAsk(\(jsString(state { $0["rev"] = 13 })))")
        shown = try await picked(page)
        XCTAssertEqual(shown, [], "the state after the pick is the truth")
    }

    func testARefusedEventGoesAndTheOthersStay() async throws {
        let (page, events) = try await open()
        try await pick(page, "1")
        _ = try await run(page, "return window.clubmate.askFocus('b1', false)")
        try await key(page, "c")
        try await submit(page, ".cm-comment.edit textarea", "Say why a/b")
        _ = try await run(page, "return window.clubmate.askFocus('b16', false)")
        try await pick(page, "2")
        try await waitUntil { events.json.count == 3 }
        await page.askRefused(events.json[0])
        await page.askRefused(events.json[1])
        let shown = try await picked(page)
        XCTAssertEqual(shown, ["2"])
        let comment = try await run(page, "return document.querySelector('.cm-comment[data-for=\"b1\"]')?.textContent ?? ''") as? String
        XCTAssertEqual(comment?.contains("Say why a/b"), false)
    }

    func testEventsWaitForTheReplyBeforeThemAndBackDoesNot() async throws {
        let ask = DocumentAsk()
        var sent: [String] = []
        var reply: CheckedContinuation<Bool, Never>?
        ask.post(#"{"op":"pick"}"#) {
            sent.append("pick")
            return await withCheckedContinuation { reply = $0 }
        }
        ask.post(#"{"op":"send"}"#) {
            sent.append("send")
            return true
        }
        ask.post(#"{"op":"back"}"#) {
            sent.append("back")
            return true
        }
        try await waitUntil { sent.count == 2 && reply != nil }
        XCTAssertEqual(sent, ["pick", "back"])
        reply?.resume(returning: true)
        try await waitUntil { sent.count == 3 }
        XCTAssertEqual(sent.last, "send")
    }

    func testAStateThatComesDuringAPressKeepsTheOptionUnderThePointer() async throws {
        let (page, _) = try await open()
        let next = try state { $0["rev"] = 13 }
        let same = try await run(page, """
            const option = document.querySelector('section[data-q="backport"] .cq-opt[data-value="1"]')
            option.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
            window.clubmate.setAsk(\(jsString(next)))
            return option.isConnected
            """) as? Bool
        XCTAssertEqual(same, true)
    }
}
