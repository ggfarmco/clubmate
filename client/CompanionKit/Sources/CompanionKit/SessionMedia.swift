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
        shelf.show(Self.imageKey(path, entry: entry, in: session, side: side), shown)
    }

    public func loadImage(_ path: String, entry: String, in session: String, side: Int? = nil) async {
        let key = Self.imageKey(path, entry: entry, in: session, side: side)
        guard shelf.wants(key), let runner else { return }
        var args: [String: JSONValue] = ["session": .string(session), "path": .string(path)]
        if let side { args["side"] = .number(Double(side)) }
        let full = side == nil ? nil : Self.imageKey(path, entry: entry, in: session)
        await shelf.load(key, full: full) { try await runner.command(Self.imageCommand, workspace: workspace, args: .object(args)) }
    }

    public func landCommits(_ request: String) async throws -> LandCommits {
        guard let runner else { throw RemoteError.badResponse }
        return try await runner.command(TaskCommand.landCommits, workspace: workspace, args: .object(["request": .string(request)]), as: LandCommits.self)
    }
}
