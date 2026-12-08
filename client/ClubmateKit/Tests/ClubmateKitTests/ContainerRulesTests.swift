import CoreGraphics
import Foundation
import XCTest

import ClubmateKit
import ClubmateProtocol

final class ContainerRulesTests: XCTestCase {
    private let a = ActivityID.session("a")
    private let b = ActivityID.session("b")
    private let c = ActivityID.session("c")
    private let d = ActivityID.session("d")
    private let nvim = ActivityID.nvim(root: "/r")
    private let wiki = "wiki:page/x"
    private let terminal = ActivityID.terminal("t1")
    private let area = CGRect(x: 0, y: 0, width: 1000, height: 600)

    private func tab(_ activities: String?...) -> Container {
        var container = Container()
        for (index, activity) in activities.enumerated() {
            if index > 0 { container = ContainerRules.split(container, .right).0 }
            if let activity { container = ContainerRules.fill(container, activity: activity, in: container.active.keys!).0 }
        }
        return container
    }

    private func part(of activity: String, in container: Container) -> PartID {
        container.active.holder(of: activity)!.id
    }

    private func shown(_ container: Container) -> [String?] {
        container.active.parts.map(\.activity)
    }

    func testOldWindowPadGoesToTheFrontTab() throws {
        let tabs = [Tab(id: "t1", layout: PartLayout(root: .part(Part(id: "p1")), keys: "p1")), Tab(id: "t2", layout: PartLayout(root: .part(Part(id: "p2")), keys: "p2"))]
        let pad = PartLayout(root: .part(Part(id: "p3", activity: wiki)), keys: "p3")
        let old = try JSONEncoder().encode(["tabs": AnyEncodable(tabs), "front": AnyEncodable(1), "pad": AnyEncodable(pad), "padShown": AnyEncodable(true)])

        let container = try JSONDecoder().decode(Container.self, from: old)

        XCTAssertEqual(container.front, 1)
        XCTAssertTrue(container.padShown)
        XCTAssertEqual(shown(container), [wiki])
        XCTAssertFalse(container.tabs[0].padShown)
    }

    func testContainerRoundTrip() throws {
        var container = tab(a, nvim)
        container = ContainerRules.zoom(container).0
        container = ContainerRules.newTab(container).0
        container = ContainerRules.togglePad(container).0
        container.lastNvim = "/r"

        let decoded = try JSONDecoder().decode(Container.self, from: JSONEncoder().encode(container))

        XCTAssertEqual(decoded, container)
    }

    func testDefaultContainerHasOneEmptyTab() {
        let container = Container()

        XCTAssertEqual(container.tabs.count, 1)
        XCTAssertEqual(container.active.parts.map(\.activity), [nil])
        XCTAssertEqual(container.active.keys, container.active.parts[0].id)
        XCTAssertFalse(container.padShown)
        XCTAssertNil(container.pad.root)
    }

    func testSplitCutsThePartWithTheKeys() {
        let start = Container()
        let first = start.active.keys!
        let (right, note) = ContainerRules.split(start, .right)
        let second = right.active.keys!
        let (down, _) = ContainerRules.split(right, .down)
        let third = down.active.keys!

        XCTAssertNil(note)
        XCTAssertNotEqual(first, second)
        XCTAssertEqual(
            down.active.root,
            .split(axis: .right, ratio: 0.5, first: .part(Part(id: first)), second: .split(axis: .down, ratio: 0.5, first: .part(Part(id: second)), second: .part(Part(id: third))))
        )
    }

    func testSplitAtFourPartsIsRefused() {
        let full = tab(a, b, c, d)

        let (next, note) = ContainerRules.split(full, .down)

        XCTAssertEqual(note, .partLimit)
        XCTAssertEqual(next, full)
        XCTAssertEqual(note?.text, "4 parts is the limit · ⌘W closes one")
    }

    func testCloseLastPartLeavesEmptyTab() {
        let one = tab(a)

        let (closed, _) = ContainerRules.closePart(one)

        XCTAssertEqual(shown(closed), [nil])
        XCTAssertEqual(closed.tabs.count, 1)
        XCTAssertEqual(ContainerRules.closePart(closed).0, closed)
    }

    func testClosePartGivesRoomAndKeysToTheSibling() {
        var container = tab(a, b, c)
        container = ContainerRules.focus(container, part: part(of: b, in: container)).0

        let (closed, _) = ContainerRules.closePart(container)

        XCTAssertEqual(shown(closed), [a, c])
        XCTAssertEqual(closed.active.keys, part(of: c, in: closed))
    }

    func testNewTabIsEmptyAndInFront() {
        let (next, note) = ContainerRules.newTab(tab(a))

        XCTAssertNil(note)
        XCTAssertEqual(next.tabs.count, 2)
        XCTAssertEqual(next.front, 1)
        XCTAssertEqual(shown(next), [nil])
    }

