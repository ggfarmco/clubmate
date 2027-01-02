import AppKit

import ClubmateClient
import ClubmateProtocol

/// The texts that a person typed under the passages of documents, and the questions that no frame confirmed. They live on this Mac.
/// All windows share one book for each document.
@MainActor
final class DocumentReviewDrafts {
    static let shared = DocumentReviewDrafts()

    private var books: [ScreenRef: ReviewBook] = [:]

    private init() {
        NotificationCenter.default.addObserver(forName: NSApplication.willTerminateNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { Self.shared.flush() }
        }
    }

    /// The person is the one of the line. Before the first line it is the last one that this Mac knew. Nil: there was none, and the page has no threads then.
    func book(of document: ScreenRef, for client: ClientWorkspace, in storage: any ClientStorage) async -> ReviewBook? {
        let known = ScreenRef(workspace: document.workspace, route: document.route, params: ["last": "person"])
        let current = client.line?.signedIn.subject.person
        var person = current
        do {
            let last = try await storage.local(known)?.stringValue
            if let current, last != current { try await storage.write(local: .string(current), of: known) }
            person = current ?? last
        } catch {
            clientLog.error("cannot read who typed the drafts of a document: \(error)")
        }
        guard let person else { return nil }
        var ref = document
        ref.params["person"] = person
        let book = books[ref] ?? ReviewBook(ref: ref, storage: storage)
        books[ref] = book
        await book.load()
        return book
    }

    /// Call it before the disk of the computer is cleaned, else a late write brings the texts back.
    func forget(computer: String) {
        for (ref, book) in books where ref.workspace.computer == computer {
            book.forget()
            books[ref] = nil
        }
    }

    /// The app ends, so the main thread waits for the disk.
    private func flush() {
        let late = books.values.compactMap { $0.unsaved() }
        guard !late.isEmpty else { return }
        let done = DispatchSemaphore(value: 0)
        Task.detached {
            for write in late { await write() }
            done.signal()
        }
        _ = done.wait(timeout: .now() + 1)
    }
}

/// What the app keeps of one document for one person.
struct ReviewRecord: Codable {
    /// `key` is the field: the thread whose card holds it, or the id that a new thread gets. It stays when `thread` changes.
    struct Draft: Codable {
        var key: String
        var thread: String
        var place: JSONValue?
        var sum: String?
        var text: String
        /// The id of what perhaps arrived. The next press of the same kind uses it again, so the computer takes it once.
        var message: String?
        /// The id of the change of that question, when it asked for one.
        var edit: String?
        var why: String?
        /// The computer had the thread, so its absence means that somebody deleted it.
        var reply: Bool?
        /// What the person pressed when this text did not go through. Nil: nothing yet, or a question of an earlier build.
        var kind: String?
        /// The note that this text changes, and the digest of the note that the person has before them.
        var note: String?
        var was: String?
        /// The people whom the text names, and the version that they get whole.
        var to: [Mention]?
        var whole: String?

        /// The page joins two texts in the same way: `returned` in `review.js`. Nobody saw the box for the whole document with both texts.
        fileprivate mutating func add(_ later: Draft) {
            let first = text.isEmpty ? "" : text + "\n\n", by = first.utf16.count
            to = (text.isEmpty ? [] : to ?? []) + (later.to ?? []).map { Mention(person: $0.person, start: $0.start + by, end: $0.end + by) }
            whole = text.isEmpty ? later.whole : nil
            text = first + later.text
        }

        /// A new note at the same passage, for a text whose old note is not there any more.
        fileprivate mutating func begin() {
            // A guest writes only in the thread that they were asked in. It can come back with a new invitation.
            guard kind != ReviewRecord.reply else { return }
            (thread, reply) = (ReviewRecord.id("th"), nil)
            if kind == ReviewRecord.noteEdit { (kind, note, was) = ("note", nil, nil) }
        }
    }

    /// A name that the person picked with @: its place in the text, in UTF-16 units, and whom it means.
    struct Mention: Codable, Equatable {
        var person: String
        var start, end: Int
    }

    struct Sent: Codable {
        var key: String
        var thread: String
        var message: String
        var place: JSONValue?
        var sum: String?
        var text: String
        var pictures: JSONValue?
        var shown: String
        var at: String
        /// Nil until the question is ready to go out.
        var digest: String?
        var reply: Bool?
        /// What the page asked for, the name of the action in the core. Nil in a record of an earlier build, which had only questions.
        var kind: String?
        /// The id of the change that the question asks for.
        var edit: String?
        /// A new text of a note goes out with an id of its own in `message`. `note` is the note, and `was` is the digest that the person saw.
        var note: String?
        var was: String?
        /// As in a draft. `copyPlace` is the passage in the version that goes whole.
        var to: [Mention]?
        var whole: String?
        var copyPlace: JSONValue?
    }

