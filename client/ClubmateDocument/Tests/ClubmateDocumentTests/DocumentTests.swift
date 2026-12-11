import CoreText
import Foundation
import WebKit
import XCTest

@testable import ClubmateDocument

@MainActor
final class DocumentTests: XCTestCase {
    func testLinkRouting() throws {
        let cases: [(String, DocumentLink)] = [
            ("clubmate-doc:/r/a.md#x", .doc(path: "/r/a.md", anchor: "x")),
            ("clubmate-doc:/r/my%20plan.md", .doc(path: "/r/my plan.md", anchor: nil)),
            ("clubmate-file:/r/m.go", .file(path: "/r/m.go")),
            ("https://e.com", .external(URL(string: "https://e.com")!)),
            ("#sec", .anchor("sec")),
            ("file:///etc/passwd", .ignore),
            ("javascript:alert(1)", .ignore),
        ]
        for (raw, want) in cases {
            XCTAssertEqual(DocumentLink(try XCTUnwrap(URL(string: raw))), want, raw)
        }
    }

    func testTemplateHasStrictCSPAndNoRemoteURL() throws {
        let html = try String(contentsOf: DocumentPage.web.appendingPathComponent("document.html"), encoding: .utf8)
        XCTAssertTrue(html.contains(#"<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src data:; font-src 'self'">"#))
        XCTAssertFalse(html.replacingOccurrences(of: "http-equiv", with: "").contains("http"))
    }

    func testMarkdownDocumentCannotLoadRemoteImagesScriptsOrConnections() async throws {
        let page = DocumentController()
        page.webView.frame = CGRect(x: 0, y: 0, width: 400, height: 300)
        page.show(DocumentContent(path: "/r/a.md", html: "<p>text</p><img src=\"https://example.com/a.png\">", rev: 1), theme: .mate(dark: true), size: .fill)
        await page.settled()
        let violations = try await page.webView.callAsyncJavaScript("""
            const seen = []
            document.addEventListener('securitypolicyviolation', e => seen.push(e.violatedDirective))
            const image = document.body.appendChild(document.createElement('img'))
            image.src = 'https://example.com/b.png'
            const script = document.body.appendChild(document.createElement('script'))
            script.src = 'https://example.com/c.js'
            try { await fetch('https://example.com/d') } catch (e) {}
            const has = prefix => seen.some(d => d.startsWith(prefix))
            for (let i = 0; i < 500 && !(has('img-src') && has('script-src') && (has('connect-src') || has('default-src'))); i++) {
                await new Promise(resolve => setTimeout(resolve, 10))
            }
            return seen
            """, contentWorld: .page) as? [String] ?? []
        XCTAssertTrue(violations.contains { $0.hasPrefix("img-src") }, "\(violations)")
        XCTAssertTrue(violations.contains { $0.hasPrefix("script-src") }, "\(violations)")
        XCTAssertTrue(violations.contains { $0.hasPrefix("connect-src") || $0.hasPrefix("default-src") }, "\(violations)")
    }

    func testMermaidLightbox() async throws {
        let page = DocumentController()
        let zoom = DocumentZoom()
        page.zoom = zoom
        page.webView.frame = CGRect(x: 0, y: 0, width: 400, height: 300)
        page.show(DocumentContent(path: "/r/a.md", html: "<pre class=\"mermaid\">flowchart LR\n  A --&gt; B</pre>", rev: 1), theme: .mate(dark: true), size: .fill)
        await page.settled()
        let opened = try await page.webView.callAsyncJavaScript("""
            document.querySelector('.mermaid-diagram svg').dispatchEvent(new MouseEvent('click', { bubbles: true }));
            const box = document.querySelector('.lightbox');
            const scale = () => new DOMMatrix(box.querySelector('.lightbox-stage').style.transform).a;
            const before = scale();
            box.querySelector('button[aria-label="Zoom in"]').click();
            return [!box.hidden, box.querySelectorAll('svg').length, scale() / before];
            """, contentWorld: .page) as? [Any]
        XCTAssertEqual(opened?[0] as? Bool, true)
        XCTAssertEqual(opened?[1] as? Int, 1)
        XCTAssertEqual(opened?[2] as? Double ?? 0, 1.25, accuracy: 0.001)
        for _ in 0..<50 where !zoom.lightbox { try await Task.sleep(for: .milliseconds(10)) }
        XCTAssertTrue(zoom.lightbox)
        let closed = try await page.webView.callAsyncJavaScript("""
            document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
            return document.querySelector('.lightbox').hidden;
            """, contentWorld: .page) as? Bool
        XCTAssertEqual(closed, true)
        for _ in 0..<50 where zoom.lightbox { try await Task.sleep(for: .milliseconds(10)) }
        XCTAssertFalse(zoom.lightbox)
    }
}