    func testTenthTabRefused() {
        var container = Container()
        for _ in 1..<9 { container = ContainerRules.newTab(container).0 }

        let (next, note) = ContainerRules.newTab(container)

        XCTAssertEqual(container.tabs.count, 9)
        XCTAssertEqual(note, .tabLimit)
        XCTAssertEqual(next, container)
        XCTAssertEqual(note?.text, "9 tabs is the limit")
    }

    func testCloseOnlyTabLeavesEmptyTab() {
        let (closed, _) = ContainerRules.closeTab(tab(a), index: 0)

        XCTAssertEqual(closed.tabs.count, 1)
        XCTAssertEqual(shown(closed), [nil])
    }

    func testCloseFirstTabGoesToNewFirst() {
        var container = Container()
        container = ContainerRules.newTab(container).0
        container = ContainerRules.newTab(container).0
        container = ContainerRules.goToTab(container, 0).0
        let second = container.tabs[1].id

        let (closed, _) = ContainerRules.closeTab(container, index: 0)

        XCTAssertEqual(closed.front, 0)
        XCTAssertEqual(closed.tabs[closed.front].id, second)
    }

    func testCloseTabGoesToTheOneAtItsLeftAndKeepsAnotherFront() {
        var container = Container()
        container = ContainerRules.newTab(container).0
        container = ContainerRules.newTab(container).0
        let ids = container.tabs.map(\.id)

        let closedFront = ContainerRules.closeTab(container, index: 2).0
        let closedOther = ContainerRules.closeTab(container, index: 0).0

        XCTAssertEqual(closedFront.tabs[closedFront.front].id, ids[1])
        XCTAssertEqual(closedOther.tabs[closedOther.front].id, ids[2])
    }

    func testStepTabWraps() {
        var container = Container()
        container = ContainerRules.newTab(container).0
        container = ContainerRules.newTab(container).0

        XCTAssertEqual(ContainerRules.stepTab(container, by: 1).0.front, 0)
        XCTAssertEqual(ContainerRules.stepTab(ContainerRules.goToTab(container, 0).0, by: -1).0.front, 2)
    }

    func testDigitKeysGoToTabsAndNineToTheLast() {
        XCTAssertEqual((1...9).map { ContainerRules.tabIndex(key: $0, count: 3) }, [0, 1, 2, nil, nil, nil, nil, nil, 2])
        XCTAssertEqual((0..<3).map { ContainerRules.tabKey(index: $0, count: 3) }, [1, 2, 3])
        XCTAssertEqual(ContainerRules.tabKey(index: 8, count: 9), 9)
        XCTAssertEqual(ContainerRules.tabIndex(key: 9, count: 0), nil)
    }

    func testEachTabKeepsItsOwnPad() {
        let first = ContainerRules.togglePad(tab(a)).0
        let padded = ContainerRules.fill(first, activity: wiki, in: first.active.keys!).0
        let second = ContainerRules.newTab(padded).0
        let back = ContainerRules.goToTab(second, 0).0

        XCTAssertFalse(second.padShown)
        XCTAssertNil(second.pad.root)
        XCTAssertTrue(back.padShown)
        XCTAssertEqual(shown(back), [wiki])
        XCTAssertTrue(ContainerRules.goToTab(back, 0).0.padShown)
        XCTAssertEqual(ContainerRules.views(of: second).behind, [a, wiki])
    }

    func testSessionClickKeepsNvimOfPair() {
        let pair = tab(a, nvim)

        let (next, _) = ContainerRules.click(pair, activity: b, kind: .session)

        XCTAssertEqual(shown(next), [b, nvim])
        XCTAssertEqual(next.active.keys, next.active.parts[0].id)
    }

    func testSessionClickFillsAnEmptyOrSessionKeysPart() {
        XCTAssertEqual(shown(ContainerRules.click(Container(), activity: a, kind: .session).0), [a])
        XCTAssertEqual(shown(ContainerRules.click(tab(a), activity: b, kind: .session).0), [b])
    }

    func testSessionClickReplacesItsAskPageInThePartWithTheKeys() {
        let ask = "agents:page/ask:a/r1"
        let pair = tab(ask, b)
        let focused = ContainerRules.focus(pair, part: part(of: ask, in: pair)).0

        XCTAssertEqual(shown(ContainerRules.click(focused, activity: a, kind: .session).0), [a, b])
    }

    func testPageClickReplacesThePartWithTheKeys() {
        let pair = tab(a, nvim)
        let focused = ContainerRules.focus(pair, part: part(of: a, in: pair)).0

        XCTAssertEqual(shown(ContainerRules.click(focused, activity: wiki, kind: .page).0), [wiki, nvim])
    }

