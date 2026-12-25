import XCTest

@testable import ClubmateKit

final class DictationTargetTests: XCTestCase {
    func testThePressPicksOneTargetAndNeverTypes() {
        func pick(_ field: DictationTarget.Field, quick: Bool = false, composer: String? = nil, conversing: Bool = false) -> DictationTarget {
            DictationTarget.pick(field, quick: quick, composer: composer, conversing: conversing)
        }
        XCTAssertEqual(pick(.text, composer: "s/composer"), .composer("s/composer"))
        XCTAssertEqual(pick(.text, quick: true), .quickField)
        XCTAssertEqual(pick(.text, conversing: true), .text)
        XCTAssertEqual(pick(.password, composer: "s/composer"), .password)
        XCTAssertEqual(pick(.ask(document: "d", key: "k")), .askField(document: "d", key: "k"))
        XCTAssertEqual(pick(.readOnly), .assistant)
        XCTAssertEqual(pick(.none, conversing: true), .conversation)

        XCTAssertEqual(DictationTarget.text.press(voiceOn: true, workspace: true), .talk)
        XCTAssertEqual(DictationTarget.text.press(voiceOn: false, workspace: true), .swallow(nil))
        XCTAssertEqual(DictationTarget.text.press(voiceOn: true, workspace: false), .swallow(DictationTarget.workspaceNote))
        XCTAssertEqual(DictationTarget.password.press(voiceOn: true, workspace: true), .swallow(DictationTarget.passwordNote))
        XCTAssertEqual(DictationTarget.password.press(voiceOn: false, workspace: true), .swallow(nil))
        XCTAssertEqual(DictationTarget.assistant.press(voiceOn: false, workspace: true), .pass)
    }
}
