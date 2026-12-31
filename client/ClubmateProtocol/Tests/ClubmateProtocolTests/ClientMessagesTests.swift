import Foundation
import XCTest

import ClubmateProtocol

final class ClientMessagesTests: XCTestCase {
    func testReadsAndWritesTheMessagesOfTheCore() throws {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("pkg/contract/testdata/client/messages.json")
        let kept = try JSONDecoder().decode([String: JSONValue].self, from: Data(contentsOf: url))
        let types: [String: any Codable.Type] = [
            "client.sign-in": ClientSignIn.self, "client.sign-in reply": ClientSignedIn.self, "nav": ClientPlace.self,
            "ui.open": ScreenOpen.self, "ui.open reply": ScreenOpened.self, "ui.frame": ScreenFrame.self,
            "ui.rows": RowsRequest.self, "ui.rows reply": RowsAnswer.self,
            "ui.read": ReadRequest.self, "ui.read reply": ReadAnswer.self,
            "ui.blob": BlobRequest.self, "ui.blob reply": BlobAnswer.self,
            "ui.blob.put": BlobPutRequest.self, "ui.blob.put reply": BlobPutAnswer.self,
            "ui.act": ScreenAct.self, "ui.act reply": ScreenActed.self, "ui.act refused": ScreenActed.self,
        ]
        XCTAssertEqual(Set(types.keys), Set(kept.keys))
        for (name, type) in types {
            let value = try XCTUnwrap(kept[name])
            let read = try JSONDecoder().decode(type, from: JSONEncoder().encode(value))
            XCTAssertEqual(try JSONDecoder().decode(JSONValue.self, from: JSONEncoder().encode(read)), value, name)
        }
    }

    /// A closed row draws no fields. Without them the core would take the rights of that board away.
    func testAFormSendsTheFieldsOfItsClosedRows() throws {
        let form = try JSONDecoder().decode(SDUINode.self, from: Data(#"""
        {"type": "form", "id": "access", "props": {}, "children": [
          {"type": "toggle", "id": "see", "props": {"value": true}},
          {"type": "stack", "id": "board/a", "props": {"folds": {"none": "No access"}}, "children": [
            {"type": "stack", "id": "row", "props": {}},
            {"type": "stack", "id": "body", "props": {}, "children": [
              {"type": "toggle", "id": "a/view", "props": {"value": true}}, {"type": "toggle", "id": "a/post", "props": {"value": true}}]}]}]}
        """#.utf8))
        XCTAssertEqual(UIForm.collect(["see": .bool(false), "a/post": .bool(false)], in: form), .object(["see": .bool(false), "a/view": .bool(true), "a/post": .bool(false)]))
    }
}
