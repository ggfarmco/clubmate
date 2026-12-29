import ClubmateProtocol
import Foundation
import XCTest

@testable import ClubmateClient

private struct ClosedCarrier: LineCarrier {
    let incoming = AsyncThrowingStream<Data, any Error> { _ in }
    let hostKey: Data? = nil
    func send(_ bytes: Data) async throws { XCTFail("Unverified line sent data") }
    func close() {}
}

@MainActor
final class AdmissionTests: XCTestCase {
    func testDenyBeforeProof() async throws {
        let line = CoreLine(ClosedCarrier())
        let ready = await line.readyForConfirmation
        XCTAssertFalse(ready)
        do {
            try await line.installConfirmationHandler { _ in true }
            XCTFail("Handler installed")
        } catch { XCTAssertEqual(error as? AdmissionProblem, .pending) }
        await line.close()
        XCTAssertThrowsError(try TrustStore.verify("B"))
        let attempt = PairingAttempt(computer: "B", operation: UUID(), previousBundle: "old", pendingBundle: "new")
        XCTAssertThrowsError(try attempt.commit())
        let wire = #"{"computer":{"id":"B","name":"Mac"},"core":{"version":"1","protocol":1,"minProtocol":1},"subject":{"person":"owner","device":"phone","local":false,"kind":"app","rights":["board.watch"]},"plugins":[],"caps":[]}"#
        let client = ClientLine(channel: CoreLine(ClosedCarrier()), signedIn: try JSONDecoder().decode(ClientSignedIn.self, from: Data(wire.utf8)))
        defer { client.end() }
        XCTAssertThrowsError(try client.admission(for: .init(computer: "B", workspace: "w"))) {
            XCTAssertEqual($0 as? AdmissionProblem, .pending)
        }
        let refs = LocalReferences(pending: "p", retired: ["r"])
        XCTAssertEqual(try JSONDecoder().decode(LocalReferences.self, from: JSONEncoder().encode(refs)), refs)
    }

    func testQueueStaysOnItsComputer() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let storage = try Storage(folder: folder, fold: { screen, _ in screen })
        let outbox = try await Outbox.open(storage)
        let act = ScreenAct(workspace: "w", route: "backlog.task", node: "done", action: "done", requestId: "r1")
        try await outbox.enqueue(QueuedAction(act: act, computer: "B", object: "task/1", title: "Done", at: .now))
        let line = CoreLine(ClosedCarrier())
        outbox.connect("A", .init(channel: line, local: true))
        outbox.connect("B", .init(channel: line, local: false))
        do {
            _ = try await outbox.recovery(for: LocalReferences(retired: ["B"]))
            XCTFail("An active computer cannot be read as a retired one")
        } catch StorageError.changed {}
        XCTAssertEqual(outbox.actions.map(\.id), ["r1"])
        XCTAssertNil(outbox.actions.first?.nextTry)
        outbox.disconnect("A")
        await line.close()
    }
}

extension AdmissionTests {
    func testOriginalTicketOnlyOnInnerRetry() throws {
        var access = LineAccess(token: "cmt_test", device: "phone", signer: .init())
        let first = try TunnelTestResponder.pair().device
        let request = try access.request(on: first)
        let decoder = JSONDecoder()
        let initial = try decoder.decode(LineAccess.Opening.self, from: XCTUnwrap(request.httpBody))
        XCTAssertNil(initial.relayTicket)
        let ask = try XCTUnwrap(HTTPURLResponse(url: XCTUnwrap(request.url), statusCode: 428, httpVersion: nil, headerFields: nil))
        XCTAssertThrowsError(try access.accept(ask)) { XCTAssertEqual($0 as? AdmissionProblem, .proofRequired) }
        access.relayTicket = "cmk_original"
        let retry = try access.request(on: TunnelTestResponder.pair(channel: "fresh").device)
        let proof = try decoder.decode(LineAccess.Opening.self, from: XCTUnwrap(retry.httpBody))
        XCTAssertEqual(proof.relayTicket, "cmk_original")
        XCTAssertEqual(initial.key, proof.key)
        XCTAssertNotEqual(initial.sign, proof.sign)
        XCTAssertFalse(retry.allHTTPHeaderFields?.values.contains("cmk_original") ?? false)
        XCTAssertThrowsError(try access.accept(ask)) { XCTAssertEqual($0 as? AdmissionProblem, .denied) }
        access.probe = true
        let probe = try access.request(on: first)
        XCTAssertNil(try decoder.decode(LineAccess.Opening.self, from: XCTUnwrap(probe.httpBody)).relayTicket)
    }
}

struct TestQueueChannel: QueueChannel {
    let inner: any CoreChannel
    var hostKey: Data? = Data([1])
    let notifications = AsyncStream<ChannelNotification> { _ in }

    func call(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        switch method {
        case "bus.subscribe": return .null
        case "workspace.list": return .array(["w1", "ws_1", "w"].map { .object(["id": .string($0)]) })
        default: return try await inner.call(method, params)
        }
    }

    func close() async {}
}

@MainActor
func queueClient(_ computer: String, _ channel: any CoreChannel, generation: String = "d", local: Bool = false) throws -> ClientLine {
    let wire = #"{"computer":{"id":"\#(computer)","name":"Mac"},"core":{"version":"1","protocol":1,"minProtocol":1},"subject":{"person":"owner","device":"phone","local":false,"kind":"app","rights":["board.watch","board.act","board.build","work.see","owner","admin","agent.prompt","land"]},"admission":{"machineGeneration":"m","deviceGeneration":"\#(generation)","operation":"o"},"plugins":[],"caps":[]}"#
    var sign = try JSONDecoder().decode(ClientSignedIn.self, from: Data(wire.utf8))
    if local {
        sign.subject.local = true
        sign.subject.device = computer
        sign.admission = nil
    }
    return ClientLine(channel: channel, signedIn: sign)
}

func queueTrust(_ generation: String = "d") -> QueueTrust {
    .remote(hostKey: Data([1]), device: "phone", machineGeneration: "m", deviceGeneration: generation, replacementPending: false)
}

extension Outbox {
    func goOffline(_ computer: String) async throws {
        try await connectAdmitted(computer, .init(channel: CoreLine(ClosedCarrier()), local: false))
        disconnect(computer)
    }

    func connectAdmitted(_ computer: String, _ line: Line) async throws {
        let client = try queueClient(computer, TestQueueChannel(inner: line.channel))
        try await connect(computer, client: client) { queueTrust() }
    }
}
