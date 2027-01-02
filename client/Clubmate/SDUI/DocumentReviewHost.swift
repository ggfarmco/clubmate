import SwiftUI

import ClubmateClient
import ClubmateDocument
import ClubmateKit
import ClubmateProtocol

/// The conversations of the document on the page. They come from a screen of their own, so a word of an answer does not draw the document again.
struct DocumentReviewHost: ViewModifier {
    let node: SDUINode
    let feed: ReviewFeed

    @Environment(AppModel.self) private var app
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.screenEmbedded) private var embedded
    @Environment(\.documentThreads) private var threads

    private var slot: String { ScreenNodeView.slot(node, in: dispatch.slot) + "/review/" + feed.id }

    private func ref(in screens: WorkspaceScreens) -> ScreenRef? {
        guard !embedded, let review = node.props["review"], let route = review["route"]?.stringValue else { return nil }
        return screens.screen(route, (review["params"]?.objectValue ?? [:]).compactMapValues(\.stringValue))
    }

    func body(content: Content) -> some View {
        if let screens = app.hosts.screens(dispatch.workspaceID), let ref = ref(in: screens) {
            let seat = screens.seat(slot)
            content
                .modifier(DocumentReviewViewer(pictures: feed.pictures))
                .background(WindowObserver(onKey: { Task { feed.see() } }, onAttach: { _ in }, onClose: {}))
                .onChange(of: ref, initial: true) {
                    screens.embed(ref, at: slot)
                    feed.leftQuestion = { [weak session = app.sessions.existing(dispatch.workspaceID), weak screens, app, workspace = dispatch.workspaceID] next in
                        if let thread = next["thread"]?.stringValue { return screens?.openDoc(ScreenRef(workspace: ref.workspace, route: PassageEntry.route, params: [PassageEntry.param: thread])) ?? () }
                        session?.closePopup()
                        if let question = next["question"]?.stringValue { app.showQuestion(question, in: workspace) }
                    }
                    feed.openedSession = { [weak session = app.sessions.existing(dispatch.workspaceID)] in
                        if let session, !session.popupPoppedOut { session.closePopup() }
                    }
                    feed.take(seat, ref, of: screens, for: threads)
                }
                .onChange(of: Sight(seat.drawn), initial: true) { feed.show() }
                .onDisappear {
                    feed.leave()
                    screens.close(slot, holding: ref)
                }
        } else {
            content
        }
    }

    private struct Sight: Equatable {
        let ref: ScreenRef?
        let revision: Int64?
        let status: ScreenStatus?

        @MainActor init(_ model: ScreenModel?) {
            (ref, revision, status) = (model?.ref, model?.revision, model?.status)
        }
    }
}

/// Carries the threads to the page and the presses of the page to the core. The book of the document keeps what is not sent or not confirmed.
@MainActor
final class ReviewFeed {
    private static let author = "author"
    private static let thread = "thread"
    /// What the page asks of the core as it is.
    private static let presses: Set<String> = ["ready", "retry", "stop", "resolve", "reopen", "author", "openSession", "cancelEdit", "retryEdit", "accept", "undo", "place", "sendNotes", "reviewed", "takeBack"]
    /// What the book keeps until a frame shows it.
    private static let asks: Set<String> = ["ask", "invite", "fix", "note", ReviewRecord.noteEdit, ReviewRecord.reply]
    private static let pictured: Set<String> = ["attach", "drop", "pictures", "pictureRemove", "pictureDismiss", "pictureOpen"]

    /// Two windows can show one document. Each has a seat of its own, so one that closes does not take the seat of the other.
    let id = UUID().uuidString
    let page = DocumentReview()
    let pictures = DocumentReviewPictures()
    let hold = DocumentReviewHold()

    /// The panel lies over the session, and a window of its own does not.
    var openedSession: () -> Void = {}
    /// A guest put a question off. The answer names the next one: a thread, a question of another kind, or nothing.
    var leftQuestion: (JSONValue) -> Void = { _ in }

