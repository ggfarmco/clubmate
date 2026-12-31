import XCTest

@testable import ClubmateKit

final class RemoteApprovalTests: XCTestCase {
    private let params: JSONValue = .object(["title": .string("Delete"), "workspaceName": .string("shared"), "command": .string("wiki.delete"), "args": .object([:])])

    /// The line cancels the question when it goes away. A late Allow is then worth nothing.
    @MainActor
    func testAQuestionOfAnotherComputerEndsWithItsLine() async throws {
        for allow in [true, false] {
            let answer = try await ConfirmRequest.answer(params, from: "Box-B") { request, _ in
                XCTAssertTrue(request.detail.hasPrefix("Computer: Box-B"))
                return allow
            }
            XCTAssertEqual(answer, allow)
        }

        let asked = AsyncStream.makeStream(of: Void.self), closed = AsyncStream.makeStream(of: Void.self)
        let question = Task { [params] in
            try await ConfirmRequest.answer(params, from: "Box-B") { _, expiry in
                expiry.onExpire { closed.continuation.yield() }
                asked.continuation.yield()
                for await _ in closed.stream.prefix(1) {}
                return true
            }
        }
        for await _ in asked.stream.prefix(1) {}
        question.cancel()
        let late = try await question.value
        XCTAssertFalse(late)
    }
}
