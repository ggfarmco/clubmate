import Foundation
import XCTest

import ClubmateKit

final class DiagnosticsTests: XCTestCase {
    func testRedactedSettingsHidesSecretKeys() throws {
        let data = Diagnostics.redactedSettings([
            "sidebarSide": "left",
            "GitHubToken": "abc",
            "apiKey": "k",
            "Password": "p",
            "clientSecret": "s",
            "fontSize": 13,
        ])
        let fields = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        XCTAssertEqual(fields["sidebarSide"] as? String, "left")
        XCTAssertEqual(fields["fontSize"] as? Int, 13)
        for key in ["GitHubToken", "apiKey", "Password", "clientSecret"] {
            XCTAssertEqual(fields[key] as? String, "<redacted>", key)
        }
    }
}