    private var seat: ScreenSeat?
    private var ref: ScreenRef?
    private weak var screens: WorkspaceScreens?
    private var book: ReviewBook?
    /// The book of the document that the page showed before: its last words can come after the next document.
    private var last: (subject: String, book: ReviewBook)?
    private var loading: Task<Void, Never>?
    private var checking: Task<Void, Never>?
    private var open: String?
    private var shown: Shown?
    private var frame: ReviewRecord.Frame = [:]
    private var liveSince: ContinuousClock.Instant?
    /// What the header and the list of the window show of this page.
    private weak var threads: DocumentThreads?
    private var views: [String: [String: JSONValue]] = [:]
    private var checks = 0
    private var notes: JSONValue?
    private var order: [ThreadPlace] = []
    /// The answer that the person has before their eyes, and the one that the computer was told about.
    private var sight: ThreadSight?
    private var seen: ThreadSight?
    private var waiting: [(press: ScreenPress, done: (JSONValue?) -> Void)] = []

    private struct Shown: Equatable {
        var author: String
        var offline: Bool
        var threads: [String]
        var live: [String]
    }

    /// A person who was asked sees one thread and not the document.
    private var isGuest: Bool { ref?.params[Self.thread] != nil }
    /// What the page is about, its name in all messages between the page and the app: the path of the document, or for a guest the thread.
    private var subject: String? { ref.flatMap { $0.params["path"] ?? $0.params[Self.thread].map { "thread:" + $0 } } }

    init() {
        page.onLoad = { [weak self] in
            guard let self, book != nil else { return }
            restore()
            shown = nil
            show()
        }
        page.onMessage = { [weak self] op, json in self?.receive(op, json) }
        page.onPicture = { [weak self] in await self?.pictures.data($0) }
        page.onBoard = { [weak self] in self?.pictures.board($0, $1) ?? false }
        pictures.page = page
    }

    func take(_ seat: ScreenSeat, _ ref: ScreenRef, of screens: WorkspaceScreens, for threads: DocumentThreads?) {
        self.screens = screens
        self.threads = threads
        pictures.take(ref, client: screens.client)
        seat.onAnswer = { [weak self] in self?.answered($0) ?? false }
        guard self.seat !== seat || self.ref != ref else { return }
        if let old = self.ref, old != ref { page.reset() }
        leave()
        (self.seat, self.ref) = (seat, ref)
    }

    /// The page closes, or goes on with another document.
    func leave() {
        if let book, let subject {
            last = (subject, book)
            book.leave(self)
        }
        loading?.cancel()
        checking?.cancel()
        let late = waiting
        waiting = []
        late.forEach { $0.done(nil) }
        threads?.leave(self)
        (views, checks, notes, order, sight, seen) = ([:], 0, nil, [], nil, nil)
        (seat, ref, book, loading, checking, shown, liveSince, frame, open) = (nil, nil, nil, nil, nil, nil, nil, [:], nil)
        if hold.hasAuthor { hold.hasAuthor = false }
        weigh()
    }

    /// The text stays while there is work on it. Each change of the threads, of the drafts and of the notes comes here.
    private func weigh() {
        // A guest gets the next version only when the reviewer gives it, and then it is the one to read.
        let hasDrafts = book.map { !$0.record.drafts.isEmpty || !$0.record.sent.isEmpty } ?? false
        let hasNotes = (notes?["count"]?.numberValue ?? 0) > 0
        let isOn = !isGuest && (hasDrafts || hasNotes || views.values.contains { $0["state"]?.stringValue != "resolved" })
        if hold.isOn != isOn { hold.isOn = isOn }
    }

    /// A seat draws its last screen while the next one loads. The threads of another document are not for this page.
    private var model: ScreenModel? {
        seat?.drawn.flatMap { $0.ref == ref ? $0 : nil }
    }

    /// The drafts come first: the page draws nothing before them.
    private func load() {
        guard loading == nil, let ref, let screens else { return }
        loading = Task {
            let found = await DocumentReviewDrafts.shared.book(of: ref, for: screens.client, in: screens.storage)
            guard !Task.isCancelled else { return }
            loading = nil
            guard let found else { return }
            book = found
            open = found.record.open
            found.join(self)
            restore()
            show()
        }
    }

