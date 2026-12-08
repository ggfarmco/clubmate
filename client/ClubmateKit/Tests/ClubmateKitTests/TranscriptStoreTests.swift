import Foundation
import XCTest

import ClubmateKit

private final class GatedPreparer: TranscriptPreparing, @unchecked Sendable {
    let key = "theme"
    let started = DispatchSemaphore(value: 0)
    let release = DispatchSemaphore(value: 0)
    private let lock = NSLock()
    private var held = false

    init(hold: Bool = false) {
        held = hold
    }

    func prepare(_ item: TranscriptItem, width: CGFloat) -> TranscriptPrepared {
        let wait = lock.withLock {
            defer { held = false }
            return held
        }
        if wait {
            started.signal()
            release.wait()
        }
        if case .node(let child) = item, child.node.string("role") == "agent" { return TranscriptPrepared(shape: "answer", height: width / 10) }
        return TranscriptPrepared(shape: "other", guess: 50)
    }
}

@MainActor
final class TranscriptStoreTests: XCTestCase {
    private func message(_ id: String, _ role: String, _ text: String) -> SDUINode {
        SDUINode(type: "message", id: id, props: ["role": .string(role), "text": .string(text)])
    }

    private func transcript(_ answer: String, extra: [SDUINode] = []) -> SDUINode {
        SDUINode(type: "transcript", id: "s/transcript", children: [message("s/p", "user", "fix it"), message("s/a", "agent", answer)] + extra)
    }

    func testAFrameThatChangesOneMessageUpdatesOnlyThatRow() async {
        let store = TranscriptStore(id: "s/transcript")
        var seen: [TranscriptChanges] = []
        store.watch(self) { seen.append($0) }
        store.submit(transcript("Do"), width: 400, preparer: GatedPreparer())
        await store.settled()
        let first = store.rows

        store.submit(transcript("Done.", extra: [message("s/q", "user", "thanks")]), width: 400, preparer: GatedPreparer())
        await store.settled()

        XCTAssertEqual(seen, [TranscriptChanges(inserted: [0, 1]), TranscriptChanges(inserted: [2], updated: [1])])
        XCTAssertEqual(store.rows[0], first[0])
        XCTAssertNotEqual(store.rows[1].rev, first[1].rev)
        XCTAssertEqual(store.digest.lastAgent, "s/a")
        XCTAssertTrue(store.ready)
    }

    func testAnUnfoldedGroupIsAHeaderRowAndOneRowForEachCallThatFoldingRemoves() async {
        let store = TranscriptStore(id: "s/transcript")
        var seen: [TranscriptChanges] = []
        store.watch(self) { seen.append($0) }
        let cards = (1...3).map { SDUINode(type: "toolCard", id: "s/t\($0)", props: ["kind": .string("read"), "status": .string("completed")]) }
        let node = transcript("Done.", extra: cards)
        var open = ToolExpansionState()
        open.toggle(group: cards.compactMap(\.id))

        for tools in [ToolExpansionState(), open, ToolExpansionState()] {
            store.submit(node, width: 400, tools: tools, preparer: GatedPreparer())
            await store.settled()
            if tools == open {
                XCTAssertEqual(store.rows.map(\.id), ["s/p", "s/a", "s/t1/actions", "s/t1", "s/t2", "s/t3"])
                XCTAssertEqual(store.rows.map { if case let .member(_, group, last) = $0.item { "\(group) \(last)" } else { "" } }, ["", "", "", "s/t1/actions false", "s/t1/actions false", "s/t1/actions true"])
            }
        }

        XCTAssertEqual(seen, [TranscriptChanges(inserted: [0, 1, 2]), TranscriptChanges(inserted: [3, 4, 5], updated: [2]), TranscriptChanges(removed: [3, 4, 5], updated: [2])])
        guard case .actions(_, _, false)? = store.rows.last?.item else { return XCTFail("the folded group is not one row") }
    }

