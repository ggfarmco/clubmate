import Foundation
import XCTest

import CompanionKit

final class ModelTests: XCTestCase {
    struct Plugin: CompanionPlugin {
        let id: String
        let title = ""
        let systemImage = ""
        let requiredCommands: [String]
    }

    func testRegistryKeepsPluginsTheComputerSupports() throws {
        let registry = PluginRegistry([Plugin(id: "agents", requiredCommands: ["agents.sessions", "agents.prompt"]), Plugin(id: "git", requiredCommands: ["git.status"]), Plugin(id: "inbox", requiredCommands: [])])
        let hello = Hello(computer: ComputerInfo(id: "m", name: "M"), version: "1", commands: ["agents.prompt", "agents.sessions"], topics: [])
        XCTAssertEqual(registry.supported(by: hello).map(\.id), ["agents", "inbox"])
        XCTAssertEqual(registry.supported(by: nil).map(\.id), [])
    }

    func testInboxKeepsNewestFirstWithoutDuplicates() throws {
        var inbox = Inbox()
        let base = Date(timeIntervalSince1970: 1_000)
        for index in 0..<205 {
            inbox.add(InboxItem(notificationID: "n\(index)", computerID: "m", workspace: "w", message: "", date: base.addingTimeInterval(TimeInterval(index))))
        }
        XCTAssertFalse(inbox.add(InboxItem(notificationID: "n204", computerID: "m", workspace: "w", message: "", date: base)))
        XCTAssertEqual(inbox.items.count, 200)
        XCTAssertEqual(inbox.items.first?.notificationID, "n204")
        XCTAssertEqual(inbox.items.last?.notificationID, "n5")
        XCTAssertEqual(inbox.unread.count, 200)
    }

    func testInboxRowOpensItsPageBeforeItsSession() {
        let date = Date(timeIntervalSince1970: 0)
        let page = InboxItem(notificationID: "away", computerID: "m", workspace: "w", session: "s1", message: "", open: NotifyOpen(section: "factory", page: "morning"), date: date)
        let plain = InboxItem(notificationID: "done", computerID: "m", workspace: "w", session: "s1", message: "", date: date)

        XCTAssertEqual(page.destination, .section(id: "factory", item: "morning"))
        XCTAssertEqual(plain.destination, .session("s1"))
    }

    func testTurnEndResolveLeavesGateCardsAndAgentPostsUnread() {
        var inbox = Inbox()
        let date = Date(timeIntervalSince1970: 1_000)
        inbox.add(InboxItem(notificationID: "asks", computerID: "m", workspace: "w", session: "s1", message: "", kind: .needsInput, date: date))
        inbox.add(InboxItem(notificationID: "card", computerID: "m", workspace: "w", session: "s1", message: "", kind: .needsInput, request: "lg_1", date: date))
        inbox.add(InboxItem(notificationID: "agent", computerID: "m", workspace: "w", session: "s1", message: "", kind: .needsInput, viaAgent: true, date: date))
        XCTAssertEqual(inbox.resolve(computer: "m", session: "s1", kind: .needsInput, plain: true), ["m|asks"])
        XCTAssertEqual(inbox.unread, ["m|card", "m|agent"])
    }

    func testInboxCommandIsThePendingPermissionsCommand() throws {
        let transcript = try JSONDecoder.clubmate.decode(AgentTranscript.self, from: fixture("agents-transcript"))
        XCTAssertEqual(InboxItem.pendingCommand(transcript.entries), "go test ./...")
        XCTAssertNil(InboxItem.pendingCommand(Array(transcript.entries.prefix(6))))
    }