    func restore() {
        guard let book, let subject else { return }
        var record = book.record
        record.open = open
        page.restore(path: subject, Self.encode(record))
        weigh()
    }

    func take(_ change: ReviewRecord.Change) {
        switch change {
        case .settled(let message): page.settled(message: message)
        case .dropped(let key): page.dropped(key: key)
        case .returned(let was, let text, let draft):
            page.returned(was: was, text: text, draft: Self.encode(draft))
        }
        weigh()
    }

    /// A frame that only adds words to an answer gives the page only these words.
    func show() {
        guard let model, let tree = model.tree, let author = tree.node(Self.author)?.string("data") else { return }
        guard book != nil else { return load() }
        let nodes = tree.children.filter { $0.id != Self.author }
        let new = Shown(author: author, offline: model.status != .live, threads: nodes.compactMap { $0.string("data") }, live: nodes.map { $0.string("live") ?? "" })
        defer { shown = new }
        if let shown, shown.author == new.author, shown.offline == new.offline, shown.threads == new.threads, zip(shown.live, new.live).allSatisfy({ $1.hasPrefix($0) }) {
            for (index, node) in nodes.enumerated() where shown.live[index] != new.live[index] {
                page.append(thread: String((node.id ?? "").dropFirst(2)), text: String(new.live[index].dropFirst(shown.live[index].count)))
            }
            return
        }
        let threads = nodes.compactMap { node -> [String: JSONValue]? in
            guard var fields = Self.decode(node.string("data"))?.objectValue else { return nil }
            fields["live"] = node.string("live").map(JSONValue.string)
            return fields
        }
        views = threads.reduce(into: [:]) { $0[$1["id"]?.stringValue ?? ""] = $1 }
        frame = threads.reduce(into: [:]) { frame, thread in
            guard let id = thread["id"]?.stringValue else { return }
            frame[id] = (thread["messages"]?.arrayValue ?? []).reduce(into: [:]) { messages, message in
                if let id = message["id"]?.stringValue { messages[id] = message["digest"]?.stringValue ?? "" }
            }
        }
        let facts = Self.decode(author) ?? .null
        checks = Int(facts["checks"]?.numberValue ?? 0)
        notes = facts["notes"]
        let hasAuthor = facts["state"]?.stringValue == "known"
        if hold.hasAuthor != hasAuthor { hold.hasAuthor = hasAuthor }
        if facts["ended"] != nil { pictures.closeSent() }
        let state: [String: JSONValue] = [
            "author": facts, "threads": .array(threads.map(JSONValue.object)),
            "offline": new.offline ? .string("Offline · Draft kept on this Mac") : .null,
        ]
        page.apply(Self.encode(state))
        if new.offline { liveSince = nil } else if liveSince == nil { liveSince = .now }
        settle()
        list()
        see()
    }

    /// The page says where the threads are, and the frame says what they hold.
    private func list() {
        weigh()
        guard let book, let threads else { return }
        // A guest has one thread, so the window shows no list and no way from thread to thread.
        if isGuest { return threads.join(self) }
        threads.show(order.compactMap { ThreadRow($0, view: views[$0.thread], in: book.record) }, open: open, checks: checks, of: self)
        threads.notes.show(notes, threads: views)
    }

    /// An answer is read when its card is in view in the window that has the keys.
    func see() {
        guard let sight, sight != seen, page.isInKeyWindow, let model, model.status == .live,
              views[sight.thread]?["unread"]?.numberValue ?? 0 > 0 else { return }
        seen = sight
        model.send(node: Self.author, action: "seen", value: .object(["thread": .string(sight.thread), "message": .string(sight.message)]))
    }

    /// Only a fresh frame tells what became of a question.
    func settle() {
        guard let book, let liveSince, let again = book.settle(by: frame, since: liveSince, from: self) else { return }
        checking?.cancel()
        checking = Task {
            try? await Task.sleep(for: again)
            if !Task.isCancelled { settle() }
        }
    }

