import Foundation
import WebKit
import XCTest

@testable import ClubmateDocument

@MainActor
final class ArtifactTests: XCTestCase {
    private func open(_ html: String, remote: Bool = true, onLink: @escaping (DocumentLink) -> Void = { _ in }) async -> DocumentController {
        let page = DocumentController(kind: .artifact)
        page.webView.frame = CGRect(x: 0, y: 0, width: 400, height: 300)
        page.onLink = onLink
        page.show(DocumentContent(path: "/r/out/report.html", html: html, rev: 1, kind: .artifact, remote: remote), theme: .mate(dark: true), size: .fill)
        await page.settled()
        return page
    }

    private func run(_ page: DocumentController, _ script: String) async throws -> Any? {
        try await page.webView.callAsyncJavaScript(script, contentWorld: .page)
    }

    func testArtifactCannotFetch() async throws {
        let page = await open("""
            <html><head><script>window.violations = []; document.addEventListener('securitypolicyviolation', e => window.violations.push(e.violatedDirective))</script>
            <meta http-equiv="Content-Security-Policy" content="default-src *">
            </head><body><iframe src="https://example.com"></iframe><p id="alive">alive</p></body></html>
            """)
        let fetched = try await run(page, "try { await fetch('https://example.com'); return 'loaded' } catch (e) { return 'blocked' }") as? String
        XCTAssertEqual(fetched, "blocked")
        let state = try await run(page, "return [window.violations.join(' '), document.getElementById('alive').textContent]") as? [String]
        XCTAssertTrue(state?.first?.contains("frame-src") == true, "\(state ?? [])")
        XCTAssertTrue(state?.first?.contains("connect-src") == true, "\(state ?? [])")
        XCTAssertEqual(state?.last, "alive")
    }

}

extension ArtifactTests {
    private func showAsk(_ page: DocumentController, edits: [[String: String]], queued: [[String: String]] = [], saved: Bool = false, typed: [String] = []) async throws {
        page.typed = typed
        let url = try XCTUnwrap(Bundle.module.url(forResource: "phone-ask", withExtension: "json", subdirectory: "Fixtures"))
        let data = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let html = try XCTUnwrap(data["html"] as? String)
        var state = try XCTUnwrap(data["state"] as? [String: Any])
        state["localEdits"] = edits
        state["queuedEdits"] = queued
        if saved { state["blocks"] = ["b1": ["comment": ["text": "draft comment", "head": "You"]]] }
        let raw = String(decoding: try JSONSerialization.data(withJSONObject: state), as: UTF8.self)
        page.show(DocumentContent(path: "ask.html", html: html, rev: 1, kind: .ask, remote: true, ask: raw),
                  theme: .mate(dark: false), size: .fill)
        await page.settled()
    }

    func testNativeAskDraftReplacesPreviewAtSameRevision() async throws {
        let page = DocumentController(kind: .ask)
        page.webView.frame = CGRect(x: 0, y: 0, width: 400, height: 800)
        let answer = ["op": "other", "q": "question-0", "text": "SQLite"]
        let comment = ["op": "comment", "b": "b1", "text": "draft comment"]
        try await showAsk(page, edits: [])
        var events: [String] = []
        page.onAsk = { events.append($0) }
        _ = try await run(page, """
            document.querySelector('.cq-opt.other').click();
            const field = document.querySelector('.cq-ed textarea');
            field.value = 'SQLite';
            field.dispatchEvent(new Event('blur'));
            """)
        for _ in 0..<100 where events.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        let event = try XCTUnwrap(events.first)
        XCTAssertEqual(try JSONDecoder().decode([String: String].self, from: Data(event.utf8)), answer)
        try await showAsk(page, edits: [answer, comment])
        let content = try await run(page, "return document.body.innerText") as? String
        XCTAssertTrue(content?.contains("SQLite") == true)
        XCTAssertTrue(content?.contains("draft comment") == true)
        let text = try await run(page, "document.querySelector('.cm-comment').click(); return document.querySelector('.cm-comment textarea')?.value") as? String
        XCTAssertEqual(text, "draft comment")
        _ = try await run(page, "document.querySelector('.cm-comment textarea').dispatchEvent(new KeyboardEvent('keydown', {key:'Escape'}))")
        try await showAsk(page, edits: [answer])
        let next = try await run(page, "return document.body.innerText") as? String
        XCTAssertFalse(next?.contains("draft comment") == true)
        XCTAssertTrue(next?.contains("SQLite") == true)
    }

