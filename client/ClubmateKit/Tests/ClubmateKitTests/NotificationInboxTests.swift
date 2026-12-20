import XCTest

import ClubmateKit
import ClubmateProtocol

final class NotificationInboxTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_000_000.25)

    private func note(_ id: String, _ workspace: String = "w", kind: NotificationKind = .info, ago: TimeInterval = 0) -> HubNotification {
        HubNotification(id: id, workspace: workspace, message: id, kind: kind, date: now.addingTimeInterval(-ago))
    }

    func testKeepsAtMost200AndSevenDays() {
        var inbox = NotificationInbox()
        inbox.add(note("stale"), at: now.addingTimeInterval(-NotificationInbox.maxAge), handled: false, now: now)
        for index in 0..<205 {
            inbox.add(note("n\(index)"), at: now.addingTimeInterval(Double(index - 205)), handled: false, now: now)
        }
        XCTAssertEqual(inbox.entries.count, 200)
        XCTAssertEqual(inbox.entries.first?.id, "n204")
        XCTAssertEqual(inbox.entries.last?.id, "n5")
    }

    func testFileIsPrivateWhenWrittenAndWhenAlreadyExisting() throws {
        let directory = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: directory) }
        let url = directory.appending(path: "notifications.json")
        func mode() throws -> Int { try XCTUnwrap(FileManager.default.attributesOfItem(atPath: url.path)[.posixPermissions] as? Int) }
        try NotificationInbox().save(to: url)
        XCTAssertEqual(try mode(), 0o600)
        try FileManager.default.setAttributes([.posixPermissions: 0o644], ofItemAtPath: url.path)
        _ = NotificationInbox.load(from: url)
        XCTAssertEqual(try mode(), 0o600)
    }

    func testRestoresAfterRestartAndReplaysMissedQuietly() throws {
        let url = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString).appending(path: "notifications.json")
        defer { try? FileManager.default.removeItem(at: url.deletingLastPathComponent()) }
        var hub = NotificationHub()
        let away = HubFocus(appActive: false, workspace: nil)
        XCTAssertTrue(hub.receive(note("live"), focus: away, now: now))
        hub.inbox.handle("live")
        hub.inbox.record(seq: 7)
        try hub.inbox.save(to: url)

        var restored = NotificationHub(inbox: NotificationInbox.load(from: url))
        XCTAssertEqual(restored.inbox, hub.inbox)
        XCTAssertEqual(restored.inbox.lastSeq, 7)
        XCTAssertFalse(restored.receive(note("live"), focus: away, now: now))
        XCTAssertFalse(restored.receive(note("missed", ago: 3600), focus: away, now: now))
        XCTAssertEqual(restored.inbox.entries.map(\.id), ["live", "missed"])
        XCTAssertEqual(restored.bellCount, 1)
    }

    func testTurnEndedHandlesOnlyThatSessionsOwnTurnEnds() {
        var hub = NotificationHub()
        let away = HubFocus(appActive: false, workspace: nil)
        func end(_ id: String, _ session: String, _ kind: NotificationKind, request: String? = nil) -> HubNotification {
            HubNotification(id: id, workspace: "w", session: session, message: id, kind: kind, date: now, request: request)
        }
        for note in [end("done", "agt_a", .done), end("stuck", "agt_a", .stuck), end("asks", "agt_a", .needsInput), end("card", "agt_a", .needsInput, request: "c1"), end("info", "agt_a", .info), end("other", "agt_b", .done), HubNotification(id: "agent", workspace: "w", session: "agt_a", message: "agent", kind: .done, viaAgent: true, date: now)] {
            hub.receive(note, focus: away, now: now)
        }

        XCTAssertEqual(Set(hub.handleTurnEnded(workspace: "w", session: "agt_a")), ["done", "stuck", "asks"])
        XCTAssertEqual(hub.inbox.unhandled, ["card", "info", "other", "agent"])
    }

    func testHistoryLeavesOutWhatIsPinnedAsWaitingForYou() {
        var inbox = NotificationInbox()
        inbox.add(note("waits", kind: .needsInput), at: now, handled: false, now: now)
        inbox.add(note("answered", kind: .needsInput), at: now, handled: true, now: now)
        inbox.add(note("done", kind: .done), at: now, handled: false, now: now)

        XCTAssertEqual(inbox.pinned(waiting: []).map(\.id), ["waits"])
        XCTAssertEqual(Set(inbox.history(nil).map(\.id)), ["answered", "done"])
        XCTAssertEqual(inbox.history(.needsInput).map(\.id), ["answered"])
    }

    func testPostedNotificationShowsThePluginsWordsAndSource() throws {
        let payload = JSONValue.object(["id": .string("n1"), "workspace": .string("w"), "session": .string("fc_0123456789abcdef"), "message": .string("Answer on the Mac · Waits"), "macMessage": .string("Waits"), "source": .string("Product"), "kind": .string("needs-input")])
        let card = try XCTUnwrap(HubNotification.posted(payload))
        let plain = try XCTUnwrap(HubNotification.posted(.object(["id": .string("n2"), "workspace": .string("w"), "session": .string("fc_0123456789abcdef"), "message": .string("Waits")])))

        XCTAssertEqual(card.message, "Waits")
        XCTAssertEqual(card.source(workspaceName: "scratch"), "scratch · Product")
        XCTAssertEqual(plain.source(workspaceName: "scratch"), "scratch · Session")
    }

    func testPostedPageSurvivesARestart() throws {
        let url = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString).appending(path: "notifications.json")
        defer { try? FileManager.default.removeItem(at: url.deletingLastPathComponent()) }
        let payload = JSONValue.object(["id": .string("n1"), "workspace": .string("w"), "message": .string("While you were away: 1 landed"), "open": .object(["section": .string("factory"), "page": .string("morning")])])
        var inbox = NotificationInbox()
        inbox.add(try XCTUnwrap(HubNotification.posted(payload)), at: now, handled: false, now: now)
        try inbox.save(to: url)

        XCTAssertEqual(NotificationInbox.load(from: url).entries.first?.note.open?.activity, "factory:page/morning")
    }

    func testWriterKeepsTheNewestGeneration() {
        let url = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString).appending(path: "notifications.json")
        defer { try? FileManager.default.removeItem(at: url.deletingLastPathComponent()) }
        var final = NotificationInbox()
        final.record(seq: 2)
        var stale = NotificationInbox()
        stale.record(seq: 1)
        let writer = InboxWriter(url: url)
        writer.save(final, generation: 2)
        writer.save(stale, generation: 1)
        XCTAssertEqual(NotificationInbox.load(from: url).lastSeq, 2)
    }

    func testResumesFromLastSeqUnlessTheBusLostIt() {
        let found: JSONValue = .array([.object(["seq": .number(7)])])
        XCTAssertEqual(NotificationInbox.resumePoint(lastSeq: 7, read: .success(found)), 7)
        XCTAssertEqual(NotificationInbox.resumePoint(lastSeq: 7, read: .failure(ClubmateError.timeout)), 7)
        XCTAssertEqual(NotificationInbox.resumePoint(lastSeq: 7, read: .success(.array([]))), .max)
    }

    func testLoadSkipsBadEntries() throws {
        var inbox = NotificationInbox()
        inbox.add(note("good"), at: now, handled: false, now: now)
        var json = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(inbox)) as? [String: Any])
        var entries = try XCTUnwrap(json["entries"] as? [[String: Any]])
        var unknown = entries[0]
        var unknownNote = try XCTUnwrap(unknown["note"] as? [String: Any])
        unknownNote["kind"] = "urgent"
        unknownNote["id"] = "unknown"
        unknown["note"] = unknownNote
        entries += [unknown, ["broken": true]]
        json["entries"] = entries
        let url = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString + ".json")
        defer { try? FileManager.default.removeItem(at: url) }
        try JSONSerialization.data(withJSONObject: json).write(to: url)
        XCTAssertEqual(NotificationInbox.load(from: url).entries.map(\.id), ["good"])
    }
}