    private static func decode(_ json: String?) -> JSONValue? {
        json.flatMap { try? JSONDecoder().decode(JSONValue.self, from: Data($0.utf8)) }
    }

    private static func encode(_ value: some Encodable) -> String {
        (try? JSONEncoder().encode(value)).map { String(decoding: $0, as: UTF8.self) } ?? "null"
    }

    private func receive(_ op: String, _ json: Data) {
        guard var value = (try? JSONDecoder().decode(JSONValue.self, from: json))?.objectValue else { return }
        value["type"] = nil
        value["op"] = nil
        let about = value.removeValue(forKey: "path")?.stringValue
        let isCurrent = about == subject
        let body = JSONValue.object(value)
        if op == "draft" {
            guard let book = isCurrent ? book : last.flatMap({ $0.subject == about ? $0.book : nil }), let draft = try? body.decode(ReviewRecord.Draft.self) else { return }
            book.type(draft, isEmpty: value["empty"]?.boolValue == true)
            return list()
        }
        guard isCurrent, let book else { return }
        if Self.pictured.contains(op) { return pictures.press(op, value) }
        switch op {
        case "open":
            open = value["thread"]?.stringValue
            book.open(open)
            list()
        case "order":
            order = (try? body["threads"]?.decode([ThreadPlace].self)) ?? []
            list()
        case "kept": threads?.notes.kept = try? body.decode(DocumentNotes.Kept.self)
        case "esc": threads?.takes(value["takes"]?.boolValue == true, of: self)
        case "seen":
            sight = try? body.decode(ThreadSight.self)
            see()
        case "left": book.left(self)
        case "version": hold.take()
        case "later": press(op, value) { [weak self] next in if let next { self?.leftQuestion(next) } }
        case "original":
            guard let thread = value["thread"]?.stringValue else { return }
            press(op, value) { [weak self] answer in
                guard let html = answer?["html"]?.stringValue, let sum = answer?["sum"]?.stringValue else { return }
                self?.page.original(thread: thread, html: html, sum: sum)
            }
        case "noteOpen":
            guard let key = value["key"]?.stringValue, let thread = value["thread"]?.stringValue else { return }
            pictures.open(key, thread: thread, value["pictures"]?.arrayValue ?? [])
        case "noteClose": if let key = value["key"]?.stringValue { pictures.remove(key) }
        case _ where Self.asks.contains(op):
            guard var question = try? body.decode(ReviewRecord.Sent.self) else { return }
            question.kind = op
            question.reply = frame[question.thread] != nil
            book.ask(question, from: self)
            let moved = pictures.send(question.key, with: question.message)
            Task { await ask(question, with: moved, in: book) }
        case "delete":
            if let thread = value["thread"]?.stringValue { Task { await delete(thread, hasDraft: value["draft"]?.boolValue == true, in: book) } }
        case _ where Self.presses.contains(op): model?.send(node: Self.author, action: op, value: body)
        default: clientLog.error("the page of a document asked for \(op), which this app does not know")
        }
    }

    private func ask(_ question: ReviewRecord.Sent, with moved: [DraftPicture], in book: ReviewBook) async {
        let model = model
        do {
            let refs = try await pictures.refs(moved, for: question.message)
            let digest = ReviewRecord.digest(question.text, pictures: refs.map(\.sum), to: question.to, whole: question.whole)
            await book.ready(question.message, digest: digest)
            var value: [String: JSONValue] = [
                "thread": .string(question.thread), "message": .string(question.message), "text": .string(question.text), "shown": .string(question.shown),
                "pictures": .array(refs.map { .string($0.id) }), "digest": .string(digest),
            ]
            // A place makes a new thread, so a reply goes without it: a deleted thread does not come back.
            if question.reply != true { value["place"] = question.place }
            if let to = question.to, !to.isEmpty {
                value["to"] = .array(to.map { .object(["person": .string($0.person), "start": .number(Double($0.start)), "end": .number(Double($0.end))]) })
                if let whole = question.whole { (value["whole"], value["copyPlace"]) = (.string(whole), question.copyPlace) }
            }
            if let edit = question.edit { value["edit"] = .string(edit) }
            if let note = question.note {
                (value["op"], value["message"], value["was"]) = (.string(question.message), .string(note), .string(question.was ?? ""))
                value["shown"] = nil
            }
            model?.send(node: Self.author, action: question.kind ?? "ask", value: .object(value))
        } catch {
            book.fail(question.message, words: error.localizedDescription, from: self)
        }
    }