    func testClickOnShownActivityMovesKeysOnly() {
        let pair = tab(a, nvim)

        let (next, note) = ContainerRules.click(pair, activity: a, kind: .session)

        XCTAssertNil(note)
        XCTAssertEqual(shown(next), [a, nvim])
        XCTAssertEqual(next.active.keys, part(of: a, in: next))
    }

    func testDropOfShownActivityIsRefusedKeysStay() {
        let pair = tab(a, nvim)
        let target = part(of: nvim, in: pair)

        let result = ContainerRules.drop(pair, activity: a, on: target)

        XCTAssertEqual(result, .failure(.alreadyInTab(part(of: a, in: pair))))
        XCTAssertEqual(pair.active.keys, target)
    }

    func testDropReplacesAndGivesTheKeys() throws {
        var pair = tab(a, nvim)
        pair = ContainerRules.focus(pair, part: part(of: a, in: pair)).0

        let next = try ContainerRules.drop(pair, activity: wiki, on: part(of: nvim, in: pair)).get()

        XCTAssertEqual(shown(next), [a, wiki])
        XCTAssertEqual(next.active.keys, part(of: wiki, in: next))
    }

    func testADropOnThePadMovesTheThingOffTheTab() throws {
        var container = ContainerRules.togglePad(tab(a)).0
        let target = container.active.keys!

        container = try ContainerRules.drop(container, activity: a, on: target).get()

        XCTAssertEqual(shown(container), [a])
        XCTAssertEqual(container.tabs[0].layout.parts.map(\.activity), [nil])
        XCTAssertEqual(ContainerRules.drop(container, activity: a, on: target), .failure(.alreadyInTab(target)))
    }

    func testOpenNvimShownGivesItTheKeys() {
        let pair = tab(nvim, a)

        let (next, _) = ContainerRules.openNvim(pair, root: "/r")

        XCTAssertEqual(shown(next), [nvim, a])
        XCTAssertEqual(next.active.keys, part(of: nvim, in: next))
    }

    func testOpenNvimSplitsRightOfThePartWithTheKeys() {
        let (next, _) = ContainerRules.openNvim(tab(a), root: "/r")

        XCTAssertEqual(shown(next), [a, nvim])
        XCTAssertEqual(next.active.keys, part(of: nvim, in: next))
        guard case .split(let axis, _, _, _) = next.active.root else { return XCTFail("no split") }
        XCTAssertEqual(axis, .right)
    }

    func testAtFourPartsAnotherKindIsRefusedAndLikeTurnsOverLike() {
        var full = tab(a, b, c, d)
        full = ContainerRules.focus(full, part: part(of: a, in: full)).0

        let (next, note) = ContainerRules.openNvim(full, root: "/r")
        let (page, none) = ContainerRules.click(full, activity: wiki, kind: .page)

        XCTAssertEqual(note, .partLimit)
        XCTAssertEqual(next, full)
        XCTAssertNil(none)
        XCTAssertEqual(shown(page), [wiki, b, c, d])
    }

    func testClickNeverReplacesAnotherKind() {
        let alone = tab(nvim)

        let (session, _) = ContainerRules.click(alone, activity: a, kind: .session)
        let (shell, _) = ContainerRules.click(session, activity: terminal, kind: .terminal)

        XCTAssertEqual(shown(session), [nvim, a])
        XCTAssertEqual(shown(shell), [nvim, a, terminal])
        guard case .split(.right, _, _, .split(.down, _, _, _)) = shell.active.root else { return XCTFail("terminal not below") }
    }

    func testClickTurnsOverThePartOfItsKindThatHadTheKeysLast() {
        var trio = tab(a, b, nvim)
        trio = ContainerRules.focus(trio, part: part(of: b, in: trio)).0
        trio = ContainerRules.focus(trio, part: part(of: nvim, in: trio)).0

        let (next, _) = ContainerRules.click(trio, activity: c, kind: .session)

        XCTAssertEqual(shown(next), [a, c, nvim])
    }

    func testAThingOnTheHiddenPadBringsThePadInFront() {
        var container = ContainerRules.togglePad(tab(a)).0
        container = ContainerRules.fill(container, activity: nvim, in: container.active.keys!).0
        container = ContainerRules.togglePad(container).0

        let (next, _) = ContainerRules.openNvim(container, root: "/r")

        XCTAssertTrue(next.padShown)
        XCTAssertEqual(next.active.keysPart?.activity, nvim)
        XCTAssertEqual(next.tabs[0].layout.activities, [a])
    }

    func testASessionOverAPadWithNoReadingPartGoesToTheTabUnderIt() {
        let other = ActivityID.nvim(root: "/o")
        var container = ContainerRules.togglePad(tab(other)).0
        container = ContainerRules.fill(container, activity: nvim, in: container.active.keys!).0

        let (next, _) = ContainerRules.click(container, activity: a, kind: .session)
        let (turned, _) = ContainerRules.click(ContainerRules.togglePad(next).0, activity: b, kind: .session)

        XCTAssertFalse(next.padShown)
        XCTAssertEqual(shown(next), [other, a])
        XCTAssertEqual(next.pad.activities, [nvim])
        XCTAssertFalse(turned.padShown)
        XCTAssertEqual(shown(turned), [other, b])
    }

