import XCTest
@testable import ClubmateKit

@MainActor
final class ConnectionsTests: XCTestCase {
    func testNoLegacyInvitation() async {
        XCTAssertEqual(SettingsRequest(argument: "connections"), SettingsRequest(argument: "devices"))
        let model = RemoteDevicesModel(run: { call in
            XCTAssertEqual(call.id, "remote.status", "No invitation before this Mac is confirmed")
            return .success(.object(["enabled": .bool(true), "access": .object(["state": .string("phone")])]))
        }, confirm: { _ in true })
        await model.pair(in: "settings")
        XCTAssertFalse(model.pairReady)
        XCTAssertNil(model.code)
        XCTAssertNil(model.qr)
        XCTAssertEqual(model.error, model.pairHint)
    }

    /// The owner closes the sheet before the core answers: the secret link must not stay good behind the back of the owner.
    func testInvitationClosedTooEarlyIsCancelled() async {
        var calls: [String] = []
        var answer: CheckedContinuation<Void, Never>?
        let model = RemoteDevicesModel(run: { call in
            calls.append(call.id)
            switch call.id {
            case "remote.status": return .success(.object(["enabled": .bool(true), "access": .object(["state": .string("ready")])]))
            case "remote.invite":
                await withCheckedContinuation { answer = $0 }
                return .success(.object(["link": .string("clubmate://pair?v=3"), "expiresAt": .string("2099-01-01T00:00:00Z")]))
            default: return .success(.null)
            }
        }, confirm: { _ in true })
        let invite = Task { await model.pair(in: "w1") }
        while answer == nil { await Task.yield() }
        await model.done(in: "w1")
        answer?.resume()
        await invite.value
        XCTAssertNil(model.code)
        XCTAssertEqual(calls.filter { $0 == "remote.cancel-invite" }.count, 1)
    }

    /// A sheet that closed here would cancel the code that the owner has just asked for.
    func testSheetStaysOpenForNewCode() async {
        var shown: [Bool] = []
        var model: RemoteDevicesModel!
        model = RemoteDevicesModel(run: { call in
            switch call.id {
            case "remote.status": return .success(.object(["enabled": .bool(true), "access": .object(["state": .string("ready")])]))
            case "remote.invite":
                shown.append(model.presents(in: "settings"))
                return .success(.object(["link": .string("clubmate://pair?v=3"), "expiresAt": .string("2020-01-01T00:00:00Z")]))
            default: return .success(.null)
            }
        }, confirm: { _ in true })
        await model.pair(in: "settings")
        await model.pair(in: "settings")
        XCTAssertEqual(shown, [false, true])
        XCTAssertNotNil(model.code)
    }
}