    func testBackCommitsFocusedCommentBeforeClosing() async throws {
        let page = DocumentController(kind: .ask)
        page.webView.frame = CGRect(x: 0, y: 0, width: 500, height: 800)
        let ask = DocumentAsk()
        ask.controller = page
        let draft = ["op": "comment", "b": "b1", "text": "first", "previous": ""]
        try await showAsk(page, edits: [draft])
        var received: [String] = [], typed: [String] = []
        page.onAsk = { json in
            if DocumentEditMark(json).typed { return typed.append(json) }
            ask.post(json) {
                await Task.yield()
                received.append(json)
                return true
            }
        }
        let focused = try await run(page, """
            document.querySelector('.cm-comment').click();
            const field = document.querySelector('.cm-comment textarea');
            field.focus();
            field.value = 'second';
            field.dispatchEvent(new Event('input'));
            return document.activeElement === field;
            """)
        XCTAssertEqual(focused as? Bool, true)
        XCTAssertTrue(received.isEmpty)
        for _ in 0..<100 where typed.isEmpty { try await Task.sleep(for: .milliseconds(5)) }
        let killed = DocumentController(kind: .ask)
        try await showAsk(killed, edits: [draft], typed: typed)
        let unsaved = try await run(killed, "return document.querySelector('.cm-comment textarea')?.value") as? String
        XCTAssertEqual(unsaved, "second", "text that was typed and not saved comes back in its open field")
        let ready = await ask.prepareBack()
        XCTAssertTrue(ready)
        page.close()
        let edits = try received.map { try JSONDecoder().decode([String: String].self, from: Data($0.utf8)) }
        XCTAssertEqual(edits, [["op": "comment", "b": "b1", "text": "second", "previous": ""]])
        let reopened = DocumentController(kind: .ask)
        try await showAsk(reopened, edits: edits)
        let text = try await run(reopened, "return document.body.innerText") as? String
        XCTAssertTrue(text?.contains("second") == true)
    }

    func testUndoAllowsExplicitCommentSaveOnce() async throws {
        let page = DocumentController(kind: .ask)
        page.webView.frame = CGRect(x: 0, y: 0, width: 400, height: 800)
        let restored = ["op": "comment", "b": "b1", "text": "draft comment", "previous": ""]
        var events: [String] = []
        page.onAsk = { events.append($0) }
        func save(_ action: String) async throws {
            _ = try await run(page, """
                document.querySelector('.cm-comment').click();
                const field = document.querySelector('.cm-comment textarea');
                \(action)
                """)
        }
        let button = "document.querySelector('.cm-comment .primary').click()"
        let enter = "field.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter'}))"

        for (index, action) in [button, enter].enumerated() {
            try await showAsk(page, edits: [restored])
            try await save("field.blur()")
            XCTAssertEqual(events.count, index)
            try await save(action)
            try await save(action)
            try await showAsk(page, edits: [], queued: [restored])
            try await save(action)
            try await showAsk(page, edits: [restored], queued: [restored])
            try await save(action)
            try await showAsk(page, edits: [restored], saved: true)
            try await save(action)
        }
        for _ in 0..<100 where events.count < 2 { try await Task.sleep(for: .milliseconds(5)) }
        let commits = try events.map { try JSONDecoder().decode([String: String].self, from: Data($0.utf8)) }
        XCTAssertEqual(commits, [restored, restored])
    }

    func testReturnRestoresEachNoteWithItsOriginalBase() async throws {
        let page = DocumentController(kind: .ask)
        page.webView.frame = CGRect(x: 0, y: 0, width: 400, height: 800)
        let notes = [
            ["op": "note", "q": "question-0", "text": "Question draft", "previous": "First"],
            ["op": "docNote", "text": "Document draft", "previous": "Second"],
        ]
        try await showAsk(page, edits: notes)
        var events: [String] = []
        page.onAsk = { events.append($0) }
        _ = try await run(page, """
            const enter = field => field.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter'}));
            document.querySelector('.cq-note').click();
            enter(document.querySelector('.cq-noteblock textarea'));
            enter(document.querySelector('.cm-docnote textarea'));
            """)
        for _ in 0..<100 where events.count < 2 { try await Task.sleep(for: .milliseconds(5)) }
        let commits = try events.map { try JSONDecoder().decode([String: String].self, from: Data($0.utf8)) }
        XCTAssertEqual(commits, notes)
    }
}

private struct DocumentEditMark {
    let typed: Bool

    init(_ json: String) {
        let event = (try? JSONSerialization.jsonObject(with: Data(json.utf8))) as? [String: Any]
        typed = event?["typed"] as? Bool == true
    }
}
