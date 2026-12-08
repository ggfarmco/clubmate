import XCTest

import ClubmateKit

@MainActor
final class NvimQuitTests: XCTestCase {
    func testUnsavedBuffersAskAndTheChoiceIsSent() async throws {
        let unsaved = ClubmateError.rpc(code: -32013, message: "plugin editor-nvim command.run: unsaved buffers: a.go")
        var calls: [CommandInvocation] = []
        func run(_ invocation: CommandInvocation) -> Result<JSONValue, ClubmateError> {
            calls.append(invocation)
            return invocation.args.objectValue?.count == 1 ? .failure(unsaved) : .success(.null)
        }

        let saved = await NvimQuit.run(root: "/r", name: "main", run: run) { _ in .save }
        let savedCall = calls.last
        calls = []
        let declined = await NvimQuit.run(root: "/r", name: "main", run: run) { _ in .cancel }

        XCTAssertEqual(saved, .quit)
        XCTAssertEqual(savedCall, CommandInvocation(id: "editor-nvim.close", args: .object(["root": .string("/r"), "save": .bool(true)])))
        XCTAssertEqual(declined, .declined)
        XCTAssertEqual(calls.count, 1)
    }
}
