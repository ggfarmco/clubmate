import Foundation

import ClubmateClient
import ClubmateKit

/// Sends a file of this Mac to the computer of the page. The message carries the name that the computer gives it, never the path.
@MainActor
enum ComposerUpload {
    /// How long a file waits for the line to come back. Send waits with it.
    private static let patience: Duration = .seconds(30)

    static func send(_ file: URL, over client: ClientWorkspace, waits: () -> Void) async throws -> JSONValue {
        let data = try await Task.detached { try Data(contentsOf: file, options: .mappedIfSafe) }.value
        let ref = try await send(data, over: client, waits: waits)
        let image = ComposerPaste.isImage(file)
        return .object(["name": .string(file.lastPathComponent), "ref": .string(ref), "kind": .string(image ? "image" : "file")])
    }

    /// The computer keeps the parts that came, so a new line goes on where the old one stopped.
    private static func send(_ data: Data, over client: ClientWorkspace, waits: () -> Void) async throws -> String {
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

    static func words(_ error: Error) -> String {
        switch error {
        case UploadError.empty: "The file is empty."
        case UploadError.tooLarge(let limit): "The file is larger than \(limit >> 20) MB."
        case ChannelError.refused(_, _, let message): message
        case is ChannelError: "The connection was lost. Attach it again when it is back."
        default: error.localizedDescription
        }
    }
}
