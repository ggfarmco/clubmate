import AppKit
import SwiftUI
import UniformTypeIdentifiers

import ClubmateClient
import ClubmateDocument
import ClubmateKit
import ClubmateProtocol

/// A picture of a question. `id` is the name that the computer gave the upload, `sum` is the SHA-256 of the bytes that the person attached:
/// the same file has another `id` after a second upload.
struct PictureRef: Sendable, Equatable {
    let id: String
    let sum: String
}

/// The pictures of the questions and answers on one page. `key` is the field of the page, as in `review-pictures.js`. The files of the drafts are on
/// the shelf of the document. A sent picture is a blob of the screen of its threads.
@MainActor
@Observable
final class DocumentReviewPictures {
    private static let draft = "draft/"

    struct Shown: Identifiable {
        let id: String
        let path: String
        let title: String
        let isSent: Bool
    }

    /// The page draws what `page.pictures(key:tiles:)` gives it.
    @ObservationIgnored weak var page: DocumentReview?
    /// The line to the computer of the document, and the screen of its threads, whose blobs are the sent pictures.
    private(set) var client: ClientWorkspace?
    private(set) var ref: ScreenRef?
    fileprivate(set) var model: ScreenModel?
    var shown: Shown?
    @ObservationIgnored private var shelf: ReviewShelf?
    /// The field under the files that the person drags.
    @ObservationIgnored private var target: String?

    private struct Lost: LocalizedError {
        let errorDescription: String?
    }

    func take(_ ref: ScreenRef, client: ClientWorkspace) {
        guard self.ref != ref || self.client !== client else { return }
        shelf?.leave(self)
        (self.ref, self.client, target) = (ref, client, nil)
        shelf = .of(ref)
        shelf?.join(self)
    }

    /// The pictures of a draft leave it for the question `message`. A picture that comes later stays in the draft.
    func send(_ key: String, with message: String) -> [DraftPicture] { shelf?.send(key, with: message) ?? [] }

    /// Uploads the pictures that `send` gave.
    func refs(_ pictures: [DraftPicture], for message: String) async throws -> [PictureRef] {
        guard let shelf, let client else { return [] }
        var refs: [PictureRef] = []
        for picture in pictures {
            do {
                let data = try await ComposerUpload.read(shelf.url(picture, sentWith: message))
                refs.append(PictureRef(id: try await ComposerUpload.send(data, over: client) {}, sum: picture.sum))
            } catch {
                throw Lost(errorDescription: "Could not send \(picture.name). \(ReviewShelf.reason(error))")
            }
        }
        return refs
    }

    /// The sums of the pictures in a field, in their order, as `refs` gives them for the digest.
    func sums(_ key: String) -> [String] { shelf?.pictures(of: key).map(\.sum) ?? [] }

    /// The computer has the question.
    func sent(_ message: String) { shelf?.sent(message) }

    /// The question did not arrive, and its pictures go back to the draft, before those that it has now.
    func restore(_ key: String, from message: String) { shelf?.restore(key, from: message) }

    /// The draft is gone.
    func remove(_ key: String) { shelf?.remove(key) }

    /// The pictures of a note go into the field that changes it.
    func open(_ key: String, thread: String, _ pictures: [JSONValue]) {
        guard let client, let ref else { return }
        shelf?.copy(pictures.map { $0["name"]?.stringValue ?? "image" }, to: key, over: client) { index in
            try await client.blob("blob:picture/" + thread + "/" + (pictures[index]["sum"]?.stringValue ?? ""), of: ref).data
        }
    }

    /// A press of the page, or what it says about the files that the person drags.
    func press(_ op: String, _ value: [String: JSONValue]) {
        let key = value["key"]?.stringValue, id = value["id"]?.stringValue
        switch op {
        case "attach": if let key { choose(for: key) }
        case "drop": target = key
        case "pictures": if let key { show(key) }
        case "pictureRemove": if let key, let id { shelf?.remove(id, of: key) }
        case "pictureDismiss": if let key, let id { shelf?.dismiss(id, of: key) }
        case "pictureOpen": if let name = value["name"]?.stringValue { open(name, title: value["title"]?.stringValue) }
        default: break
        }
    }

    private func choose(for key: String) {
        if TestMode.current {
            let picked = TestHarness.takePickedFiles()
            if !picked.isEmpty { shelf?.add(picked, to: key, scratch: nil, over: client) }
            return
        }
        let panel = NSOpenPanel()
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = true
        panel.allowedContentTypes = ComposerPaste.imageExtensions.compactMap { UTType(filenameExtension: $0) }
        panel.prompt = "Attach"
        guard panel.runModal() == .OK else { return }
        shelf?.add(panel.urls, to: key, scratch: nil, over: client)
    }

