import ClubmateProtocol
import CryptoKit
import Foundation
import Synchronization
import XCTest
@testable import ClubmateClient

private final class Resolver: NetworkProbe {
    let calls = Mutex(0)
    let connects = Mutex(0)
    func tailnetAddresses() -> [String] { ["100.64.1.1"] }
    func resolve(_ name: String) async -> ResolveResult {
        calls.withLock { $0 += 1 }
        return .addresses(["8.8.8.8", "100.64.1.2"])
    }
    func connect(host: String, port: Int, timeout: Duration) async -> ConnectResult {
        connects.withLock { $0 += 1 }
        XCTAssertEqual(host, "100.64.1.2")
        return .open
    }
}

private struct Diagnostic: CheckTalker {
    func open(_ route: CheckRoute) async throws -> any CheckTalk {
        guard case .host("100.64.1.2") = route else { throw LinkFailure.dns }
        return LineTalker.Talk()
    }
}

private struct Answering: CheckTalker {
    let frame: Data
    func open(_ route: CheckRoute) async throws -> any CheckTalk { try LineTalker.result(frame) }
}

@MainActor
final class ProtectedLinkTests: XCTestCase {
    let key = Tunnel.encodeKey(Data(repeating: 7, count: 32))
    let identity = DeviceIdentity(id: "phone", name: "One", model: "phone")

    func testInvitationBoundaries() throws {
        let now = Date(timeIntervalSince1970: 1000)
        let base = "clubmate://pair?v=3&id=B&c=private&e=1300&h=100.64.1.2"
        let good = base + "&k=" + key
        for bad in [base, good + "&%76=3", good + "&v=1", good + "&v=", good + "&k=" + key,
                    good + "&h=100.64.1.2", good + "&h=1.2.3.4", good + "&p=0", good + "#x",
                    good.replacingOccurrences(of: "v=3", with: "v=2"), good.replacingOccurrences(of: "v=3", with: "v=1"),
                    good.replacingOccurrences(of: "1300", with: "1000"), base + "&k=AA", good + "&id=abc"] {
            XCTAssertThrowsError(try PairingLink.parse(bad, now: now))
        }
        let link = try PairingLink.parse(good, now: now)
        XCTAssertEqual(link.publicKey, try Tunnel.decodeKey(key))
        XCTAssertThrowsError(try RecoveryLink(URL(string: good)!))
        XCTAssertThrowsError(try WitnessAddress(URL(string: "clubmate://witness?c=A&h=100.64.1.2&p=123&k=" + key)!))
        XCTAssertNoThrow(try WitnessAddress(URL(string: "clubmate://witness?c=A&h=100.64.1.2&p=123")!))
        XCTAssertNoThrow(try WitnessAddress(URL(string: "clubmate://witness?c=A")!))
        XCTAssertThrowsError(try WitnessAddress(URL(string: "clubmate://witness?h=100.64.1.2&p=123")!))
    }

