import Observation

import ClubmateDocument

/// Keeps the version of a document that the person reads while they work on it: the text on the screen changes when they ask for the newer one.
/// It lives as long as the page, so a document that opens again shows the newest version.
@MainActor
@Observable
final class DocumentReviewHold {
    /// An open thread, a draft or a note that is not sent.
    var isOn = false
    /// The person can ask people in a thread of this document, so its menu does not offer the separate question.
    var hasAuthor = false
    private var shown: Shown?
    @ObservationIgnored private var isLatest = false

    private struct Shown: Equatable {
        let content: DocumentContent
        /// The computer gave this version. An older copy of this Mac gives way to the first one that it sends.
        let isLive: Bool

        static func == (a: Shown, b: Shown) -> Bool { Key(a.content) == Key(b.content) && a.isLive == b.isLive }
    }

    private struct Key: Equatable {
        let path: String
        let rev: Int
        let sum: String?

        init(_ content: DocumentContent) { (path, rev, sum) = (content.path, content.rev, content.sum) }
    }

    /// What changes on the page, without the text itself.
    struct Turn: Equatable {
        private let shown, latest: Key
        private let isLive: Bool

        init(_ shown: DocumentContent, latest: DocumentContent, isLive: Bool) {
            (self.shown, self.latest, self.isLive) = (Key(shown), Key(latest), isLive)
        }
    }

    /// The content for the page: the held version, or the one of the last frame.
    func version(of latest: DocumentContent) -> DocumentContent {
        guard isOn, let shown, shown.isLive, shown.content.path == latest.path, latest.sum != nil else { return latest }
        let held = shown.content
        return DocumentContent(path: held.path, html: held.html, rev: held.rev, anchor: latest.anchor, kind: latest.kind, remote: latest.remote, ask: latest.ask, sum: held.sum)
    }

    func drew(_ content: DocumentContent, latest: DocumentContent, isLive: Bool, on page: DocumentReview) {
        let wasLive = shown.map { $0.isLive && Key($0.content) == Key(content) } ?? false
        let now = Shown(content: content, isLive: isLive || wasLive)
        if shown != now { shown = now }
        isLatest = content.sum == latest.sum
        page.latest(content.sum == latest.sum ? nil : latest.sum.map { DocumentReview.Version(html: latest.html, sum: $0) })
    }

    /// The person asked for the newer version. When it is on the page already, nothing draws again, so the page would be held no more.
    func take() {
        if !isLatest { shown = nil }
    }
}
