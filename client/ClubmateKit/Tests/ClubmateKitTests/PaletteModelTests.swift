import Foundation
import XCTest

@testable import ClubmateKit

@MainActor
final class PaletteModelTests: XCTestCase {
    private let all = Set(PaletteKind.allCases)

    private func groups() -> (Source, PaletteNames) {
        let source = Source()
        return (source, PaletteNames { try await source.load($0) })
    }

    func testLateRowsGoBelowAndLeaveTheSelection() async throws {
        for order in [[PaletteKind.wiki, .doc], [.doc, .wiki]] {
            let (source, names) = groups()
            let model = PaletteModel(names: names, context: context())
            await source.answer(.session, (1...3).map { thing(.session, "\($0)", "Land review \($0)") })
            await source.answer(.task, [thing(.task, "19", "Parser: land it", number: 19)])
            await source.answer(.card, [])
            model.update("land")
            try await waitUntil { model.rows.count == 5 && model.rows.last?.icon == .search }
            model.move(2)
            let before = model.rows.dropLast().map(\.id), selected = model.selection

            await source.answer(order[0], [thing(order[0], "p/first.md", "Land")])
            try await waitUntil { model.rows.count == 6 }
            await source.answer(order[1], [thing(order[1], "p/second.md", "Land")])
            try await waitUntil { model.rows.count == 7 }

            XCTAssertEqual(Array(model.rows.map(\.id).prefix(4)), Array(before))
            XCTAssertEqual(model.rows.map(\.icon).suffix(3), [.thing(order[0]), .thing(order[1]), .search])
            XCTAssertEqual(model.selection, selected)
            model.update("land ")
            XCTAssertEqual(model.rows.first?.title, "Land", "a new letter ranks all again")
        }
    }

    func testTheNextOpeningDrawsAtOnceAndSkipsAFailedGroup() async throws {
        let (source, names) = groups()
        let first = PaletteModel(names: names, context: context())
        for kind in all.subtracting([.wiki]) { await source.answer(kind, [thing(kind, "p/\(kind)", "Land \(kind)")]) }
        await source.fail(.wiki)
        first.update("land")
        try await waitUntil { first.rows.count == 5 && first.rows.last?.icon == .search && names.awaited(all).isEmpty }
        first.close()

        let second = PaletteModel(names: names, context: context())
        second.update("land")

        XCTAssertEqual(second.rows.count, 5)
        XCTAssertEqual(second.selection, second.rows.first?.id)
        await source.answer(.wiki, [thing(.wiki, "p/a.md", "Landing")])
        try await waitUntil { second.rows.count == 6 }
    }

    func testReturnWaitsForTheFirstRowUntilALetter() async throws {
        for letter in [false, true] {
            let (source, names) = groups()
            let model = PaletteModel(names: names, context: context(kinds: [.session]))
            var chosen: [PaletteChoice] = []
            model.chosen = { chosen.append($0) }
            model.update("land")
            model.submit()
            if letter { model.update("landi") }
            let landing = thing(.session, "1", "Landing")
            await source.answer(.session, [landing])
            try await waitUntil { model.rows.count == 2 }
            XCTAssertEqual(chosen, letter ? [] : [.thing(landing)])
        }
    }

    func testNothingFoundSelectsTheSearchRow() async throws {
        let (source, names) = groups()
        let model = PaletteModel(names: names, context: context(kinds: [.session]))
        var chosen: PaletteChoice?
        model.chosen = { chosen = $0 }
        model.update(" zzz ")
        try await Task.sleep(for: PaletteNames.patience * 2)
        XCTAssertNil(model.selection, "another group can still answer")
        await source.answer(.session, [])
        try await waitUntil { model.note == "Nothing with this name" }
        model.submit()
        XCTAssertEqual(chosen, .search("zzz"))

        model.update("> zzz")
        XCTAssertEqual(model.rows, [])
        XCTAssertEqual(model.note, "No command with this name")
        model.update(">new ter")
        XCTAssertEqual(model.rows.map(\.title), ["New terminal"])
    }

    func testEmptyFieldShowsWhatTheUserOpened() async throws {
        let (source, names) = groups()
        let old = Date(timeIntervalSinceNow: -60)
        var recents = RecentThings((1...10).map { RecentThing(activity: "agents:session/\($0)", title: "Stored \($0)", at: old) })
        recents.stamp(RecentThing(activity: "wiki:page/p/off.md", title: "Page of a plugin that is off", at: old))
        recents.stamp(RecentThing(activity: "docs:file//w/gone.md", title: "gone.md", at: old))
        recents.stamp(RecentThing(activity: "docs:file//w/build/plan.md", title: "plan.md", at: old))
        let model = PaletteModel(names: names, context: context(recents: recents, onScreen: ["agents:session/1"], kinds: [.session, .doc]), exists: { $0 != "/w/gone.md" })
        try await waitUntil { model.rows.map(\.title).prefix(2) == ["plan.md", "Stored 2"] }
        model.move(1)

        await source.answer(.doc, [])
        await source.answer(.session, (3...10).map { thing(.session, "\($0)", "Named \($0)") })
        try await waitUntil { model.rows.dropFirst().first?.title == "Named 3" }

        XCTAssertEqual(model.selection, "agents:session/3", "the row that took the place of a deleted one")
        XCTAssertEqual(model.rows.filter { $0.icon == .command }.map(\.title), ["Switch branch…", "New terminal", "New worktree…", "Open doc…"])
        XCTAssertEqual(model.rows.filter(\.ruled).map(\.title), ["Switch branch…"])
        model.update("plan")
        XCTAssertEqual(model.rows.first?.title, "plan.md", "a doc outside the index is found by its name")
    }