    static let noteEdit = "noteEdit"
    /// What a guest writes in the thread of another person.
    static let reply = "reply"
    private static let edited = "This note changed on another device. Look at it and save again."

    var drafts: [Draft] = []
    var sent: [Sent] = []
    var open: String?

    /// What the page has to do after a change that it did not make. `text` is what comes back from the question `was`.
    enum Change {
        case settled(String)
        case returned(was: String?, text: String, draft: Draft)
        case dropped(String)
    }

    /// The questions of a frame: the digest of each message, by thread.
    typealias Frame = [String: [String: String]]

    enum Fate {
        case waiting, accepted, unknown
    }

    static func id(_ kind: String) -> String {
        kind + "_" + UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased()
    }

    /// The core compares this sum and never makes it: it can store a smaller picture than the one that was sent.
    static func digest(_ text: String, pictures: [String], to: [Mention]?, whole: String?) -> String {
        let people = (to ?? []).map { "\($0.person) \($0.start) \($0.end)" }
        return ReviewShelf.sum(Data(([text] + pictures + people + (whole.map { ["whole \($0)"] } ?? [])).joined(separator: "\n").utf8))
    }

    /// The text of the question goes over what the person typed since.
    mutating func giveBack(_ question: Sent, keepsID: Bool, isGone: Bool = false, why: String? = nil) -> Change {
        sent.removeAll { $0.message == question.message }
        var draft = Draft(key: question.key, thread: question.thread, place: question.place, sum: question.sum, text: question.text, message: keepsID ? question.message : nil, edit: keepsID ? question.edit : nil, why: why, reply: question.reply, kind: question.kind, note: question.note, was: question.was, to: question.to, whole: question.whole)
        if isGone { draft.begin() }
        if let typed = drafts.first(where: { $0.key == draft.key }), !typed.text.isEmpty { draft.add(typed) }
        put(draft)
        return .returned(was: question.message, text: question.text, draft: draft)
    }

    mutating func put(_ draft: Draft) {
        if let index = drafts.firstIndex(where: { $0.key == draft.key }) { drafts[index] = draft } else { drafts.append(draft) }
    }

    /// A fresh frame decides what became of each question. `fate` says what is known without it, and `sums` has the pictures of a draft.
    mutating func settle(by frame: Frame, deleting: Set<String>, sums: (String) -> [String], fate: (String) -> Fate) -> [Change] {
        var changes: [Change] = []
        for question in sent {
            if question.kind == Self.noteEdit {
                if let change = settle(question, by: frame, fate: fate) { changes.append(change) }
                continue
            }
            if let digest = frame[question.thread]?[question.message] {
                // Another digest: an earlier try arrived, and this text did not.
                if digest != question.digest {
                    changes.append(giveBack(question, keepsID: false))
                } else {
                    sent.removeAll { $0.message == question.message }
                    changes.append(.settled(question.message))
                }
                continue
            }
            switch fate(question.message) {
            case .waiting: break
            case .accepted:
                sent.removeAll { $0.message == question.message }
                changes.append(.settled(question.message))
            case .unknown: changes.append(giveBack(question, keepsID: question.digest != nil))
            }
        }
        for var draft in drafts {
            var isChanged = false
            if draft.kind == Self.noteEdit, let messages = frame[draft.thread] {
                let now = draft.note.flatMap { messages[$0] }
                draft.reply = true
                if let now, now == draft.was {
                    put(draft)
                    continue
                }
                if let now, draft.message != nil, now == Self.digest(draft.text, pictures: sums(draft.key), to: nil, whole: nil) {
                    drafts.removeAll { $0.key == draft.key }
                    changes.append(.dropped(draft.key))
                    continue
                }
                if now == nil { draft.begin() } else { (draft.was, draft.why) = (now, Self.edited) }
                (draft.message, draft.edit) = (nil, nil)
                put(draft)
                changes.append(.returned(was: nil, text: "", draft: draft))
                continue
            }
            if let message = draft.message, let digest = frame[draft.thread]?[message] {
                if digest == Self.digest(draft.text, pictures: sums(draft.key), to: draft.to, whole: draft.whole) {
                    drafts.removeAll { $0.key == draft.key }
                    changes.append(.dropped(draft.key))
                    continue
                }
                (draft.message, draft.edit, draft.why, isChanged) = (nil, nil, nil, true)
            }
            if frame[draft.thread] != nil {
                if draft.key == draft.thread { draft.reply = true } else { (draft.thread, isChanged) = (Self.id("th"), true) }
            } else if draft.kind != Self.reply, draft.reply == true || draft.kind == Self.noteEdit, !deleting.contains(draft.thread) {
                // A new text of a note had its thread from the start.
                draft.begin()
                (draft.message, draft.edit, isChanged) = (nil, nil, true)
            }
            put(draft)
            if isChanged { changes.append(.returned(was: nil, text: "", draft: draft)) }
        }
        return changes
    }