    /// An empty `key` is a drop on the field that the page named last.
    func board(_ board: NSPasteboard, _ key: String) -> Bool {
        let board = board.name == .general ? Clipboard.board : board
        guard let shelf, let key = key.isEmpty ? target : key, let found = ComposerPaste.files(on: board, any: true) else { return false }
        target = nil
        shelf.add(found.paths.map { URL(fileURLWithPath: $0) }, to: key, scratch: found.scratch, over: client)
        return true
    }

    // MARK: The page

    private struct Tiles: Encodable {
        struct Item: Encodable {
            let id, name: String
            let width, height: Int
            let loading: Bool
        }

        struct Failure: Encodable {
            let id, words: String
        }

        let items: [Item]
        let errors: [Failure]
    }

    /// The pictures of messages have no field. The page looks at the ones that did not come.
    private struct Fetched: Encodable {
        var missing: [String] = []
        var retry = false
    }

    func show(_ key: String) {
        guard let shelf else { return }
        let items = shelf.pictures(of: key).map { Tiles.Item(id: $0.id, name: $0.name, width: $0.width, height: $0.height, loading: $0.isLoading) }
        tell(key, Tiles(items: items, errors: (shelf.failures[key] ?? []).map { Tiles.Failure(id: $0.id, words: $0.words) }))
    }

    private func tell(_ key: String, _ value: some Encodable) {
        guard let json = try? JSONEncoder().encode(value) else { return }
        page?.pictures(key: key, tiles: String(decoding: json, as: UTF8.self))
    }

    /// The bytes of a picture that the page draws: `draft/<id>` from this Mac, `<thread>/<sum>` from the computer.
    func data(_ name: String) async -> (data: Data, type: String)? {
        if name.hasPrefix(Self.draft) {
            guard let file = shelf?.file(of: String(name.dropFirst(Self.draft.count))), let data = try? await ComposerUpload.read(file.url) else {
                tell("", Fetched(missing: [name]))
                return nil
            }
            return (data, ReviewShelf.type(data))
        }
        guard let client, let ref else { return nil }
        do {
            let data = try await client.blob("blob:picture/" + name, of: ref).data
            return (data, ReviewShelf.type(data))
        } catch ChannelError.refused(_, "gone", _) {
            tell("", Fetched(missing: [name]))
        } catch {
            clientLog.error("cannot load a picture of a conversation: \(error)")
        }
        return nil
    }

    /// The person may not see the pictures of the thread any more.
    func closeSent() { if shown?.isSent == true { shown = nil } }

    fileprivate func cameBack() { tell("", Fetched(retry: true)) }

    private func open(_ name: String, title: String?) {
        if name.hasPrefix(Self.draft) {
            guard let file = shelf?.file(of: String(name.dropFirst(Self.draft.count))) else { return }
            shown = Shown(id: name, path: file.url.path, title: file.name, isSent: false)
        } else {
            shown = Shown(id: name, path: "picture/" + name, title: title.flatMap { $0.isEmpty ? nil : $0 } ?? "Image", isSent: true)
        }
    }
}

/// The large view of a picture over the document.
struct DocumentReviewViewer: ViewModifier {
    @Bindable var pictures: DocumentReviewPictures

    private struct Place: Equatable {
        let ref: ScreenRef?
        let client: ObjectIdentifier?
    }

    func body(content: Content) -> some View {
        content
            .task(id: Place(ref: pictures.ref, client: pictures.client.map(ObjectIdentifier.init))) {
                guard let client = pictures.client, let ref = pictures.ref else { return }
                pictures.model = client.open(ref)
                while !Task.isCancelled { try? await Task.sleep(for: .seconds(3600)) }
                client.close(ref)
            }
            .onChange(of: pictures.model?.status == .live) { _, live in
                if live { pictures.cameBack() }
            }
            .sheet(item: $pictures.shown) { shown in
                ImageViewerSheet(message: shown.id, path: shown.path, rel: nil, size: NSApp.keyWindow?.contentLayoutRect.size, title: shown.title)
                    .environment(\.chatScreen, chat(shown))
            }
    }

    /// A picture of a thread comes from the computer also when that is this Mac: only the core knows its file.
    private func chat(_ shown: DocumentReviewPictures.Shown) -> ChatScreen? {
        guard shown.isSent, let client = pictures.client, let model = pictures.model else { return nil }
        return ChatScreen(client: client, model: model, isLocal: false)
    }
}
