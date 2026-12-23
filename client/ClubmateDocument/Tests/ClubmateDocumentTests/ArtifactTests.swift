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
