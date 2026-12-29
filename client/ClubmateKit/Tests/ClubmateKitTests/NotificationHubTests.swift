import XCTest

import ClubmateKit

final class NotificationHubTests: XCTestCase {
    private let start = Date(timeIntervalSince1970: 1_800_000_000)

    func testARestartOfThePluginMakesNoClosedNote() throws {
        var hub = NotificationHub()
        let rows = try [row("agt_a", since: 0), row("agt_b", since: 1)]
        list(&hub, rows, at: 10)
        hub.unlist()
        XCTAssertEqual(hub.count(), 0)
        list(&hub, rows, at: 20)
        XCTAssertEqual(hub.count(), 2)
        XCTAssertEqual(past(hub), [])

        list(&hub, [rows[1]], at: 30)
        XCTAssertEqual(hub.count(), 1)
        hub.settle()
        XCTAssertEqual(past(hub), ["Asks agt_a"])
    }

    func testARowThatComesBackTakesItsClosedNoteBack() throws {
        var hub = NotificationHub()
        let card = try row("fc_a", since: 0)
        list(&hub, [card], at: 10)
        list(&hub, [], at: 20)
        list(&hub, [card], at: 30)
        hub.settle()
        XCTAssertEqual(past(hub), [])

        list(&hub, [], at: 40)
        list(&hub, [try row("fc_a", since: 45)], at: 50)
        XCTAssertEqual(past(hub), ["Asks fc_a"])
        XCTAssertEqual(hub.count(), 1)
    }

    func testAQuestionThatMovesToItsCardAndBackIsNotAnswered() throws {
        var hub = NotificationHub()
        let session = try row("agt_a", since: 0), card = try row("fc_a", since: 1, session: "agt_a")
        for (at, rows) in [(10.0, [session]), (20, [card]), (30, [session]), (40, [card])] {
            list(&hub, rows, at: at)
            XCTAssertEqual(hub.trail.rows(hub.rows).map(\.word), [nil])
            XCTAssertEqual(past(hub), [])
            XCTAssertEqual(hub.count(), 1)
        }
        list(&hub, [], at: 50)
        XCTAssertEqual(hub.trail.rows(hub.rows).map(\.id), [card.id])
        XCTAssertEqual(hub.count(), 0)
    }

    func testOnlyWhatWaitsOrIsStuckCounts() throws {
        var hub = NotificationHub()
        let front = HubFocus(appActive: true, workspace: "ws")
        for (i, kind) in [NotificationKind.done, .info, .stuck, .needsInput].enumerated() {
            _ = hub.receive(HubNotification(id: "n\(i)", workspace: "ws", session: "ses_\(i)", title: "T", message: "m", kind: kind, date: start), focus: HubFocus(appActive: false, workspace: nil), now: start)
        }
        _ = hub.receive(HubNotification(id: "n9", workspace: "ws", title: "Nightly", message: "3 failed", kind: .stuck, date: start), focus: front, now: start)
        XCTAssertEqual(hub.count(), 3)
        _ = hub.receive(HubNotification(id: "n10", workspace: "ws", session: "agt_a", title: "T", message: "Asks you a question", kind: .needsInput, date: start.addingTimeInterval(30)), focus: HubFocus(appActive: false, workspace: nil), now: start.addingTimeInterval(30))
        XCTAssertEqual(hub.count(), 4)
        list(&hub, [], at: 20)
        XCTAssertEqual(hub.count(), 4)
        list(&hub, [], at: 40)
        XCTAssertEqual(hub.count(), 3)
        hub.inbox.handleStuck()
        XCTAssertEqual(hub.count(), 1)
        let restored = try JSONDecoder().decode(NotificationInbox.self, from: JSONEncoder().encode(hub.inbox))
        XCTAssertEqual(restored, hub.inbox)
        let day = try XCTUnwrap(InboxDay.list(hub.split.past, now: start).first)
        XCTAssertEqual([day.finished.count, day.closed.count, day.rest.count], [1, 1, 3])
        XCTAssertEqual(day.closed.lines.first?.point, "")
    }

    private func row(_ id: String, since: Double, session: String? = nil) throws -> HubRow {
        let at = start.addingTimeInterval(since).formatted(.iso8601)
        let json: JSONValue = .object([
            "id": .string(id), "title": .string("Asks " + id), "status": .string("waiting"), "needsYou": .bool(true), "needsYouSince": .string(at),
            "needsKey": .string(id), "needWords": .string("Asks \(id): Merge?"), "needSession": session.map(JSONValue.string) ?? .null,
        ])
        return HubRow(workspace: "ws", row: try XCTUnwrap(WaitingRow.rows(.array([json]))?.first))
    }

