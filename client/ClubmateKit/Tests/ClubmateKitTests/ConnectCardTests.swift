import XCTest

import ClubmateProtocol
@testable import ClubmateKit

@MainActor
final class ConnectCardTests: XCTestCase {
    private let repos = [
        SDUIConnectRepo(key: "/a", name: "a"),
        SDUIConnectRepo(key: "/b", name: "b"),
        SDUIConnectRepo(key: "https://x/c.git", name: "c", clone: true, folded: true),
    ]

    func testInlineSpansKeepTextThatIsNotMarkup() {
        let spans = CardInline.spans("needs `a:b` in **shop** at 2*3 [x](http://y) `open")

        XCTAssertEqual(spans.map(\.text), ["needs ", "a:b", " in ", "shop", " at 2*3 [x](http://y) `open"])
        XCTAssertEqual(spans.map(\.style), [.plain, .code, .plain, .strong, .plain])
    }
}