    /// The note itself tells if its new text arrived: it has the new digest, or the old one, or one of another device.
    private mutating func settle(_ question: Sent, by frame: Frame, fate: (String) -> Fate) -> Change? {
        let messages = frame[question.thread]
        let now = question.note.flatMap { messages?[$0] }
        if let now, now == question.digest {
            sent.removeAll { $0.message == question.message }
            return .settled(question.message)
        }
        if let now, now != question.was, question.digest != nil {
            var late = question
            late.was = now
            return giveBack(late, keepsID: false, why: Self.edited)
        }
        switch fate(question.message) {
        case .waiting: return nil
        case .accepted where now != nil:
            sent.removeAll { $0.message == question.message }
            return .settled(question.message)
        case .accepted, .unknown:
            return giveBack(question, keepsID: now != nil && question.digest != nil, isGone: now == nil)
        }
    }
}

/// The record of one document in memory, its copy on the disk, and the pages that show it.
@MainActor
final class ReviewBook {
    private static let patience: Duration = .seconds(3)
    private static let pause: Duration = .milliseconds(300)

    private let ref: ScreenRef
    private let storage: any ClientStorage
    private(set) var record = ReviewRecord()
    private var loading: Task<Void, Never>?
    private var pausing: Task<Void, Never>?
    private var writing: Task<Void, Never>?
    private var isDirty = false
    /// The other pages do not have the last words yet.
    private var isTyped = false

    private struct Page { weak var feed: ReviewFeed? }
    private var pages: [Page] = []
    /// The page of each question that waits for the answer of the computer.
    private var asking: [String: Page] = [:]
    private var accepted: Set<String> = []
    /// When the fate of a question became unknown.
    private var doubts: [String: ContinuousClock.Instant] = [:]
    private var deleting: Set<String> = []
    private let start = ContinuousClock.now

    init(ref: ScreenRef, storage: any ClientStorage) {
        (self.ref, self.storage) = (ref, storage)
    }

    func load() async {
        let task = loading ?? Task {
            do {
                if let kept = try await storage.local(ref), kept != .null { record = try kept.decode(ReviewRecord.self) }
            } catch {
                clientLog.error("cannot read the drafts of a document: \(error)")
            }
        }
        loading = task
        await task.value
    }

    // MARK: The pages

    func join(_ feed: ReviewFeed) {
        pages.removeAll { $0.feed == nil || $0.feed === feed }
        pages.append(Page(feed: feed))
    }

    /// No answer comes to a page that is gone.
    func leave(_ feed: ReviewFeed) {
        pages.removeAll { $0.feed == nil || $0.feed === feed }
        for (message, page) in asking where page.feed == nil || page.feed === feed { doubt(message) }
        Task { await save() }
    }

    private func tell(_ changes: [ReviewRecord.Change], from feed: ReviewFeed) {
        guard !changes.isEmpty else { return }
        for change in changes {
            if case .settled(let message) = change { feed.pictures.sent(message) }
            if case .dropped(let key) = change { feed.pictures.remove(key) }
            feed.take(change)
        }
        wrote()
        refreshOthers(of: feed)
        // The pictures come last: a page that does not have the text yet would report a draft without it.
        for case .returned(let was?, _, let draft) in changes { feed.pictures.restore(draft.key, from: was) }
    }

    private func refreshOthers(of feed: ReviewFeed) {
        for page in pages where page.feed !== feed { page.feed?.restore() }
    }

    /// The windows of a document share its screen, so the answer can come to another one than that of the press. Each page knows its own press.
    func undone(_ edit: String, sum: String?) {
        for page in pages { page.feed?.page.undone(edit: edit, sum: sum) }
    }

    // MARK: What the page reports

    func type(_ draft: ReviewRecord.Draft, isEmpty: Bool) {
        let old = record.drafts.first { $0.key == draft.key }
        if isEmpty {
            record.drafts.removeAll { $0.key == draft.key }
        } else {
            var draft = draft
            (draft.thread, draft.message, draft.edit, draft.reply) = (old?.thread ?? draft.thread, old?.message, old?.edit, old?.reply)
            if let old { (draft.kind, draft.note, draft.was) = (old.kind, old.note, old.was) }
            draft.why = old?.text == draft.text ? old?.why : nil
            record.put(draft)
        }
        isTyped = true
        wrote()
    }

