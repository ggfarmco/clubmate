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
        /// The id of a question that perhaps arrived. The next Ask uses it again, so the computer takes the question once.
        var message: String?
        var why: String?
        /// The computer had the thread, so its absence means that somebody deleted it.
        var reply: Bool?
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
    }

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
    static func digest(_ text: String, pictures: [String]) -> String {
        ReviewShelf.sum(Data(([text] + pictures).joined(separator: "\n").utf8))
    }

    /// The text of the question goes over what the person typed since.
    mutating func giveBack(_ question: Sent, keepsID: Bool, isGone: Bool = false, why: String? = nil) -> Change {
        sent.removeAll { $0.message == question.message }
        var draft = Draft(key: question.key, thread: question.thread, place: question.place, sum: question.sum, text: question.text, message: keepsID ? question.message : nil, why: why, reply: question.reply)
        if isGone { (draft.thread, draft.reply) = (Self.id("th"), nil) }
        if let typed = drafts.first(where: { $0.key == draft.key })?.text, !typed.isEmpty { draft.text = draft.text.isEmpty ? typed : draft.text + "\n\n" + typed }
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
            if let message = draft.message, let digest = frame[draft.thread]?[message] {
                if digest == Self.digest(draft.text, pictures: sums(draft.key)) {
                    drafts.removeAll { $0.key == draft.key }
                    changes.append(.dropped(draft.key))
                    continue
                }
                (draft.message, draft.why, isChanged) = (nil, nil, true)
            }
            if frame[draft.thread] != nil {
                if draft.key == draft.thread { draft.reply = true } else { (draft.thread, isChanged) = (Self.id("th"), true) }
            } else if draft.reply == true, !deleting.contains(draft.thread) {
                (draft.thread, draft.message, draft.reply, isChanged) = (Self.id("th"), nil, nil, true)
            }
            put(draft)
            if isChanged { changes.append(.returned(was: nil, text: "", draft: draft)) }
        }
        return changes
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

    // MARK: What the page reports

    func type(_ draft: ReviewRecord.Draft, isEmpty: Bool) {
        let old = record.drafts.first { $0.key == draft.key }
        if isEmpty {
            record.drafts.removeAll { $0.key == draft.key }
        } else {
            var draft = draft
            (draft.thread, draft.message, draft.reply) = (old?.thread ?? draft.thread, old?.message, old?.reply)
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
        record.drafts.removeAll { $0.key == thread }
        tell([.dropped(thread)], from: feed)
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
        tell([record.giveBack(question, keepsID: isUnclear, isGone: code == "gone", why: words)], from: feed)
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
