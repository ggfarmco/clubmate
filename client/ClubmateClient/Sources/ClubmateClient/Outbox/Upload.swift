import CryptoKit
import Foundation

import ClubmateProtocol

public enum UploadError: Error, Equatable {
    case empty
    case tooLarge(limit: Int)

    /// Why a file did not go up, in the words of the user. `lost` is the sentence for a line that was cut.
    public static func reason(_ error: any Error, lost: String) -> String {
        switch error {
        case UploadError.empty: "The file is empty."
        case UploadError.tooLarge(let limit): "The file is larger than \(limit >> 20) MB."
        case ChannelError.refused(_, _, let message): message
        case is ChannelError: lost
        default: error.localizedDescription
        }
    }
}

/// Sends a file to the computer before the action that names it. A call after a cut line goes on where the first one stopped.
public enum Upload {
    public static let limit = 32 << 20
    private static let part = 256 << 10
    private static let maxStalls = 3

    /// Gives the `blob:` name that the action carries in its value.
    public static func send(_ data: Data, on line: ClientLine) async throws -> String {
        try await send(data) { try await line.call("ui.blob.put", $0) }
    }

    static func send(_ data: Data, put: @Sendable (BlobPutRequest) async throws -> BlobPutAnswer) async throws -> String {
        guard !data.isEmpty else { throw UploadError.empty }
        guard data.count <= limit else { throw UploadError.tooLarge(limit: limit) }
        let id = SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
        var offset = 0, stalls = 0
        while true {
            try Task.checkCancellation()
            let end = min(offset + part, data.count)
            let chunk = data.subdata(in: data.startIndex + offset..<data.startIndex + end)
            let answer = try await put(BlobPutRequest(id: id, size: Int64(data.count), offset: Int64(offset), data: chunk))
            if let ref = answer.ref { return ref }
            guard let next = Int(exactly: answer.next), 0...data.count ~= next else { throw ChannelError.lost }
            stalls = next > offset ? 0 : stalls + 1
            guard stalls < maxStalls else { throw ChannelError.lost }
            offset = next
        }
    }
}