    func testNewSessionOpensOneNewTabUnlessTheFrontTabIsEmpty() throws {
        let (same, inEmpty) = try ContainerRules.newSessionTarget(Container()).get()
        let once = ContainerRules.showNew(tab(a), activity: b).0
        let filled = ContainerRules.showNew(once, activity: b).0

        XCTAssertEqual(same.tabs.count, 1)
        XCTAssertEqual(inEmpty, same.active.keys)
        XCTAssertEqual(filled.tabs.count, 2)
        XCTAssertEqual(filled.front, 1)
        XCTAssertEqual(shown(filled), [b])
        XCTAssertEqual(filled.tabs[0].layout.activities, [a])
    }

    func testNewSessionAtTabLimitUsesTheOrderInTheFrontTab() {
        var full = tab(a, b, c, d)
        full = ContainerRules.focus(full, part: part(of: a, in: full)).0
        while full.tabs.count < ContainerRules.tabLimit { full = ContainerRules.newTab(full).0 }
        full = ContainerRules.goToTab(full, 0).0
        var tools = tab(nvim, terminal)
        while tools.tabs.count < ContainerRules.tabLimit { tools = ContainerRules.newTab(tools).0 }
        tools = ContainerRules.goToTab(tools, 0).0
        tools = ContainerRules.split(ContainerRules.split(tools, .down).0, .down).0
        tools = ContainerRules.fill(tools, activity: ActivityID.terminal("t2"), in: tools.active.keys!).0
        tools = ContainerRules.fill(tools, activity: ActivityID.terminal("t3"), in: tools.active.parts.first { $0.activity == nil }!.id).0

        let (next, _) = ContainerRules.showNew(full, activity: ActivityID.session("e"))
        let (refused, note) = ContainerRules.showNew(tools, activity: ActivityID.session("e"))

        XCTAssertEqual(next.tabs.count, ContainerRules.tabLimit)
        XCTAssertEqual(shown(next), [ActivityID.session("e"), b, c, d])
        XCTAssertEqual(note, .partLimit)
        XCTAssertEqual(refused, tools)
    }

    func testLeftSessionsAreTheClosedTabsSessionsNoOtherTabHolds() {
        var container = tab(a, b, nvim)
        container = ContainerRules.newTab(container).0
        container = ContainerRules.fill(container, activity: b, in: container.active.keys!).0

        XCTAssertEqual(ContainerRules.leftSessions(container, closing: 0), ["a"])
    }

    func testTerminalTargetSplitsDownAndHidesOnTheSecondPress() {
        let start = tab(a)

        let (split, move) = ContainerRules.terminalTarget(start, root: "/r", terminals: [], new: false)
        guard case .fill(let target) = move else { return XCTFail("no fill") }
        let filled = ContainerRules.fill(split, activity: terminal, in: target).0
        let (hidden, again) = ContainerRules.terminalTarget(filled, root: "/r", terminals: [terminal], new: false)
        let (more, extra) = ContainerRules.terminalTarget(filled, root: "/r", terminals: [terminal], new: true)

        guard case .split(let axis, _, _, _) = split.active.root else { return XCTFail("no split") }
        XCTAssertEqual(axis, .down)
        XCTAssertEqual(shown(filled), [a, terminal])
        XCTAssertEqual(again, .hidden)
        XCTAssertEqual(shown(hidden), [a])
        guard case .fill = extra else { return XCTFail("new terminal does not fill") }
        XCTAssertEqual(more.active.parts.count, 3)
        let four = ContainerRules.split(more, .right).0
        XCTAssertEqual(ContainerRules.terminalTarget(four, root: "/r", terminals: [terminal], new: true).1, .refused(.partLimit))
    }

    func testTerminalKeyOnAPadTerminalHidesThePad() {
        var container = ContainerRules.togglePad(tab(a)).0
        container = ContainerRules.fill(container, activity: terminal, in: container.active.keys!).0
        container = ContainerRules.togglePad(container).0

        let (shownPad, move) = ContainerRules.terminalTarget(container, root: "/r", terminals: [terminal], new: false)
        let (hidden, again) = ContainerRules.terminalTarget(shownPad, root: "/r", terminals: [terminal], new: false)

        XCTAssertEqual(move, .shown(shownPad.active.keys!))
        XCTAssertTrue(shownPad.padShown)
        XCTAssertEqual(again, .hidden)
        XCTAssertFalse(hidden.padShown)
        XCTAssertEqual(hidden.pad.activities, [terminal])
    }