    func testNoProbeWritesOrDNSRebinding() async throws {
        let file = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: file) }
        let bytes = Data("""
        [{"id":"B","name":"Mac","hosts":["a.ts.net"],"port":123,"pairedAt":"2026-01-01T00:00:00Z","key":"\(key)"}]
        """.utf8)
        try bytes.write(to: file)
        let vault = MemoryTokenVault()
        vault.setToken("token", for: "B")
        let store = ComputerStore(file: file, vault: vault)
        let before = try Data(contentsOf: file)
        let row = try XCTUnwrap(store.computers.first)
        let connection = Connection(computer: row, store: store, identity: identity, device: .mac, app: ClientApp(build: "1"))
        let check = connection.makeCheck()
        await check.run()
        XCTAssertTrue(check.failed)
        XCTAssertThrowsError(try store.existingSigner(for: "B"))
        XCTAssertEqual(try Data(contentsOf: file), before)
        let resolver = Resolver()
        let test = ConnectionCheck(hosts: row.hosts + ["100.64.1.2"], port: 123, transport: URLSessionTransport(), policy: .tailnet,
            probe: resolver, talker: Diagnostic(), computer: "B", device: .mac)
        await test.run()
        XCTAssertFalse(test.failed, test.text)
        XCTAssertEqual(resolver.connects.withLock { $0 }, 1)
        XCTAssertFalse(test.steps.contains { $0.verdict == .running })
        XCTAssertEqual(Set(test.steps.map(\.id)).count, test.steps.count)
        XCTAssertEqual(resolver.calls.withLock { $0 }, 1)
        let endpoint = try await HostPolicy.tailnet.endpoint("https://server.example:8443", port: 9, probe: resolver)
        let upgrade = WebSocketChannel.outerRequest(endpoint)
        XCTAssertTrue(upgrade.allHTTPHeaderFields?.isEmpty ?? true)
        XCTAssertNil(upgrade.httpBody)
        XCTAssertNil(upgrade.url?.query)
        XCTAssertEqual(endpoint.absoluteString, "wss://server.example:8443/v2/stream")
        XCTAssertEqual(resolver.calls.withLock { $0 }, 1)
        for bad in ["https://user@a.example", "https://a.example?c=private", "https://a.example/path", "http://a.example"] {
            XCTAssertNil(HostPolicy.tailnet.https(bad))
        }
    }

    func testProofAndWitness() async throws {
        let access = LineAccess(token: "token", device: "phone", signer: .init())
        let dial = LineDial(hosts: [], port: 1, key: nil, access: access, transport: URLSessionTransport(), originalTicket: "cmk_original")
        let calls = Mutex<[String]>([])
        do {
            let _: Bool = try await dial.authenticated { proof in
                calls.withLock { $0.append(proof.relayTicket ?? "-") }
                throw AdmissionProblem.proofRequired
            }
            XCTFail()
        } catch { XCTAssertEqual(error as? LinkFailure, .missingProof) }
        XCTAssertEqual(calls.withLock { $0 }, ["-", "cmk_original"])
        var probe = access
        probe.probe = true
        let pair = try TunnelTestResponder.pair()
        let request = try probe.request(on: pair.device)
        XCTAssertEqual(request.url?.path, "/v3/probe")
        XCTAssertEqual(request.httpMethod, "POST")
        let witness = try WitnessAddress(URL(string: "clubmate://witness?c=CODE")!)
        func challenge(_ code: String) -> Data {
            let proof = WitnessAddress.proof(of: code, side: "computer", on: pair.mac).base64EncodedString()
            return Data(#"{"computer":"B","check":"nonce","code":"\#(proof)"}"#.utf8)
        }
        let msg = challenge("CODE")
        XCTAssertNil(WitnessAddress.challengeRequest().httpBody)
        XCTAssertThrowsError(try witness.answer(msg, on: pair.device, selected: "C", access: access))
        XCTAssertThrowsError(try witness.answer(challenge("OTHER"), on: pair.device, selected: "B", access: access))
        // Another computer with the same key took the next connection: no token for it.
        XCTAssertThrowsError(try witness.answer(msg, on: TunnelTestResponder.pair().device, selected: "B", access: access))
        let reply = try witness.answer(msg, on: pair.device, selected: "B", access: access)
        XCTAssertEqual(reply.value(forHTTPHeaderField: "Authorization"), "Bearer token")
        let fields = try JSONDecoder().decode([String:String].self, from: XCTUnwrap(reply.httpBody))
        XCTAssertEqual(fields["check"], "nonce")
        XCTAssertNil(fields["token"])
        let sig = try XCTUnwrap(Data(base64Encoded: fields["signature"]!))
        XCTAssertTrue(access.signer.publicKey.isValidSignature(sig, for: LineAccess.signed(pair.mac.keys.h2, device: "phone")))
    }

    func testDiagnosticsAndIndependentClocks() throws {
        for code: URLError.Code in [.serverCertificateHasBadDate, .serverCertificateNotYetValid,
                                    .serverCertificateUntrusted, .serverCertificateHasUnknownRoot] {
            XCTAssertEqual(LinkFailure.from(URLError(code)), .certificate)
        }
        let failures: [LinkFailure] = [.offline, .dns, .tailscaleOff, .localNetworkDenied, .noAnswer(4), .refused(123),
            .silent(10), .slow, .relayDown, .notAtRelay, .revoked, .relayRevoked, .keyMissing, .keyLocked, .unknownKey,
            .wrongKey, .certificate, .appTooOld, .computerTooOld, .keyUnreadable, .missingProof, .unrecognised, .closed]
        for failure in failures {
            for device in [LinkDevice.phone, .mac, .pad] {
                let words = failure.words(computer: "B", device: device)
                XCTAssertFalse(words.detail.isEmpty)
                XCTAssertFalse(words.hint?.isEmpty ?? true)
            }
        }
        XCTAssertThrowsError(try LineTalker.result(Data()))
        let now = SuspendingClock.now
        var quiet = Liveness(at: now)
        guard case .ping = quiet.step(at: now + .seconds(5)) else { return XCTFail() }
        quiet.finishSending(at: now + .seconds(5), ping: true)
        var busy = quiet
        busy.hear(at: now + .seconds(14))
        guard case .dead = quiet.step(at: now + .seconds(15)), case .wait = busy.step(at: now + .seconds(15)) else { return XCTFail() }
    }
}

