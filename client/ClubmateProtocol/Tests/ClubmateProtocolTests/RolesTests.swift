import XCTest

import ClubmateProtocol

final class RolesTests: XCTestCase {
    func testToneAliases() {
        XCTAssertEqual(["warn", "ok", "danger", "bogus", nil].map(Roles.canonicalTone), ["warning", "success", "danger", nil, nil])
    }

    func testUnknownIdentityIsGraphite() {
        XCTAssertEqual(Roles.identity("bogus"), Roles.identity("graphite"))
        XCTAssertNotEqual(Roles.identity("sky"), Roles.identity("graphite"))
    }
}
