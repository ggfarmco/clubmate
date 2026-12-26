import Foundation

public enum NvimRestart {
    public static let command = "editor-nvim.restart"
    static let unsavedMarker = "unsaved buffers: "

    public enum Outcome: Equatable, Sendable {
        case restarted
        case declined
        case failed(String)
    }

    @MainActor
    public static func run(
        root: String,
        name: String,
        run: @MainActor (CommandInvocation) async -> Result<JSONValue, ClubmateError>,
        confirm: @MainActor (String) async -> Bool
    ) async -> Outcome {
        let args: [String: JSONValue] = ["root": .string(root)]
        guard case .failure(let failure) = await run(CommandInvocation(id: command, args: .object(args))) else { return .restarted }
        let message = failure.commandText
        guard let marker = message.range(of: unsavedMarker) else { return .failed(message) }
        guard await confirm("Neovim in “\(name)” has \(message[marker.lowerBound...]). Restart and discard the changes?") else { return .declined }
        if case .failure(let forced) = await run(CommandInvocation(id: command, args: .object(args.merging(["force": .bool(true)]) { $1 }))) {
            return .failed(forced.commandText)
        }
        return .restarted
    }
}