    /// A press of the app itself on the threads of this document. `done` gets the answer, or nil after a refusal, whose words then stand in the page.
    func press(_ op: String, _ value: [String: JSONValue], done: ((JSONValue?) -> Void)? = nil) {
        guard let model else { return done?(nil) ?? () }
        let press = ScreenPress(node: Self.author, action: op, value: .object(value))
        if let done { waiting.append((press, done)) }
        model.send(node: press.node, action: press.action, value: press.value)
    }

    private func finish(_ press: ScreenPress, with answer: JSONValue?) {
        guard let index = waiting.firstIndex(where: { $0.press == press }) else { return }
        waiting.remove(at: index).done(answer)
    }

    /// The id of what the person wrote: a new text of a note has one beside the id of the note.
    private static func written(_ press: ScreenPress) -> String? {
        guard asks.contains(press.action) else { return nil }
        return (press.value?["op"] ?? press.value?["message"])?.stringValue
    }

    private static func undone(_ press: ScreenPress) -> String? {
        press.action == "undo" ? press.value?["edit"]?.stringValue : nil
    }

    private func delete(_ thread: String, hasDraft: Bool, in book: ReviewBook) async {
        let model = model
        let detail = "Its questions and answers go away for good." + (hasDraft ? " So does the text that you did not send." : "")
        guard await Confirmation.ask("Delete this thread?", detail: detail, action: "Delete", destructive: true), let model, model === self.model else { return }
        book.delete(thread)
        model.send(node: Self.author, action: "delete", value: .object(["thread": .string(thread)]))
    }

    /// A refusal stands at its question, not in the strip of the window. The answer can come to another page of the same document.
    private func answered(_ effect: ScreenEffect) -> Bool {
        guard let book else { return false }
        switch effect {
        case .acted(let press, let answer):
            finish(press, with: answer.current ?? .null)
            if let message = Self.written(press) { book.accept(message, from: self) }
            if press.action == "delete", let thread = press.value?["thread"]?.stringValue { book.deleted(thread, isDone: true, from: self) }
            if press.action == "openSession" { openedSession() }
            if let edit = Self.undone(press) {
                let sum = answer.current?["sum"]?.stringValue ?? ""
                book.undone(edit, sum: sum.isEmpty ? nil : sum)
            }
            if press.action == "reviewed" { threads?.notes.marked(nil) }
            // These can leave the frame as it was, and a button that was pressed waits for a new drawing.
            if ["openSession", "undo"].contains(press.action) { page.settled(message: "") }
        case .refused(let press, let refusal):
            finish(press, with: nil)
            // The next frame tries again.
            if press.action == "seen" { seen = nil }
            guard !["ready", "seen"].contains(press.action), let screens else { return true }
            let isOffline = if case .offline = refusal { true } else { false }
            let words = refusal.text(nil, on: screens.status())
            if let edit = Self.undone(press) { book.undone(edit, sum: nil) }
            if let message = Self.written(press) {
                // The page says itself that the computer is away, for as long as it is.
                book.refuse(message, refusal, words: isOffline ? nil : words, from: self)
                return true
            }
            let thread = press.value?["thread"]?.stringValue
            // The list has these presses, and a press of a card names its thread.
            if thread == nil, ["sendNotes", "reviewed", "cancelEdit"].contains(press.action) {
                threads?.notes.marked(words)
                return true
            }
            if press.action == "delete", let thread { book.deleted(thread, isDone: false, from: self) }
            page.refused(thread: thread, words: words)
        default: return false
        }
        return true
    }
}
