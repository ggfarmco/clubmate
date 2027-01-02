import Foundation
import WebKit

@MainActor
final class DocumentScheme: NSObject, WKURLSchemeHandler {
    static let name = "clubmate-document"
    static let base = URL(string: "\(name)://bundle/")!
    private static let pictureHost = "review"

    private static let review = ["review.css": "text/css", "review.js": "text/javascript"]
        .merging(["pictures", "edit", "compare", "notes", "people"].map { ("review-\($0).css", "text/css") }) { old, _ in old }
        .merging(["anchor", "blocks", "field", "post", "pictures", "nav", "long", "edit", "compare", "notes", "people"].map { ("review-\($0).js", "text/javascript") }) { old, _ in old }
    private static let files = ["document.css": "text/css", "document.js": "text/javascript", "ask.css": "text/css", "ask.js": "text/javascript", "mermaid.min.js": "text/javascript"]
        .merging(review) { old, _ in old }
        .merging(BundledFonts.files.map { ($0, "font/ttf") }) { old, _ in old }

    /// A task that WebKit stopped takes no answer: one more call ends the app.
    private var pictures: [ObjectIdentifier: Task<Void, Never>] = [:]

    func webView(_ webView: WKWebView, start task: any WKURLSchemeTask) {
        #if os(macOS)
        if let url = task.request.url, url.host() == Self.pictureHost { return start(url, task, for: (webView as? DocumentWKWebView)?.page?.review) }
        #endif
        guard let url = task.request.url,
              url.host() == Self.base.host(),
              url.path == "/" + url.lastPathComponent,
              let type = Self.files[url.lastPathComponent],
              let data = try? Data(contentsOf: DocumentPage.web.appendingPathComponent(url.lastPathComponent))
        else {
            task.didFailWithError(URLError(.fileDoesNotExist))
            return
        }
        task.didReceive(URLResponse(url: url, mimeType: type, expectedContentLength: data.count, textEncodingName: type.hasPrefix("font/") ? nil : "utf-8"))
        task.didReceive(data)
        task.didFinish()
    }

    private func start(_ url: URL, _ task: any WKURLSchemeTask, for review: DocumentReview?) {
        let id = ObjectIdentifier(task)
        pictures[id] = Task {
            let found = await review?.onPicture(String(url.path.dropFirst()))
            guard !Task.isCancelled else { return }
            pictures[id] = nil
            guard let (data, type) = found else { return task.didFailWithError(URLError(.fileDoesNotExist)) }
            task.didReceive(URLResponse(url: url, mimeType: type, expectedContentLength: data.count, textEncodingName: nil))
            task.didReceive(data)
            task.didFinish()
        }
    }

    func webView(_ webView: WKWebView, stop task: any WKURLSchemeTask) {
        pictures.removeValue(forKey: ObjectIdentifier(task))?.cancel()
    }
}