    func testTerminalTargetGivesKeysToAShownTerminal() {
        let pair = tab(terminal, a)

        let (next, move) = ContainerRules.terminalTarget(pair, root: "/r", terminals: [terminal], new: false)

        XCTAssertEqual(move, .shown(part(of: terminal, in: pair)))
        XCTAssertEqual(next.active.keys, part(of: terminal, in: next))
    }

    func testTerminalTargetWithoutAWorktreeIsRefused() {
        let start = tab(a)

        let (next, move) = ContainerRules.terminalTarget(start, root: nil, terminals: [], new: false)

        XCTAssertEqual(move, .refused(.noWorktree))
        XCTAssertEqual(next, start)
    }

    func testZoomToggles() {
        let pair = tab(a, b)
        let zoomed = ContainerRules.zoom(pair).0

        XCTAssertEqual(zoomed.active.zoom, pair.active.keys)
        XCTAssertNil(ContainerRules.zoom(zoomed).0.active.zoom)
        XCTAssertEqual(ContainerRules.zoom(tab(a)).0, tab(a))
    }

    func testZoomEndsOnSplitClickDropWalk() throws {
        let zoomed = ContainerRules.zoom(tab(a, b)).0
        let other = part(of: a, in: zoomed)

        XCTAssertNil(ContainerRules.split(zoomed, .down).0.active.zoom)
        XCTAssertNil(ContainerRules.click(zoomed, activity: wiki, kind: .page).0.active.zoom)
        XCTAssertNil(try ContainerRules.drop(zoomed, activity: wiki, on: other).get().active.zoom)
        XCTAssertNil(ContainerRules.walk(zoomed, .left, frames: zoomed.active.frames(in: area)).0.active.zoom)
    }

    func testTogglePadShowsAnEmptyPadAndKeepsItsContent() {
        let shownPad = ContainerRules.togglePad(tab(a)).0
        let filled = ContainerRules.fill(shownPad, activity: wiki, in: shownPad.active.keys!).0

        let again = ContainerRules.togglePad(ContainerRules.togglePad(filled).0).0

        XCTAssertEqual(shown(shownPad), [nil])
        XCTAssertTrue(again.padShown)
        XCTAssertEqual(shown(again), [wiki])
    }

    func testHidePadGivesKeysBack() {
        var container = tab(a, nvim)
        let keys = container.active.keys
        container = ContainerRules.togglePad(container).0
        container = ContainerRules.fill(container, activity: wiki, in: container.active.keys!).0

        let hidden = ContainerRules.togglePad(container).0

        XCTAssertEqual(hidden.active.keys, keys)
    }

    func testPadPartContextIsTabUnderPad() {
        var container = tab(a, nvim)
        container = ContainerRules.focus(container, part: part(of: a, in: container)).0
        container = ContainerRules.togglePad(container).0
        container = ContainerRules.fill(container, activity: wiki, in: container.active.keys!).0

        let context = ContainerRules.suggestContext(container)

        XCTAssertEqual(context.keys, a)
        XCTAssertEqual(Set(context.activities), [a, nvim, wiki])
    }

    func testNewEmptyPartTakesTheContextOfItsTab() {
        let container = ContainerRules.split(tab(a), .right).0

        let context = ContainerRules.suggestContext(container)

        XCTAssertEqual(context.keys, a)
        XCTAssertEqual(context.activities, [a])
    }

    func testEmptyTabContextLeavesOutNothing() {
        var container = tab(a)
        container = ContainerRules.newTab(container).0

        let context = ContainerRules.suggestContext(container)

        XCTAssertNil(context.keys)
        XCTAssertEqual(context.activities, [])
    }

    func testActivityGoneEmptiesPart() {
        var container = tab(a, nvim)
        container = ContainerRules.togglePad(container).0
        container = ContainerRules.fill(container, activity: a, in: container.active.keys!).0
        container = ContainerRules.noteKeys(container, activity: nvim).0

        let (next, _) = ContainerRules.activityGone(container, a)
        let (after, _) = ContainerRules.activityGone(next, nvim)

        XCTAssertEqual(shown(next), [nil])
        XCTAssertEqual(shown(ContainerRules.togglePad(next).0), [nil, nvim])
        XCTAssertEqual(next.active.keys, container.active.keys)
        XCTAssertFalse(next.recent.contains(a))
        XCTAssertEqual(container.lastNvim, "/r")
        XCTAssertNil(after.lastNvim)
    }

    func testWalkGoesByGeometry() {
        var container = tab(a, b)
        container = ContainerRules.split(container, .down).0
        let frames = container.active.frames(in: area)
        let left = part(of: a, in: container)
        let top = part(of: b, in: container)
        let bottom = container.active.keys!

        XCTAssertEqual(ContainerRules.walk(container, .up, frames: frames).1, .part(top))
        XCTAssertEqual(ContainerRules.walk(container, .left, frames: frames).1, .part(left))
        XCTAssertEqual(ContainerRules.walk(container, .down, frames: frames).1, .part(bottom))
        let atLeft = ContainerRules.focus(container, part: left).0
        XCTAssertEqual(ContainerRules.walk(atLeft, .right, frames: frames).1, .part(top))
    }

