import Foundation
#if os(macOS)
import AppKit
#endif

/// The conversations about the passages of a document, between the page and the app. The page draws them and finds their places. The app
/// sends what the page asks for and gives the page what came.
@MainActor
public final class DocumentReview {
    /// A press or a report of the page. `json` is the whole message, with its `op`.
    public var onMessage: (_ op: String, _ json: Data) -> Void = { _, _ in }
    /// The page is new and knows no threads.
    public var onLoad: () -> Void = {}
    /// The bytes of a picture that the page draws. `name` is the path of its address after `review/`.
    public var onPicture: (_ name: String) async -> (data: Data, type: String)? = { _ in nil }
    #if os(macOS)
    /// A paste or a drop over the field `key`. False leaves it to the page.
    public var onBoard: (_ board: NSPasteboard, _ key: String) -> Bool = { _, _ in false }
    #endif
    /// The field that the person types in.
    public private(set) var field: String?

    weak var controller: DocumentController? {
        didSet { flush() }
    }

    private var pending: [(script: String, arguments: [String: Any])] = []
    private var isRunning = false
    private var waiting: Version?

    public struct Version: Equatable {
        let html: String
        let sum: String

        public init(html: String, sum: String) { (self.html, self.sum) = (html, sum) }
    }

    public init() {}

    /// The author of the document, all threads and the state of the line, as JSON.
    public func apply(_ state: String) { run("apply(JSON.parse(state))", ["state": state]) }

    /// More words of an answer that still comes.
    public func append(thread: String, text: String) { run("append(thread, text)", ["thread": thread, "text": text]) }

    /// What the app keeps of the document `path`: the drafts, the questions that no frame confirmed, and the open thread.
    public func restore(path: String, _ kept: String) { run("restore(JSON.parse(kept), path)", ["kept": kept, "path": path]) }

    /// The version of the file that is newer than the text on the page. Nil: the page has the newest one.
    public func latest(_ version: Version?) {
        guard version?.sum != waiting?.sum else { return }
        waiting = version
        tellLatest()
    }

    private func tellLatest() {
        run("latest(version)", ["version": waiting.map { ["html": $0.html, "sum": $0.sum] } ?? NSNull()])
    }

    /// The version in which the passage of a thread was found.
    public func original(thread: String, html: String, sum: String) { run("original(thread, html, sum)", ["thread": thread, "html": html, "sum": sum]) }

    /// The computer answered Undo change. `sum` is the version with the old text, or nil when the file did not change.
    public func undone(edit: String, sum: String?) { run("undone(edit, sum)", ["edit": edit, "sum": sum ?? ""]) }

    /// The frames show this question, so the page does not draw it any more.
    public func settled(message: String) { run("settled(message)", ["message": message]) }

    /// The text of the question `was` goes back to its field. Without a question only the numbers of the draft change.
    public func returned(was: String?, text: String, draft: String) { run("returned(was, text, JSON.parse(draft))", ["was": was ?? "", "text": text, "draft": draft]) }

    public func dropped(key: String) { run("dropped(key)", ["key": key]) }

    /// The computer did not do a press in this thread. `words` say why.
    public func refused(thread: String?, words: String) { run("refused(thread, words)", ["thread": thread ?? "", "words": words]) }

    public func pictures(key: String, tiles: String) { run("pictures(key, JSON.parse(tiles))", ["key": key, "tiles": tiles]) }

    /// The page goes on with another document.
    public func reset() { run("reset()", [:]) }

    /// To a thread, or to the field of a question that is not sent. The keys go to the page too.
    public func go(thread: String) {
        run("go(thread)", ["thread": thread])
        takeFocus()
    }

    /// The person read the version on the screen. The page knows its blocks and sends them.
    public func markReviewed() { run("reviewed()", [:]) }

    /// To the thread before or after the open one, in the order of the text.
    public func step(_ delta: Int) {
        run("step(delta)", ["delta": delta])
        takeFocus()
    }

    /// One step back: a menu, then the field, then the card.
    public func dismiss() { run("dismiss()", [:]) }

    /// Presses Later, when the page has that button.
    public func later() { run("later()", [:]) }

    /// The list of threads is a window of its own. After it AppKit can give the keys to another window than the one of this page.
    public func takeFocus() {
        #if os(macOS)
        controller?.webView.window?.makeKey()
        #endif
        Task { await controller?.takeFocus() }
    }

    #if os(macOS)
    /// The person looks at the window of this page.
    public var isInKeyWindow: Bool { controller?.webView.window?.isKeyWindow == true }

    public func holds(_ responder: NSResponder?) -> Bool {
        guard let page = controller?.webView, let view = responder as? NSView else { return false }
        return view.isDescendant(of: page)
    }
    #endif

    func loaded() {
        field = nil
        // These calls were for the page before. The new one gets all from the start.
        pending = []
        onLoad()
        if waiting != nil { tellLatest() }
    }

    func receive(_ message: [String: Any]) {
        guard let op = message["op"] as? String else { return }
        if op == "field" {
            field = message["key"] as? String
            guard field == nil else { return }
        }
        guard JSONSerialization.isValidJSONObject(message),
              let json = try? JSONSerialization.data(withJSONObject: message) else { return }
        onMessage(op == "field" ? "left" : op, json)
    }

    private func run(_ script: String, _ arguments: [String: Any]) {
        pending.append((script, arguments))
        flush()
    }

    /// The calls go one after another, so words of an answer never come before its thread.
    private func flush() {
        guard !isRunning, controller != nil, !pending.isEmpty else { return }
        isRunning = true
        Task {
            while let controller, !pending.isEmpty {
                let (script, arguments) = pending.removeFirst()
                await controller.review(script, arguments)
            }
            isRunning = false
        }
    }
}
