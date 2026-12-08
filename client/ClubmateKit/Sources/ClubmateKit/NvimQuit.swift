import Foundation

public enum NvimQuit {
    public static let command = "editor-nvim.close"

    public enum Choice: Equatable, Sendable {
        case save
        case discard
        case cancel
    }

    public enum Outcome: Equatable, Sendable {
        case quit
        case declined
        case failed(String)
    }

    @MainActor
    public static func run(
        root: String,
        name: String,
        run: @MainActor (CommandInvocation) async -> Result<JSONValue, ClubmateError>,
        choose: @MainActor (String) async -> Choice
    ) async -> Outcome {
        let args: [String: JSONValue] = ["root": .string(root)]
        guard case .failure(let failure) = await run(CommandInvocation(id: command, args: .object(args))) else { return .quit }
        let message = failure.commandText
        guard let marker = message.range(of: NvimRestart.unsavedMarker) else { return .failed(message) }
        let flag: String
        switch await choose("nvim in “\(name)” has \(message[marker.lowerBound...]).") {
        case .cancel: return .declined
        case .save: flag = "save"
        case .discard: flag = "force"
        }
        if case .failure(let again) = await run(CommandInvocation(id: command, args: .object(args.merging([flag: .bool(true)]) { $1 }))) {
            return .failed(again.commandText)
        }
        return .quit
    }
}