    func testWalkLeftFromLeftmostGoesToSidebar() {
        var container = tab(a, b)
        container = ContainerRules.focus(container, part: part(of: a, in: container)).0
        let frames = container.active.frames(in: area)

        let (next, place) = ContainerRules.walk(container, .left, frames: frames)

        XCTAssertEqual(place, .sidebar)
        XCTAssertEqual(next.active.keys, container.active.keys)
        XCTAssertEqual(ContainerRules.walk(next, .right, frames: frames, from: .sidebar).1, .part(container.active.keys!))
    }

    func testResizeClampsToPartMinimum() {
        let pair = tab(a, b)

        func ratio(_ wanted: Double) -> Double {
            guard case .split(_, let ratio, _, _) = ContainerRules.resize(pair, divider: 0, ratio: wanted, in: area.size).0.active.root else { return -1 }
            return ratio
        }

        XCTAssertEqual(ratio(0.05), 0.24, accuracy: 0.0001)
        XCTAssertEqual(ratio(0.99), 0.76, accuracy: 0.0001)
        XCTAssertEqual(ratio(0.6), 0.6, accuracy: 0.0001)
    }

    func testNarrowStepWalksPartsInOrder() {
        let trio = tab(a, b, c)

        let back = ContainerRules.narrowStep(trio, by: -1).0

        XCTAssertEqual(back.active.keys, part(of: b, in: back))
        XCTAssertEqual(ContainerRules.narrowStep(ContainerRules.narrowStep(back, by: -1).0, by: -1).0.active.keys, part(of: a, in: back))
    }

    func testNoteKeysKeepsTwentyRecentAndLastNvim() {
        var container = Container()
        for index in 0..<25 { container = ContainerRules.noteKeys(container, activity: ActivityID.session("s\(index)")).0 }
        container = ContainerRules.noteKeys(container, activity: nvim).0
        container = ContainerRules.noteKeys(container, activity: ActivityID.session("s20")).0

        XCTAssertEqual(container.recent.count, 20)
        XCTAssertEqual(container.recent.prefix(2), [ActivityID.session("s20"), nvim])
        XCTAssertEqual(container.lastNvim, "/r")
    }

    func testSuccessorReplacesEveryViewAndRecent() {
        var container = tab(a, wiki)
        container = ContainerRules.newTab(container).0
        container = ContainerRules.togglePad(container).0
        container = ContainerRules.fill(container, activity: a, in: container.active.keys!).0
        container.recent = [a, wiki]

        let (next, _) = ContainerRules.successor(container, old: "a", new: "b")

        XCTAssertEqual(next.recent, [b, wiki])
        XCTAssertEqual(shown(next), [b])
        XCTAssertEqual(next.tabs[0].layout.parts.map(\.activity), [b, wiki])
        XCTAssertEqual(next.active.keys, container.active.keys)
    }

    func testMoveTabKeepsFront() {
        var container = Container()
        container = ContainerRules.newTab(container).0
        container = ContainerRules.newTab(container).0
        container = ContainerRules.goToTab(container, 1).0
        let ids = container.tabs.map(\.id)

        let (next, _) = ContainerRules.moveTab(container, from: 0, to: 2)

        XCTAssertEqual(next.tabs.map(\.id), [ids[1], ids[2], ids[0]])
        XCTAssertEqual(next.tabs[next.front].id, ids[1])
    }

    func testMovePartSwapTradesPlacesAndKeysFollow() {
        let container = ContainerRules.zoom(tab(a, b, nvim)).0

        let (next, note) = ContainerRules.movePart(container, part(of: a, in: container), to: .swap(part(of: nvim, in: container)))

        XCTAssertNil(note)
        XCTAssertEqual(shown(next), [nvim, b, a])
        XCTAssertEqual(next.active.keysPart?.activity, a)
        XCTAssertEqual(next.active.zoom, next.active.keys)
    }

    func testMovePartToAnEdgeSplitsTheTargetThere() throws {
        let container = tab(a, b, c)
        let moved = part(of: c, in: container)

        let (next, _) = ContainerRules.movePart(container, moved, to: .edge(part(of: a, in: container), .up))

        let frames = next.active.frames(in: area)
        let top = try XCTUnwrap(frames[moved])
        let below = try XCTUnwrap(frames[part(of: a, in: next)])
        XCTAssertEqual(next.active.parts.count, 3)
        XCTAssertEqual(top.maxY, below.minY)
        XCTAssertEqual(top.minX, below.minX)
        XCTAssertEqual(next.active.keys, moved)
    }

