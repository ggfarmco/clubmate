import CryptoKit
import Foundation
import ImageIO
import UniformTypeIdentifiers

import ClubmateClient
import ClubmateKit

/// A picture that waits in a field, or went with a question that no frame confirmed. All that is known of it stands in the name of its file,
/// so the folder is the whole record.
struct DraftPicture: Equatable {
    var order: Int
    let id: String
    let name: String
    /// The SHA-256 of the bytes. Empty while the file is read.
    var sum = ""
    var width = 0
    var height = 0
    var isLoading = true

    private static let maxName = 90

    init(order: Int, id: String = UUID().uuidString, name: String) {
        (self.order, self.id, self.name) = (order, id, name)
    }

    init?(file: String) {
        let parts = file.split(separator: "~", maxSplits: 5, omittingEmptySubsequences: false).map(String.init)
        guard parts.count == 6, let order = Int(parts[0]), let width = Int(parts[3]), let height = Int(parts[4]) else { return nil }
        self.init(order: order, id: parts[1], name: parts[5])
        (sum, self.width, self.height, isLoading) = (parts[2], width, height, false)
    }

    var file: String {
        var name = name
        while name.utf8.count > Self.maxName { name.removeFirst() }
        return [String(order), id, sum, String(width), String(height), name].joined(separator: "~")
    }
}

/// The pictures of the drafts of one document, on this Mac. All pages of the document share one shelf.
@MainActor
final class ReviewShelf {
    struct Failure: Equatable {
        let id = UUID().uuidString
        let words: String
    }

    private static var shelves: [ScreenRef: ReviewShelf] = [:]
    private static let root = ClubmatePaths.resolve().state.appending(path: "client/review-pictures", directoryHint: .isDirectory)
    /// The core takes no more with one question.
    private static let most = 10

    private let folder: URL
    /// By the name of the folder: a field or a question.
    private var lists: [String: [DraftPicture]] = [:]
    private(set) var failures: [String: [Failure]] = [:]

    private struct Page { weak var pictures: DocumentReviewPictures? }
    private var pages: [Page] = []

    static func of(_ ref: ScreenRef) -> ReviewShelf {
        if let shelf = shelves[ref] { return shelf }
        let shelf = ReviewShelf(ref)
        shelves[ref] = shelf
        return shelf
    }

    static func forget(computer: String) {
        for (ref, shelf) in shelves where ref.workspace.computer == computer {
            (shelf.lists, shelf.failures) = ([:], [:])
            shelves[ref] = nil
        }
        try? FileManager.default.removeItem(at: folder(of: computer))
    }

    private static func folder(of computer: String) -> URL { root.appending(path: hash(computer), directoryHint: .isDirectory) }

    private static func hash(_ text: String) -> String { String(sum(Data(text.utf8)).prefix(32)) }

    nonisolated static func sum(_ data: Data) -> String { SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined() }

    private init(_ ref: ScreenRef) {
        let params = ref.params.sorted { $0.key < $1.key }.flatMap { [$0.key, $0.value] }
        folder = Self.folder(of: ref.workspace.computer)
            .appending(path: Self.hash(([ref.workspace.workspace, ref.route] + params).joined(separator: "\n")), directoryHint: .isDirectory)
        for place in (try? FileManager.default.contentsOfDirectory(atPath: folder.path)) ?? [] {
            let files = (try? FileManager.default.contentsOfDirectory(atPath: folder.appending(path: place).path)) ?? []
            let list = files.compactMap(DraftPicture.init(file:)).sorted { $0.order < $1.order }
            if !list.isEmpty { lists[place] = list }
        }
    }

    func join(_ pictures: DocumentReviewPictures) {
        leave(pictures)
        pages.append(Page(pictures: pictures))
    }

    func leave(_ pictures: DocumentReviewPictures) {
        pages.removeAll { $0.pictures == nil || $0.pictures === pictures }
    }

    private func changed(_ key: String) {
        for page in pages { page.pictures?.show(key) }
    }

    // MARK: Places

