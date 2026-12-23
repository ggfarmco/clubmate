import XCTest

@testable import ClubmateKit

final class BoardLinkTests: XCTestCase {
    func testBoardLinkGoesToTheFactory() throws {
        let link = "clubmate://board?server=https%3A%2F%2Fboards.example.com#q3Vt8mZr1LxYw6Kd0sNfPA"
        let expected = CommandInvocation(id: "factory.team-link", args: .object(["link": .string(link)]))
        XCTAssertEqual(BoardLink.invocation(for: try XCTUnwrap(URL(string: link))), expected)
        let dev = try XCTUnwrap(URL(string: link.replacingOccurrences(of: "clubmate://", with: "clubmate-dev://")))
        XCTAssertEqual(BoardLink.invocation(for: dev), expected)
    }

    func testOtherLinksAreIgnored() throws {
        let long = "clubmate://board?server=" + String(repeating: "a", count: 3000)
        for link in ["clubmate://pair?v=1&c=ABCDEF", "clubmate://run?command=x", "https://board/x", "clubmate:board", long] {
            XCTAssertNil(BoardLink.invocation(for: try XCTUnwrap(URL(string: link))), link)
        }
    }
}