private actor PairPeer: HTTPTransport {
    nonisolated let key = Curve25519.KeyAgreement.PrivateKey()
    private var channel: TunnelChannel?
    private(set) var submissions = 0
    private(set) var protocols: [Int] = []
    let drop: Bool
    init(drop: Bool) { self.drop = drop }

    func stream(_ request: URLRequest) async throws -> (HTTPURLResponse, AsyncThrowingStream<Data, any Error>) {
        throw LinkFailure.closed
    }

    func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let url = try XCTUnwrap(request.url)
        if url.path == "/healthz" {
            return (Data(), HTTPURLResponse(url: url, statusCode: 200, httpVersion: nil, headerFields: nil)!)
        }
        let wire = try XCTUnwrap(request.httpBody)
        let response = HTTPURLResponse(url: url, statusCode: 200, httpVersion: nil,
            headerFields: [TunnelTransport.relayHeader:"1", TunnelTransport.channelHeader:"ch_test"])!
        XCTAssertNil(request.value(forHTTPHeaderField: "Authorization"))
        XCTAssertNil(wire.range(of: Data("private-code".utf8)))
        if url.path == "/v1/d/open" {
            let (ch, reply) = try TunnelTestResponder.respond(channel: "ch_test", msg1: wire, statics: [key])
            channel = ch
            return (reply, response)
        }
        let ch = try XCTUnwrap(channel)
        let message = try XCTUnwrap(ch.readMessages(wire).first)
        let (head, body) = try TunnelPack.unpack(message, dict: ch.dict)
        let inner = try JSONDecoder().decode(TunnelRequestHead.self, from: XCTUnwrap(head))
        if inner.path == "/v3/probe" {
            XCTAssertEqual(inner.method, "POST")
            let params = try XCTUnwrap(JSONSerialization.jsonObject(with: body) as? [String:Any])
            XCTAssertEqual(Set(params.keys), ["key", "sign", "protocol"])
            let version = params["protocol"] as? Int ?? -1
            protocols.append(version)
            let reason = version < 1 ? "appTooOld" : ""
            let data = try JSONSerialization.data(withJSONObject: ["reason":reason, "path":"relay", "step":reason.isEmpty ? "events" : "hello", "plugins":[]])
            let (plain, flags) = try TunnelPack.packReply(.init(status: 200), body: data, dict: ch.dict, deflate: false)
            return (try ch.sealAnswer(type: .reply, flags: flags, re: message.msg, seq: 0, plain: plain), response)
        }
        XCTAssertEqual(inner.path, "/v2/pair")
        XCTAssertEqual(inner.method, "POST")
        struct Pair: Decodable {
            let operation, code: String
            let key, sign: Data
            let device: DeviceIdentity
        }
        let pair = try JSONDecoder().decode(Pair.self, from: body)
        XCTAssertEqual(pair.code, "private-code")
        let signer = try Curve25519.Signing.PublicKey(rawRepresentation: pair.key)
        XCTAssertTrue(signer.isValidSignature(pair.sign, for: LineAccess.signed(ch.keys.h2, device: pair.device.id)))
        submissions += 1
        if drop { throw URLError(.networkConnectionLost) }
        let result = Data("""
        {"computer":{"id":"B","name":"B"},"token":"token","relayTicket":"cmk_original",
         "admission":{"operation":"\(pair.operation)","machineGeneration":"m","deviceGeneration":"d"}}
        """.utf8)
        let (plain, flags) = try TunnelPack.packReply(.init(status: 200), body: result, dict: ch.dict, deflate: false)
        return (try ch.sealAnswer(type: .reply, flags: flags, re: message.msg, seq: 0, plain: plain), response)
    }
}

