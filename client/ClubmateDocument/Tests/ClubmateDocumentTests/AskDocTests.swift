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

    func testQuestionStatesAreDrawn() async throws {
        let (page, _) = try await open()
        let drawn = try await run(page, """
            const q = (id) => document.querySelector(`section[data-q="${id}"]`)
            const text = (el) => el?.textContent.replace(/\\s+/g, ' ').trim()
            return {
                folded: [...document.querySelectorAll('section.is-folded')].map((s) => s.dataset.q),
                approve: [q('approve').querySelector('.ring'), q('approve').querySelector('.cq-chip'), q('approve').querySelector('.ft'), q('approve').querySelector('.tag'), q('approve').querySelector('.about')].map(text),
                mark: text(q('approve').querySelector('.mark')),
                unmarked: q('backoff').querySelector('.mark') === null,
                other: text(q('backoff').querySelector('.ft')),
                options: [...q('backport').querySelectorAll('.cq-opt')].map((o) => o.className.replace('cq-opt', '').trim() || 'option'),
                multi: text(q('backport').querySelector('.cq-meta')),
                note: text(q('backport').querySelector('.cq-note')),
                rule: q('backport').querySelectorAll('.cq-rule').length,
                field: q('release-note').querySelectorAll('textarea').length,
                bars: document.querySelectorAll('#ask-outline .ol-row').length,
                badge: text(document.querySelector('.ask-badge')),
            }
            """) as? [String: Any]
        XCTAssertEqual(drawn?["folded"] as? [String], ["approve", "backoff", "changelog"])
        XCTAssertEqual(drawn?["approve"] as? [String], ["1", "Approve", "Approve and merge", "recommended", "↑ Figure 1"])
        XCTAssertEqual(drawn?["mark"] as? String, "from the card")
        XCTAssertEqual(drawn?["unmarked"] as? Bool, true)
        XCTAssertEqual(drawn?["other"] as? String, "Other: Cap at 30 s, but keep the jitter")
        XCTAssertEqual(drawn?["options"] as? [String], ["option", "option", "other", "none"])
        XCTAssertEqual(drawn?["multi"] as? String, "any that apply↑ Figure 2")
        XCTAssertEqual(drawn?["note"] as? String, "these two, but 0.8 needs its own PR")
        XCTAssertEqual(drawn?["rule"] as? Int, 1)
        XCTAssertEqual(drawn?["field"] as? Int, 1)
        XCTAssertEqual(drawn?["bars"] as? Int, 15)
        XCTAssertEqual(drawn?["badge"] as? String, "needs you")
    }

    func testNoneOfTheseIsTheOnlyTick() async throws {
        let (page, _) = try await open { object in
            var questions = object["questions"] as! [[String: Any]]
            questions[3]["none"] = ["picked": true]
            questions[3]["answered"] = true
            object["questions"] = questions
        }
        _ = try await run(page, "return window.clubmate.askFocus('b16', false)")
        let picked = try await run(page, "return [...document.querySelectorAll('section[data-q=\"backport\"] .cq-opt.picked')].map((o) => o.className.includes('none') ? 'none' : o.dataset.value)") as? [String]
        XCTAssertEqual(picked, ["none"])
    }

    func testAnswersPostTheirEvents() async throws {
        let (page, events) = try await open()
        _ = try await run(page, "document.querySelector('section[data-q=\"backport\"] .cq-opt[data-value=\"2\"]').click()")
        try await expectEvent(events, ["op": "pick", "q": "backport", "value": "2"], after: 0)
        _ = try await run(page, "document.querySelector('section[data-q=\"backport\"] .cq-opt.none').click()")
        try await expectEvent(events, ["op": "none", "q": "backport"], after: 1)
        _ = try await run(page, "document.querySelector('section[data-q=\"backport\"] .cq-opt.other').click()")
        try await submit(page, "section[data-q=\"backport\"] textarea", "Both, 0.8 first")
        try await expectEvent(events, ["op": "other", "q": "backport", "text": "Both, 0.8 first"], after: 2)
        try await key(page, "c")
        try await submit(page, "section[data-q=\"backport\"] textarea", "two PRs")
        try await expectEvent(events, ["op": "note", "q": "backport", "text": "two PRs"], after: 3)
        _ = try await run(page, "return window.clubmate.askFocus('b1', false)")
        try await key(page, "c")
        try await submit(page, ".cm-comment.edit textarea", "Say why 1 s")
        try await expectEvent(events, ["op": "comment", "b": "b1", "text": "Say why 1 s"], after: 4)
        try await submit(page, ".cm-docnote textarea", "Merge after mira-o answers")
        try await expectEvent(events, ["op": "docNote", "text": "Merge after mira-o answers"], after: 5)
        try await key(page, "a")
        try await expectEvent(events, ["op": "aside", "b": "b1"], after: 6)
        _ = try await run(page, "document.querySelector('section[data-q=\"release-note\"]')")
        try await submit(page, "section[data-q=\"release-note\"] textarea", "Sync retries on 429.")
        try await expectEvent(events, ["op": "text", "q": "release-note", "text": "Sync retries on 429."], after: 7)
    }

    func testHoverButtonsLightboxControlsAndDrawingTextKeepTheirRoomAtTheMacGutter() async throws {
        let (page, _) = try await open(width: 640, inset: 8)
        let got = try await run(page, """
            const p = document.querySelector('p[data-b="b1"]');
            p.dispatchEvent(new MouseEvent('mouseover', { bubbles: true }));
            const [plus, aside] = [...document.querySelectorAll('#ask-hover button')].map((b) => b.getBoundingClientRect());
            const text = p.getBoundingClientRect();
            document.querySelector('figure[data-fig="f2"] .fh .enlarge').click();
            const pad = parseFloat(getComputedStyle(document.querySelector('.lightbox-button')).paddingLeft);
            window.clubmate.lightbox.close();
            const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
            const mono = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
            mono.setAttribute('font-family', 'monospace');
            document.querySelector('figure[data-fig="f2"] .fb').append(svg, mono);
            return [plus.right <= text.left, aside.left >= text.right, pad > 0, getComputedStyle(svg).fontFamily.includes('system-ui'), getComputedStyle(mono).fontFamily === 'monospace'];
            """) as? [Bool]
        XCTAssertEqual(got, [true, true, true, true, true])
    }

    func testNativeZoomHandsTheFigureToTheAppAndItsCommentOpensTheBand() async throws {
        let (page, _) = try await open(width: 390, height: 800, nativeChrome: true, nativeZoom: true)
        var figures: [DocumentFigure] = []
        page.onEnlarge = { figures.append($0) }
        _ = try await run(page, "document.querySelector('figure[data-fig=\"f2\"] .fh .enlarge').click()")
        try await waitUntil { !figures.isEmpty }
        let figure = try XCTUnwrap(figures.first)
        XCTAssertEqual(figure.title, "Figure 2 \u{00b7} chart")
        try await waitUntil { figure.image != nil }
        let image = try XCTUnwrap(figure.image)
        XCTAssertGreaterThan(CGFloat(image.width) / figure.scale, 300)
        XCTAssertEqual(figure.scale, DocumentFigure.zoom, accuracy: 0.05)
        let bar = try await run(page, "return getComputedStyle(document.querySelector('.lightbox-bar')).display") as? String
        XCTAssertEqual(bar, "none")
        try await waitUntil { try await self.run(page, "return document.querySelector('.lightbox').hidden") as? Bool == true }
        try XCTUnwrap(figure.comment)()
        try await waitUntil { try await self.run(page, "return document.activeElement?.closest('figure[data-fig=\"f2\"]') != null || document.activeElement?.closest('.cm-comment') != null") as? Bool == true }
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

    func testFooterShowsAllAnsweredWhenNothingIsLeft() async throws {
        let (page, _) = try await open(dock: true) { object in
            var footer = object["footer"] as! [String: Any]
            footer["left"] = ""
            footer["leftUrgent"] = ""
            footer["next"] = NSNull()
            footer["all"] = "All 5 answered"
            object["footer"] = footer
        }
        let left = try await run(page, "return document.querySelector('#ask-footer .left').textContent") as? String
        XCTAssertEqual(left, "All 5 answered")
    }

    func testSendWithOpenQuestionsMovesToTheFirstOneAndSendsNothing() async throws {
        let (page, events) = try await open(dock: true)
        try await key(page, "Enter", meta: true)
        let moved = try await run(page, "return [document.querySelector('section.is-focus')?.dataset.q, document.querySelector('#ask-footer .left').textContent, document.querySelector('#ask-footer .left').className]") as? [String]
        XCTAssertEqual(moved, ["backport", "↑ 2 left", "left urgent"])
        XCTAssertTrue(events.all.isEmpty)
    }

    func testSendPostsWhenTheStateIsReady() async throws {
        let (page, events) = try await open { object in
            var footer = object["footer"] as! [String: Any]
            footer["send"] = ["label": "Send answers", "ready": true, "a11y": "Send"]
            object["footer"] = footer
        }
        try await key(page, "Enter", meta: true)
        try await expectEvent(events, ["op": "send"], after: 0)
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

    func testChartIsDrawnAgainAtTheColumnWidth() async throws {
        let (page, _) = try await open(width: 800)
        let script = "const svg = document.querySelector('figure[data-kind=\"chart\"] svg.chart'); return [svg.viewBox.baseVal.width, svg.querySelectorAll('rect.bar').length, svg.querySelector('title').textContent]"
        let wide = try await run(page, script) as? [Any]
        XCTAssertEqual(wide?[1] as? Int, 8)
        page.webView.frame = CGRect(x: 0, y: 0, width: 480, height: 700)
        try await waitUntil { (try await self.run(page, script) as? [Any])?[0] as? Double != wide?[0] as? Double }
        let narrow = try await run(page, script) as? [Any]
        XCTAssertLessThan(narrow?[0] as? Double ?? 9999, wide?[0] as? Double ?? 0)
        XCTAssertEqual(narrow?[1] as? Int, 8)
        XCTAssertEqual(narrow?[2] as? String, "Syncs that failed on 429 · last 4 weeks")
    }

    func testFailedDiagramShowsTheErrorAndTheSourceAndReportsIt() async throws {
        let body = try fixture("askdoc-body", "html").replacingOccurrences(of: "<pre class=\"mermaid\">(?s:.*?)</pre>", with: "<pre class=\"mermaid\">flowchart LR\n  A --&gt;</pre>", options: .regularExpression)
        let (page, events) = try await open(body: body)
        try await waitUntil { !events.all.isEmpty }
        XCTAssertEqual(events.all[0]["op"] as? String, "mermaidError")
        XCTAssertEqual(events.all[0]["fig"] as? String, "f1")
        let failed = try await run(page, """
            const f = document.querySelector('figure[data-fig="f1"] .failed')
            return [f?.querySelector('.m b')?.textContent, f?.querySelector('pre')?.textContent, f?.querySelectorAll('button').length, document.querySelector('figure[data-fig="f1"] .mermaid-diagram') == null]
            """) as? [Any]
        XCTAssertEqual(failed?[0] as? String, "Couldn't draw this diagram")
        XCTAssertEqual(failed?[1] as? String, "flowchart LR\n  A -->\n")
        XCTAssertEqual(failed?[2] as? Int, 2)
        XCTAssertEqual(failed?[3] as? Bool, true)
    }

    func testExcerptFrameShowsLinesStaleLineAndOpenInNvimOnTheMacOnly() async throws {
        let probe = """
            const x = document.querySelector('figure.cm-excerpt')
            const nvim = x.querySelector('.open-nvim')
            return [x.querySelector('.ft').textContent, x.querySelector('.fk').textContent, x.querySelectorAll('.line').length, x.querySelector('.line').dataset.n, x.querySelector('.stale').textContent, getComputedStyle(nvim).display !== 'none']
            """
        let (phone, _) = try await open { object in
            object["excerpts"] = ["x1": ["stale": "PR updated since 3f9c2e1"]]
        }
        let off = try await run(phone, probe) as? [Any]
        XCTAssertEqual(off?[0] as? String, "sync/client.go:40")
        XCTAssertEqual(off?[1] as? String, "lines 40–46 · 3f9c2e1")
        XCTAssertEqual(off?[2] as? Int, 7)
        XCTAssertEqual(off?[3] as? String, "40")
        XCTAssertEqual(off?[4] as? String, "PR updated since 3f9c2e1")
        XCTAssertEqual(off?[5] as? Bool, false)
        let (mac, events) = try await open(dock: true)
        let on = try await run(mac, probe) as? [Any]
        XCTAssertEqual(on?[4] as? String, "")
        XCTAssertEqual(on?[5] as? Bool, true)
        _ = try await run(mac, "document.querySelector('.open-nvim').click()")
        try await expectEvent(events, ["op": "openFile", "x": "x1"], after: 0)
    }

    func testExcerptThatCannotBeReadShowsTheReasonInsteadOfCode() async throws {
        let body = try fixture("askdoc-body", "html").replacingOccurrences(of: "<pre class=\"chroma\">(?s:.*?)</pre>", with: "", options: .regularExpression)
            .replacingOccurrences(of: "data-range=", with: "data-missing=\"Couldn't read sync/client.go:40–46 at 3f9c2e1.\" data-reason=\"The file has 48 lines at this commit.\" data-range=")
        let (page, _) = try await open(body: body)
        let missing = try await run(page, """
            const x = document.querySelector('figure.cm-excerpt')
            return [x.querySelector('.missing .m').textContent, x.querySelector('.why').textContent, x.querySelector('pre') == null, x.querySelectorAll('.missing button').length]
            """) as? [Any]
        XCTAssertEqual(missing?[0] as? String, "Couldn't read sync/client.go:40–46 at 3f9c2e1.")
        XCTAssertEqual(missing?[1] as? String, "The file has 48 lines at this commit.")
        XCTAssertEqual(missing?[2] as? Bool, true)
        XCTAssertEqual(missing?[3] as? Int, 2)
    }

    func testAnsweredDocIsReadOnlyAndShowsTheSentFooter() async throws {
        let (page, events) = try await open(dock: true) { object in
            object["readOnly"] = true
            object["state"] = "answered"
            object["badge"] = ["text": "answered", "tone": "success"]
            var questions = object["questions"] as! [[String: Any]]
            for i in questions.indices {
                questions[i]["answered"] = true
                if questions[i]["folded"] is NSNull { questions[i]["folded"] = ["prefix": NSNull(), "text": "0.9.4, 0.8 LTS", "tag": NSNull()] }
            }
            object["questions"] = questions
            var footer = object["footer"] as! [String: Any]
            footer["sent"] = ["line": "Sent · 5 answers · 3 comments", "nextLabel": "Next waiting:", "next": ["label": "Rate-limit notices · 1 question", "session": "agt_2"], "none": "Nothing else waits for you", "back": "Back"]
            object["footer"] = footer
        }
        let drawn = try await run(page, """
            return [
                document.querySelectorAll('section.is-folded').length,
                [...document.querySelectorAll('section.cq-fold, .cq-fold')].every((b) => b.disabled),
                document.querySelectorAll('.ask-iconbtn[aria-haspopup]').length,
                document.querySelector('#ask-footer .cnt').textContent,
                document.querySelector('#ask-footer .btn.primary').textContent,
                document.querySelectorAll('textarea:not([readonly])').length,
            ]
            """) as? [Any]
        XCTAssertEqual(drawn?[0] as? Int, 5)
        XCTAssertEqual(drawn?[1] as? Bool, true)
        XCTAssertEqual(drawn?[2] as? Int, 0)
        XCTAssertEqual(drawn?[3] as? String, "Sent · 5 answers · 3 comments")
        XCTAssertEqual(drawn?[4] as? String, "Rate-limit notices · 1 questionN")
        XCTAssertEqual(drawn?[5] as? Int, 0)
        try await key(page, "Enter", meta: true)
        let menu = try await run(page, """
            document.querySelector('section.cm-ask').dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 40, clientY: 40 }))
            return document.querySelector('.ask-ctx').hidden
            """) as? Bool
        XCTAssertEqual(menu, true)
        _ = try await run(page, "document.querySelector('#ask-footer .btn.primary').click()")
        try await expectEvent(events, ["op": "next"], after: 0)
    }

    func testNativeChromeDrawsAPlainHeaderAndTheAppRunsItsMenu() async throws {
        let (page, events) = try await open(width: 390, height: 800, nativeChrome: true, mutate: Self.withoutReject)
        let head = try await run(page, """
            const top = document.querySelector('#ask-top');
            return [
                getComputedStyle(top).position,
                top.querySelector('.ask-title').textContent,
                top.querySelector('.ask-line').textContent,
                top.querySelectorAll('button').length,
                document.documentElement.style.getPropertyValue('--top-h'),
            ]
            """) as? [Any]
        XCTAssertEqual(head?[0] as? String, "static")
        XCTAssertEqual(head?[1] as? String, "PR #212 · Retry on 429")
        XCTAssertEqual(head?[2] as? String, "needs you · Claude · asked 09:14 · 5 questions · 1 note · 2 figures")
        XCTAssertEqual(head?[3] as? Int, 0)
        XCTAssertEqual(head?[4] as? String, "0px")
        await page.askMenu("dismiss")
        let sheet = try await run(page, "return document.querySelector('.ask-sheet').hidden") as? Bool
        XCTAssertEqual(sheet, false)
        XCTAssertTrue(events.all.isEmpty)
        await page.askMenu("skipRest")
        try await expectEvent(events, ["op": "skipRest"], after: 0)
    }

    func testRejectIsOfferedInTheHeaderTheMenuAndOnTheKeyInsteadOfTheSheet() async throws {
        let offer: (inout [String: Any]) -> Void = { object in
            object["reject"] = ["label": "Not this approach…", "key": "⌥X"]
            object["menu"] = [["op": "reject", "label": "Not this approach…"], ["op": "skipRest", "label": "Skip the rest"]]
        }
        XCTAssertTrue(DocumentAsk.rejects(try state(offer)))
        XCTAssertFalse(DocumentAsk.rejects(try state(Self.withoutReject)))
        let (page, events) = try await open(width: 1100, mutate: offer)
        let drawn = try await run(page, """
            const button = document.querySelector('.ask-reject')
            button.click()
            document.querySelector('.ask-iconbtn[aria-haspopup]').click()
            const rows = [...document.querySelectorAll('.ask-menu button')]
            rows[0].click()
            const press = (target) => target.dispatchEvent(new KeyboardEvent('keydown', { key: '≈', code: 'KeyX', altKey: true, bubbles: true }))
            press(document.querySelector('.cm-docnote textarea'))
            press(document)
            return [button.textContent, getComputedStyle(button.querySelector('.lbl')).display, button.parentElement.lastElementChild.getAttribute('aria-label'), ...rows.map((r) => r.textContent), document.querySelector('.ask-sheet').hidden ? 'no sheet' : 'sheet']
            """) as? [String]
        XCTAssertEqual(drawn, ["Not this approach…⌥X", "block", "More", "Not this approach…⌥X", "Skip the rest", "no sheet"])
        try await waitUntil { events.all.count >= 3 }
        XCTAssertEqual(events.all.compactMap { $0["op"] as? String }, ["reject", "reject", "reject"])
        page.webView.frame = CGRect(x: 0, y: 0, width: 600, height: 700)
        try await waitUntil { try await self.run(page, "return getComputedStyle(document.querySelector('.ask-reject .lbl')).display") as? String == "none" }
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

    func testCancelledDocWithNoFooterShowsNoSendBar() async throws {
        let (page, _) = try await open(dock: true) { object in
            object["readOnly"] = true
            object["state"] = "cancelled"
            object["footer"] = NSNull()
        }
        let hidden = try await run(page, "return document.querySelector('#ask-footer').hidden") as? Bool
        XCTAssertEqual(hidden, true)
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
