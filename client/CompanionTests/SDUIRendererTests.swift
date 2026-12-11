import XCTest

import CompanionKit

@testable import Companion

@MainActor
final class SDUIRendererTests: XCTestCase {
    private var sent: [(String, String, JSONValue?)] = []
    private var opened: [String] = []

    private func context(_ slot: String) -> SDUIContext {
        SDUIContext(slot: slot, send: { [weak self] in self?.sent.append(($0, $1, $2)) }, open: { [weak self] in self?.opened.append($0) })
    }

    func testUnknownTypePlaceholder() {
        let tree = SDUINode(type: "stack", props: ["direction": .string("vertical")], children: [
            SDUINode(type: "text", props: ["text": .string("before")]),
            SDUINode(type: "futureWidget"),
            SDUINode(type: "button", id: "go", props: ["label": .string("Go")]),
        ])
        XCTAssertEqual(tree.children.map { SDUIKind(rawValue: $0.type) }, [.text, nil, .button])
        XCTAssertEqual(SDUIPlaceholder.title(for: "futureWidget"), "futureWidget isn't supported on the phone")
    }

    func testAutosaveFormSendsItsFieldValues() async {
        let toggle = SDUINode(type: "toggle", id: "autostart", props: ["value": .bool(true)])
        let form = SDUINode(type: "form", id: "settings", props: ["action": .string("settings.save"), "autosave": .bool(true)], children: [
            SDUINode(type: "textField", id: "name", props: ["value": .string("clubmate")]),
            SDUINode(type: "stack", props: ["direction": .string("horizontal")], children: [toggle]),
        ])
        let state = SDUIFormState()
        state.update(form, context: context("settings.main"))
        state.values = ["name": .string("clubmate"), "gone": .string("stale")]
        await context("settings.main").changed(toggle, .toggle(false), in: state)
        XCTAssertEqual(sent.map(\.0), ["settings"])
        XCTAssertEqual(sent.map(\.1), ["settings.save"])
        XCTAssertEqual(sent.map(\.2), [.object(["name": .string("clubmate"), "autostart": .bool(false)])])
    }
}