    func testADocThatIsAWikiPageIsThatPageOnce() async throws {
        let (source, names) = groups()
        let recents = RecentThings([RecentThing(activity: "docs:file//w/wiki/a.md", title: "a.md", at: Date())])
        let page = PaletteThing(id: "wiki:page/p/a.md", kind: .wiki, title: "Deploy", path: "/w/wiki/a.md")
        await source.answer(.wiki, [page])
        await source.answer(.doc, [PaletteThing(id: "docs:file//w/wiki/a.md", kind: .doc, title: "a.md", path: "/w/wiki/a.md")])
        names.refresh([.wiki, .doc])
        try await waitUntil { names.awaited([.wiki, .doc]).isEmpty }

        let model = PaletteModel(names: names, context: context(recents: recents, kinds: [.wiki, .doc]), exists: { _ in true })
        XCTAssertEqual(model.rows.first?.id, page.id)
        XCTAssertEqual(model.rows.count { $0.icon != .command }, 1)
        let shown = PaletteModel(names: names, context: context(recents: recents, onScreen: ["docs:file//w/wiki/a.md"], kinds: [.wiki, .doc]), exists: { _ in true })
        XCTAssertTrue(shown.bare, "the page is open in the doc popup")
    }

    func testSameNamesGetTheirTimeOrFolder() async throws {
        let (source, names) = groups()
        let now = try XCTUnwrap(ISO8601DateFormatter().date(from: "2026-03-05T12:00:00Z"))
        let at = Int64(now.timeIntervalSince1970)
        await source.answer(.session, [
            PaletteThing(id: "agents:session/1", kind: .session, title: "Land review", at: at - 7200 - 60, ended: true),
            PaletteThing(id: "agents:session/2", kind: .session, title: "Land review", at: at - 7200 - 120, ended: true),
        ])
        await source.answer(.doc, ["a/design/r1", "b/design/r1"].map { PaletteThing(id: "docs:file//w/\($0)/land.md", kind: .doc, title: "land.md", state: $0) })
        names.refresh([.session, .doc])
        try await waitUntil { names.awaited([.session, .doc]).isEmpty }
        let model = PaletteModel(names: names, context: context(kinds: [.session, .doc]), now: { now })
        model.update("land")
        let sides = model.rows.dropLast().map(\.side)
        XCTAssertEqual(sides.prefix(2), ["Doc · a/design/r1", "Doc · b/design/r1"])
        XCTAssertTrue(sides.suffix(2).allSatisfy { $0.hasPrefix("Session · closed today ") } && Set(sides).count == 4, "\(sides)")
    }

    private func context(recents: RecentThings = RecentThings(), onScreen: Set<String> = [], kinds: Set<PaletteKind>? = nil) -> PaletteContext {
        let commands = [PaletteAction.command("terminals.new"): "New terminal", .newWorktree: "New worktree…", .openDoc: "Open doc…", .switchBranch: "Switch branch…", .command("awake.on"): "Keep Mac awake"]
        return PaletteContext(commands: commands.sorted { $0.value > $1.value }.map { PaletteEntry(id: $0.key.entryID, title: $0.value, detail: "") }, lastCommands: ["switch-branch", "a command that is gone"], recents: recents, onScreen: onScreen, kinds: kinds ?? all)
    }

    private func thing(_ kind: PaletteKind, _ id: String, _ title: String, number: Int? = nil) -> PaletteThing {
        let prefix = switch kind {
        case .session: "agents:session/"
        case .task: "backlog:task/"
        case .card: "factory:page/card:"
        case .wiki: "wiki:page/"
        case .doc: "docs:file/"
        }
        return PaletteThing(id: prefix + id, kind: kind, number: number, title: title)
    }
}

private actor Source {
    private struct Failed: Error {}
    private var replies: [PaletteKind: Result<[PaletteThing], any Error>] = [:]
    private var waiting: [PaletteKind: [CheckedContinuation<[PaletteThing], any Error>]] = [:]

    func load(_ kind: PaletteKind) async throws -> [PaletteThing] {
        if let reply = replies[kind] {
            replies[kind] = nil
            return try reply.get()
        }
        return try await withCheckedThrowingContinuation { waiting[kind, default: []].append($0) }
    }

    func answer(_ kind: PaletteKind, _ things: [PaletteThing]) { settle(kind, .success(things)) }
    func fail(_ kind: PaletteKind) { settle(kind, .failure(Failed())) }

    private func settle(_ kind: PaletteKind, _ reply: Result<[PaletteThing], any Error>) {
        guard let calls = waiting.removeValue(forKey: kind) else {
            replies[kind] = reply
            return
        }
        for call in calls { call.resume(with: reply) }
    }
}
