import CoreImage
import Foundation
import XCTest

import ClubmateKit

@MainActor
final class RemoteDevicesTests: XCTestCase {
    private var core: TestCore?

    override func tearDown() async throws {
        await core?.stop()
        core = nil
    }

    func testPairingClosesWhenAccessIsTurnedOff() async throws {
        let fake = FakeRemote()
        let model = fake.model()
        await model.pair()
        XCTAssertNotNil(model.pairing)

        fake.status = #"{"enabled":false,"port":47621,"listening":[],"hosts":[],"error":""}"#
        await model.load()

        XCTAssertNil(model.pairing)
        XCTAssertNil(model.qr)
    }

    func testDoneCancelsCode() async throws {
        let fake = FakeRemote()
        let model = fake.model()
        await model.pair()

        await model.done()

        XCTAssertNil(model.pairing)
        XCTAssertEqual(fake.calls.last, CommandInvocation(id: "remote.cancel-pair", args: .object([:])))
    }

    func testPairingFromAWindowShowsOnlyThereAndKeepsAFailureOpen() async throws {
        let fake = FakeRemote()
        let model = fake.model()
        fake.failure = .rpc(code: -32000, message: "pairing needs a Tailscale address")

        await model.pair(in: "w1")
        let failedThere = model.presents(in: "w1")
        fake.failure = nil
        await model.pair()
        let settings = model.presents(in: RemoteDevicesModel.settingsPresenter)
        await model.done()

        XCTAssertTrue(failedThere)
        XCTAssertFalse(settings)
        XCTAssertTrue(fake.calls.contains(CommandInvocation(id: "remote.pair", args: .object([:]))))
        XCTAssertFalse(model.presents(in: "w1"))
    }

    func testAnOldSheetClosingKeepsTheCodeOfTheNewPlace() async throws {
        let fake = FakeRemote()
        let model = fake.model()
        await model.pair(in: "w1")
        await model.pair(in: "w2")

        await model.done(in: "w1")

        XCTAssertTrue(model.presents(in: "w2"))
        XCTAssertNotNil(model.pairing)
        XCTAssertFalse(fake.calls.contains { $0.id == "remote.cancel-pair" })
    }

    func testClosingSettingsAfterAFailedCodeClearsItsPresenter() async throws {
        let fake = FakeRemote()
        let model = fake.model()
        fake.failure = .rpc(code: -32000, message: "pairing needs a Tailscale address")
        await model.pair()
        let failed = model.presenter

        await model.done(in: RemoteDevicesModel.settingsPresenter)

        XCTAssertEqual(failed, RemoteDevicesModel.settingsPresenter)
        XCTAssertNil(model.presenter)
    }

    func testRelayActionsSendCommands() async throws {
        let fake = FakeRemote()
        let model = fake.model()

        await model.setTunnel(true)
        XCTAssertEqual(fake.calls.last, CommandInvocation(id: "remote.set-tunnel", args: .object(["on": .bool(true)])))
        XCTAssertEqual(model.status?.tunnel?.on, true)

        fake.confirmed = false
        await model.rotateRelayKey()
        XCTAssertFalse(fake.calls.contains { $0.id == "remote.tunnel-rotate" })

        fake.confirmed = true
        await model.rotateRelayKey()
        XCTAssertEqual(fake.asked, [RemoteDevicesModel.rotate, RemoteDevicesModel.rotate])
        XCTAssertEqual(fake.calls.last, CommandInvocation(id: "remote.tunnel-rotate", args: .object([:])))
        XCTAssertNil(model.error)
    }

    func testRevokeNeedsConfirmation() async throws {
        let fake = FakeRemote()
        let model = fake.model()
        let device = RemoteDevice(id: "d1", name: "Phone", model: "iPhone", pairedAt: Date(), lastSeen: nil, connected: false)

        fake.confirmed = false
        await model.revoke(device)
        XCTAssertFalse(fake.calls.contains { $0.id == "remote.revoke" })

        fake.confirmed = true
        await model.revoke(device)
        XCTAssertEqual(fake.asked, [RemoteDevicesModel.revoke, RemoteDevicesModel.revoke])
        XCTAssertTrue(fake.calls.contains(CommandInvocation(id: "remote.revoke", args: .object(["device": .string("d1")]))))
        XCTAssertNil(model.error)
    }
}

private func decoded<T: Decodable>(_ text: String, as type: T.Type) throws -> T {
    try JSONDecoder().decode(JSONValue.self, from: Data(text.utf8)).decode(type)
}

@MainActor
private final class FakeRemote {
    var status = #"{"enabled":true,"port":47621,"listening":["100.101.1.2:47621"],"hosts":["mac.tailnet.ts.net","100.101.1.2"],"error":""}"#
    var devices = "null"
    var failure: ClubmateError?
    var confirmed = true
    private(set) var calls: [CommandInvocation] = []
    private(set) var asked: [RemoteDevicesModel.Ask] = []

    func model() -> RemoteDevicesModel {
        RemoteDevicesModel(
            run: { [unowned self] invocation in self.answer(invocation) },
            confirm: { [unowned self] ask in
                self.asked.append(ask)
                return self.confirmed
            }
        )
    }

    private func answer(_ invocation: CommandInvocation) -> Result<JSONValue, ClubmateError> {
        calls.append(invocation)
        if let failure { return .failure(failure) }
        switch invocation.id {
        case "remote.status": return .success(json(status))
        case "remote.devices": return .success(json(devices))
        case "remote.enable": return .success(json(#"{"enabled":false,"port":47621,"listening":[],"hosts":[],"error":""}"#))
        case "remote.set-colour": return .success(json(#"{"enabled":true,"computer":{"id":"c1","name":"Mac Studio","colour":"magenta"},"titleBarColour":false,"otherMacs":[{"name":"MacBook Pro","colour":"blue","devices":["iPhone"]}],"titleDot":true}"#))
        case "remote.set-tunnel", "remote.tunnel-rotate": return .success(json(#"{"enabled":true,"tunnel":{"on":true,"state":"connecting","detail":"Connecting…"}}"#))
        case "remote.pair": return .success(json(#"{"link":"clubmate://pair?v=1&c=ABC&n=Mac","code":"ABC","expiresAt":"2026-10-30T10:05:00Z"}"#))
        default: return .success(.null)
        }
    }

    private func json(_ text: String) -> JSONValue {
        (try? JSONDecoder().decode(JSONValue.self, from: Data(text.utf8))) ?? .null
    }
}
