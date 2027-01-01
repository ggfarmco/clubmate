import Foundation

import ClubmateClient
import CompanionKit

/// Sends the attachments of a message. A file that fails does not stop the others.
@MainActor
struct AttachmentUpload {
    private(set) var sent: [(item: ComposerAttachment, refs: [String])] = []
    private(set) var failures = AttachmentFailures()

    static func send(_ items: [ComposerAttachment], on line: () -> ClientLine?) async throws -> AttachmentUpload {
        var result = AttachmentUpload()
        for item in items {
            do {
                var refs: [String] = []
                for data in item.parts {
                    guard let line = line() else { throw ChannelError.notSent }
                    refs.append(try await Upload.send(data, on: line))
                }
                result.sent.append((item, refs))
            } catch let error as CancellationError {
                throw error
            } catch {
                result.failures.add(item, error)
            }
        }
        return result
    }
}

/// The files that did not go, each with its reason. The line stays while one of them is still attached.
struct AttachmentFailures: Equatable {
    private var list: [(item: ComposerAttachment, reason: String)] = []

    var isEmpty: Bool { list.isEmpty }
    var items: [ComposerAttachment] { list.map(\.item) }
    var text: String? { list.isEmpty ? nil : list.map { "\($0.item.fileName ?? "Photo"): \($0.reason)" }.joined(separator: "\n") }

    static func == (one: Self, other: Self) -> Bool { one.text == other.text }

    mutating func add(_ item: ComposerAttachment, _ error: any Error) {
        list.append((item, UploadError.reason(error, lost: "The connection was lost. Send it again when it is back.")))
    }

    mutating func keep(_ attached: [ComposerAttachment]) {
        list.removeAll { !attached.contains($0.item) }
    }
}

private extension ComposerAttachment {
    var parts: [Data] {
        if case .file(_, let data) = self { [data] } else { images }
    }
}