    func left(_ feed: ReviewFeed) {
        guard isTyped else { return }
        isTyped = false
        Task { await save() }
        refreshOthers(of: feed)
    }

    func open(_ thread: String?) {
        record.open = thread
        wrote()
    }

    func ask(_ question: ReviewRecord.Sent, from feed: ReviewFeed) {
        record.drafts.removeAll { $0.key == question.key }
        record.sent.append(question)
        asking[question.message] = Page(feed: feed)
        wrote()
        refreshOthers(of: feed)
    }

    /// The question is on the disk before it goes out.
    func ready(_ message: String, digest: String) async {
        guard let index = record.sent.firstIndex(where: { $0.message == message }) else { return }
        record.sent[index].digest = digest
        isDirty = true
        await save()
    }

    func delete(_ thread: String) { deleting.insert(thread) }

    // MARK: What the computer says

    func deleted(_ thread: String, isDone: Bool, from feed: ReviewFeed) {
        guard isDone else { return _ = deleting.remove(thread) }
        let gone = Set(record.drafts.filter { $0.thread == thread }.map(\.key)).union([thread])
        record.drafts.removeAll { gone.contains($0.key) }
        tell(gone.map(ReviewRecord.Change.dropped), from: feed)
    }

    func accept(_ message: String, from feed: ReviewFeed) {
        guard asking.removeValue(forKey: message) != nil || doubts[message] != nil else { return }
        accepted.insert(message)
        doubts[message] = .now
        feed.settle()
    }

    private func doubt(_ message: String) {
        asking[message] = nil
        doubts[message] = .now
    }

    func refuse(_ message: String, _ refusal: ScreenRefusal, words: String?, from feed: ReviewFeed) {
        if case .mayHaveRun = refusal {
            doubt(message)
            return feed.settle()
        }
        let feed = asking.removeValue(forKey: message)?.feed ?? feed
        guard let question = record.sent.first(where: { $0.message == message }) else { return }
        var code: String?, isUnclear = false
        if case .said(let said, _) = refusal { (code, isUnclear) = (said, said == nil) }
        // The author already has a note that is sent, so its new text stays as a note of its own.
        let isGone = code == "gone" || question.kind == ReviewRecord.noteEdit && code == "sent"
        tell([record.giveBack(question, keepsID: isUnclear, isGone: isGone, why: words)], from: feed)
    }

    /// The files of the question could not go out.
    func fail(_ message: String, words: String, from feed: ReviewFeed) {
        asking[message] = nil
        guard let question = record.sent.first(where: { $0.message == message }) else { return }
        tell([record.giveBack(question, keepsID: false, why: words)], from: feed)
    }

    /// `since` is when the page began to get fresh frames. The core can still work on a question when the first one comes. The result is when to look again.
    func settle(by frame: ReviewRecord.Frame, since: ContinuousClock.Instant, from feed: ReviewFeed) -> Duration? {
        let now = ContinuousClock.now
        var again: Duration?
        let changes = record.settle(by: frame, deleting: deleting, sums: feed.pictures.sums) { message in
            guard asking[message] == nil else { return .waiting }
            let left = max(doubts[message] ?? start, since) + Self.patience - now
            guard left <= .zero else {
                again = max(again ?? .zero, left)
                return .waiting
            }
            return accepted.contains(message) ? .accepted : .unknown
        }
        deleting.formIntersection(frame.keys)
        let waits = Set(record.sent.map(\.message))
        asking = asking.filter { waits.contains($0.key) }
        doubts = doubts.filter { waits.contains($0.key) }
        accepted.formIntersection(waits)
        tell(changes, from: feed)
        return again
    }

    // MARK: The disk

    private func wrote() {
        isDirty = true
        guard pausing == nil else { return }
        pausing = Task {
            try? await Task.sleep(for: Self.pause)
            pausing = nil
            await save()
        }
    }

    private func save() async {
        let task = Task { [before = writing] in
            await before?.value
            guard isDirty else { return }
            isDirty = false
            do {
                try await storage.write(local: value(), of: ref)
            } catch {
                isDirty = true
                clientLog.error("cannot keep the drafts of a document: \(error)")
            }
        }
        writing = task
        await task.value
    }

    func forget() {
        pausing?.cancel()
        (record, isDirty) = (ReviewRecord(), false)
    }

    private func value() throws -> JSONValue {
        record.drafts.isEmpty && record.sent.isEmpty && record.open == nil ? .null : try JSONDecoder().decode(JSONValue.self, from: JSONEncoder().encode(record))
    }

    func unsaved() -> (@Sendable () async -> Void)? {
        guard isDirty, let value = try? value() else { return nil }
        return { [storage, ref] in try? await storage.write(local: value, of: ref) }
    }
}