    @MainActor
    func testCatchUpResumesFromTheSavedCursor() async throws {
        let defaults = try XCTUnwrap(UserDefaults(suiteName: UUID().uuidString))
        let store = ComputerStore(file: nil, vault: MemoryTokenVault())
        try store.save(Computer(id: "mac1", name: "Mac", hosts: ["100.64.0.1"], port: 47621), token: "t")
        let transport = FakeTransport(reply: { request in
            switch FakeTransport.rpc(request) {
            case "workspaces": return (FakeTransport.result(workspacesJSON), 200)
            case AgentCommand.sessions:
                try await Task.sleep(for: .milliseconds(300))
                return (FakeTransport.result(#"[{"id":"agt_2","notifyEffective":"muted"}]"#), 200)
            default: return (FakeTransport.result(helloJSON), 200)
            }
        }, stream: { request in
            let after = request.value(forHTTPHeaderField: "Last-Event-ID")
            let wire = after == nil
                ? ": connected\n\nid: 7\nevent: bus\ndata: {\"seq\":7,\"topic\":\"agents.changed\",\"payload\":{}}\n\n"
                : ": connected\n\nid: 8\nevent: bus\ndata: {\"seq\":8,\"topic\":\"notify.posted\",\"workspace\":\"w\",\"payload\":{\"id\":\"n8\",\"session\":\"agt_2\",\"message\":\"m\",\"kind\":\"done\"}}\n\n"
            return (200, AsyncThrowingStream { $0.yield(Data(wire.utf8)) })
        })
        let device = DeviceIdentity(id: "d", name: "Phone", model: "iPhone")
        let first = CompanionModel(store: store, transport: transport, device: device, cursors: defaults, sleep: { _ in })
        first.start()
        try await waitUntil { first.connection("mac1")?.lastEventID == 7 }
        first.connection("mac1")?.stop()

        let second = CompanionModel(store: store, transport: transport, device: device, cursors: defaults, sleep: { _ in })
        let posted = Recorder<String>()
        second.posted = { posted.add($0.notificationID) }
        await second.catchUp(quiet: .milliseconds(50), timeout: .seconds(5))

        XCTAssertEqual(second.connection("mac1")?.state, .online)
        XCTAssertEqual(transport.requests.first { $0.url?.path == "/v1/events" && $0.value(forHTTPHeaderField: "Last-Event-ID") != nil }?.value(forHTTPHeaderField: "Last-Event-ID"), "7")
        XCTAssertEqual(second.inbox.items.map(\.notificationID), ["n8"])
        XCTAssertEqual(second.inbox.unread, [])
        XCTAssertEqual(posted.values, [])
        second.connection("mac1")?.stop()
    }

    @MainActor
    func testComputerStoreKeepsTokensInVault() throws {
        let file = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString).appending(path: "computers.json")
        let vault = MemoryTokenVault()
        let store = ComputerStore(file: file, vault: vault)
        try store.save(Computer(id: "m", name: "Mac", hosts: ["h"], port: 1, pairedAt: Date(timeIntervalSince1970: 0)), token: "cmt_secret")
        XCTAssertFalse(try String(contentsOf: file, encoding: .utf8).contains("cmt_secret"))
        XCTAssertEqual(ComputerStore(file: file, vault: vault).computers.map(\.id), ["m"])
        try store.remove("m")
        XCTAssertNil(vault.token(for: "m"))
    }

    @MainActor
    func testPairFallsToTheRelayAndStoresTicketAndKey() async throws {
        let relay = FakeRelay()
        let route = relayRoute(relay.privateKey)
        relay.answer("/v1/pair", #"{"token":"cmt_dev","relayTicket":"cmk_dev","computer":{"id":"mac1","name":"Mac Studio"}}"#)
        let store = ComputerStore(file: nil, vault: MemoryTokenVault())
        let model = CompanionModel(store: store, transport: relay.transport, device: DeviceIdentity(id: "d", name: "Phone", model: "iPhone"))
        let link = PairingLink(code: "C", hosts: ["100.64.0.1"], port: 47621, computerID: "mac1", computerName: "Mac", expiresAt: .distantFuture, relay: route, pairingTicket: "cmk_pt")

        let computer = try await model.pair(link)
        model.connection("mac1")?.stop()

        XCTAssertEqual(computer.relay, route)
        XCTAssertEqual(store.token(for: "mac1"), "cmt_dev")
        XCTAssertEqual(store.relayTicket(for: "mac1"), "cmk_dev")
        let requests = relay.transport.requests
        XCTAssertEqual(requests.first?.url?.absoluteString, "http://100.64.0.1:47621/v1/pair")
        XCTAssertEqual(requests.first?.timeoutInterval, RemoteClient.probeTimeout)
        XCTAssertEqual(requests.dropFirst().first?.value(forHTTPHeaderField: TunnelTransport.ticketHeader), "cmk_pt")
        XCTAssertEqual(relay.seen.map(\.path), ["/v1/pair"])
        let routes = try XCTUnwrap(model.connection("mac1")?.routes)
        guard routes.count == 2, case .tailnet = routes[0], case .relay(let tunnel, "mac1") = routes[1] else { return XCTFail("routes \(routes)") }
        XCTAssertEqual(tunnel.macKey, route.macKey)
        try store.remove("mac1")
        XCTAssertNil(store.relayTicket(for: "mac1"))
    }

    @MainActor
    func testATailscalePairThatTimesOutGoesToTheRelayAndAUsedCodeSaysItMayHavePaired() async throws {
        let relay = FakeRelay()
        let transport = RoutedTransport(relay: relay, tailnet: FakeTransport(reply: { _ in throw URLError(.timedOut) }))
        let link = PairingLink(code: "C", hosts: ["mac.tail1.ts.net", "100.64.0.1"], port: 47621, computerID: "mac1", computerName: "Mac", expiresAt: .distantFuture, relay: relayRoute(relay.privateKey), pairingTicket: "cmk_pt")
        let device = DeviceIdentity(id: "d", name: "Phone", model: "iPhone")
        relay.answer("/v1/pair", #"{"error":{"code":"forbidden","message":"wrong, expired or already used"}}"#, status: 403)

        do {
            _ = try await RemoteClient.pair(link, device: device, transport: transport)
            XCTFail("paired")
        } catch {
            XCTAssertEqual(error as? RemoteError, .pairingFailed(RemoteClient.mayHavePairedMessage))
        }

        relay.answer("/v1/pair", #"{"token":"cmt_dev","relayTicket":"cmk_dev","computer":{"id":"mac1","name":"Mac Studio"}}"#)
        let paired = try await RemoteClient.pair(link, device: device, transport: transport)
        XCTAssertEqual(paired.relayTicket, "cmk_dev")
        XCTAssertEqual(relay.seen.map(\.path), ["/v1/pair", "/v1/pair"])
    }

    @MainActor
    func testARelayPairWithoutARelayTicketIsRefused() async throws {
        let relay = FakeRelay()
        relay.answer("/v1/pair", #"{"token":"cmt_dev","computer":{"id":"mac1","name":"Mac Studio"}}"#)
        let store = ComputerStore(file: nil, vault: MemoryTokenVault())
        let model = CompanionModel(store: store, transport: relay.transport, device: DeviceIdentity(id: "d", name: "Phone", model: "iPhone"))
        let link = PairingLink(code: "C", hosts: [], port: 47621, computerID: "mac1", computerName: "Mac", expiresAt: .distantFuture, relay: relayRoute(relay.privateKey), pairingTicket: "cmk_pt")

        do {
            _ = try await model.pair(link)
            XCTFail("paired")
        } catch {
            XCTAssertEqual(error as? RemoteError, .pairingFailed(RemoteClient.noRelayTicketMessage))
        }
        XCTAssertTrue(store.computers.isEmpty)
    }

    @MainActor
    func testNewRelayKeyFromHelloIsStored() async throws {
        let file = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString).appending(path: "computers.json")
        let vault = MemoryTokenVault()
        let store = ComputerStore(file: file, vault: vault)
        try store.save(Computer(id: "mac1", name: "Mac Studio", hosts: ["100.64.0.1"], port: 47621, relay: relayRoute()), token: "t", relayTicket: "cmk_dev")
        let rotated = relayRoute()
        let hello = #"{"computer":{"id":"mac1","name":"Mac Studio"},"version":"1","commands":[],"topics":[],"tunnel":{"url":"https://relay.example","key":"\#(rotated.key)","kid":"\#(rotated.kid)"}}"#
        let transport = FakeTransport(reply: { request in
            (FakeTransport.result(FakeTransport.rpc(request) == "workspaces" ? workspacesJSON : hello), 200)
        }, stream: { _ in (200, AsyncThrowingStream { $0.yield(Data(": connected\n\n".utf8)) }) })
        let model = CompanionModel(store: store, transport: transport, device: DeviceIdentity(id: "d", name: "Phone", model: "iPhone"), sleep: { _ in })
        model.start()
        try await waitUntil { model.computers.first?.relay == rotated }
        model.connection("mac1")?.stop()

        XCTAssertEqual(ComputerStore(file: file, vault: vault).computers.first?.relay, rotated)
        guard case .relay(let tunnel, _)? = model.connection("mac1")?.routes.last else { return XCTFail("no relay route") }
        XCTAssertEqual(tunnel.macKey, rotated.macKey)
    }

    @MainActor
    func testComputerStoreKeepsLastSeenAcrossLaunches() async throws {
        let file = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString).appending(path: "computers.json")
        try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data(#"[{"id":"m","name":"Mac","hosts":["100.64.0.1"],"port":1,"pairedAt":"2026-10-31T10:00:00Z"}]"#.utf8).write(to: file)
        let vault = MemoryTokenVault()
        let store = ComputerStore(file: file, vault: vault)
        XCTAssertEqual(store.computers.map(\.id), ["m"])
        XCTAssertNil(store.computers[0].lastSeen)
        XCTAssertNil(store.computers[0].relay)
        XCTAssertEqual(store.computers[0].path, .auto)
        XCTAssertEqual(store.computers[0].tag.macColour, .graphite)

        let seen = Date(timeIntervalSince1970: 1_800_000_000)
        try store.seen("m", at: seen)
        try store.seen("m", at: seen.addingTimeInterval(ComputerStore.seenEvery - 1))
        XCTAssertEqual(ComputerStore(file: file, vault: vault).computers[0].lastSeen, seen)

        let connection = ComputerConnection(computer: ComputerStore(file: file, vault: vault).computers[0], token: "t", transport: FakeTransport(reply: { _ in throw URLError(.notConnectedToInternet) }))
        XCTAssertEqual(connection.presence, "offline since " + ComputerConnection.clock(seen))
        XCTAssertEqual(connection.shortPresence, "offline")
        XCTAssertEqual(connection.blocked, "Can't answer — Mac is offline · as of " + ComputerConnection.clock(seen))
        XCTAssertEqual(connection.blocked("add"), "Can't add — Mac is offline · as of " + ComputerConnection.clock(seen))
        do {
            _ = try await connection.command("backlog.add", workspace: "w", args: nil)
            XCTFail("sent offline")
        } catch {
            XCTAssertEqual(connection.failure(error, action: "add"), connection.blocked("add"))
        }
    }

    @MainActor
    func testReplayedPushDoesNotAlertAgain() async throws {
        let store = ComputerStore(file: nil, vault: MemoryTokenVault())
        try store.save(Computer(id: "m", name: "Mac", hosts: ["100.64.0.1"], port: 1), token: "t")
        let transport = FakeTransport(reply: { request in
            switch FakeTransport.rpc(request) {
            case "workspaces": (FakeTransport.result(workspacesJSON), 200)
            default: (FakeTransport.result(helloJSON), 200)
            }
        }, stream: { _ in
            let wire = [
                #"{"seq":1,"topic":"notify.posted","workspace":"w","payload":{"id":"n1","message":"m","kind":"done","pushed":true}}"#,
                #"{"seq":2,"topic":"notify.posted","workspace":"w","payload":{"id":"n2","message":"m","kind":"done"}}"#,
            ].enumerated().map { "id: \($0.offset + 1)\nevent: bus\ndata: \($0.element)\n\n" }.joined()
            return (200, AsyncThrowingStream { $0.yield(Data((": connected\n\n" + wire).utf8)) })
        })
        let model = CompanionModel(store: store, transport: transport, device: DeviceIdentity(id: "d", name: "P", model: "iPhone"), sleep: { _ in })
        let posted = Recorder<String>()
        model.posted = { posted.add($0.id) }

        model.start()

        try await waitUntil { model.inbox.items.count == 2 }
        XCTAssertEqual(posted.values, ["m|n2"])
        XCTAssertEqual(model.inbox.unread, ["m|n1", "m|n2"])
        try model.remove("m")
    }
}

extension ModelTests {
}