    private func list(_ hub: inout NotificationHub, _ rows: [HubRow], at: Double) {
        hub.list(rows, known: ["ws"], from: start.addingTimeInterval(at), now: start.addingTimeInterval(at + 0.2))
    }

    private func past(_ hub: NotificationHub) -> [String] {
        hub.split.past.map(\.name)
    }
}

extension NotificationHubTests {
    private func notice(read: Bool = false) -> JSONValue {
        .object(["id": .string("ntf_1"), "workspace": .string("ws"), "session": .string("agt_a"),
                 "message": .string("Ready"), "ts": .string(start.formatted(.iso8601)), "read": .bool(read)])
    }

    func testBellAndBusInEitherOrder() throws {
        let note = try XCTUnwrap(HubNotification.posted(notice()))
        for screenFirst in [false, true] {
            for active in [true, false] {
                for workspace in ["ws", "other", nil] {
                    var hub = NotificationHub()
                    let front = active && workspace == "ws"
                    let focus = HubFocus(appActive: active, workspace: workspace, onScreen: [ShellItem.session("agt_a")])
                    if screenFirst { hub.mergeNotices([notice()], focus: focus, now: start) }
                    XCTAssertEqual(hub.receive(note, focus: focus, now: start), !front)
                    hub.mergeNotices([notice()], focus: focus, now: start)
                    XCTAssertFalse(hub.receive(note, focus: focus, now: start))
                    XCTAssertEqual(hub.inbox.entries.count, 1)
                    XCTAssertEqual(hub.readsToSend(), front ? ["ntf_1"] : [])
                    hub.inbox.handle(note.id)
                    XCTAssertEqual(hub.readsToSend(), ["ntf_1"])
                    hub.mergeNotices([notice(read: true)], focus: focus, now: start)
                    XCTAssertTrue(hub.readsToSend().isEmpty)
                }
            }
        }
    }

    func testRemoteReadBeforeLiveEvent() throws {
        let focus = HubFocus(appActive: false, workspace: nil)
        var hub = NotificationHub()
        hub.mergeNotices([notice(read: true)], focus: focus, now: start)
        XCTAssertFalse(hub.receive(try XCTUnwrap(HubNotification.posted(notice())), focus: focus, now: start))
        XCTAssertTrue(hub.inbox.entries[0].handled)
        XCTAssertTrue(hub.readsToSend().isEmpty)
    }

    func testTwoComputersWithTheSameWorkspaceKeepTheirOwnNotes() throws {
        let focus = HubFocus(appActive: false, workspace: nil)
        var hub = NotificationHub()
        for computer in ["B", "C"] {
            hub.mergeNotices([notice()], from: computer, focus: focus, now: start)
            let rows = [HubRow(workspace: WorkspaceKey.mark("ws", of: computer), row: try row("agt_a", since: 0).row)]
            hub.list(rows, known: ["B#ws", "C#ws"], on: computer, from: start, now: start)
        }
        XCTAssertEqual(hub.count(), 2)
        hub.inbox.handle("B#ntf_1")
        XCTAssertEqual(hub.readsToSend(to: "B"), ["ntf_1"])
        XCTAssertEqual(hub.readsToSend(to: "C"), [])

        hub.unlist("B")
        hub.keep([], on: "B")
        XCTAssertEqual(hub.rows.map(\.workspace), ["C#ws"])
        XCTAssertEqual(hub.inbox.entries.map(\.id), ["C#ntf_1"])
    }

    func testLocalNotificationTargets() {
        XCTAssertEqual(HubReveal(session: "agt_a", owner: nil), .session("agt_a"))
        XCTAssertEqual(HubReveal(session: "sec_a", owner: nil), .secrets)
        XCTAssertNil(HubReveal(session: "", owner: "agents"))
        for (id, route, key) in [("gr_a", "agents.graphs.page", "run"), ("gt_a", "agents.gates.page", "gate"), ("fc_a", "factory.card", "card")] {
            guard case .page(let page) = HubReveal(session: id, owner: nil) else { return XCTFail(id) }
            XCTAssertEqual(PageAddress.route(of: page.activity), PageRoute(route, [key: id]))
        }
    }
}
