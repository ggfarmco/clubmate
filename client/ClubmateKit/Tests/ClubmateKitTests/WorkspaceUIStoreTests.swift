import XCTest

@testable import ClubmateKit
import ClubmateProtocol

@MainActor
final class WorkspaceUIStoreTests: XCTestCase {
    private var core: TestCore?

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    func testAPageSlotKeepsTheWholePageIDAndASessionSlotDropsItsTail() {
        XCTAssertEqual(WorkspaceUIStore.activity(ofSlot: "agents.view/page/ask:agt_1/ask-2"), "agents:page/ask:agt_1/ask-2")
        XCTAssertEqual(WorkspaceUIStore.activity(ofSlot: "agents.view/session/agt_1/composer"), "agents:session/agt_1")
    }

    func testSectionHomeIsTheFirstActivity() async throws {
        let (client, store) = try await startStore()
        store.adopt([try factory(home: "page/needs"), try factory(id: "plain", home: nil)])

        store.pick(FactorySection.id, focus: false)
        XCTAssertEqual(store.activity, "factory:page/needs")
        XCTAssertEqual(store.mainFocus, "factory.view/page/needs")

        store.pick("plain", focus: false)
        XCTAssertEqual(store.activity, ActivityID.main("plain"))

        store.showCard("fc_1")
        XCTAssertEqual(store.front, FactorySection.id)
        XCTAssertEqual(store.activity, "factory:page/card:fc_1")
        await store.stop()
        await client.close()
    }

    func testEmptyFactoryChatHidesTheColumn() async throws {
        let (client, store) = try await startStore()
        store.adopt([try factory(home: "page/needs")])
        store.pick(FactorySection.id, focus: false)
        let slot = ChatColumn.slot(for: FactorySection.id)
        func render(_ tree: SDUINode) {
            store.replace(with: [SlotView(workspaceId: store.workspaceID, slot: slot, owner: "agents", rev: (store.slot(slot)?.rev ?? 0) + 1, tree: tree)])
        }

        render(SDUINode(type: "empty", props: ["text": .string("")]))
        XCTAssertNil(store.columnSlot)

        render(SDUINode(type: "empty", props: ["text": .string("No session on this card yet")]))
        XCTAssertEqual(store.columnSlot, slot)

        render(SDUINode(type: "stack"))
        XCTAssertEqual(store.columnSlot, slot)
        await store.stop()
        await client.close()
    }

    private func factory(id: String = FactorySection.id, home: String?) throws -> SectionInfo {
        var object: [String: JSONValue] = [
            "id": .string(id), "title": .string("Factory"), "icon": .string("square"), "order": .number(28),
            "scope": .string("workspace"), "plugin": .string(id), "views": .bool(true),
        ]
        if let home { object["home"] = .string(home) }
        return try JSONDecoder().decode(SectionInfo.self, from: JSONEncoder().encode(JSONValue.object(object)))
    }

    private func startStore() async throws -> (CoreClient, WorkspaceUIStore) {
        let core = try await TestCore.start()
        self.core = core
        let client = try await CoreClient.connect(paths: core.paths)
        let workspace = try await client.createWorkspace(name: "demo")
        let store = WorkspaceUIStore(client: client, workspaceID: workspace.id)
        try await store.start()
        return (client, store)
    }
}
