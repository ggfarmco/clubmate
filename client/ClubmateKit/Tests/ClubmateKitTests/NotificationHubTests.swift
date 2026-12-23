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