extension ProtectedLinkTests {
    func testProtectedPairAndLostReceipt() async throws {
        for drop in [false, true] {
            let peer = PairPeer(drop: drop)
            let pub = peer.key.publicKey.rawRepresentation
            let link = try PairingLink.parse("clubmate://pair?v=3&c=private-code&id=B&k=\(Tunnel.encodeKey(pub))&kid=\(Tunnel.keyID(pub))&pt=cmk_temp&r=https://relay.example&e=\(Int(Date.now.timeIntervalSince1970)+240)")
            let store = ComputerStore(file: nil, vault: MemoryTokenVault())
            do {
                _ = try await link.pair(in: store, identity: identity, device: .mac, transport: peer)
                XCTFail("Mac used relay")
            } catch { XCTAssertEqual(error as? PairingLink.Problem, .noTailnetHost) }
            do {
                _ = try await link.pair(in: store, identity: identity, device: .phone, transport: peer)
                XCTAssertFalse(drop)
                XCTAssertEqual(try store.token(for: "B"), "token")
                XCTAssertEqual(store.trust(for: "B")?.generation, "d")
            } catch {
                XCTAssertTrue(drop, String(describing: error))
                XCTAssertNotNil(store.attempt(for: "B"))
                XCTAssertThrowsError(try store.token(for: "B"))
            }
            let count = await peer.submissions
            XCTAssertEqual(count, 1)
        }
    }
}

