import XCTest

import ClubmateProtocol
@testable import ClubmateKit

final class GuideTourTests: XCTestCase {
    private func actions() throws -> [SDUIStepAction] {
        let json = """
        {"type": "guide.steps", "id": "s/steps", "props": {"session": "s", "step": "step-1", "actions": [
          {"id": "continue", "label": "Continue", "enabled": true, "primary": true, "shortcut": "cmd+return"},
          {"id": "test_me", "label": "Test me", "enabled": true, "shortcut": "opt+t"},
          {"id": "show_me", "label": "Show me", "enabled": false, "shortcut": "opt+s"}]}}
        """
        return try XCTUnwrap(JSONDecoder().decode(SDUINode.self, from: Data(json.utf8)).stepControls()).actions
    }

    func testStepKeyFiresOnlyAnEnabledNonContinueAction() throws {
        let actions = try actions()

        XCTAssertEqual(GuideTour.stepAction(in: actions, keyCode: 17, command: false, control: false, option: true, shift: false)?.id, "test_me")
        XCTAssertNil(GuideTour.stepAction(in: actions, keyCode: 1, command: false, control: false, option: true, shift: false))
        XCTAssertNil(GuideTour.stepAction(in: actions, keyCode: 36, command: true, control: false, option: false, shift: false))
    }

    @MainActor
    func testCommandReturnContinuesOnlyAnEmptyComposerThatOffersContinue() throws {
        let model = ComposerModel()
        let send = try XCTUnwrap(ComposerKey(keyCode: 36, characters: "\r", command: true, control: false, option: false, shift: false))
        let enter = try XCTUnwrap(ComposerKey(keyCode: 36, characters: "\r", command: false, control: false, option: false, shift: false))

        XCTAssertEqual(model.handle(send), .handled)
        model.continues = true
        XCTAssertEqual(model.handle(send), .continueStep)
        XCTAssertEqual(model.handle(enter), .handled)
        model.text = "why"
        XCTAssertEqual(model.handle(send), .send("why"))
    }
}