    private static func draft(_ key: String) -> String { "draft-" + key }
    private static func question(_ message: String) -> String { "sent-" + message }

    func pictures(of key: String) -> [DraftPicture] { lists[Self.draft(key)] ?? [] }

    func file(of id: String) -> (url: URL, name: String)? {
        for (place, list) in lists {
            if let picture = list.first(where: { $0.id == id && !$0.sum.isEmpty }) { return (url(picture, in: place), picture.name) }
        }
        return nil
    }

    func url(_ picture: DraftPicture, sentWith message: String) -> URL { url(picture, in: Self.question(message)) }

    private func url(_ picture: DraftPicture, in place: String) -> URL { folder.appending(path: place).appending(path: picture.file) }

    /// Puts pictures at the end of a place. One whose file is gone stays in the list: the field and the question then say that it failed.
    private func move(_ from: String, to place: String, first: Bool = false) {
        guard let moved = lists.removeValue(forKey: from) else { return }
        let here = lists[place] ?? []
        try? FileManager.default.createDirectory(at: folder.appending(path: place), withIntermediateDirectories: true)
        var list: [DraftPicture] = []
        for (source, old) in first ? moved.map({ (from, $0) }) + here.map({ (place, $0) }) : here.map({ (place, $0) }) + moved.map({ (from, $0) }) {
            var new = old
            new.order = list.count
            if !old.sum.isEmpty, source != place || new != old {
                do { try FileManager.default.moveItem(at: url(old, in: source), to: url(new, in: place)) } catch {
                    clientLog.error("cannot move a picture of a question: \(error)")
                }
            }
            list.append(new)
        }
        lists[place] = list.isEmpty ? nil : list
        try? FileManager.default.removeItem(at: folder.appending(path: from))
    }

    private func drop(_ place: String) {
        lists[place] = nil
        try? FileManager.default.removeItem(at: folder.appending(path: place))
    }

    // MARK: The field

    /// Each file fails alone. `scratch` holds files that only this call needs.
    func add(_ files: [URL], to key: String, scratch: URL?, over client: ClientWorkspace?) {
        let place = Self.draft(key)
        var new: [(DraftPicture, URL)] = []
        for file in files {
            let list = lists[place] ?? []
            guard ComposerPaste.isImage(file) else {
                fail(file.lastPathComponent, "Only PNG, JPEG, GIF and WebP images can go here.", in: key)
                continue
            }
            guard list.count < Self.most else {
                fail(file.lastPathComponent, "A question takes up to \(Self.most) images.", in: key)
                continue
            }
            let picture = DraftPicture(order: (list.last?.order ?? -1) + 1, name: file.lastPathComponent)
            lists[place] = list + [picture]
            new.append((picture, file))
        }
        changed(key)
        Task {
            await withTaskGroup { group in
                for (picture, file) in new { group.addTask { await self.load(picture, from: file, key: key, over: client) } }
            }
            if let scratch { try? FileManager.default.removeItem(at: scratch) }
        }
    }

