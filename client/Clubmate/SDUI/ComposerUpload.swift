import Foundation

import ClubmateClient
import ClubmateKit

/// Sends a file of this Mac to the computer of the page. The message carries the name that the computer gives it, never the path.
@MainActor
enum ComposerUpload {
    /// How long a file waits for the line to come back. Send waits with it.
    private static let patience: Duration = .seconds(30)
    /// The agents plugin takes no larger image. It would refuse the message only after the whole upload.
    private static let imageLimit = 8 << 20

    static func send(_ file: URL, over client: ClientWorkspace, waits: () -> Void) async throws -> JSONValue {
        let data = try await read(file)
        let ref = try await send(data, over: client, waits: waits)
        return .object(["name": .string(file.lastPathComponent), "ref": .string(ref), "kind": .string(ComposerPaste.isImage(file) ? "image" : "file")])
    }

    static func read(_ file: URL) async throws -> Data {
        let data = try await Task.detached { try Data(contentsOf: file, options: .mappedIfSafe) }.value
        guard !ComposerPaste.isImage(file) || data.count <= imageLimit else { throw UploadError.tooLarge(limit: imageLimit) }
        return data
    }

    /// The computer keeps the parts that came, so a new line goes on where the old one stopped.
    static func send(_ data: Data, over client: ClientWorkspace, waits: () -> Void) async throws -> String {
        var cut = ContinuousClock.now, tried: ClientLine?, told = false
        while true {
            let line = client.line
            do {
                guard let line else { throw ChannelError.notSent }
                return try await Upload.send(data, on: line)
            } catch let error as ChannelError where error == .notSent || error == .lost {
                // Only a new line starts the wait again, so a line that answers nothing does not hold Send.
                let isNew = line != nil && line !== tried
                if isNew { (cut, tried) = (.now, line) }
                if isNew || !told { waits() }
                told = true
                guard cut.duration(to: .now) < patience else { throw error }
                try await Task.sleep(for: .milliseconds(250))
            }
        }
    }
}
