import Foundation
import Observation

public enum AnswerError: Error, Equatable, LocalizedError {
    case alreadyAnswered

    static let unknownRequest = "unknown permission request"

    public var errorDescription: String? {
        "Already answered"
    }
}

public enum TranscriptImage: Sendable, Equatable {
    case loading
    case loaded(Data)
    case missing
    /// The computer gave no answer. It is asked again while the image is on the screen, and when the computer or its plugin is back.
    case unread
}

@MainActor
@Observable
public final class SessionMedia {
    public let workspace: String
    private weak var runner: (any CommandRunner)?
    private let shelf = ImageShelf()
    public var images: [String: TranscriptImage] { shelf.images }
    static let imageLimit = 48
    static let imageBytes = 48 << 20
    private static let imageCommand = "agents.image"
    private static let pauses: [Duration] = [.seconds(1), .seconds(2), .seconds(4)]

    private struct Ask {
        let path: String
        let entry: String
        let session: String
        let side: Int?
    }

    @ObservationIgnored private var shown: [String: Ask] = [:]
    @ObservationIgnored private var joins = 0

    init(workspace: String, runner: any CommandRunner) {
        self.workspace = workspace
        self.runner = runner
    }

    nonisolated public static func imageKey(_ path: String, entry: String, in session: String, side: Int? = nil) -> String {
        session + "|" + entry + "|" + path + (side.map { "|\($0)" } ?? "")
    }

    public func image(_ path: String, entry: String, in session: String, side: Int? = nil) -> TranscriptImage? {
        images[Self.imageKey(path, entry: entry, in: session, side: side)]
    }

    public func showImage(_ path: String, entry: String, in session: String, side: Int? = nil, shown: Bool) {
        let key = Self.imageKey(path, entry: entry, in: session, side: side)
        shelf.show(key, shown)
        self.shown[key] = shown ? Ask(path: path, entry: entry, session: session, side: side) : nil
    }

    func reloadUnread() {
        joins += 1
        for (key, ask) in shown where images[key] == .unread {
            Task { await loadImage(ask.path, entry: ask.entry, in: ask.session, side: ask.side) }
        }
    }

    private func answer(_ runner: any CommandRunner, _ args: JSONValue, for key: String) async throws -> JSONValue {
        var joined = joins, left = Self.pauses[...]
        while true {
            do {
                return try await runner.command(Self.imageCommand, workspace: workspace, args: args)
            } catch where ImageShelf.absence(after: error) == .unread && shown[key] != nil {
                // The line or the plugin can come back before the failure of an older call.
                if joined != joins { (joined, left) = (joins, Self.pauses[...]) }
                guard let pause = left.popFirst() else { throw error }
                try await Task.sleep(for: pause)
            }
        }
    }

    public func loadImage(_ path: String, entry: String, in session: String, side: Int? = nil) async {
        let key = Self.imageKey(path, entry: entry, in: session, side: side)
        guard shelf.wants(key), let runner else { return }
        var args: [String: JSONValue] = ["session": .string(session), "path": .string(path)]
        if let side { args["side"] = .number(Double(side)) }
        let full = side == nil ? nil : Self.imageKey(path, entry: entry, in: session)
        await shelf.load(key, full: full) { try await answer(runner, .object(args), for: key) }
    }

    public func landCommits(_ request: String) async throws -> LandCommits {
        guard let runner else { throw RemoteError.badResponse }
        return try await runner.command(TaskCommand.landCommits, workspace: workspace, args: .object(["request": .string(request)]), as: LandCommits.self)
    }
}