    /// Pictures that the computer has come back to a field, each in its place at once. `fetch` gives the bytes of one.
    func copy(_ names: [String], to key: String, over client: ClientWorkspace?, fetch: @escaping @MainActor (Int) async throws -> Data) {
        let place = Self.draft(key)
        let new = names.enumerated().map { DraftPicture(order: $0, name: $1) }
        guard !new.isEmpty, lists[place] == nil else { return }
        lists[place] = new
        changed(key)
        let scratch = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString, directoryHint: .isDirectory)
        Task {
            defer { try? FileManager.default.removeItem(at: scratch) }
            for (index, picture) in new.enumerated() {
                do {
                    let data = try await fetch(index), file = scratch.appending(path: picture.id)
                    try await Task.detached {
                        try FileManager.default.createDirectory(at: scratch, withIntermediateDirectories: true)
                        try data.write(to: file)
                    }.value
                    await load(picture, from: file, key: key, over: client)
                } catch {
                    drop(picture, of: key)
                    fail(picture.name, Self.reason(error), in: key)
                }
            }
        }
    }

    private func load(_ picture: DraftPicture, from file: URL, key: String, over client: ClientWorkspace?) async {
        let place = Self.draft(key)
        do {
            let data = try await ComposerUpload.read(file)
            guard !data.isEmpty else { throw UploadError.empty }
            guard let found = await Task.detached(operation: { Self.size(data).map { ($0, Self.sum(data)) } }).value else {
                drop(picture, of: key)
                return fail(picture.name, "The file is not an image.", in: key)
            }
            var read = picture
            (read.width, read.height, read.sum) = (found.0.width, found.0.height, found.1)
            // The person can take the picture away while it is read.
            guard index(of: picture, in: place) != nil else { return }
            try FileManager.default.createDirectory(at: folder.appending(path: place), withIntermediateDirectories: true)
            let target = url(read, in: place)
            try await Task.detached { try data.write(to: target, options: .atomic) }.value
            guard let index = index(of: picture, in: place) else { return _ = try? FileManager.default.removeItem(at: target) }
            lists[place]?[index] = read
            changed(key)
            // Ask sends it again, and the computer takes the bytes once. Without a line the picture waits here.
            if let client, client.line != nil {
                do { _ = try await ComposerUpload.send(data, over: client) {} } catch is ChannelError { } catch { clientLog.error("cannot send a picture early: \(error)") }
            }
            if let index = self.index(of: picture, in: place) { lists[place]?[index].isLoading = false }
            changed(key)
        } catch {
            drop(picture, of: key)
            fail(picture.name, Self.reason(error), in: key)
        }
    }

    private func index(of picture: DraftPicture, in place: String) -> Int? { lists[place]?.firstIndex { $0.id == picture.id } }

    private func drop(_ picture: DraftPicture, of key: String) {
        let place = Self.draft(key)
        guard let index = index(of: picture, in: place), let gone = lists[place]?.remove(at: index) else { return }
        if !gone.sum.isEmpty { try? FileManager.default.removeItem(at: url(gone, in: place)) }
        if lists[place]?.isEmpty == true { drop(place) }
    }

    func remove(_ id: String, of key: String) {
        guard let picture = pictures(of: key).first(where: { $0.id == id }) else { return }
        drop(picture, of: key)
        changed(key)
    }

    private func fail(_ name: String, _ reason: String, in key: String) {
        failures[key, default: []].append(Failure(words: "Could not attach \(name). \(reason)"))
        changed(key)
    }

    func dismiss(_ failure: String, of key: String) {
        failures[key]?.removeAll { $0.id == failure }
        changed(key)
    }

    static func reason(_ error: any Error) -> String {
        if case UploadError.tooLarge(let limit) = error { return "Image is over \(limit >> 20) MB." }
        // The words of the system hold the name that the file has here.
        if error is CocoaError { return "The file could not be read." }
        return UploadError.reason(error, lost: "The connection was lost.")
    }

    nonisolated private static func size(_ data: Data) -> (width: Int, height: Int)? {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil),
              let facts = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
              let width = facts[kCGImagePropertyPixelWidth] as? Int, let height = facts[kCGImagePropertyPixelHeight] as? Int else { return nil }
        let turned = (facts[kCGImagePropertyOrientation] as? Int ?? 1) >= 5
        return turned ? (height, width) : (width, height)
    }

    nonisolated static func type(_ data: Data) -> String {
        CGImageSourceCreateWithData(data as CFData, nil).flatMap(CGImageSourceGetType).flatMap { UTType($0 as String)?.preferredMIMEType } ?? "image/png"
    }

    // MARK: The question

    /// The pictures leave the field for a question.
    func send(_ key: String, with message: String) -> [DraftPicture] {
        failures[key] = nil
        move(Self.draft(key), to: Self.question(message))
        changed(key)
        return lists[Self.question(message)] ?? []
    }

    func restore(_ key: String, from message: String) {
        move(Self.question(message), to: Self.draft(key), first: true)
        changed(key)
    }

    func sent(_ message: String) { drop(Self.question(message)) }

    func remove(_ key: String) {
        failures[key] = nil
        drop(Self.draft(key))
        changed(key)
    }
}