private final class Pipe: LineCarrier {
    let hostKey: Data? = nil
    let incoming: AsyncThrowingStream<Data, any Error>
    private let feed: AsyncThrowingStream<Data, any Error>.Continuation
    let sent = Mutex<[String]>([])
    init() { (incoming, feed) = AsyncThrowingStream.makeStream() }
    func close() { feed.finish() }
    func input(_ text: String) { feed.yield(Data((text + "\n").utf8)) }
    func send(_ bytes: Data) async throws {
        let text = String(decoding: bytes, as: UTF8.self)
        sent.withLock { $0.append(text) }
        if text.contains("client.sign-in") {
            input(#"{"id":1,"result":{"computer":{"id":"B","name":"Mac"},"core":{"version":"1","protocol":1,"minProtocol":1},"subject":{"person":"owner","device":"phone","local":false,"kind":"app","rights":["owner"]},"plugins":[],"caps":[]}}"#)
        }
    }
}

extension ProtectedLinkTests {
    func testRemoteConfirmAndWithdrawal() async throws {
        let pipe = Pipe()
        let line = CoreLine(pipe, remote: true)
        let life = Task { await line.run() }
        let started = Mutex<[String]>([])
        try await line.installConfirmationHandler { params in
            let id = try XCTUnwrap(params["id"]?.stringValue)
            started.withLock { $0.append(id) }
            if id != "yes" {
                do { try await Task.sleep(for: .seconds(60)) }
                catch { started.withLock { $0.append("cancelled-" + id) } }
            }
            return true
        }
        _ = try await line.signIn(ClientApp(build: "1", caps: [ClientProtocol.uiConfirm]), timeout: .seconds(1))
        func ask(_ id: String, _ rpc: Int) {
            pipe.input(#"{"method":"ui.confirm","id":\#(rpc),"params":{"id":"\#(id)","command":"p.run","args":{"x":"one"},"timeoutMs":60000}}"#)
        }
        func until(_ condition: () -> Bool) async throws {
            for _ in 0..<200 {
                if condition() { return }
                try await Task.sleep(for: .milliseconds(5))
            }
            XCTFail("Timeout")
        }
        ask("early", 43)
        try await until { pipe.sent.withLock { $0.joined().contains("-32601") } }
        XCTAssertTrue(started.withLock { $0.isEmpty })
        line.admitConfirmation()
        ask("first", 44)
        try await until { started.withLock { $0.contains("first") } }
        pipe.input(#"{"method":"ui.confirm.cancelled","params":{"id":"first"}}"#)
        try await until { started.withLock { $0.contains("cancelled-first") } }
        ask("yes", 45)
        try await until { pipe.sent.withLock { $0.joined().contains("approved") } }
        pipe.input(#"{"method":"browser.call","id":46}"#)
        try await until { pipe.sent.withLock { $0.joined().contains("\"id\":46") } }
        ask("last", 47)
        try await until { started.withLock { $0.contains("last") } }
        line.retire()
        _ = await life.value
        try await until { started.withLock { $0.contains("cancelled-last") } }
        let wire = pipe.sent.withLock { $0.joined() }
        XCTAssertFalse(wire.contains("\"id\":44"))
        XCTAssertFalse(wire.contains("\"id\":47"))
        XCTAssertTrue(wire.contains("\"approved\":true"))
        let ready = await line.readyForConfirmation
        XCTAssertFalse(ready)
    }
}

extension ProtectedLinkTests {
    func testMigrationPinsGenerationsAndOperation() throws {
        let file = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: file) }
        let bytes = Data(#"[{"id":"B","name":"Mac","hosts":[],"port":123,"pairedAt":"2026-01-01T00:00:00Z"}]"#.utf8)
        try bytes.write(to: file)
        let vault = MemoryTokenVault()
        let store = ComputerStore(file: file, vault: vault)
        let recovery = try RecoveryLink(URL(string: "clubmate://recover?id=B&k=" + key)!)
        XCTAssertThrowsError(try recovery.recover(in: store, selected: "C"))
        try recovery.recover(in: store, selected: "B")
        XCTAssertThrowsError(try recovery.recover(in: store, selected: "B"))
        XCTAssertThrowsError(try store.witnessKey(for: "B"))
        let old = try Tunnel.decodeKey(key)
        let next = Data(repeating: 9, count: 32)
        func proof(_ machine: String, _ device: String, _ op: String) throws -> LineAdmission {
            try JSONDecoder().decode(LineAdmission.self, from: JSONSerialization.data(withJSONObject:
                ["machineGeneration":machine,"deviceGeneration":device,"operation":op]))
        }
        let original = try proof("m", "d", "import")
        try store.acceptSignIn(original, for: "B", authenticatedBy: old, current: next)
        let restored = ComputerStore(file: file, vault: vault)
        XCTAssertNotNil(QueueTrust.verified("B", device: "phone", in: restored))
        XCTAssertThrowsError(try restored.acceptSignIn(proof("x","d","import"), for: "B", authenticatedBy: next, current: next))
        for bad in try [proof("m","x","import"),proof("m","d","x")] {
            XCTAssertThrowsError(try restored.acceptSignIn(bad, for: "B", authenticatedBy: next, current: old))
        }
        try restored.acceptSignIn(original, for: "B", authenticatedBy: next, current: next)
        XCTAssertEqual(restored.trust(for: "B")?.currentKey, next)
        // "Make a new relay key" gives the computer a new generation. The device stays paired.
        let rotated = Data(repeating: 7, count: 32)
        try restored.acceptSignIn(proof("m2","d","import"), for: "B", authenticatedBy: next, current: rotated)
        try restored.acceptSignIn(proof("m2","d","import"), for: "B", authenticatedBy: rotated, current: rotated)
        XCTAssertThrowsError(try restored.acceptSignIn(proof("m2","d","import"), for: "B", authenticatedBy: next, current: rotated))
    }
}

extension ProtectedLinkTests {
    /// The frames are what plugins/remote/probe.go sends.
    func testRemoteCheckPassesOnlyWithAnAnswerOfTheCore() async {
        func check(_ frame: String) async -> ConnectionCheck {
            let check = ConnectionCheck(hosts: ["100.64.1.2"], port: 1, transport: URLSessionTransport(), policy: .tailnet, probe: Resolver(), talker: Answering(frame: Data(frame.utf8)), computer: "B", device: .phone)
            check.hasRestart = { _ in false }
            await check.run()
            return check
        }
        let good = await check(#"{"path":"https","step":"events","reason":"","plugins":[]}"#)
        XCTAssertFalse(good.failed, good.text)
        let stopped = await check(#"{"path":"https","step":"events","reason":"","plugins":[{"id":"agents","name":"Agents","page":true,"version":"1","state":"failed","lastError":"exit status 2"}]}"#)
        let row = stopped.steps.first { $0.id == "plugin:agents" }
        XCTAssertEqual(row?.title, "Agents stopped")
        XCTAssertEqual(row?.detail, "exit status 2")
        XCTAssertTrue(row?.hint?.contains("clubmate plugin restart agents") == true)
        for frame in [#"{"path":"https","step":"hello","reason":""}"#, #"{"path":"https","step":"events","reason":"coreSilent"}"#, #"{"path":"https","step":"hello","reason":"appTooOld"}"#, #"{"path":"https","step":"events","reason":"new"}"#] {
            let check = await check(frame)
            XCTAssertTrue(check.failed, frame)
            XCTAssertNotEqual(check.steps.first { $0.id == "events" }?.verdict, .pass, frame)
        }
    }

    func testPathsFallOverOnlyWithTrust() {
        let paths = PathSelector(choice: .auto, paths: [.https,.tailnet,.relay])
        XCTAssertEqual(paths.order, [.https,.tailnet,.relay])
        for failure in [LinkFailure.wrongKey, .certificate, .missingProof, .unknownKey, .unrecognised] {
            XCTAssertFalse(failure.fallsOver)
            XCTAssertNil(paths.next(after: .https, failed: failure))
        }
    }

    func testProbeDoesNotRetryOrSendProof() async throws {
        var access = LineAccess(token: "token", device: "phone", signer: .init())
        access.probe = true
        let dial = LineDial(hosts: [], port: 1, key: nil, access: access, transport: URLSessionTransport(), originalTicket: "cmk_original")
        let calls = Mutex(0)
    let connects = Mutex(0)
        do {
            let _: Bool = try await dial.authenticated { proof in
                calls.withLock { $0 += 1 }
                XCTAssertNil(proof.relayTicket)
                throw AdmissionProblem.proofRequired
            }
            XCTFail()
        } catch { XCTAssertEqual(error as? LinkFailure, .missingProof) }
        XCTAssertEqual(calls.withLock { $0 }, 1)
    }
}

extension ProtectedLinkTests {
    func testRelayProbeComparesActualClientProtocolWithoutSigningIn() async throws {
        let peer = PairPeer(drop: false)
        let pub = peer.key.publicKey.rawRepresentation
        let route = RelayRoute(url: URL(string: "https://relay.example")!, key: Tunnel.encodeKey(pub), kid: Tunnel.keyID(pub))
        let row = Computer(id: "B", name: "B", hosts: [], port: 123, relay: route)
        let file = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: file) }
        let store = ComputerStore(file: file, vault: MemoryTokenVault())
        try store.save(row, token: "token", relayTicket: "cmk_original")
        let bytes = try Data(contentsOf: file)
        let before = store.trust(for: "B")
        for version in [0, 1, 2] {
            let app = ClientApp(build: "1", protocol: version, caps: ["ui.confirm", "nav"])
            let connection = Connection(computer: row, store: store, identity: identity, device: .phone, app: app, transport: peer)
            let check = connection.makeCheck()
            await check.run()
            XCTAssertEqual(check.failed, version < 1, check.text)
            if version == 0 { XCTAssertTrue(check.text.contains("too old"), check.text) }
            XCTAssertNil(connection.signedIn)
            XCTAssertEqual(store.trust(for: "B"), before)
            XCTAssertEqual(try Data(contentsOf: file), bytes)
        }
        let versions = await peer.protocols
        XCTAssertEqual(versions, [0,1,2])
    }
}
