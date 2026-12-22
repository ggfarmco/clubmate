import XCTest

import ClubmateKit

final class PermissionKeysTests: XCTestCase {
    private let legacy = [
        SDUIPermissionOption(id: "a", label: "Yes", kind: .allowOnce),
        SDUIPermissionOption(id: "b", label: "Yes, always", kind: .allowAlways),
        SDUIPermissionOption(id: "c", label: "No", kind: .rejectOnce),
    ]
    private let keyed = [
        SDUIPermissionOption(id: "once", label: "Allow once", kind: .allowOnce, shortcut: "opt+1"),
        SDUIPermissionOption(id: "always", label: "Always allow…", kind: .allowAlways, shortcut: "opt+2", rule: "Bash(go test:*)"),
        SDUIPermissionOption(id: "never", label: "Always reject", kind: .rejectAlways, menu: true),
        SDUIPermissionOption(id: "reject", label: "Reject", kind: .rejectOnce, shortcut: "opt+3"),
    ]

    func testOptionDigitPicksTheOptionInButtonOrder() {
        XCTAssertEqual(PermissionKeys.option(characters: "3", option: true, otherModifiers: false, options: legacy), 2)
        XCTAssertNil(PermissionKeys.option(characters: "1", option: false, otherModifiers: false, options: legacy))
        XCTAssertNil(PermissionKeys.option(characters: "1", option: true, otherModifiers: true, options: legacy))
        XCTAssertNil(PermissionKeys.option(characters: "4", option: true, otherModifiers: false, options: legacy))
    }

    func testBareKeysOnlyWhenAllowed() {
        XCTAssertNil(PermissionKeys.option(characters: "1", option: false, otherModifiers: false, bare: false, options: legacy))
        XCTAssertEqual(PermissionKeys.option(characters: "3", option: false, otherModifiers: false, bare: true, options: legacy), 2)
        XCTAssertEqual(PermissionKeys.option(characters: "y", option: false, otherModifiers: false, bare: true, options: legacy), 0)
        XCTAssertEqual(PermissionKeys.option(characters: "n", option: false, otherModifiers: false, bare: true, options: legacy), 2)
        XCTAssertNil(PermissionKeys.option(characters: "y", option: true, otherModifiers: false, bare: true, options: legacy))
    }

    func testADockedCardAnswersInItsOwnSessionWithItsOwnConfirm() throws {
        let node = try JSONDecoder().decode(SDUINode.self, from: Data(#"""
        {"type": "permissionCard", "id": "k/permission/p-1", "props": {"request": "p-1", "text": "t", "session": "k", "options": [{"id": "allow_always", "label": "Allow for this session", "kind": "allow_always", "confirmTitle": "Allow GH_TOKEN for this session?", "confirmText": "Until it closes."}]}}
        """#.utf8))
        let option = try XCTUnwrap(node.permissionOptions().first)
        XCTAssertEqual([option.confirmTitle, option.confirmText], ["Allow GH_TOKEN for this session?", "Until it closes."])
        let event = UIAction.event(for: node, trigger: .permission(request: "p-1", option: option.id), slot: "agents.main", workspaceID: "w")
        XCTAssertEqual(event.value, .object(["request": .string("p-1"), "option": .string("allow_always"), "session": .string("k")]))
    }

    func testWithoutShortcutsPersistentChoicesHaveNoKey() {
        XCTAssertNil(PermissionKeys.option(characters: "2", option: true, otherModifiers: false, options: legacy))
        XCTAssertNil(PermissionKeys.label(1, in: legacy))
    }

    func testShortcutsKeyTheirOptionAndSkipTheMenu() {
        XCTAssertEqual(PermissionKeys.option(characters: "2", option: true, otherModifiers: false, options: keyed), 1)
        XCTAssertEqual(PermissionKeys.option(characters: "3", option: false, otherModifiers: false, bare: true, options: keyed), 3)
        XCTAssertEqual(PermissionKeys.option(characters: "n", option: false, otherModifiers: false, bare: true, options: keyed), 3)
        XCTAssertEqual(PermissionKeys.label(1, in: keyed), "⌥2")
        XCTAssertNil(PermissionKeys.label(2, in: keyed))
    }

    func testBareKeysReachTheLandCardOnlyWithItsOwnFocus() {
        XCTAssertTrue(PermissionKeys.bare(cardOnly: false, focused: false, composing: false, reading: true, promptEmpty: false))
        XCTAssertTrue(PermissionKeys.bare(cardOnly: false, focused: false, composing: false, reading: false, promptEmpty: true))
        XCTAssertFalse(PermissionKeys.bare(cardOnly: true, focused: false, composing: false, reading: true, promptEmpty: true))
        XCTAssertTrue(PermissionKeys.bare(cardOnly: true, focused: true, composing: false, reading: false, promptEmpty: false))
        XCTAssertFalse(PermissionKeys.bare(cardOnly: false, focused: true, composing: true, reading: true, promptEmpty: true))
    }
}