    func testMovePartToAnotherTabLeavesHereAndSplitsThere() {
        var container = ContainerRules.newTab(tab(a)).0
        container = ContainerRules.fill(container, activity: b, in: container.active.keys!).0
        container = ContainerRules.split(container, .right).0
        container = ContainerRules.fill(container, activity: c, in: container.active.keys!).0
        container = ContainerRules.zoom(container).0

        let (next, note) = ContainerRules.movePart(container, part(of: c, in: container), to: .tab(0))

        XCTAssertNil(note)
        XCTAssertEqual(next.front, 0)
        XCTAssertEqual(shown(next), [a, c])
        XCTAssertEqual(next.active.keysPart?.activity, c)
        XCTAssertEqual(next.tabs[1].layout.parts.map(\.activity), [b])
        XCTAssertNil(next.tabs[1].layout.zoom)
    }

    func testMoveOnlyPartToNewTabLeavesAnEmptyPartWithAnotherID() {
        let container = tab(a)

        let (next, note) = ContainerRules.movePart(container, part(of: a, in: container), to: .newTab)

        XCTAssertNil(note)
        XCTAssertEqual(next.front, 1)
        XCTAssertEqual(shown(next), [a])
        XCTAssertEqual(next.tabs[0].layout.parts.map(\.activity), [nil])
        XCTAssertNotEqual(next.tabs[0].layout.parts[0].id, next.active.parts[0].id)
    }

    func testMovePartToThePadAndBack() {
        let container = tab(a, b)

        let (onPad, _) = ContainerRules.movePart(container, part(of: b, in: container), to: .pad)
        let (back, _) = ContainerRules.movePart(onPad, part(of: b, in: onPad), to: .tab(0))

        XCTAssertTrue(onPad.padShown)
        XCTAssertEqual(shown(onPad), [b])
        XCTAssertEqual(onPad.tabs[0].layout.parts.map(\.activity), [a])
        XCTAssertFalse(back.padShown)
        XCTAssertEqual(shown(back), [a, b])
        XCTAssertEqual(back.pad.parts.map(\.activity), [nil])
    }

    func testDropZoneIsTheNearestEdgeBandElseSwap() {
        let size = CGSize(width: 1000, height: 160)

        XCTAssertEqual(ContainerRules.dropZone(at: CGPoint(x: 500, y: 80), in: size, on: "p1"), .swap("p1"))
        XCTAssertEqual(ContainerRules.dropZone(at: CGPoint(x: 100, y: 20), in: size, on: "p1"), .edge("p1", .up))
        XCTAssertEqual(ContainerRules.dropZone(at: CGPoint(x: 845, y: 80), in: size, on: "p1"), .edge("p1", .right))
        XCTAssertEqual(ContainerRules.dropZone(at: CGPoint(x: 835, y: 80), in: size, on: "p1"), .swap("p1"))
    }

    func testMoveToThePocketOfAnotherTabShowsItsPad() {
        let container = ContainerRules.newTab(tab(a, b)).0
        let back = ContainerRules.goToTab(container, 0).0

        let (next, note) = ContainerRules.movePart(back, part(of: b, in: back), to: .padOf(1))

        XCTAssertNil(note)
        XCTAssertEqual(next.front, 1)
        XCTAssertTrue(next.padShown)
        XCTAssertEqual(shown(next), [b])
        XCTAssertEqual(next.tabs[0].layout.activities, [a])
    }

    func testMovePartRefusals() {
        var full = ContainerRules.newTab(tab(a, b, c, d)).0
        full = ContainerRules.fill(full, activity: a, in: full.active.keys!).0
        full = ContainerRules.split(full, .right).0
        full = ContainerRules.fill(full, activity: nvim, in: full.active.keys!).0
        var many = tab(wiki)
        for _ in 1..<9 { many = ContainerRules.newTab(many).0 }
        many = ContainerRules.goToTab(many, 0).0

        let shownThere = ContainerRules.movePart(full, part(of: a, in: full), to: .tab(0))
        let fourParts = ContainerRules.movePart(full, part(of: nvim, in: full), to: .tab(0))
        let nineTabs = ContainerRules.movePart(many, part(of: wiki, in: many), to: .newTab)
        var padded = ContainerRules.newTab(tab(a, b)).0
        padded = ContainerRules.togglePad(padded).0
        padded = ContainerRules.fill(padded, activity: b, in: padded.active.keys!).0
        padded = ContainerRules.goToTab(ContainerRules.togglePad(padded).0, 0).0
        let onTheirPad = ContainerRules.movePart(padded, part(of: b, in: padded), to: .tab(1))

        XCTAssertEqual(shownThere.1, .alreadyInThatTab)
        XCTAssertEqual(shownThere.0, full)
        XCTAssertEqual(fourParts.1, .tabFull)
        XCTAssertEqual(nineTabs.1, .tabLimit)
        XCTAssertEqual(onTheirPad.1, .alreadyInThatTab)
    }