    func testFramesThatArriveWhileOnePrepareRunsAreCoalescedIntoOne() async {
        let store = TranscriptStore(id: "s/transcript")
        let preparer = GatedPreparer(hold: true)
        store.submit(transcript("1"), width: 400, preparer: preparer)
        await withCheckedContinuation { continuation in
            DispatchQueue.global().async {
                preparer.started.wait()
                continuation.resume()
            }
        }

        for step in 2...10 {
            store.submit(transcript("\(step)"), width: 400, preparer: preparer)
        }
        preparer.release.signal()
        await store.settled()

        XCTAssertEqual(store.prepares, 2)
        guard case .node(let answer)? = store.rows.last?.item else { return XCTFail("no answer row") }
        XCTAssertEqual(answer.node.string("text"), "10")
    }

    func testAHeightIsExactOnlyForTheContentAndWidthItWasMeasuredAt() async {
        let store = TranscriptStore(id: "s/transcript")
        let preparer = GatedPreparer()
        store.submit(transcript("Do", extra: [message("s/q", "user", "thanks")]), width: 400, preparer: preparer)
        await store.settled()
        let prompt = store.rows[0]

        XCTAssertEqual(store.height(of: store.rows[1], width: 400), TranscriptHeight(value: 40, exact: true))
        XCTAssertEqual(store.height(of: prompt, width: 400), TranscriptHeight(value: 50, exact: false))

        store.measure(prompt, width: 400, height: 61, plain: true)

        XCTAssertEqual(store.height(of: prompt, width: 400), TranscriptHeight(value: 61, exact: true))
        XCTAssertEqual(store.height(of: store.rows[2], width: 400), TranscriptHeight(value: 61, exact: false))
        XCTAssertEqual(store.height(of: prompt, width: 300), TranscriptHeight(value: 50, exact: false))

        store.resize(300)
        await store.settled()

        XCTAssertEqual(store.height(of: store.rows[1], width: 300), TranscriptHeight(value: 30, exact: true))
        XCTAssertEqual(store.rows[1].rev, 1)
    }

    func testStoresOverTheByteLimitDropTheLeastRecentOneThatIsNotShown() async {
        let stores = TranscriptStores(limit: 500)
        for id in ["a", "b", "c"] {
            stores.store(id).submit(SDUINode(type: "transcript", id: id, children: [message(id + "/m", "agent", String(repeating: "x", count: 100))]), width: 400, preparer: GatedPreparer())
            await stores.store(id).settled()
        }
        stores.show("a")
        _ = stores.store("b")

        stores.trim()

        XCTAssertEqual(stores.ids, ["a", "b"])
        XCTAssertNil(stores.peek("c"))
    }

    func testKeptSlotViewsOverTheByteLimitDropTheOldestAndAFreshViewLeavesTheCache() {
        var cache = SlotViewCache(limit: 100)
        let slots = ["a", "b", "c"].map { AgentsSection.sessionViewPrefix + $0 }
        XCTAssertFalse(SlotViewCache.keeps("agents.sidebar"))
        cache.keep(slots[0])
        XCTAssertEqual(cache.cost(slots[0], bytes: 60), [])
        cache.keep(slots[1])
        XCTAssertEqual(cache.cost(slots[1], bytes: 30), [])
        cache.fresh(slots[1])
        cache.keep(slots[2])

        XCTAssertEqual(cache.cost(slots[2], bytes: 60), [slots[0]])
        XCTAssertEqual(cache.slots, [slots[2]])
    }

    func testLoadingShowsNothingThenASpinnerThatStaysAndAFastLoadShowsNoSpinner() {
        var slow = LoadingPhase(ready: false, at: 10)
        XCTAssertEqual(slow.update(ready: false, at: 10.1), 10.2)
        XCTAssertEqual(slow.show, .blank)
        XCTAssertNil(slow.update(ready: false, at: 10.2))
        XCTAssertEqual(slow.show, .spinner)
        XCTAssertEqual(slow.update(ready: true, at: 10.25), 10.5)
        XCTAssertEqual(slow.show, .spinner)
        XCTAssertNil(slow.update(ready: true, at: 10.5))
        XCTAssertEqual(slow.show, .content)

        var fast = LoadingPhase(ready: false, at: 20)
        XCTAssertNil(fast.update(ready: true, at: 20.15))
        XCTAssertEqual(fast.show, .content)
        XCTAssertEqual(fast.update(ready: false, at: 21), 21.2)
        XCTAssertEqual(fast.show, .blank)
    }
}