    func testCloseNamesWhatKeepsRunningAndTheEmptyPadHides() {
        let pair = tab(a, nvim)
        let shell = tab(a, terminal)
        let pad = ContainerRules.togglePad(tab(a)).0

        let runs: (String) -> Bool = { _ in true }

        XCTAssertEqual(ContainerRules.closePart(pair, running: runs).1, .nvimRuns)
        XCTAssertEqual(ContainerRules.closePart(pair, running: runs).1?.text, "nvim keeps running · ⌘K Quit nvim")
        XCTAssertNil(ContainerRules.closePart(pair).1)
        XCTAssertEqual(ContainerRules.closePart(shell, running: runs).1, .terminalRuns)
        XCTAssertNil(ContainerRules.closePart(ContainerRules.focus(pair, part: part(of: a, in: pair)).0, running: runs).1)
        XCTAssertFalse(ContainerRules.closePart(pad).0.padShown)
        XCTAssertEqual(shown(ContainerRules.closePart(pad).0), [a])
    }

    func testEndedClosesItsPartInFrontAndEmptiesItElsewhere() {
        var container = tab(a, nvim)
        container = ContainerRules.newTab(container).0
        container = ContainerRules.fill(container, activity: nvim, in: container.active.keys!).0
        container = ContainerRules.goToTab(container, 0).0

        let (next, _) = ContainerRules.ended(container, nvim)

        XCTAssertEqual(shown(next), [a])
        XCTAssertEqual(next.active.keysPart?.activity, a)
        XCTAssertEqual(next.tabs[1].layout.parts.map(\.activity), [nil])
    }

    func testAClickOnTheBodyShowsThePartsAndOnThePocketThePad() {
        var container = ContainerRules.togglePad(tab(a)).0
        container = ContainerRules.fill(container, activity: wiki, in: container.active.keys!).0
        container = ContainerRules.newTab(container).0

        let body = ContainerRules.pickTab(container, 0, pad: false).0
        let pocket = ContainerRules.pickTab(container, 0, pad: true).0
        let key = ContainerRules.goToTab(container, 0).0

        XCTAssertFalse(body.padShown)
        XCTAssertEqual(shown(body), [a])
        XCTAssertTrue(pocket.padShown)
        XCTAssertTrue(key.padShown)
        XCTAssertFalse(ContainerRules.pickTab(pocket, 0, pad: true).0.padShown)
    }

    func testAStoredPadThatRepeatsItsTabLoadsEmpty() throws {
        let tabs = [Tab(id: "t1", layout: PartLayout(root: .part(Part(id: "p1", activity: nvim)), keys: "p1"), pad: PartLayout(root: .part(Part(id: "p2", activity: nvim)), keys: "p2"))]

        let container = try JSONDecoder().decode(Container.self, from: JSONEncoder().encode(["tabs": tabs]))

        XCTAssertEqual(container.tabs[0].layout.activities, [nvim])
        XCTAssertEqual(container.tabs[0].pad.parts.map(\.activity), [nil])
    }

    func testViewsListFrontBehindAndKeys() {
        var container = tab(a, nvim)
        container = ContainerRules.newTab(container).0
        container = ContainerRules.fill(container, activity: b, in: container.active.keys!).0
        container = ContainerRules.togglePad(container).0
        container = ContainerRules.fill(container, activity: wiki, in: container.active.keys!).0

        let padFront = ContainerRules.views(of: container)
        let tabFront = ContainerRules.views(of: ContainerRules.togglePad(container).0)

        XCTAssertEqual(padFront.front, [wiki])
        XCTAssertEqual(padFront.behind, [a, nvim, b])
        XCTAssertEqual(padFront.keys, wiki)
        XCTAssertEqual(tabFront.front, [b])
        XCTAssertEqual(tabFront.behind, [a, nvim, wiki])
        XCTAssertEqual(tabFront.keys, b)
    }
}

private struct AnyEncodable: Encodable {
    let value: any Encodable

    init(_ value: any Encodable) {
        self.value = value
    }

    func encode(to encoder: any Encoder) throws {
        try value.encode(to: encoder)
    }
}

final class ChipTilesTests: XCTestCase {
    func testAThingThatNeedsYouIsNeverBehindTheCount() {
        let items = ["a", "b", "c", "late"]

        XCTAssertEqual(ChipTiles.pick(items, limit: 2) { $0 == "late" }.tiles, ["a", "late"])
        XCTAssertEqual(ChipTiles.pick(items, limit: 2) { $0 == "late" }.more, 2)
        XCTAssertEqual(ChipTiles.pick(items, limit: 1, lead: 2) { $0 == "late" }.tiles, ["late"])
        XCTAssertEqual(ChipTiles.pick(items, limit: 1, lead: 2) { _ in false }.tiles, ["c"])
        XCTAssertEqual(ChipTiles.pick(items, limit: 4) { _ in false }.more, 0)
    }
}
