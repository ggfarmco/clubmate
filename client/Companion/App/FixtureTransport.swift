import CryptoKit
import Foundation
import OSLog
import Synchronization
import UIKit

import CompanionKit

final class FixtureTransport: HTTPTransport {
    private let servers: [String: FixtureServer]
    private let fallback: FixtureServer
    private let offline: ContinuousClock.Instant?
    private let latency: Duration
    private let jitter: Int
    private static let signposter = OSSignposter(subsystem: "com.clubmate.companion.perf", category: .pointsOfInterest)
    private static let log = Logger(subsystem: "com.clubmate.companion.perf", category: "request")
    private let offlineHosts = Mutex<[String: ContinuousClock.Instant]>([:])
    private static let traffic = Mutex<(open: Int, last: ContinuousClock.Instant)>((0, .now))

    static var idle: Duration {
        traffic.withLock { $0.open > 0 ? .zero : .now - $0.last }
    }
    #if DEBUG
    private let channels = Mutex<(opened: Int, open: [String: (TunnelChannel, FixtureServer)])>((0, [:]))
    #endif

    init(directory: URL, offlineAfter: Duration? = nil, demo: Bool = false) {
        fallback = FixtureServer(directory: directory, mac: .studio, demo: demo)
        servers = [FixtureMac.pro.host: FixtureServer(directory: directory, mac: .pro, demo: demo), FixtureMac.air.host: FixtureServer(directory: directory, mac: .air, demo: demo)]
        offline = offlineAfter.map { .now + $0 }
        latency = .milliseconds(FixtureFlags.object(forKey: "latency") == nil ? 120 : FixtureFlags.integer(forKey: "latency"))
        jitter = max(FixtureFlags.integer(forKey: "latencyJitter"), 0)
    }

    private func server(_ request: URLRequest) -> FixtureServer {
        servers[request.url?.host() ?? ""] ?? fallback
    }

    private func deadline(_ request: URLRequest) -> ContinuousClock.Instant? {
        let host = request.url?.host() ?? ""
        guard host == FixtureMac.air.host else { return offline }
        return offlineHosts.withLock { $0[host] }
    }

    private func reachable(_ request: URLRequest) throws {
        if let deadline = deadline(request), ContinuousClock.now >= deadline { throw URLError(.cannotConnectToHost, userInfo: [NSLocalizedDescriptionKey: "Could not connect to the server."]) }
    }

    func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let name = Self.describe(request)
        let state = Self.signposter.beginInterval("request", id: Self.signposter.makeSignpostID(), "\(name, privacy: .public)")
        Self.log.info("begin \(name, privacy: .public)")
        Self.traffic.withLock { $0.open += 1 }
        defer {
            Self.traffic.withLock { $0 = ($0.open - 1, .now) }
            Self.signposter.endInterval("request", state)
            Self.log.info("end \(name, privacy: .public)")
        }
        try await Task.sleep(for: latency + .milliseconds(jitter > 0 ? Int.random(in: 0...jitter) : 0))
        try reachable(request)
        #if DEBUG
        if request.url?.host() == FixtureMac.relayHost { return try await relay(request) }
        #endif
        let (status, body) = await server(request).handle(path: request.url?.path() ?? "", body: request.httpBody ?? Data())
        guard status != 0 else { throw URLError(.timedOut) }
        return (body, HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1", headerFields: nil)!)
    }

    private static func describe(_ request: URLRequest) -> String {
        let path = request.url?.path() ?? ""
        guard let body = request.httpBody, let fields = try? JSONSerialization.jsonObject(with: body) as? [String: Any] else { return path }
        let params = fields["params"] as? [String: Any] ?? [:]
        let command = params["id"] as? String ?? ""
        let args = (params["args"]).flatMap { try? JSONSerialization.data(withJSONObject: $0, options: [.sortedKeys]) }.map { String(decoding: $0, as: UTF8.self) } ?? ""
        return "\(path) \(fields["method"] as? String ?? "") \(command) \(args.prefix(160))"
    }

    func stream(_ request: URLRequest) async throws -> (HTTPURLResponse, AsyncThrowingStream<Data, any Error>) {
        try reachable(request)
        #if DEBUG
        if request.url?.host() == FixtureMac.relayHost { return try await relayStream(request) }
        #endif
        if request.url?.host() == FixtureMac.air.host {
            offlineHosts.withLock { $0[FixtureMac.air.host] = $0[FixtureMac.air.host] ?? .now + .seconds(3) }
        }
        let server = server(request)
        let stream = await server.subscribe()
        if let deadline = deadline(request) {
            Task {
                try? await Task.sleep(until: deadline)
                await server.drop()
            }
        }
        return (HTTPURLResponse(url: request.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!, stream)
    }
}

#if DEBUG
extension FixtureTransport {
    private static let relayKey = try! Curve25519.KeyAgreement.PrivateKey(rawRepresentation: Data((1...32).map { UInt8($0) }))

    private func relayResponse(_ request: URLRequest, _ status: Int, _ header: [String: String] = [:]) -> HTTPURLResponse {
        HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1", headerFields: header.merging([TunnelTransport.relayHeader: "1"]) { first, _ in first })!
    }

    private func relayServer(ticket: String?) -> FixtureServer? {
        let all = [FixtureMac.studio.id: fallback, FixtureMac.pro.id: servers[FixtureMac.pro.host], FixtureMac.air.id: servers[FixtureMac.air.host]]
        guard let ticket, let id = ticket.split(separator: "_", maxSplits: 1).last.map(String.init), ticket.hasPrefix("pt_") || ticket.hasPrefix("rt_") else { return nil }
        return all[id] ?? nil
    }

    private func inner(_ request: URLRequest) throws -> (TunnelChannel, FixtureServer, TunnelRequestHead, Data, UInt32)? {
        guard let id = request.value(forHTTPHeaderField: TunnelTransport.channelHeader), let open = channels.withLock({ $0.open[id] }) else { return nil }
        let (ch, server) = open
        guard let message = try ch.readMessages(request.httpBody ?? Data()).first else { throw URLError(.badServerResponse) }
        let (head, body) = try TunnelPack.unpack(message, dict: ch.dict)
        let decoded = try JSONDecoder().decode(TunnelRequestHead.self, from: head ?? Data())
        return (ch, server, decoded, body, message.msg)
    }

    private func relay(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        switch request.url?.path() {
        case "/healthz":
            return (Data("ok".utf8), relayResponse(request, 200))
        case "/v1/d/open":
            guard !FixtureFlags.bool(forKey: "relayRevoked"), let server = relayServer(ticket: request.value(forHTTPHeaderField: TunnelTransport.ticketHeader)) else { return (Data(), relayResponse(request, 401)) }
            let id = channels.withLock { state in
                state.opened += 1
                return "ch_fx\(state.opened)"
            }
            let (ch, msg2) = try TunnelResponder.respond(channel: id, msg1: request.httpBody ?? Data(), statics: [Self.relayKey])
            channels.withLock { $0.open[id] = (ch, server) }
            return (msg2, relayResponse(request, 200, [TunnelTransport.channelHeader: id]))
        case "/v1/d/call":
            guard let found = try inner(request) else { return (Data(), relayResponse(request, 410)) }
            let (ch, server, head, body, re) = found
            let path = URLComponents(string: head.path)?.path ?? head.path
            let (status, reply) = await server.handle(path: path, body: body)
            let (plain, flags) = try TunnelPack.packReply(TunnelReplyHead(status: status, header: ["Content-Type": "application/json"]), body: reply, dict: ch.dict, deflate: head.deflate)
            return (try ch.sealAnswer(type: .reply, flags: flags, re: re, seq: 0, plain: plain), relayResponse(request, 200))
        default:
            return (Data(), relayResponse(request, 404))
        }
    }

    private func relayStream(_ request: URLRequest) async throws -> (HTTPURLResponse, AsyncThrowingStream<Data, any Error>) {
        guard let found = try inner(request) else { return (relayResponse(request, 410), AsyncThrowingStream { $0.finish() }) }
        let (ch, server, _, _, re) = found
        let events = await server.subscribe()
        if let deadline = deadline(request) {
            Task {
                try? await Task.sleep(until: deadline)
                await server.drop()
            }
        }
        let (out, continuation) = AsyncThrowingStream<Data, any Error>.makeStream()
        let pump = Task {
            do {
                var seq: UInt32 = 0
                for try await chunk in events {
                    let (plain, flags) = try TunnelPack.pack(head: nil, body: chunk, dict: ch.dict, deflate: true)
                    continuation.yield(Data("data: \(try ch.sealAnswer(type: .chunk, flags: flags, re: re, seq: seq, plain: plain).base64EncodedString())\n".utf8))
                    seq += 1
                }
                continuation.finish()
            } catch {
                continuation.finish(throwing: error)
            }
        }
        continuation.onTermination = { _ in pump.cancel() }
        return (relayResponse(request, 200, ["Content-Type": "text/event-stream"]), out)
    }
}
#endif

struct FixtureMac: Sendable {
    static let relayHost = "relay.clubmate.test"
    static let relayKey = "B6N8vBQgk8i3VdwbEOhstCY3StFqqFPtC9_AsrhtHHw"
    static let relayKid = "aaa8fff703b50b22"
    static let homeWorkspace = "prj_00000000000000f0"

    static let studio = FixtureMac(id: "mac-mock", name: "Mac Studio", colour: "blue", model: "desktop", host: "100.101.1.2", workspaces: [("prj_00000000000000f1", "shop"), ("prj_00000000000000f2", "clubmate")])
    static let pro = FixtureMac(id: "mac-pro", name: "MacBook Pro", colour: "magenta", model: "laptop", host: "100.101.1.3", workspaces: [("prj_00000000000000f3", "infra")])
    static let air = FixtureMac(id: "mac-air", name: "MacBook Air", colour: "graphite", model: "laptop", host: "100.101.1.4", workspaces: [("prj_00000000000000f4", "shop-api")])

    let id: String
    let name: String
    let colour: String
    let model: String
    let host: String
    let workspaces: [(id: String, name: String)]

    var link: String {
        "clubmate://pair?v=1&c=ABCDEF&h=\(host)&p=47622&id=\(id)&n=\(name.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? name)&e=4000000000"
    }
}

actor FixtureServer {
    private let mac: FixtureMac
    private let demo: Bool
    private let workspace: String
    private var colour: String
    private var ownName: String?

    private var sessions: [[String: JSONValue]] = []
    private var agentModels: JSONValue = .null
    private lazy var olderRows: [[String: JSONValue]] = closed?.rows ?? Self.olderRows(sessions.first)
    private lazy var closed: ClosedFixture? = ClosedFixture.on ? sessions.first.map { template in
        ClosedFixture { Self.listKeyed(Self.session(template, id: $0, title: $1, status: "closed", ago: $2 * 3_600)) }
    } : nil
    private var others: [[String: JSONValue]] = []
    private var transcripts: [String: [String: JSONValue]] = [:]
    private var askFlow = AskDocFixture.Flow()
    private var tasks: [[String: JSONValue]] = []
    private let cursorEpoch = "fx.\(UUID().uuidString.prefix(8))"
    private var taskSeq = 1
    private var taskRevs: [JSONValue: Int] = [:]
    private var renamed = false
    private var docs: [String: JSONValue] = [:]
    private var docsList: [JSONValue] = []
    private var sessionDocs: [String: [String]] = [:]
    private var docRevs: [String: Int] = [:]
    private var turns: [String: Task<Void, Never>] = [:]
    private var subscribers: [AsyncThrowingStream<Data, any Error>.Continuation] = []
    private var uiSections: JSONValue = .array([])
    private var uiViews: [String: (rev: Int, tree: JSONValue)] = [:]
    private var decide: DecideFixture?
    private var wikiSelected = WikiFixture.pages[0].id
    private var wikiQuery = ""
    private var needs: NeedsFixture?
    private var factoryDrifted = false
    private var factoryAnswers = 0
    private var factoryWorker = "Dev-1"
    private var gateTrusted: [String: JSONValue] = [:]
    private var streams = 0
    private var seq = 100
    private var notified = false
    private var streaming: Task<Void, Never>?
    private var streamed = 0
    private var voice: JSONValue = .null
    private var voicePhase = "listening"
    private var voiceMode = "assistant"
    private var voiceRev = 0
    private var voiceChunks = 0
    private var voiceModeOn = false
    private var voiceModeDevice = ""
    private var voiceModeSession = ""
    private var voiceModeRev = 1
    private var voiceModeQuiet = false
    private var voiceModeLoop: Task<Void, Never>?
    private var runAnswers: [String: String] = [:]
    private var prefills: [String: [JSONValue]] = [:]
    private var asideSeq = 0
    private let awakeScene = FixtureFlags.string(forKey: "awake") ?? "off"
    private lazy var awakeMode = ["hours": "hours", "armed": "agents", "on": "on"][awakeScene] ?? ""
    private lazy var awakeHours = awakeScene == "hours" ? 4 : 0
    private lazy var awakeUntil: Date? = awakeScene == "hours" ? Date.now.addingTimeInterval(4 * 3600) : nil

    init(directory: URL, mac: FixtureMac, demo: Bool = false) {
        self.mac = mac
        self.demo = demo
        workspace = mac.workspaces[0].id
        colour = mac.colour
        let decode = { (name: String) in
            (try? JSONDecoder().decode(JSONValue.self, from: Data(contentsOf: directory.appending(path: name)))) ?? .null
        }
        let list = decode("agents-sessions.json").arrayValue ?? []
        agentModels = decode("agents-models.json")
        var sessions: [[String: JSONValue]] = []
        for (index, value) in list.enumerated() {
            guard case .object(var fields) = value else { continue }
            let stamp = Self.stamp(ago: [90, 1_500, 86_400][min(index, 2)])
            fields["createdAt"] = stamp
            fields["updatedAt"] = stamp
            if index == 2 { fields["title"] = .string("Bump dependencies") }
            if index == 1 { fields["afk"] = .bool(true) }
            if index == 1, let parent = list.first?["id"] { fields["parentSession"] = parent }
            if case .object(var summary) = fields["pendingSummary"] ?? .null {
                summary["at"] = stamp
                fields["pendingSummary"] = .object(summary)
            }
            if fields["needsYouSince"] != nil { fields["needsYouSince"] = stamp }
            sessions.append(fields)
        }
        if let template = sessions.first {
            let extra: [(String, String, String, Double, String?)] = [
                ("agt_0000000000000004", "Add stock reservation expiry", "running", 240, "Editing reserve.go"),
                ("agt_0000000000000005", "Migrate cart storage", "error", 2_400, nil),
                ("agt_0000000000000006", "Bump Go to 1.25", "done", 3_700, nil),
            ]
            for (id, title, status, ago, activity) in extra {
                var record = Self.session(template, id: id, title: title, status: status, ago: ago, activity: activity)
                if id == "agt_0000000000000006" { record["review"] = .bool(true) }
                if id != "agt_0000000000000004" { record["worktree"] = .string(Self.choreWorktree) }
                sessions.append(record)
            }
            others = [Self.session(template, id: "agt_0000000000000007", title: "Draft the companion brief", status: "running", ago: 600)]
        }
        var transcripts: [String: [String: JSONValue]] = [:]
        if case .object(var first) = decode("agents-transcript.json"), let id = sessions.first?["id"]?.stringValue {
            let entries = first["entries"]?.arrayValue ?? []
            first["entries"] = .array(entries.enumerated().map { index, entry in
                guard case .object(var fields) = entry else { return entry }
                fields["at"] = Self.stamp(ago: Double(entries.count - index) * 3)
                return .object(fields)
            })
            transcripts[id] = first
        }
        if sessions.count > 1, let id = sessions[1]["id"]?.stringValue {
            transcripts[id] = ["entries": .array([
                Self.entry("user", "prompt-1", text: "Explain the checkout flow"),
                Self.entry("agent", "agent-1", text: "Checkout runs in three steps: *validate*, *reserve*, *charge* ([the retries plan](docs/checkout-retries.md)).\n\n- **validate** checks the cart\n- **reserve** holds stock for 10 minutes\n- **charge** calls the payment provider, see `docs/payments.md`; retries are #7, the stale cart badge is #9 (PR #3 is unrelated)\n\nThe flow is drawn in `docs/checkout-flow.mmd`, the numbers are in `docs/conversion.html`, the funnel in `docs/checkout-funnel.png` and the screen in `build/screens/checkout.png` (the previous version is `docs/old-flow.png`).\n\nShould I add retries to the charge step?", docLinks: ["docs/checkout-retries.md": "/Users/me/src/shop/docs/checkout-retries.md", "docs/payments.md": "/Users/me/src/shop/docs/payments.md", "docs/checkout-flow.mmd": "/Users/me/src/shop/docs/checkout-flow.mmd", "docs/conversion.html": "/Users/me/src/shop/docs/conversion.html"], docCards: [
                    Self.docCard("/Users/me/src/shop/docs/checkout-retries.md", kind: "markdown", title: "Checkout retries", presented: true),
                    Self.docCard("/Users/me/src/shop/docs/checkout-flow.mmd", kind: "mermaid", title: "checkout-flow"),
                    Self.docCard("/Users/me/src/shop/docs/conversion.html", kind: "artifact", title: "Checkout conversion"),
                ], images: [
                    Self.imageRef("/Users/me/src/shop/docs/checkout-funnel.png", width: 1200, height: 750),
                    Self.imageRef("/Users/me/src/shop/build/screens/checkout.png"),
                    Self.imageRef("/Users/me/src/shop/docs/old-flow.png"),
                ], imageLinks: ["docs/checkout-funnel.png": "/Users/me/src/shop/docs/checkout-funnel.png", "build/screens/checkout.png": "/Users/me/src/shop/build/screens/checkout.png", "docs/old-flow.png": "/Users/me/src/shop/docs/old-flow.png"], taskLinks: ["7": "Retry the charge step on 502", "9": "Cart badge shows stale count after checkout"]),
            ])]
        }
        transcripts["agt_00000000000000a1"] = ["session": .object(Self.session(sessions.first ?? [:], id: "agt_00000000000000a1", title: "Voice", status: "idle", ago: 60)), "entries": .array([
            Self.voiceEntry("voice-1", heard: "Ответь агенту в checkout: да, добавь ретраи к шагу оплаты и покрой это тестом"),
            Self.entry("agent", "agent-v1", text: "Sent to «Explain the checkout flow»."),
        ])]
        if ResultFixture.on, case .object(let result) = decode("agents-result.json") {
            transcripts["agt_0000000000000003"] = result
        }
        if FixtureFlags.string(forKey: "reopenAction") == "resume", let index = sessions.firstIndex(where: { $0["id"] == .string("agt_0000000000000003") }) {
            sessions[index]["reopen"] = .object(["id": .string("reopen"), "label": .string("Reopen"), "icon": .string("arrow.clockwise"), "command": .string("agents.resume"), "args": .object(["session": .string("agt_0000000000000003")])])
        }
        if FixtureFlags.bool(forKey: "inboxQuiet") {
            for index in sessions.indices where sessions[index]["needsYou"] == .bool(true) {
                for key in ["pending", "requests", "pendingSummary", "needsYouSince"] { sessions[index][key] = nil }
                sessions[index]["needsYou"] = .bool(false)
                sessions[index]["status"] = .string("done")
                Self.regroup(&sessions[index])
            }
        }
        if FixtureFlags.bool(forKey: "docsWaiting"), !sessions.isEmpty {
            sessions[0]["docsWaiting"] = .array([.object(["path": .string("/Users/me/src/shop/docs/conversion.html"), "kind": .string("artifact"), "title": .string("Checkout conversion"), "rel": .string("docs/conversion.html")])])
            sessions[0]["rowWord"] = .string("▤ doc")
            sessions[0]["rowLine"] = .string("▤ wants to show Checkout conversion")
        }
        let asideFixture = FixtureFlags.string(forKey: "asideFixture")
        if FixtureFlags.bool(forKey: "questionFixture") || asideFixture != nil, sessions.count > 3 {
            sessions[3]["status"] = .string("waiting")
            sessions[3]["activity"] = nil
            sessions[3]["pending"] = .array([.string("elicitation-1")])
            sessions[3]["pendingSummary"] = .object(["kind": .string("question"), "text": .string("Please answer the following questions."), "at": Self.stamp(ago: 240)])
            sessions[3]["needsYou"] = .bool(true)
            sessions[3]["needsYouSince"] = Self.stamp(ago: 240)
            Self.regroup(&sessions[3])
            transcripts["agt_0000000000000004"] = ["entries": .array([
                Self.entry("agent", "agent-q1", text: "`reserve.go` holds stock with no end date. Before I add the expiry job I need two decisions from you."),
            ] + Self.askedEntries(FixtureFlags.string(forKey: "askedFixture")) + [
                Self.questionEntry(),
            ])]
        }
        if let asideFixture, sessions.count > 3 {
            sessions[3]["canAside"] = .bool(true)
            let parent = sessions[3]
            if asideFixture != "empty" {
                var aside = Self.session(parent, id: "agt_00000000000000b1", title: "Aside · 30 minutes", status: "done", ago: 120)
                aside["parentSession"] = parent["id"]
                aside["canAside"] = nil
                aside["aside"] = .object(["anchor": .object(["elicitation": .string("elicitation-1"), "field": .number(0), "option": .string("30 minutes"), "question": .string("Hold")])])
                sessions.append(aside)
                transcripts["agt_00000000000000b1"] = ["entries": .array([
                    Self.entry("user", "aside-u1", text: "Would 30 minutes break the checkout timeout?"),
                    Self.entry("agent", "aside-a1", text: "No. The checkout page gives up after ten minutes, but the stock stays held for thirty, so a shopper who comes back within the half hour still finds the items in the cart."),
                ])]
            }
            if asideFixture == "many" {
                var aside = Self.session(parent, id: "agt_00000000000000b2", title: "Aside · “reserve.go holds stock with no end…”", status: "done", ago: 60)
                aside["parentSession"] = parent["id"]
                aside["canAside"] = nil
                aside["aside"] = .object(["anchor": .object(["message": .string("agent-q1"), "quote": .string("`reserve.go` holds stock with no end date. Before I add the expiry job I need two decisions from you:\n\n- how long a **hold** lasts\n- whether `sale_day` changes it")])])
                sessions.append(aside)
                transcripts["agt_00000000000000b2"] = ["entries": .array([])]
            }
        }
        if FixtureFlags.bool(forKey: "longTranscript") {
            transcripts["agt_0000000000000004"] = ["entries": .array(Self.longTranscript)]
        }
        if PerfFixture.on, let template = sessions.first {
            let parent = "agt_0000000000000004"
            for index in 0..<PerfFixture.sessions {
                let id = PerfFixture.id(index)
                let status = ["done", "idle", "done", "error", "running", "done", "idle"][index % 7]
                var record = Self.session(template, id: id, title: PerfFixture.title(index), status: status, ago: Double(300 + (PerfFixture.sessions - index) * 900))
                if index % 4 == 1 { record["parentSession"] = .string(parent) }
                sessions.append(record)
                transcripts[id] = ["entries": .array(Self.perfTranscript(turns: index < PerfFixture.long ? PerfFixture.turns : 2, seed: index))]
            }
            transcripts[parent] = ["entries": .array(Self.perfTranscript(turns: PerfFixture.turns, seed: 99))]
        }
        if FixtureFlags.bool(forKey: "manyImages") {
            transcripts["agt_0000000000000004"] = ["entries": .array((1...60).map { shot in
                let path = "/Users/me/src/shop/build/shots/shot-\(shot).png"
                return Self.entry("agent", "shot-\(shot)", text: "Shot \(shot)", images: [Self.imageRef(path, width: 400, height: 300)])
            })]
        }
        if FixtureFlags.bool(forKey: "smallImage") {
            transcripts["agt_0000000000000004"] = ["entries": .array([
                Self.entry("agent", "icon", text: "The icon", images: [Self.imageRef("/Users/me/src/shop/build/icon.png", width: 60, height: 40)]),
            ])]
        }
        if FixtureFlags.bool(forKey: "promptImages") {
            transcripts["agt_0000000000000004"] = ["entries": .array([
                Self.entry("user", "prompt-1", text: "The badge is cut off on the cart screen.", images: [Self.imageRef("/Users/me/src/shop/docs/checkout-funnel.png", width: 1200, height: 750)]),
                Self.entry("agent", "agent-1", text: "I see it. The row is one point too short."),
                Self.entry("user", "prompt-2", text: "", images: (1...3).map { Self.imageRef("/Users/me/src/shop/build/shots/shot-\($0).png", width: 400, height: 300) }),
            ])]
        }
        if FixtureFlags.bool(forKey: "noReply"), let template = sessions.first {
            var asks = Self.session(template, id: "agt_0000000000000051", title: "Rename the checkout labels", status: "done", ago: 240)
            asks["needsYou"] = .bool(true)
            asks["needsYouSince"] = Self.stamp(ago: 240)
            asks["question"] = .string("Keep the old label for guests?")
            asks["pendingSummary"] = .object(["kind": .string("question"), "text": .string("Keep the old label for guests?"), "at": Self.stamp(ago: 240)])
            asks["noReply"] = .string("clear")
            Self.regroup(&asks)
            var unread = Self.session(template, id: "agt_0000000000000052", title: "Update the price table", status: "done", ago: 600)
            unread["endWords"] = .object(["turn": .number(1), "text": .string("Tell me if the yearly plan stays at the old price.")])
            Self.regroup(&unread)
            sessions += [asks, unread]
            transcripts["agt_0000000000000051"] = ["entries": .array([Self.entry("user", "p", text: "Rename the labels"), Self.entry("agent", "a", text: "The labels are renamed.\n\nKeep the old label for guests?")])]
            transcripts["agt_0000000000000052"] = ["entries": .array([Self.entry("user", "p", text: "Update the prices"), Self.entry("agent", "a", text: "The table is updated. Tell me if the yearly plan stays at the old price.")])]
        }
        if FixtureFlags.bool(forKey: "openFixture"), let template = sessions.first {
            for (id, title, ago, report, items) in Self.openSessions {
                var record = Self.session(template, id: id, title: title, status: "done", ago: ago)
                let open = items.count
                if open > 0 {
                    Self.countOpen(&record, items.map(JSONValue.object))
                    record["openSince"] = Self.stamp(ago: ago)
                } else if id == "agt_0000000000000023" {
                    record["mayAsk"] = .bool(true)
                }
                Self.regroup(&record)
                sessions.append(record)
                var entries = [Self.entry("user", "open-prompt", text: "Rework it"), Self.entry("agent", "open-report", text: report)]
                if open > 0 {
                    entries.append(.object(["kind": .string("tool"), "id": .string("open-call"), "turn": .number(1), "hidden": .bool(true), "tool": .object(["title": .string("mcp__clubmate__agents_open_items"), "kind": .string("other"), "status": .string("completed")])]))
                }
                let numbered = Self.openNumbered(items)
                for (index, group) in (open == 7 ? [Array(numbered.prefix(2)), Array(numbered.dropFirst(2))] : [numbered]).enumerated() where !group.isEmpty {
                    var fields: [String: JSONValue] = ["kind": .string("openItems"), "id": .string("open-\(index + 1)"), "turn": .number(Double(index + 1)), "items": .array(group.map { Self.openItem($0, at: Self.stamp(ago: ago)) })]
                    if open == 7, index == 0 { fields["overflow"] = .array([.number(211), .number(212)]) }
                    entries.append(.object(fields))
                }
                transcripts[id] = ["entries": .array(entries)]
            }
        }
        if TaskFixture.scene != nil, let template = sessions.first {
            sessions = TaskFixture.sessions(template) { Self.stamp(ago: $0) }
            transcripts[TaskFixture.owner] = TaskFixture.transcript { kind, id, text in Self.entry(kind, id, text: text) }
        }
        if FixtureFlags.string(forKey: "usage") != nil {
            for (id, five, seven) in [("agt_0000000000000001", 6.2, 3.1), ("agt_0000000000000004", 1.8, 0.3)] {
                guard let index = sessions.firstIndex(where: { $0["id"] == .string(id) }) else { continue }
                let words = [five, seven].map { $0 < 0.5 ? "<1%" : "≈\(Int($0.rounded()))%" }
                sessions[index]["limitShare"] = .object(["five_hour": .number(five), "seven_day": .number(seven)])
                sessions[index]["shareLabel"] = .string(words[0] + " of 5h")
                sessions[index]["shareWords"] = .object(["five_hour": .string(words[0]), "seven_day": .string(words[1])])
                sessions[index]["shareDetail"] = .string(words[0] + " of 5h · " + words[1] + " of 7d")
            }
        }
        if FixtureFlags.string(forKey: "usage") == "reached", let template = sessions.first {
            let until = (Date.now.timeIntervalSince1970 / 60).rounded(.down) * 60 + 2 * 3_600
            let clock = Date(timeIntervalSince1970: until).formatted(date: .omitted, time: .shortened)
            for (id, title, ago) in [("agt_0000000000000031", "Add stock reservation expiry", 900.0), ("agt_0000000000000032", "Port the importer to streaming", 1_500.0)] {
                var record = Self.session(template, id: id, title: title, status: "error", ago: ago)
                record["error"] = .string("You've hit your session limit")
                record["failure"] = .object(["word": .string("resumes \(clock)"), "badge": .string("Stopped · resumes \(clock)"), "line": .string("Stopped by the usage limit · resumes \(clock)"), "actions": .array([Self.failureAction(id)])])
                record["group"] = .string("paused")
                record["paused"] = .bool(true)
                record["pausedUntil"] = .number(until)
                sessions.append(record)
            }
        }
        if AskDocFixture.on, let template = sessions.first {
            sessions = AskDocFixture.sessions(template, stamp: { Self.stamp(ago: $0) }, flow: askFlow) + sessions
            transcripts.merge(AskDocFixture.transcripts(flow: askFlow) { kind, id, text in Self.entry(kind, id, text: text) }) { $1 }
        }
        if LandReviewFixture.on, let template = sessions.first {
            sessions += LandReviewFixture.sessions(template) { Self.stamp(ago: $0) }
            transcripts.merge(LandReviewFixture.transcripts { kind, id, text in Self.entry(kind, id, text: text) }) { $1 }
        }
        if FactoryFixture.on, let template = sessions.first {
            sessions += FactoryFixture.sessions(template) { Self.stamp(ago: $0) }
            transcripts[FactoryFixture.working] = ["entries": .array([Self.entry("agent", "agent-1", text: "Card #12 is in review, the follow-up is #7.", taskLinks: ["7": "Retry the charge step on 502"], cardLinks: ["12": FactoryFixture.entry])])]
        }
        if WaysFixture.on, let template = sessions.first {
            sessions = WaysFixture.sessions(template) { Self.stamp(ago: $0) } + sessions
            transcripts.merge(WaysFixture.transcripts { kind, id, text in Self.entry(kind, id, text: text) }) { $1 }
        }
        if TalkFixture.stage != nil, let template = sessions.first {
            sessions = TalkFixture.sessions(template) { Self.stamp(ago: $0) } + sessions
            transcripts.merge(TalkFixture.transcripts { kind, id, text in Self.entry(kind, id, text: text) }) { $1 }
        }
        self.sessions = sessions
        self.transcripts = transcripts
        tasks = (decode("backlog-tasks.json")["tasks"]?.arrayValue ?? []).enumerated().compactMap { index, value in
            guard case .object(var fields) = value else { return nil }
            fields["createdAt"] = Self.stamp(ago: Double(index + 1) * 5_400)
            fields["updatedAt"] = Self.stamp(ago: Double(index + 1) * 1_800)
            if fields["claimedBy"] != nil, let id = sessions.first?["id"] { fields["claimedBy"] = id }
            return fields
        }
        if WaysFixture.on { tasks = WaysFixture.tasks { Self.stamp(ago: $0) } + tasks }
        for page in decode("docs-read.json")["docs"]?.arrayValue ?? [] {
            if let path = page["path"]?.stringValue { docs[path] = page }
        }
        let listed = decode("docs-list.json")
        docsList = (listed["docs"]?.arrayValue ?? []).enumerated().map { index, value in
            guard case .object(var fields) = value, index < 3 else { return value }
            fields["modified"] = Self.stamp(ago: [120, 1_500, 7_200][index])
            return .object(fields)
        }
        if case .object(let map) = listed["sessions"] ?? .null {
            sessionDocs = map.mapValues { $0.arrayValue?.compactMap(\.stringValue) ?? [] }
        }
        let sdui = decode("sdui.json")
        uiSections = sdui["sections"] ?? .array([])
        for (slot, tree) in sdui["views"]?.objectValue ?? [:] {
            uiViews[slot] = (1, tree)
        }
        if LandReviewFixture.on {
            for (slot, tree) in sdui["landReview"]?.objectValue ?? [:] {
                uiViews[slot] = (1, tree)
            }
            uiSections = .array((uiSections.arrayValue ?? []) + [LandReviewFixture.section])
            gateTrusted = sdui[GateTrustFixture.trustedKey]?.objectValue ?? [:]
            for (slot, tree) in GateTrustFixture.on ? sdui[GateTrustFixture.trustKey]?.objectValue ?? [:] : [:] {
                uiViews[slot] = (1, tree)
            }
        }
        if DecideFixture.on {
            uiSections = .array((uiSections.arrayValue ?? []).map(DecideFixture.section))
            decide = DecideFixture(decode("decide.json").objectValue ?? [:])
        }
        if FactoryFixture.on {
            uiSections = .array((uiSections.arrayValue ?? []) + [FactoryFixture.section])
            uiViews[FactoryFixture.sidebar] = (1, FactoryFixture.sidebarTree(selected: FactoryFixture.needs))
            uiViews[FactoryFixture.main] = (1, FactoryFixture.mainTree(FactoryFixture.needs))
        }
        if NeedsFixture.on, mac.id == FixtureMac.studio.id {
            let fixture = NeedsFixture(decode("factory-needs.json"))
            needs = fixture
            uiSections = .array((uiSections.arrayValue ?? []) + [FactoryFixture.section])
            uiViews[NeedsFixture.sidebar] = (1, fixture.homeTree)
            uiViews[NeedsFixture.main] = (1, fixture.mainTree)
        }
        if WikiFixture.on {
            uiSections = .array((uiSections.arrayValue ?? []) + [WikiFixture.section])
            uiViews[WikiFixture.sidebar] = (1, WikiFixture.sidebarTree(selected: WikiFixture.pages[0].id))
            uiViews[WikiFixture.main] = (1, WikiFixture.mainTree(WikiFixture.pages[0]))
            uiViews[WikiFixture.chat] = (1, WikiFixture.chatPicker)
        }
        if let slot = FixtureFlags.string(forKey: "empty"), let tree = sdui["empty"]?[slot] {
            uiViews[slot] = (1, tree)
        }
        voice = decode("voice-states.json")
        guard mac.id != FixtureMac.studio.id else { return }
        if FixtureFlags.bool(forKey: "wikiOnStudio") { uiSections = .array([]) }
        uiViews = [:]
        docs = [:]
        docsList = []
        tasks = []
        others = []
        self.transcripts = [:]
        self.sessions = mac.id == FixtureMac.pro.id ? sessions.prefix(1).map { first in
            var fields = first
            fields["id"] = .string("agt_0000000000000011")
            fields["workspace"] = .string(mac.workspaces[0].id)
            fields["worktree"] = .string("/Users/me/src/infra")
            fields["title"] = .string("Move the state bucket to the new account")
            fields["pendingSummary"] = .object(["kind": .string("permission"), "text": .string("terraform plan"), "tool": .string("execute"), "at": Self.stamp(ago: 240)])
            fields["needsYouSince"] = Self.stamp(ago: 240)
            return fields
        } : []
    }

    private func settleTask() {
        guard let index = sessions.firstIndex(where: { $0["id"]?.stringValue == TaskFixture.owner }) else { return }
        for key in ["pending", "requests", "pendingSummary", "needsYouSince", "taskBadge"] { sessions[index][key] = nil }
        sessions[index]["needsYou"] = .bool(false)
        sessions[index]["group"] = .string("done")
        transcripts[TaskFixture.owner]?["request"] = nil
        publish("agents.changed", ["workspace": .string(workspace), "session": .string(TaskFixture.owner)])
    }

    func subscribe() -> AsyncThrowingStream<Data, any Error> {
        let (stream, continuation) = AsyncThrowingStream<Data, any Error>.makeStream()
        streams += 1
        continuation.yield(Data(": connected\n\nevent: stream\ndata: {\"id\":\"fx\(streams)\"}\n\n".utf8))
        subscribers.append(continuation)
        if !notified {
            notified = true
            Task {
                try? await Task.sleep(for: .seconds(1))
                notifyAll()
            }
            if PerfFixture.on, PerfFixture.stream > 0 {
                streaming = Task { [weak self] in
                    while !Task.isCancelled {
                        try? await Task.sleep(for: .milliseconds(PerfFixture.stream))
                        guard let self else { return }
                        await self.streamPerf()
                    }
                }
            }
        }
        return stream
    }

    func drop() {
        for subscriber in subscribers {
            subscriber.finish(throwing: URLError(.networkConnectionLost, userInfo: [NSLocalizedDescriptionKey: "The network connection was lost."]))
        }
        subscribers = []
    }

    func handle(path: String, body: Data) async -> (Int, Data) {
        let request = (try? JSONDecoder().decode(JSONValue.self, from: body)) ?? .null
        if path == "/v1/pair" {
            return (200, Self.json(["token": .string("cmt_fixture"), "relayTicket": .string("rt_" + mac.id), "computer": computer]))
        }
        let params = request["params"] ?? .null
        switch request["method"]?.stringValue {
        case "hello":
            let commands = ["agents.sessions", "agents.transcript", "agents.prompt", "agents.cancel", "agents.stop-subagent", AgentCommand.docSeen, AgentCommand.noReply, "agents.permission", "agents.elicitation", "agents.new", "agents.close", "agents.reviewed", "agents.resume", "agents.handoff", "agents.mode", "agents.config", "agents.notify", "agents.search", AgentCommand.sessionsOlder, "backlog.list", "backlog.get", "backlog.add", "backlog.update", "backlog.claim", "backlog.release", "backlog.done", "backlog.close", "backlog.start", "backlog.takeback", "docs.read", "docs.list", "agents.image", AgentCommand.toolCall, AgentCommand.resultFold, "voice.start", "voice.audio", "voice.end", "voice.cancel", "voice.state", "voice.confirm", "voice.settings", "awake.state", "awake.set", "awake.settings-set", "agents.usage", "agents.graph-show", "agents.graph-approve", "agents.graph-continue", "agents.graph-stop", OpenCommand.answer, OpenCommand.later, OpenCommand.backlog, OpenCommand.no, OpenCommand.queue, OpenCommand.convert, TaskCommand.connectAnswer, TaskCommand.landAnswer, TaskCommand.landCommits, TaskCommand.repoFix, TaskCommand.repoLeave, TaskCommand.archivePlan, TaskCommand.archive, TaskCommand.folderRemove, AsideCommand.ask, AsideCommand.summary, AsideCommand.send, AsideCommand.pick, AsideCommand.keep, AsideCommand.busy, AskDocCommand.read, AskDocCommand.event].map(JSONValue.string) + (WikiFixture.on ? [.string("wiki.locate")] : []) + (agentModels == .null ? [] : [.string("agents.models"), .string(AgentsStore.placesCommand)]) + (Self.voiceModeFace == nil ? [] : VoiceModeFixture.commands.map(JSONValue.string))
            let ways = (WaysFixture.on ? WaysFixture.commands.map(JSONValue.string) : []) + (TalkFixture.stage == nil ? [] : [.string(TalkCommand.answer)])
            return (200, Self.json(["result": .object(["computer": computer, "version": .string("0.0.13"), "commands": .array(commands + ways + (CaptureFixture.on ? CaptureFixture.commands.map(JSONValue.string) : [])), "topics": .array([.string("voice.conversation-changed"), .string("agents.changed"), .string("backlog.changed"), .string("docs.changed"), .string("docs.opened"), .string("notify.posted"), .string("voice.changed"), .string("voice.settings-changed"), .string("awake.changed"), .string("agents.usage")] + (NeedsFixture.on ? [.string(Topic.factoryBoardChanged)] : [])), "ui": .bool(!FixtureFlags.bool(forKey: "noUIBridge")), "reports": .bool(true), "rename": .bool(true)])]))
        case "report":
            return (200, Self.json(["result": .object(["id": .string("r-fixture")])]))
        case "uiSections":
            return (200, Self.json(["result": uiSections]))
        case "uiGet":
            let slots = params["slots"]?.arrayValue?.compactMap(\.stringValue) ?? []
            let found = params["workspace"]?.stringValue == workspace ? slots.compactMap { slot in uiViews[slot].map { slotView(slot, rev: $0.rev, tree: $0.tree) } } : []
            return (200, Self.json(["result": .array(found)]))
        case "uiWatch":
            return (200, Self.json(["result": .null]))
        case "uiEvent" where params["slot"]?.stringValue == DecideFixture.slot && decide != nil:
            guard let reply = decide?.answer(params) else {
                return (200, Self.json(["error": .object(["code": .string("internal"), "message": .string("this request is not on the screen any more")])]))
            }
            decided(params)
            return (200, Self.json(["result": reply]))
        case "uiEvent" where needs != nil && [NeedsFixture.sidebar, NeedsFixture.main].contains(params["slot"]?.stringValue ?? ""):
            return await needed(params)
        case "uiEvent":
            if GateTrustFixture.on, params["action"]?.stringValue == "gateTrust" { trustGate() }
            if FactoryFixture.on, params["slot"]?.stringValue == FactoryFixture.sidebar, params["action"]?.stringValue == "select", let page = FactoryFixture.page(params["value"]?.stringValue) {
                replace(FactoryFixture.main, FactoryFixture.mainTree(page, worker: factoryWorker))
                replace(FactoryFixture.sidebar, FactoryFixture.sidebarTree(selected: page))
                if FactoryFixture.drift, page == FactoryFixture.card, !factoryDrifted {
                    factoryDrifted = true
                    Task {
                        try? await Task.sleep(for: .seconds(1.5))
                        replace(FactoryFixture.sidebar, FactoryFixture.sidebarTree(selected: FactoryFixture.needs))
                        replace(FactoryFixture.main, FactoryFixture.mainTree(FactoryFixture.needs))
                    }
                }
            }
            if FactoryFixture.on, params["slot"]?.stringValue == FactoryFixture.main, params["action"]?.stringValue == "tryAgain" {
                replace(FactoryFixture.main, FactoryFixture.partTree(queued: true))
            }
            if FactoryFixture.on, params["action"]?.stringValue == "answerSend" {
                factoryAnswers += 1
                try? await Task.sleep(for: .seconds(1))
                if let tree = FactoryFixture.answered(factoryAnswers) { replace(FactoryFixture.main, tree) }
            }
            if FactoryFixture.on, let opens = FactoryFixture.opens(params) {
                if params["action"]?.stringValue == "apply" { factoryWorker = "Dev-2" }
                return (200, Self.json(["result": opens]))
            }
            if !FactoryFixture.on, !WikiFixture.on, params["action"]?.stringValue == "select", let slot = params["slot"]?.stringValue, slot.hasSuffix(".sidebar"), let value = params["value"]?.stringValue, let view = uiViews[slot] {
                replace(slot, Self.selecting(value, in: view.tree))
            }
            if WikiFixture.on, params["slot"]?.stringValue == WikiFixture.sidebar, params["action"]?.stringValue == "select", let page = WikiFixture.page(params["value"]?.stringValue), !WikiFixture.gone(page.id) {
                wikiSelected = page.id
                replace(WikiFixture.sidebar, WikiFixture.sidebarTree(selected: page.id, query: wikiQuery))
                replace(WikiFixture.main, WikiFixture.mainTree(page))
            }
            if WikiFixture.on, params["slot"]?.stringValue == WikiFixture.sidebar, params["action"]?.stringValue == "search" {
                wikiQuery = params["value"]?.stringValue ?? ""
                replace(WikiFixture.sidebar, WikiFixture.sidebarTree(selected: wikiSelected, query: wikiQuery))
            }
            if WikiFixture.on, params["slot"]?.stringValue == WikiFixture.chat {
                switch params["action"]?.stringValue {
                case "chatBack": replace(WikiFixture.chat, WikiFixture.chatPicker)
                case "chatPick": replace(WikiFixture.chat, WikiFixture.chatSession())
                case "detach": replace(WikiFixture.chat, WikiFixture.chatSession(chip: false))
                default: break
                }
            }
            return (200, Self.json(["result": LandReviewFixture.on ? LandReviewFixture.opens(params) ?? .null : .null]))
        case "workspaces":
            let home: [JSONValue] = mac.id == FixtureMac.studio.id
                ? [.object(["id": .string(FixtureMac.homeWorkspace), "name": .string("Home"), "folders": .array([.object(["path": .string("/Users/me/.clubmate/home")])]), "home": .bool(true)])]
                : []
            let sends = FixtureFlags.bool(forKey: "activity")
            let longName = FixtureFlags.bool(forKey: "longWorkspace")
            let stamp = { (ago: TimeInterval) in JSONValue.string(Date(timeIntervalSinceNow: -ago).formatted(.iso8601)) }
            let activity: [JSONValue] = [
                .object(["needsYou": .number(2), "running": .number(1), "lastActiveAt": stamp(60)]),
                .object(["failed": .number(1), "lastActiveAt": stamp(3 * 3_600)]),
                .object(["lastActiveAt": stamp(2 * 86_400)]),
            ]
            return (200, Self.json(["result": .array(mac.workspaces.enumerated().map { index, item in
                var fields: [String: JSONValue] = ["id": .string(item.id), "name": .string(TaskFixture.scene == nil ? (longName && index == 1 ? "infra-terraform-staging-eu-central-1-migration" : item.name) : "shop"), "folders": .array(TaskFixture.scene == nil ? [.object(["path": .string("/Users/me/src/" + item.name)])] : TaskFixture.folders)]
                if sends { fields["activity"] = activity[index % activity.count] }
                if NeedsFixture.on {
                    let rows = item.id == workspace ? waitingRows(stamp) : []
                    let away: JSONValue = item.id == workspace && FixtureFlags.bool(forKey: "needsAway") ? .object(["words": .string("2 landed · 1 stuck"), "broken": .bool(true)]) : .null
                    fields["activity"] = .object(["needsYou": .number(Double(rows.count)), "waiting": .array(rows), "away": away])
                    fields["factory"] = .object(["boards": .number(needs != nil && item.id == workspace && !FixtureFlags.bool(forKey: "noBoards") ? 1 : 0)])
                }
                return .object(fields)
            } + home.map { workspace in
                guard sends, case .object(var fields) = workspace else { return workspace }
                fields["activity"] = activity[2]
                return .object(fields)
            })]))
        case "macs":
            return (200, Self.json(["result": .null]))
        case "setIdentityColour":
            colour = params["colour"]?.stringValue ?? colour
            publish("remote.identity", ["computer": computer])
            return (200, Self.json(["result": .object(["computer": computer])]))
        case "setIdentityName":
            let name = (params["name"]?.stringValue ?? "").trimmingCharacters(in: .whitespaces)
            ownName = name.isEmpty ? nil : name
            publish("remote.identity", ["computer": computer])
            return (200, Self.json(["result": .object(["computer": computer])]))
        case "command" where params["id"]?.stringValue == "agents.image":
            guard let image = LandQueueFixture.image(params["args"]?["path"]?.stringValue ?? "") ?? Self.image(params["args"]?["path"]?.stringValue ?? "", demo: demo) else {
                return (200, Self.json(["error": .object(["code": .string("internal"), "message": .string("open: no such file or directory")])]))
            }
            return (200, Self.json(["result": .object(["mimeType": .string("image/png"), "data": .string(image.base64EncodedString())])]))
        case "command" where params["id"]?.stringValue == "wiki.locate" && WikiFixture.on:
            return (200, Self.json(["result": WikiFixture.locate(params["args"]?["path"]?.stringValue ?? "", home: params["args"]?["home"] == .bool(true))]))
        case "command" where params["id"]?.stringValue == "docs.read":
            return (200, Self.json(read(params["args"]?["path"]?.stringValue ?? "")))
        case "command" where params["id"]?.stringValue == "backlog.update" && FixtureFlags.bool(forKey: "staleEdit"):
            if let index = tasks.firstIndex(where: { $0["id"] == params["args"]?["id"] }) {
                tasks[index]["title"] = .string((tasks[index]["title"]?.stringValue ?? "") + " (renamed on the Mac)")
                bump(tasks[index]["id"])
            }
            return (200, Self.json(["error": .object(["code": .string("stale"), "message": .string("task changed")])]))
        case "command" where staleSeen(params["args"] ?? .null):
            return (200, Self.json(["error": .object(["code": .string("stale"), "message": .string("task changed")])]))
        case "command" where (FixtureFlags.string(forKey: "failCommands") ?? "").split(separator: ",").contains(Substring(params["id"]?.stringValue ?? "")):
            return (200, Self.json(["error": .object(["code": .string("internal"), "message": .string("context deadline exceeded")])]))
        case "command":
            return (200, Self.json(["result": command(params["id"]?.stringValue ?? "", workspace: params["workspace"]?.stringValue ?? "", args: params["args"] ?? .null)]))
        default:
            return (200, Self.json(["error": .object(["code": .string("invalid_params"), "message": .string("unknown method")])]))
        }
    }

    private var computer: JSONValue {
        .object(["id": .string(mac.id), "name": .string(ownName ?? mac.name), "colour": .string(colour), "model": .string(mac.model)])
    }

    private func command(_ id: String, workspace: String, args: JSONValue) -> JSONValue {
        let session = args["session"]?.stringValue ?? ""
        switch id {
        case "agents.sessions" where workspace == self.workspace && args["session"] == nil && LandQueueFixture.page != nil:
            return LandQueueFixture.page ?? .null
        case "agents.transcript" where LandQueueFixture.transcript(session) != nil:
            return LandQueueFixture.transcript(session) ?? .null
        case "agents.sessions" where LandReviewFixture.on && workspace == self.workspace && args["session"] == nil:
            return .object(["sessions": .array(Self.treeKeyed(sessions.map(Self.listKeyed)).map(JSONValue.object)), "removed": .array([]), "cursor": .string("fx.land"), "dock": .array(LandReviewFixture.dock)])
        case "agents.sessions" where closed != nil && workspace == self.workspace && args["session"] == nil:
            let open = Self.treeKeyed(sessions.map(Self.withAsideState).map(Self.listKeyed))
            return closed?.sync(["removed": .array([]), "cursor": .string("fx.closed"), "groups": Self.listGroups(open)], open: open) ?? .null
        case AgentCommand.sessionsOlder where closed != nil && workspace == self.workspace:
            return closed?.page(args) ?? .null
        case "agents.sessions" where OlderFixture.on && workspace == self.workspace && args["since"] == .string("fx.older"):
            return .object(["sessions": .array([]), "removed": .array([]), "cursor": .string("fx.older"), "delta": .bool(true), "groups": Self.listGroups(Self.treeKeyed(sessions.map(Self.listKeyed))), "olderCount": .number(Double(olderRows.count))])
        case "agents.sessions" where OlderFixture.on && workspace == self.workspace && args["session"] == nil:
            let rows = Self.treeKeyed(sessions.map(Self.withAsideState).map(Self.listKeyed))
            return .object(["sessions": .array(rows.map(JSONValue.object)), "removed": .array([]), "cursor": .string("fx.older"), "groups": Self.listGroups(rows), "olderCount": .number(Double(olderRows.count))])
        case "agents.sessions" where OlderFixture.on && workspace == self.workspace && olderRows.contains(where: { $0["id"] == args["session"] }):
            return .array(olderRows.filter { $0["id"] == args["session"] }.map(Self.listKeyed).map(JSONValue.object))
        case AgentCommand.sessionsOlder:
            let start = args["before"]?.stringValue.flatMap { Int($0.split(separator: ".").last ?? "") } ?? 0
            let rows = OlderFixture.on && workspace == self.workspace ? olderRows : []
            let page = Array(rows.dropFirst(start).prefix(OlderFixture.page))
            var reply: [String: JSONValue] = ["sessions": .array(page.map(Self.listKeyed).map(JSONValue.object)), "count": .number(Double(rows.count))]
            if start + page.count < rows.count { reply["next"] = .string("fx.older.\(start + page.count)") }
            return .object(reply)
        case "agents.models":
            return PlacesFixture.models(agentModels, root: args["root"]?.stringValue)
        case AgentsStore.placesCommand:
            return PlacesFixture.places(agent: args["agent"]?.stringValue, query: args["query"]?.stringValue)
        case "agents.sessions":
            if workspace == self.workspace { scheduleHeldChange() }
            if workspace == FixtureMac.homeWorkspace { return .array([]) }
            return .array(Self.treeKeyed((workspace == self.workspace ? sessions.map(Self.withAsideState) : others).map(Self.listKeyed)).map(JSONValue.object) + (workspace == self.workspace ? [] : runEntries))
        case "agents.graph-show":
            return shownRun(args["id"]?.stringValue ?? "")
        case "agents.graph-approve":
            resolveRun(args["id"]?.stringValue ?? "", answer: args["decision"]?.stringValue ?? "once")
            return .null
        case "agents.graph-continue":
            resolveRun(args["id"]?.stringValue ?? "", answer: "continue")
            return .null
        case "agents.graph-stop":
            resolveRun(args["id"]?.stringValue ?? "", answer: "stop")
            return .null
        case "agents.transcript":
            var transcript = transcripts[session] ?? [:]
            if args["compact"] == .bool(true) {
                transcript["entries"] = .array((transcript["entries"]?.arrayValue ?? []).map(Self.compact))
            }
            if args["slim"] == .bool(true) {
                transcript["entries"] = .array((transcript["entries"]?.arrayValue ?? []).map(Self.slim))
            }
            if case .number(let from) = args["fromTurn"] ?? .null {
                transcript["entries"] = .array((transcript["entries"]?.arrayValue ?? []).filter { entry in
                    if case .number(let turn) = entry["turn"] ?? .null { return turn >= from }
                    return true
                })
            }
            if var record = sessions.first(where: { $0["id"]?.stringValue == session }) ?? olderRows.first(where: { $0["id"]?.stringValue == session }) {
                record["pending"] = nil
                transcript["session"] = .object(Self.withAsideState(record))
                withAsides(&transcript, record: record)
            }
            return .object(transcript)
        case AskDocCommand.read where session == AskDocFixture.session:
            return AskDocFixture.read(flow: askFlow, request: args["request"]?.stringValue ?? AskDocFixture.request)
        case AskDocCommand.event where session == AskDocFixture.session:
            if askFlow.apply(AskEvent.op(args["event"]?.stringValue ?? "") ?? "") {
                askChanged(workspace)
                if askFlow.stage == .held { endHold(workspace, gen: askFlow.gen) }
            }
            return .object(["state": AskDocFixture.state(flow: askFlow, request: args["request"]?.stringValue ?? AskDocFixture.request)])
        case AgentCommand.toolCall:
            let call = (transcripts[session]?["entries"]?.arrayValue ?? []).first { $0["kind"] == .string("tool") && $0["id"] == args["tool"] }
            return .object(["tool": call?["tool"] ?? .null])
        case "agents.prompt":
            if PerfFixture.on, sessions.first(where: { $0["id"]?.stringValue == session })?["status"] == .string("running") { return .null }
            let text = args["text"]?.stringValue ?? ""
            var prompt = Self.entry("user", "prompt-\(UUID().uuidString)", text: text)
            if case .object(var fields) = prompt, let attachments = args["attachments"]?.arrayValue, !attachments.isEmpty {
                fields["content"] = .array(attachments.map { attachment in
                    if attachment["kind"] == .string("file") {
                        let name = attachment["name"] ?? .null
                        return .object(["type": .string("resource_link"), "uri": .string("file:///uploads/\(name.stringValue ?? "")"), "name": name])
                    }
                    return .object(["type": .string("image"), "mimeType": attachment["mimeType"] ?? .null, "data": attachment["data"] ?? .null])
                })
                prompt = .object(fields)
            }
            append(session, prompt)
            update(session) { record in
                record["composerDraft"] = nil
                record["status"] = .string("running")
                record["asks"] = .bool(false)
                if record["title"]?.stringValue?.isEmpty ?? true { record["title"] = .string(text) }
            }
            turns[session]?.cancel()
            let turn = FixtureFlags.object(forKey: "turnSeconds") == nil ? 8 : FixtureFlags.double(forKey: "turnSeconds")
            turns[session] = Task {
                do {
                    try await Task.sleep(for: .seconds(turn))
                } catch {
                    return
                }
                finishPrompt(session, text: text)
            }
            return .null
        case TaskCommand.landCommits:
            return TaskFixture.commits
        case TaskCommand.archivePlan:
            return TaskFixture.archivePlan
        case TaskCommand.connectAnswer, TaskCommand.landAnswer, TaskCommand.archive, TaskCommand.repoFix, TaskCommand.repoLeave:
            settleTask()
            return .null
        case TaskCommand.folderRemove:
            return .object(["removed": .bool(true)])
        case "agents.permission":
            answer(session, request: args["request"]?.stringValue ?? "", option: args["option"]?.stringValue ?? "")
            return .null
        case "agents.elicitation":
            respond(session, request: args["request"]?.stringValue ?? "", action: args["action"]?.stringValue ?? "", answers: args["answers"]?.arrayValue ?? [])
            return .null
        case OpenCommand.queue:
            return .array(sessions.filter { ($0["openCount"]?.numberValue ?? 0) > 0 }.sorted { ($0["openSince"]?.stringValue ?? "") < ($1["openSince"]?.stringValue ?? "") }.map { record in
                let id = record["id"]?.stringValue ?? ""
                return .object(["session": .string(id), "title": record["title"] ?? .null, "worktree": record["worktree"] ?? .null, "updatedAt": record["updatedAt"] ?? .null, "items": .array(openEntries(id).filter { $0["state"] == .string("open") })])
            })
        case OpenCommand.answer:
            answerOpen(session, args)
            return .null
        case OpenCommand.later:
            setOpen(session) { $0["later"] = .bool(true) }
            update(session) { _ in }
            return .null
        case OpenCommand.backlog, OpenCommand.no:
            let ids = args["items"]?.arrayValue?.compactMap(\.stringValue) ?? []
            let state = id == OpenCommand.no ? "no" : "backlog"
            var filed: [JSONValue] = []
            resolveOpen(session) { item in
                guard ids.isEmpty || ids.contains(item["id"]?.stringValue ?? "") else { return nil }
                guard state == "backlog" else { return ["state": .string(state)] }
                let task = self.command("backlog.add", workspace: workspace, args: .object(["title": item["question"] ?? item["label"] ?? .string("Open item")]))["id"] ?? .null
                filed.append(task)
                return ["state": .string(state), "task": task]
            }
            return .object(["tasks": .array(filed)])
        case OpenCommand.convert:
            update(session) { $0["mayAsk"] = nil }
            return command("agents.prompt", workspace: workspace, args: .object(["session": .string(session), "text": .string("Post what you left in prose with agents_open_items.")]))
        case "agents.cancel":
            turns.removeValue(forKey: session)?.cancel()
            update(session) { $0["status"] = .string("done"); $0["pending"] = nil }
            return .null
        case AgentCommand.noReply:
            let back = args["back"] == .bool(true)
            update(session) {
                $0["needsYou"] = .bool(back)
                $0["asks"] = .bool(back)
                $0["noReply"] = .string(back ? "clear" : "back")
            }
            return .null
        case AgentCommand.docSeen:
            update(session) { $0["docsWaiting"] = nil; $0["rowWord"] = nil; $0["rowLine"] = nil }
            return .null
        case "agents.stop-subagent":
            stopSubagent(session, args["subagent"]?.stringValue ?? "")
            return .null
        case "agents.close":
            if sessions.first(where: { $0["id"]?.stringValue == session })?["aside"] != nil {
                dropAside(session)
                return .null
            }
            update(session) { $0["status"] = .string("closed") }
            return .null
        case AsideCommand.ask:
            return ask(aside: session, anchor: args["anchor"]?.arrayValue ?? [])
        case AsideCommand.busy:
            let record = sessions.first { $0["id"]?.stringValue == session }
            let unsent = record?["aside"] != nil && record?["aside"]?["sent"] != .bool(true) && (transcripts[session]?["entries"]?.arrayValue ?? []).contains { $0["kind"] == .string("user") }
            return .object(["busy": .bool(unsent), "message": .string(unsent ? "Close without sending?" : "")])
        case AsideCommand.summary:
            append(session, Self.entry("user", "summary-\(UUID().uuidString)", text: "Summarize what we found in this aside in at most 5 sentences, written to be sent back to the parent session."))
            update(session) { $0["status"] = .string("running") }
            turns[session] = Task {
                try? await Task.sleep(for: .seconds(1))
                append(session, Self.entry("agent", "summary-reply-\(UUID().uuidString)", text: "30 minutes covers slow payment pages and the provider's window; the checkout page still times out at ten, but the stock waits for the shopper."))
                update(session) { $0["status"] = .string("done") }
            }
            return .null
        case AsideCommand.send:
            sendAside(session, args)
            return .null
        case AsideCommand.pick:
            guard let record = sessions.first(where: { $0["id"]?.stringValue == session }), let parent = record["parentSession"]?.stringValue else { return .null }
            prefill(parent, anchor: record["aside"]?["anchor"] ?? .null, value: args["value"]?.stringValue ?? "", note: nil)
            update(session) { _ in }
            return .null
        case AsideCommand.keep:
            update(session) { record in
                record["forkedFrom"] = record["parentSession"]
                record["parentSession"] = nil
                record["aside"] = nil
                record["title"] = .string((record["title"]?.stringValue ?? "").replacingOccurrences(of: "Aside · ", with: ""))
            }
            return .null
        case "agents.reviewed":
            update(session) { $0["review"] = nil }
            return .null
        case "agents.resume":
            update(session) { $0["status"] = .string("idle"); $0["error"] = nil; $0["failure"] = nil }
            return .null
        case "agents.handoff":
            guard let old = sessions.first(where: { $0["id"]?.stringValue == session }) else { return .null }
            let next = command("agents.new", workspace: workspace, args: .object(["title": old["title"] ?? .null]))
            update(session) {
                $0["status"] = .string("closed"); $0["handoffTo"] = next["session"]; $0["error"] = nil; $0["failure"] = nil; $0["reopen"] = nil
                $0["continued"] = .object(["session": next["session"] ?? .null, "text": .string("Continued in a new session"), "state": .string("Idle")])
            }
            if let id = next["session"]?.stringValue {
                update(id) { $0["handoffFrom"] = .string(session) }
                relinkHandoffChain(id)
            }
            return .object(["session": next["session"] ?? .null])
        case "agents.mode":
            update(session) { $0["mode"] = args["mode"] ?? .null }
            return .null
        case "agents.notify":
            update(session) { $0["notify"] = args["policy"] == .string("all") ? nil : args["policy"] }
            return .null
        case "agents.config":
            configure(session, id: args["id"]?.stringValue ?? "", value: args["value"]?.stringValue ?? "")
            return .null
        case "agents.new":
            let id = String(format: "agt_%016x", sessions.count + 1)
            var record = sessions.first ?? [:]
            record["id"] = .string(id)
            record["title"] = .string(args["title"]?.stringValue ?? args["prompt"]?.stringValue ?? "")
            record["status"] = .string("idle")
            record["pending"] = nil
            if let worktree = PlacesFixture.worktree(args) { record["worktree"] = .string(worktree) }
            record["createdAt"] = Self.stamp(ago: 0)
            record["updatedAt"] = Self.stamp(ago: 0)
            Self.regroup(&record)
            sessions.append(record)
            transcripts[id] = ["entries": .array([])]
            if let prompt = args["prompt"]?.stringValue {
                _ = command("agents.prompt", workspace: workspace, args: .object(["session": .string(id), "text": .string(prompt)]))
            }
            return .object(["session": .string(id), "worktree": record["worktree"] ?? .null])
        case "agents.search":
            return .array(search(args["query"]?.stringValue ?? "", in: workspace))
        case "docs.list":
            guard workspace == self.workspace else { return .object(["docs": .array([]), "truncated": .bool(false)]) }
            guard let session = args["session"]?.stringValue else { return .object(["docs": .array(docsList), "truncated": .bool(false)]) }
            let paths = Set(sessionDocs[session] ?? [])
            return .object(["docs": .array(docsList.filter { paths.contains($0["path"]?.stringValue ?? "") }), "truncated": .bool(false)])
        case "backlog.list" where args["since"] != nil && workspace == self.workspace:
            let since = sequence(args["since"])
            let delta = since != nil
            let rows = tasks.filter { $0["status"] != .string("archived") && (!delta || (taskRevs[$0["id"] ?? .null] ?? 0) > since ?? 0) }.map { task in
                var task = task
                for key in ["descriptionHtml", "ownerState", "lastOwner", "history", "description"] { task[key] = nil }
                return JSONValue.object(task)
            }
            var reply: [String: JSONValue] = ["tasks": .array(rows), "removed": .array([]), "cursor": .string("\(cursorEpoch).\(taskSeq)"), "delta": .bool(delta)]
            if WaysFixture.on, !WaysFixture.noBoards { reply["boards"] = .bool(true) }
            reply["order"] = .array(tasks.filter { $0["status"] != .string("archived") }.compactMap { $0["id"] })
            return .object(reply)
        case "backlog.list":
            guard workspace == self.workspace else { return .object(["tasks": .array([])]) }
            let query = (args["query"]?.stringValue ?? "").trimmingCharacters(in: .whitespaces).lowercased()
            let number = BacklogSearch.number(query)
            let status = args["status"]?.stringValue ?? (query.isEmpty ? "open" : "")
            var list = tasks.filter { task in
                let value = task["status"]?.stringValue ?? ""
                let id = task["id"]?.numberValue.map(Int.init)
                guard query.isEmpty || id == number || (task["title"]?.stringValue ?? "").lowercased().contains(query) else { return false }
                return status.isEmpty ? value != "archived" : status == "open" ? ["idea", "todo", "in_progress"].contains(value) : value == status
            }
            list = list.filter { $0["id"]?.numberValue.map(Int.init) == number } + list.filter { $0["id"]?.numberValue.map(Int.init) != number }
            if case .number(let limit) = args["limit"] ?? .null { list = Array(list.prefix(Int(limit))) }
            return .object(["tasks": .array(list.map { task in
                var task = task
                for key in ["descriptionHtml", "ownerState", "lastOwner", "history"] + (args["slim"]?.boolValue == true ? ["description"] : []) { task[key] = nil }
                return .object(task)
            })])
        case "backlog.get":
            return tasks.first { $0["id"] == args["id"] }.map { .object(fullTask($0)) } ?? .null
        case "backlog.add":
            let id = (tasks.compactMap { $0["id"]?.numberValue }.max() ?? 0) + 1
            var task: [String: JSONValue] = ["id": .number(id), "title": args["title"] ?? .string(""), "status": args["status"] ?? .string("todo"), "priority": args["priority"] ?? .string("normal"), "createdBy": .string("user"), "createdAt": Self.stamp(ago: 0), "updatedAt": Self.stamp(ago: 0)]
            if let description = args["description"] { task["description"] = description }
            tasks.insert(task, at: 0)
            bump(task["id"])
            publish("backlog.changed", ["workspace": .string(self.workspace), "id": .number(id), "kind": .string("added")])
            return .object(task)
        case "backlog.update", "backlog.claim", "backlog.release", "backlog.done", "backlog.close", "backlog.takeback":
            return updateTask(id, args)
        case _ where CaptureFixture.owns(id):
            return CaptureFixture.reply(id, args)
        case _ where WaysFixture.on && WaysFixture.commands.contains(id):
            return waysChange(id, args)
        case TalkCommand.answer where TalkFixture.stage != nil:
            TalkFixture.decide(args, &sessions)
            publish("agents.changed", ["workspace": .string(workspace)])
            return .object([:])
        case "backlog.start":
            guard FixtureFlags.bool(forKey: "backlogStartNew") else {
                let session = sessions.first?["id"] ?? .null
                _ = updateTask("backlog.start", args)
                return .object(["session": session])
            }
            let id = args["id"]?.numberValue.map { Int($0) } ?? 0
            let session = command("agents.new", workspace: workspace, args: .object(["title": .string("Backlog #\(id)"), "worktree": sessions.first?["worktree"] ?? .null, "branch": .string("backlog/\(id)")]))["session"] ?? .null
            var owned = args.objectValue ?? [:]
            owned["owner"] = session
            _ = updateTask("backlog.start", .object(owned))
            publish("agents.changed", ["workspace": .string(self.workspace), "session": session])
            return .object(["session": session])
        case "agents.usage":
            return usageState
        case "awake.state", "awake.settings-set":
            return awakeState
        case "awake.set":
            let mode = args["mode"]?.stringValue ?? ""
            awakeMode = mode == "off" ? "" : mode
            awakeHours = mode == "hours" ? Int(args["hours"]?.numberValue ?? 1) : 0
            awakeUntil = mode == "hours" ? Date.now.addingTimeInterval(Double(awakeHours) * 3600) : nil
            if case .object(let state) = awakeState { publish("awake.changed", state) }
            return awakeState
        case "voice.settings":
            return .object(["enabled": .bool(!FixtureFlags.bool(forKey: "voiceOff")), "model": .string("nemotron"), "models": .array([])])
        case "voice.start":
            voicePhase = FixtureFlags.string(forKey: "voicePhase") ?? "listening"
            voiceMode = args["mode"]?.stringValue ?? "assistant"
            voiceRev = 1
            voiceChunks = 0
            return .object(["utterance": .string(Self.utterance)])
        case "voice.audio":
            voiceChunks += 1
            return .object(["partial": .string(Self.voiceModeFace == nil ? voicePartial : VoiceModeFixture.partial)])
        case "voice.conversation-set":
            voiceModeSet(args)
            return voiceModeState()
        case "voice.conversation":
            return voiceModeState()
        case "voice.conversation-quiet":
            voiceModeQuiet = args["quiet"] == .bool(true)
            return voiceModeState()
        case "voice.conversation-mic", "voice.conversation-route", "voice.spoken":
            return .object([:])
        case "voice.speech":
            return .object(["pcm": .string(""), "next": .number(0), "done": .bool(true)])
        case "voice.end":
            if FixtureFlags.string(forKey: "voicePhase") == nil, voiceMode == Dictation.mode {
                setVoice("thinking")
                Task {
                    try? await Task.sleep(for: .seconds(1))
                    guard voicePhase == "thinking" else { return }
                    setVoice("done")
                }
            } else if FixtureFlags.string(forKey: "voicePhase") == nil {
                setVoice("sending")
                Task {
                    try? await Task.sleep(for: .seconds(1))
                    guard voicePhase == "sending" else { return }
                    setVoice("thinking")
                    try? await Task.sleep(for: .seconds(2))
                    setVoice("confirm")
                }
            }
            return .object(["heard": .string(voicePartial)])
        case "voice.cancel":
            setVoice("cancelled")
            return .null
        case "voice.confirm":
            setVoice(args["approve"] == .bool(true) ? "done" : "cancelled")
            return .null
        case "voice.state":
            let states = voiceMode == Dictation.mode ? voice["dictation"] : voice["states"]
            guard case .object(var state) = states?[voicePhase] ?? voice["states"]?[voicePhase] ?? .null else { return .null }
            state["utterance"] = .string(Self.utterance)
            state["mode"] = .string(voiceMode)
            state["rev"] = .number(Double(voiceRev))
            if voiceChunks > 0, state["heard"] == nil { state["partial"] = .string(voicePartial) }
            if voicePhase == "sending" { state["sendAt"] = Self.stamp(ago: -1) }
            return .object(state)
        default:
            return .null
        }
    }

    private static let utterance = "vu_fixture"
    private static let voiceModeFace = FixtureFlags.string(forKey: "voiceModePhase")

    private func voiceModeSet(_ args: JSONValue) {
        voiceModeOn = args["on"] == .bool(true)
        guard voiceModeOn else {
            voiceModeLoop?.cancel()
            return
        }
        voiceModeDevice = args["device"]?.stringValue ?? ""
        voiceModeSession = args["session"]?.stringValue ?? ""
        voiceModeLoop?.cancel()
        guard Self.voiceModeFace == "undo" else { return }
        voiceModeLoop = Task {
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1.4))
                self.voiceModeRev += 1
                self.publish("voice.conversation-changed", ["workspace": .string(self.workspace)])
            }
        }
    }

    private func voiceModeState() -> JSONValue {
        guard voiceModeOn, let face = Self.voiceModeFace else { return .object(["phase": .string("off"), "rev": .number(Double(voiceModeRev))]) }
        return .object(VoiceModeFixture.state(face: face, session: voiceModeSession, workspace: workspace, device: voiceModeDevice, rev: voiceModeRev, sendAt: Self.stamp(ago: -1.5), quiet: voiceModeQuiet))
    }

    private var voicePartial: String {
        let words = (voice["partial"]?.stringValue ?? "").split(separator: " ")
        return words.prefix(voiceChunks).joined(separator: " ")
    }

    private func setVoice(_ phase: String) {
        voicePhase = phase
        voiceRev += 1
        publish("voice.changed", ["workspace": .string(workspace), "utterance": .string(Self.utterance), "rev": .number(Double(voiceRev))])
    }

    private func read(_ path: String) -> [String: JSONValue] {
        guard case .object(var page) = docs[path] ?? listed(path) else {
            return ["error": .object(["code": .string("internal"), "message": .string("not in workspace")])]
        }
        if docRevs[path] == nil {
            docRevs[path] = 1
            Task {
                try? await Task.sleep(for: .seconds(max(FixtureFlags.double(forKey: "holdFixture"), 4)))
                change(path)
            }
        }
        let rev = docRevs[path] ?? 1
        page["rev"] = .number(Double(rev))
        if rev > 1, let html = page["html"]?.stringValue {
            page["html"] = .string(html + "<p><em>Updated while you were reading.</em></p>\n")
        }
        return ["result": .object(page)]
    }

    private func listed(_ path: String) -> JSONValue {
        guard let entry = docsList.first(where: { $0["path"]?.stringValue == path }) else { return .null }
        let name = URL(filePath: path).deletingPathExtension().lastPathComponent
        return .object(["path": .string(path), "title": .string(name), "kind": entry["kind"] ?? .string("markdown"), "html": .string("<h1>\(name)</h1>\n<p>A doc from the workspace.</p>\n")])
    }

    private func change(_ path: String) {
        let rev = (docRevs[path] ?? 1) + 1
        docRevs[path] = rev
        publish("docs.changed", ["workspace": .string(workspace), "path": .string(path), "rev": .number(Double(rev))])
    }

    private func configure(_ session: String, id: String, value: String) {
        if case .array(var pickers) = transcripts[session]?["pickers"] {
            for index in pickers.indices where pickers[index]["id"]?.stringValue == id {
                guard case .object(var fields) = pickers[index] else { continue }
                fields["value"] = .string(value)
                pickers[index] = .object(fields)
            }
            transcripts[session]?["pickers"] = .array(pickers)
        }
        switch id {
        case "afk":
            update(session) { $0["afk"] = .bool(value == "on" || value == "true") }
        case "finish":
            update(session) { $0["finish"] = .string(value) }
        default:
            guard case .array(var options) = transcripts[session]?["configOptions"] else { return }
            for index in options.indices where options[index]["id"]?.stringValue == id {
                guard case .object(var fields) = options[index] else { continue }
                fields["currentValue"] = .string(value)
                options[index] = .object(fields)
            }
            transcripts[session]?["configOptions"] = .array(options)
            update(session) { _ in }
        }
    }

    private func fullTask(_ task: [String: JSONValue]) -> [String: JSONValue] {
        var task = task
        task["links"] = .array((task["links"]?.arrayValue ?? []).map { link in
            guard case .object(var fields) = link else { return link }
            let other = tasks.first { $0["id"] == fields["task"] }
            fields["title"] = other?["title"]
            fields["status"] = other?["status"]
            return .object(fields)
        })
        task["attachments"] = .array((task["attachments"]?.arrayValue ?? []).map { attachment in
            guard case .object(var fields) = attachment, let ref = fields["ref"]?.stringValue else { return attachment }
            if ref.hasPrefix("http") {
                fields["opens"] = .string("url")
            } else {
                fields["path"] = .string("/Users/me/src/shop/" + ref)
                fields["opens"] = .string(ref.hasSuffix(".md") || ref.hasSuffix(".html") || ref.hasSuffix(".mmd") ? "doc" : "editor")
            }
            return .object(fields)
        })
        let status = task["status"]?.stringValue ?? ""
        let owner = task["claimedBy"]?.stringValue ?? ""
        if status == "todo" || status == "idea" || status == "in_progress" && owner == "user" {
            var parts: [String] = []
            if !(task["description"]?.stringValue ?? "").isEmpty { parts.append("description") }
            if let n = task["links"]?.arrayValue?.count, n > 0 { parts.append(n == 1 ? "1 link" : "\(n) links") }
            if let n = task["attachments"]?.arrayValue?.count, n > 0 { parts.append(n == 1 ? "1 attachment" : "\(n) attachments") }
            task["primary"] = .object(["action": .string("start"), "label": .string("Start agent"), "summary": .string(parts.joined(separator: ", ")), "start": startOptions(task)])
        } else if status == "in_progress", let session = sessions.first(where: { $0["id"]?.stringValue == owner }) {
            task["primary"] = .object(["action": .string("reveal"), "label": .string("Open " + (session["title"]?.stringValue ?? owner)), "session": .string(owner)])
        } else if status == "in_progress" {
            task["primary"] = .object(["action": .string("takeback"), "label": .string("Take back")])
        }
        if WaysFixture.on, WaysFixture.owns(task) { task["top"] = WaysFixture.top(task, start: startOptions(task)) }
        return task
    }

    private func startOptions(_ task: [String: JSONValue]) -> JSONValue {
        let number = "#" + String(Int(task["id"]?.numberValue ?? 0))
        let title = task["title"]?.stringValue ?? ""
        let slug = title.lowercased().split { !$0.isLetter && !$0.isNumber }.joined(separator: "-")
        let option = { (value: String, label: String) in JSONValue.object(["value": .string(value), "label": .string(label)]) }
        let description = task["description"]?.stringValue ?? ""
        return .object([
            "agents": .array(startAgents(option)),
            "modes": .array([option("", "Last used"), option("default", "Ask before edits"), option("acceptEdits", "Accept edits"), option("plan", "Plan"), option("bypassPermissions", "Bypass permissions")]),
            "where": .array([option("", "this worktree"), option("worktree", "a new worktree · backlog/\(number.dropFirst())-\(slug)")]),
            "prompt": .string("Backlog task \(number): \(title)" + (description.isEmpty ? "" : "\n\n" + description)),
            "owns": .string("The session owns \(number) until it ends or you take it back."),
        ])
    }

    private func startAgents(_ option: (String, String) -> JSONValue) -> [JSONValue] {
        guard let agents = agentModels["agents"]?.arrayValue else { return [option("claude", "Claude")] }
        return agents.map { a in
            var out: [String: JSONValue] = ["value": a["agent"] ?? .null, "label": a["label"] ?? .null]
            for key in ["word", "blocked"] {
                if let value = a[key] { out[key] = value }
            }
            for (key, first) in [("models", "Default"), ("efforts", "Default"), ("modes", "Last used")] {
                out[key] = .array([option("", first)] + (a[key]?.arrayValue ?? []))
            }
            return .object(out)
        }
    }

    private func owned(_ task: inout [String: JSONValue], who: String, what: String, session: JSONValue? = nil) {
        var event: [String: JSONValue] = ["who": .string(who), "what": .string(what), "at": Self.stamp(ago: 0)]
        if let session { event["session"] = session }
        task["history"] = .array((task["history"]?.arrayValue ?? []) + [.object(event)])
    }

    private func waysChange(_ command: String, _ args: JSONValue) -> JSONValue {
        let reply = updateTask(command, args)
        guard let id = args["id"]?.numberValue, [BacklogCommand.keep, BacklogCommand.workHere].contains(command) else {
            return command == BacklogCommand.discuss ? .object(["session": .string(WaysFixture.talk)]) : reply
        }
        for index in sessions.indices where sessions[index]["discussion"]?["task"]?.numberValue == id {
            sessions[index]["discussion"] = nil
            sessions[index]["asks"] = .bool(false)
            sessions[index]["needsYou"] = .bool(false)
        }
        publish("agents.changed", ["workspace": .string(workspace)])
        return reply
    }

    private func updateTask(_ command: String, _ args: JSONValue) -> JSONValue {
        guard let index = tasks.firstIndex(where: { $0["id"] == args["id"] }) else { return .null }
        var task = tasks[index]
        switch command {
        case "backlog.claim":
            task["claimedFrom"] = task["status"]
            task["status"] = .string("in_progress")
            task["claimedBy"] = .string("user")
        case "backlog.start":
            task["claimedFrom"] = task["status"]
            task["status"] = .string("in_progress")
            let owner = sessions.first { $0["id"] == args["owner"] } ?? sessions.first
            task["claimedBy"] = owner?["id"] ?? .null
            task["ownerState"] = .string("running · turn 1")
            owned(&task, who: "Claude · " + (owner?["title"]?.stringValue ?? ""), what: "Start agent", session: owner?["id"])
        case "backlog.takeback":
            task["claimedBy"] = .string("user")
            task["ownerState"] = nil
            owned(&task, who: "you", what: "took back")
        case "backlog.release":
            task["status"] = task["claimedFrom"] ?? .string("idea")
            task["claimedBy"] = nil
        case "backlog.done":
            task["status"] = .string("done")
            task["claimedBy"] = nil
        case "backlog.close":
            let note = task["note"]?.stringValue ?? ""
            let line = "Won't do: " + (args["reason"]?.stringValue ?? "")
            task["note"] = .string(note.isEmpty ? line : note + "\n\n" + line)
            task["status"] = .string("wont_do")
            task["claimedBy"] = nil
        case _ where WaysFixture.commands.contains(command):
            WaysFixture.change(command, &task)
        default:
            for key in ["title", "description", "priority", "status"] {
                if let value = args[key] { task[key] = value }
            }
            if args["status"] != nil { task["claimedBy"] = nil }
            if args["description"] != nil { task["descriptionHtml"] = nil }
        }
        task["updatedAt"] = Self.stamp(ago: 0)
        tasks[index] = task
        bump(task["id"])
        publish("backlog.changed", ["workspace": .string(workspace), "id": task["id"] ?? .null, "kind": .string("updated")])
        return .object(task)
    }

    private func staleSeen(_ args: JSONValue) -> Bool {
        guard let seq = sequence(args["seen"]), let id = args["id"] else { return false }
        return (taskRevs[id] ?? 0) > seq
    }

    private func sequence(_ cursor: JSONValue?) -> Int? {
        guard let cursor = cursor?.stringValue, cursor.hasPrefix("\(cursorEpoch).") else { return nil }
        return Int(cursor.dropFirst(cursorEpoch.count + 1))
    }

    private func bump(_ id: JSONValue?) {
        taskSeq += 1
        taskRevs[id ?? .null] = taskSeq
    }

    private func finishPrompt(_ session: String, text: String) {
        append(session, Self.entry("agent", "agent-\(UUID().uuidString)", text: "Got it — **\(text)**. I'll take care of it and report back."))
        update(session) { $0["status"] = .string("done") }
    }

    private func answer(_ session: String, request: String, option: String) {
        guard case .array(var entries) = transcripts[session]?["entries"] else { return }
        for index in entries.indices where entries[index]["id"]?.stringValue == request {
            guard case .object(var fields) = entries[index] else { continue }
            fields["outcome"] = .object(["outcome": .string("selected"), "optionId": .string(option)])
            fields["answeredAt"] = Self.stamp(ago: 0)
            entries[index] = .object(fields)
        }
        transcripts[session]?["entries"] = .array(entries)
        update(session) { $0["status"] = .string("running"); $0["pending"] = nil }
        if LandReviewFixture.on, session == LandReviewFixture.askingReviewer {
            update(session) { $0["hidden"] = .bool(true); $0["rowUnder"] = nil }
            if let lander = sessions.firstIndex(where: { $0["id"]?.stringValue == LandReviewFixture.asking }) {
                sessions[lander]["childStatus"] = .string("running")
                sessions[lander]["group"] = .string("running")
            }
        }
        publish("agents.changed", ["workspace": .string(workspace), "session": .string(session), "kind": .string("resolved"), "request": .string(request)])
        Task {
            try? await Task.sleep(for: .milliseconds(1500))
            append(session, .object(["kind": .string("tool"), "id": .string("run1"), "turn": .number(1), "tool": .object([
                "toolCallId": .string("run1"), "title": .string("go test ./..."), "kind": .string("execute"), "status": .string("completed"),
                "content": .array([.object(["type": .string("content"), "content": .object(["type": .string("text"), "text": .string("ok  \tshop/cart\t0.412s")])])]),
            ])]))
            append(session, Self.entry("agent", "agent-9", text: "Tests pass. `cartTotal` is extracted and covered by `TestCartTotal`."))
            update(session) { $0["status"] = .string("done") }
        }
    }

    private func respond(_ session: String, request: String, action: String, answers: [JSONValue]) {
        guard case .array(var entries) = transcripts[session]?["entries"] else { return }
        if action == "askagain" || action == "answerhere" {
            askedAgain(session, request: request, here: action == "answerhere", entries: entries)
            return
        }
        var content: [String: JSONValue] = [:]
        for answer in answers {
            guard let key = answer["key"]?.stringValue, let value = answer["value"] else { continue }
            content[key] = .array((content[key]?.arrayValue ?? []) + [value])
        }
        for index in entries.indices where entries[index]["id"]?.stringValue == request {
            guard case .object(var fields) = entries[index] else { continue }
            fields["response"] = .object(["action": .string(action == "askdoc" ? "decline" : action), "content": .object(content)])
            if action == "askdoc" {
                let picked = Set(content.keys.map { $0.replacingOccurrences(of: "_custom", with: "") }).count
                fields["askedDoc"] = Self.asked("writing", line: "Asked for a doc · Two decisions on expiry" + (picked == 0 ? "" : picked == 1 ? " · 1 answer goes with it" : " · \(picked) answers go with it"), answered: picked)
            }
            entries[index] = .object(fields)
        }
        transcripts[session]?["entries"] = .array(entries)
        update(session) { $0["status"] = .string("running"); $0["pending"] = nil }
    }

    private func askedAgain(_ session: String, request: String, here: Bool, entries: [JSONValue]) {
        var entries = entries
        guard let index = entries.firstIndex(where: { $0["id"]?.stringValue == request }), case .object(var fields) = entries[index] else { return }
        let line = fields["askedDoc"]?["line"] ?? .string("Asked for a doc")
        fields["askedDoc"] = Self.asked(here ? "here" : "writing", line: line.stringValue ?? "", answered: 0)
        entries[index] = .object(fields)
        if here {
            var card = fields
            card["id"] = .string(request + "-here")
            card["response"] = nil
            card["askedDoc"] = nil
            entries.append(.object(card))
        }
        transcripts[session]?["entries"] = .array(entries)
        update(session) { record in
            record["status"] = .string(here ? "waiting" : "running")
            record["pending"] = here ? .array([.string(request + "-here")]) : nil
        }
    }

    private static func asked(_ state: String, line: String, answered: Int, since: TimeInterval = 0) -> JSONValue {
        var asked: [String: JSONValue] = ["line": .string(line), "state": .string(state), "answered": .number(Double(answered))]
        switch state {
        case "writing":
            asked["waiting"] = .string("Claude is writing the doc")
            asked["since"] = .number((Date.now.timeIntervalSince1970 - since) * 1000)
        case "nodoc":
            asked["missing"] = .string("No doc came · Claude ended its turn without one")
            asked["askAgain"] = .string("Ask again")
            asked["answerHere"] = .string("Answer here")
        case "here":
            asked["waiting"] = .string("Answering here")
        default:
            break
        }
        return .object(asked)
    }

    private static func askedEntries(_ only: String?) -> [JSONValue] {
        guard let only else { return [] }
        let states: [(String, String, Int)] = [("closed", "Asked for a doc · Which cache to use", 0), ("doc", "Asked for a doc · Cart layout", 0), ("nodoc", "Asked for a doc · Two decisions on PR #212 · 1 answer goes with it", 1), ("here", "Asked for a doc · Retry budget", 0), ("writing", "Asked for a doc · Two decisions on expiry · 1 answer goes with it", 1)]
        return states.enumerated().filter { ["YES", "1", "true", $0.element.0].contains(only) }.map { index, item in
            guard case .object(var fields) = questionEntry() else { return .null }
            fields["id"] = .string("elicitation-asked-\(index)")
            fields["response"] = .object(["action": .string("decline")])
            fields["askedDoc"] = asked(item.0, line: item.1, answered: item.2, since: 18)
            return .object(fields)
        }
    }

    private static func withAsideState(_ record: [String: JSONValue]) -> [String: JSONValue] {
        guard case .object(var aside) = record["aside"] ?? .null else { return record }
        var record = record
        let status = record["status"]?.stringValue
        let state = status == "running" ? "thinking" : status == "waiting" ? "asks" : aside["sent"] == .bool(true) ? "sent" : "open"
        aside["state"] = .string(state)
        aside["label"] = record["title"]
        aside["detail"] = .string(["open": "open", "thinking": "thinking", "asks": "asks you", "sent": "sent"][state] ?? state)
        record["aside"] = .object(aside)
        return record
    }

    private func elicitationField(_ parent: String, _ anchor: JSONValue) -> (field: JSONValue, index: Int, pending: Bool)? {
        guard let request = anchor["elicitation"]?.stringValue, let index = anchor["field"]?.numberValue.map(Int.init),
              let entry = transcripts[parent]?["entries"]?.arrayValue?.first(where: { $0["id"]?.stringValue == request }),
              let fields = entry["elicitation"]?["fields"]?.arrayValue, fields.indices.contains(index) else { return nil }
        let pending = sessions.first { $0["id"]?.stringValue == parent }?["pending"]?.arrayValue?.contains(.string(request)) == true
        return (fields[index], index, pending)
    }

    private func withAsides(_ transcript: inout [String: JSONValue], record: [String: JSONValue]) {
        let id = record["id"]?.stringValue ?? ""
        if let parent = record["parentSession"]?.stringValue, let anchor = record["aside"]?["anchor"] {
            if anchor["askDoc"] != nil, transcript["asidePanel"] != nil { return }
            var panel: [String: JSONValue] = ["text": anchor["quote"] ?? anchor["question"] ?? .null]
            if let (field, index, pending) = elicitationField(parent, anchor), let option = anchor["option"]?.stringValue {
                let options = field["options"]?.arrayValue ?? []
                let at = options.firstIndex { $0["value"]?.stringValue == option } ?? 0
                let multi = field["type"] == .string("multi")
                panel = ["question": .number(Double(index / 2 + 1)), "option": .number(Double(at + 1)), "header": field["title"] ?? .null, "text": field["description"] ?? .null, "label": .string(option), "description": options[at]["description"] ?? .null, "answer": .bool(pending), "multi": .bool(multi)]
                if pending {
                    let filled = (prefills[parent] ?? []).first { $0["field"] == field["key"] }
                    let chips: [JSONValue] = options.map { o in
                        let mark: JSONValue = o["value"] == .string(option) ? .object(["id": .string(id), "state": .string("open")]) : .null
                        let on: Bool = filled?["value"] == o["value"]
                        return .object(["value": o["value"] ?? .null, "label": o["label"] ?? .null, "description": o["description"] ?? .null, "on": .bool(on), "aside": mark])
                    }
                    var props: [String: JSONValue] = ["style": .string(multi ? "check" : "radio"), "pinned": .bool(true), "action": .string("asidePick"), "options": .array(chips)]
                    props["title"] = field["title"]
                    props["text"] = field["description"]
                    transcript["pinned"] = .object(["type": .string("choice"), "id": .string(id + "/pinned"), "props": .object(props)])
                }
            }
            transcript["asidePanel"] = .object(panel)
            return
        }
        transcript["prefills"] = .array(prefills[id] ?? [])
        transcript["optionAsides"] = .array(sessions.filter { $0["parentSession"]?.stringValue == id && $0["aside"] != nil }.compactMap { aside in
            let anchor = aside["aside"]?["anchor"] ?? .null
            guard let option = anchor["option"], let (field, _, _) = elicitationField(id, anchor) else { return nil }
            return .object(["elicitation": anchor["elicitation"] ?? .null, "field": field["key"] ?? .null, "option": option, "id": aside["id"] ?? .null, "state": Self.withAsideState(aside)["aside"]?["state"] ?? .null])
        })
    }

    private func ask(aside parent: String, anchor pairs: [JSONValue]) -> JSONValue {
        var anchor: [String: JSONValue] = [:]
        for pair in pairs {
            guard let key = pair["key"]?.stringValue, let value = pair["value"]?.stringValue else { continue }
            anchor[key] = key == "field" ? .number(Double(value) ?? 0) : .string(value)
        }
        let same = { (other: JSONValue) in ["elicitation", "field", "open", "option", "message", "quote"].allSatisfy { other[$0] == anchor[$0] } }
        if let existing = sessions.first(where: { $0["parentSession"]?.stringValue == parent && $0["aside"] != nil && same($0["aside"]?["anchor"] ?? .null) }) {
            return .object(["session": existing["id"] ?? .null, "reopened": .bool(true)])
        }
        guard let template = sessions.first(where: { $0["id"]?.stringValue == parent }) else { return .null }
        asideSeq += 1
        let id = String(format: "agt_00000000000000c%x", asideSeq)
        let label = anchor["option"]?.stringValue.map { "Aside · " + $0 } ?? "Aside · “" + String((anchor["quote"]?.stringValue ?? "").prefix(40)) + "”"
        var record = Self.session(template, id: id, title: label, status: "idle", ago: 0)
        record["parentSession"] = .string(parent)
        record["canAside"] = nil
        record["aside"] = .object(["anchor": .object(anchor)])
        sessions.append(record)
        transcripts[id] = ["entries": .array([])]
        update(parent) { _ in }
        return .object(["session": .string(id), "reopened": .bool(false)])
    }

    private func prefill(_ parent: String, anchor: JSONValue, value: String, note: String?) {
        guard let (field, _, _) = elicitationField(parent, anchor) else { return }
        var list = prefills[parent] ?? []
        let old = list.first { $0["field"] == field["key"] }
        list.removeAll { $0["field"] == field["key"] }
        list.append(.object(["elicitation": anchor["elicitation"] ?? .null, "field": field["key"] ?? .null, "value": .string(value), "note": note.map(JSONValue.string) ?? old?["note"] ?? .string("")]))
        prefills[parent] = list
        update(parent) { _ in }
    }

    private func sendAside(_ session: String, _ args: JSONValue) {
        guard let record = sessions.first(where: { $0["id"]?.stringValue == session }), let parent = record["parentSession"]?.stringValue else { return }
        let anchor = record["aside"]?["anchor"] ?? .null
        let text = args["text"]?.stringValue ?? ""
        if args["to"] == .string("answer"), let option = anchor["option"]?.stringValue {
            prefill(parent, anchor: anchor, value: option, note: text)
        } else {
            let quote = anchor["quote"]?.stringValue.map { "> " + $0 + "\n\n" } ?? ""
            update(parent) { $0["composerDraft"] = .object(["text": .string(quote + text), "rev": .number(($0["composerDraft"]?["rev"]?.numberValue ?? 0) + 1)]) }
        }
        if args["close"] == .bool(false) {
            update(session) { record in
                if case .object(var aside) = record["aside"] ?? .null { aside["sent"] = .bool(true); record["aside"] = .object(aside) }
            }
        } else {
            dropAside(session)
        }
    }

    private func dropAside(_ session: String) {
        let parent = sessions.first { $0["id"]?.stringValue == session }?["parentSession"]?.stringValue
        sessions.removeAll { $0["id"]?.stringValue == session }
        transcripts[session] = nil
        if let parent { update(parent) { _ in } }
    }

    private func openEntries(_ session: String) -> [JSONValue] {
        (transcripts[session]?["entries"]?.arrayValue ?? []).filter { $0["kind"] == .string("openItems") }.flatMap { $0["items"]?.arrayValue ?? [] }
    }

    private func setOpen(_ session: String, _ change: (inout [String: JSONValue]) -> Void) {
        guard case .array(var entries) = transcripts[session]?["entries"] else { return }
        for index in entries.indices where entries[index]["kind"] == .string("openItems") {
            guard case .object(var fields) = entries[index] else { continue }
            change(&fields)
            entries[index] = .object(fields)
        }
        transcripts[session]?["entries"] = .array(entries)
    }

    private func resolveOpen(_ session: String, _ resolution: (JSONValue) -> [String: JSONValue]?) {
        setOpen(session) { fields in
            fields["items"] = .array((fields["items"]?.arrayValue ?? []).map { item in
                guard case .object(var edited) = item, item["state"] == .string("open"), let change = resolution(item) else { return item }
                edited.merge(change) { $1 }
                return .object(edited)
            })
        }
        let left = openEntries(session).filter { $0["state"] == .string("open") }
        update(session) { Self.countOpen(&$0, left); if left.isEmpty { $0["openSince"] = nil } }
    }

    private func answerOpen(_ session: String, _ args: JSONValue) {
        var parts: [String] = []
        let offers = args["offers"]?.arrayValue?.compactMap(\.stringValue) ?? []
        var done: [String] = []
        resolveOpen(session) { item in
            let id = item["id"]?.stringValue ?? ""
            if let answer = args["answers"]?.arrayValue?.first(where: { $0["item"]?.stringValue == id }) {
                let picks = (answer["options"]?.arrayValue?.compactMap(\.stringValue) ?? []) + [answer["option"]?.stringValue, answer["other"]?.stringValue].compactMap { $0 }
                let text = picks.joined(separator: ", ")
                parts.append((item["header"]?.stringValue ?? "") + " → " + text)
                return ["state": .string("answered"), "answer": .string(text)]
            }
            guard offers.contains(id) else { return nil }
            done.append(item["label"]?.stringValue ?? "")
            return ["state": .string("answered")]
        }
        if !done.isEmpty { parts.append("do: " + done.joined(separator: ", ")) }
        let note = args["note"]?.stringValue.map { "\n\n" + $0 } ?? ""
        _ = command("agents.prompt", workspace: workspace, args: .object(["session": .string(session), "text": .string("Answers: " + parts.joined(separator: "; ") + note)]))
    }

    private func stopSubagent(_ session: String, _ subagent: String) {
        guard case .array(var entries) = transcripts[session]?["entries"] else { return }
        for index in entries.indices where entries[index]["kind"] == .string("tool") && entries[index]["id"]?.stringValue == subagent {
            guard case .object(var fields) = entries[index], case .object(var tool) = fields["tool"] ?? .null else { continue }
            tool["status"] = .string("cancelled")
            tool["title"] = .string(tool["title"]?.stringValue?.components(separatedBy: " · ").first ?? "")
            fields["tool"] = .object(tool)
            fields["stoppable"] = nil
            entries[index] = .object(fields)
        }
        transcripts[session]?["entries"] = .array(entries)
        update(session) { _ in }
    }

    private func append(_ session: String, _ entry: JSONValue) {
        var transcript = transcripts[session] ?? [:]
        transcript["entries"] = .array((transcript["entries"]?.arrayValue ?? []) + [entry])
        transcripts[session] = transcript
    }

    private func relinkHandoffChain(_ id: String) {
        func field(_ id: String, _ key: String) -> String? { sessions.first { $0["id"]?.stringValue == id }?[key]?.stringValue }
        var first = id
        var back: Set<String> = [id]
        while let prev = field(first, "handoffFrom"), back.insert(prev).inserted { first = prev }
        var chain = [first]
        while let next = field(chain[chain.count - 1], "handoffTo"), !chain.contains(next) { chain.append(next) }
        guard chain.count >= 3 else { return }
        let entries = JSONValue.array(chain.map { id in
            .object(["session": .string(id), "title": .string(field(id, "title") ?? ""), "state": .string(field(id, "status") == "closed" ? "Closed" : "Idle")])
        })
        for id in chain where field(id, "handoffFrom") != nil { update(id) { $0["handoffChain"] = entries } }
    }

    private func update(_ session: String, _ change: (inout [String: JSONValue]) -> Void) {
        guard let index = sessions.firstIndex(where: { $0["id"]?.stringValue == session }) else { return }
        change(&sessions[index])
        if sessions[index]["pending"] == nil && sessions[index]["asks"] != .bool(true) {
            sessions[index]["pendingSummary"] = nil
            sessions[index]["needsYou"] = nil
            sessions[index]["needsYouSince"] = nil
        }
        if sessions[index]["status"] != .string("running") { sessions[index]["activity"] = nil }
        Self.regroup(&sessions[index])
        sessions[index]["updatedAt"] = Self.stamp(ago: 0)
        publish("agents.changed", ["workspace": .string(workspace), "session": .string(session), "kind": .string("status")])
    }

    private static let stepRun = "gr_0000000000000004"
    private static let capRun = "gr_0000000000000001"
    private static let squash = "git merge --squash review/fix-flaky-switcher && git commit -m \"Fix the flaky switcher test\""

    private var runsWorkspace: String {
        mac.workspaces[mac.workspaces.count > 1 ? 1 : 0].id
    }

    private var runEntries: [JSONValue] {
        guard FixtureFlags.bool(forKey: "runs"), mac.id == FixtureMac.studio.id else { return [] }
        let needs: [(id: String, number: Double, request: String, kind: String, text: String, ago: Double)] = [
            (Self.stepRun, 4, "step-squash", "permission", Self.squash, 240),
            (Self.capRun, 1, "cap-1", "question", "Tests → Coder ran 2 of 2 rounds", 900),
        ]
        return needs.filter { runAnswers[$0.id] == nil }.map { need in
            var summary: [String: JSONValue] = ["kind": .string(need.kind), "text": .string(need.text), "at": Self.stamp(ago: need.ago)]
            if need.kind == "permission" { summary["tool"] = .string("execute"); summary["role"] = .string("Squash into main") }
            return .object([
                "id": .string(need.id), "kind": .string("run"), "workspace": .string(runsWorkspace), "title": .string("Review gate"), "status": .string("waiting"),
                "run": .object(["id": .string(need.id), "title": .string("Review gate"), "number": .number(need.number)]), "pending": .array([.string(need.request)]), "pendingSummary": .object(summary),
                "needsYou": .bool(true), "needsYouSince": Self.stamp(ago: need.ago), "group": .string("needsYou"), "createdAt": Self.stamp(ago: need.ago), "updatedAt": Self.stamp(ago: need.ago),
            ])
        }
    }

    private func shownRun(_ id: String) -> JSONValue {
        let answer = runAnswers[id]
        let stopped = answer == "reject" || answer == "stop"
        let node = { (id: String, role: String, step: Bool, status: String, last: [String: JSONValue]?, pending: [String: JSONValue]?, extra: [String: JSONValue]) -> JSONValue in
            var fields: [String: JSONValue] = ["id": .string(id), "role": .string(role), "session": .string(step ? "" : "agt_" + id), "status": .string(status)].merging(extra) { $1 }
            if step { fields["step"] = .bool(true) }
            if let last { fields["last"] = .object(last) }
            if let pending { fields["pending"] = .object(pending) }
            return .object(fields)
        }
        let finished = { (command: String, outcome: String, ms: Double) -> [String: JSONValue] in
            ["status": .string("finished"), "outcome": .string(outcome), "exitCode": .number(outcome == "fail" ? 1 : 0), "command": .string(command), "durationMs": .number(ms)]
        }
        let dir = JSONValue.string("/Users/me/src/clubmate")
        let nodes: [JSONValue]
        var held: [JSONValue] = []
        if id == Self.stepRun {
            let squash: [String: JSONValue] = switch answer {
            case nil: ["status": .string("waiting"), "command": .string(Self.squash), "dir": dir, "waitingAt": Self.stamp(ago: 240)]
            case "reject", "stop": ["status": .string("finished"), "outcome": .string("error"), "reason": .string("rejected"), "command": .string(Self.squash), "durationMs": .number(0)]
            default: finished(Self.squash, "done", 2_100)
            }
            nodes = [
                node("coder", "Coder", false, "done", nil, nil, ["durationMs": .number(480_000)]),
                node("tests", "Tests", true, "pass", finished("make test", "pass", 70_000), nil, [:]),
                node("reviewer", "Reviewer", false, "done", nil, nil, ["outcome": .string("approved"), "durationMs": .number(180_000)]),
                node("squash", "Squash into main", true, squash["outcome"]?.stringValue ?? "waiting", squash, answer == nil ? ["command": .string(Self.squash), "dir": dir, "main": dir, "rule": .string("Bash(\(Self.squash))")] : nil, ["command": .string(Self.squash)]),
            ]
        } else {
            if answer == nil { held = [.object(["edge": .number(1), "move": .number(6), "at": Self.stamp(ago: 900)])] }
            nodes = [
                node("coder", "Coder", false, answer == "continue" ? "running" : "idle", nil, nil, answer == "continue" ? ["startedAt": Self.stamp(ago: 0), "durationMs": .number(840_000)] : ["durationMs": .number(840_000)]),
                node("tests", "Tests", true, "fail", finished("make test", "fail", 52_000), nil, ["command": .string("make test")]),
                node("reviewer", "Reviewer", false, "idle", nil, nil, [:]),
                node("squash", "Squash into main", true, "not started", nil, nil, ["command": .string(Self.squash)]),
            ]
        }
        var run: [String: JSONValue] = [
            "id": .string(id), "graph": .string("review-gate"), "title": .string("Review gate"), "number": .number(id == Self.stepRun ? 4 : 1), "status": .string(stopped ? "stopped" : "running"),
            "input": .string(id == Self.stepRun ? "Fix the flaky switcher test" : "Make the switcher test pass"), "turns": .number(id == Self.stepRun ? 4 : 7), "maxTurns": .number(12),
            "startedAt": Self.stamp(ago: 1_800), "edges": .array([
                .object(["from": .string("coder"), "to": .string("tests"), "on": .string("done")]),
                .object(["from": .string("tests"), "to": .string("coder"), "on": .string("outcome"), "outcome": .string("fail")]),
            ]),
            "moves": .array([]), "held": .array(held), "nodes": .array(nodes),
        ]
        if stopped { run["reason"] = .string(answer == "reject" ? "Squash into main error · rejected" : "stopped"); run["stoppedAt"] = Self.stamp(ago: 0) }
        return .object(run)
    }

    private func resolveRun(_ id: String, answer: String) {
        guard runAnswers[id] == nil else { return }
        runAnswers[id] = answer
        publish("agents.changed", ["workspace": .string(runsWorkspace), "session": .string(id), "kind": .string("resolved"), "request": .string(id == Self.stepRun ? "step-squash" : "cap-1")])
    }

    deinit {
        streaming?.cancel()
    }

    private func streamPerf() {
        let session = PerfFixture.id(PerfFixture.streamed)
        streamed += 1
        let count = streamed
        let turn = Double(PerfFixture.turns + 1 + count / 6)
        var row = Self.entry("agent", "perf-stream-\(count)", text: "Streamed reply \(count): the expiry job frees **\(count)** holds in `reserve.go`.\n\n- checked `expiresAt`\n- ran `go test ./...`")
        if case .object(var fields) = row {
            fields["turn"] = .number(turn)
            row = .object(fields)
        }
        append(session, row)
        update(session) { $0["activity"] = .string("Streamed reply \(count)") }
    }

    private func notifyAll() {
        if mac.id == FixtureMac.pro.id {
            publish("notify.posted", ["id": .string("ntf_p1"), "workspace": .string(workspace), "session": sessions.first?["id"] ?? .null, "title": .string("Permission needed"), "message": .string("Claude wants to run terraform plan in infra."), "kind": .string("permission"), "agent": .bool(true), "ts": Self.stamp(ago: 240)])
        }
        guard mac.id == FixtureMac.studio.id else { return }
        if FixtureFlags.bool(forKey: "inboxQuiet") {
            return publish("notify.posted", ["id": .string("ntf_1"), "workspace": .string(workspace), "title": .string("Build finished"), "message": .string("make test passed in 42 s."), "kind": .string("done"), "ts": Self.stamp(ago: 600)])
        }
        if FixtureFlags.bool(forKey: "docOpened"), let session = sessions.first?["id"] {
            Task {
                try? await Task.sleep(for: .seconds(3))
                publish("docs.opened", ["workspace": .string(workspace), "session": session, "path": .string("/Users/me/src/shop/docs/checkout-retries.md")])
            }
        }
        let renameAfter = FixtureFlags.double(forKey: "renameAfter")
        if renameAfter > 0, !renamed {
            renamed = true
            Task {
                try? await Task.sleep(for: .seconds(renameAfter))
                guard let index = tasks.firstIndex(where: { $0["id"] == .number(9) }) else { return }
                tasks[index]["title"] = .string((tasks[index]["title"]?.stringValue ?? "") + " (renamed on the Mac)")
                bump(tasks[index]["id"])
                publish("backlog.changed", ["workspace": .string(workspace), "id": .number(9), "kind": .string("updated")])
            }
        }
        let asking = sessions.count > 1 ? sessions[1]["id"] ?? .null : .null
        let answeredAfter = FixtureFlags.double(forKey: "runAnsweredAfter")
        if answeredAfter > 0, !runEntries.isEmpty {
            Task {
                try? await Task.sleep(for: .seconds(answeredAfter))
                resolveRun(Self.stepRun, answer: "once")
            }
        }
        if !runEntries.isEmpty {
            publish("notify.posted", ["id": .string("ntf_r1"), "workspace": .string(runsWorkspace), "session": .string(Self.stepRun), "title": .string("Review gate"), "message": .string("A graph step wants to run a command"), "kind": .string("permission"), "ts": Self.stamp(ago: 240)])
        }
        publish("notify.posted", ["id": .string("ntf_0"), "workspace": .string(workspace), "title": .string("Stuck"), "message": .string("No output for 15 minutes"), "kind": .string("stuck"), "ts": Self.stamp(ago: 3600)])
        publish("notify.posted", ["id": .string("ntf_1"), "workspace": .string(workspace), "title": .string("Build finished"), "message": .string("make test passed in 42 s."), "kind": .string("done"), "ts": Self.stamp(ago: 600)])
        publish("notify.posted", ["id": .string("ntf_2"), "workspace": .string(workspace), "session": sessions.first?["id"] ?? .null, "title": .string("Permission needed"), "message": .string("Claude wants to run go test ./... in shop."), "kind": .string("permission"), "agent": .bool(true), "ts": Self.stamp(ago: 60)])
        publish("notify.posted", ["id": .string("ntf_3"), "workspace": .string(workspace), "session": asking, "title": .string("Checkout question"), "message": .string("Should I add retries to the charge step?"), "kind": .string("needs-input"), "agent": .bool(true), "ts": Self.stamp(ago: 30)])
    }

    private func trustGate() {
        for (slot, tree) in gateTrusted {
            replace(slot, tree)
        }
    }

    private static func selecting(_ item: String, in node: JSONValue) -> JSONValue {
        guard case .object(var fields) = node else { return node }
        let list = ["list", "tree"].contains(fields["type"]?.stringValue ?? "") && fields["id"] != nil
        if list, case .object(var props)? = fields["props"] ?? .object([:]) {
            props["selected"] = .string(item)
            fields["props"] = .object(props)
        }
        if let children = fields["children"]?.arrayValue { fields["children"] = .array(children.map { selecting(item, in: $0) }) }
        return .object(fields)
    }

    private func decided(_ params: JSONValue) {
        replace(DecideFixture.slot, decide?.tree ?? .null)
        if DecideFixture.delay > 0, params["action"]?.stringValue == "open" {
            Task {
                try? await Task.sleep(for: .seconds(DecideFixture.delay))
                decide?.next()
                replace(DecideFixture.slot, decide?.tree ?? .null)
            }
        }
    }

    private func waitingRows(_ stamp: (TimeInterval) -> JSONValue) -> [JSONValue] {
        let picks = needs == nil ? ["run"] : NeedsFixture.picks
        let own = sessions.filter { $0["needsYou"] == .bool(true) }.enumerated().compactMap { index, session -> JSONValue? in
            let asks = session["pendingSummary"]?["kind"] == .string("question")
            guard picks.contains(asks ? "ask" : "run"), let id = session["id"]?.stringValue, let text = session["pendingSummary"]?["text"]?.stringValue else { return nil }
            return .object(session.merging(["needsKey": .string(id + (asks ? "/ask/1" : "/permission-3")), "needWords": .string(asks ? text : "Run \(text)?"), "needsYouSince": stamp(Double(index + 1) * 1_320)]) { $1 })
        }
        return own + (needs?.rows(stamp) ?? [])
    }

    private func needed(_ params: JSONValue) async -> (Int, Data) {
        if params["action"] == .string("select"), params["slot"] == .string(NeedsFixture.sidebar) {
            needs?.select(params["value"]?.stringValue ?? "")
        }
        let reply = needs?.act(params) ?? .null
        if let needs {
            replace(NeedsFixture.main, needs.mainTree)
            replace(NeedsFixture.sidebar, needs.homeTree)
        }
        if reply["answered"] != nil { publish(Topic.factoryBoardChanged, [:]) }
        return (200, Self.json(["result": reply]))
    }

    private func replace(_ slot: String, _ tree: JSONValue) {
        let rev = (uiViews[slot]?.rev ?? 0) + 1
        uiViews[slot] = (rev, tree)
        let wire = Data("event: ui\ndata: ".utf8) + Self.json(slotView(slot, rev: rev, tree: tree).objectValue ?? [:]) + Data("\n\n".utf8)
        for subscriber in subscribers {
            subscriber.yield(wire)
        }
    }

    private func slotView(_ slot: String, rev: Int, tree: JSONValue) -> JSONValue {
        .object(["workspaceId": .string(workspace), "slot": .string(slot), "owner": .string(String(slot.prefix { $0 != "." })), "rev": .number(Double(rev)), "tree": tree])
    }

    private var awakeState: JSONValue {
        let battery = awakeScene == "armed"
        let agentHold = awakeScene == "hours"
        let time = awakeUntil.map { $0.formatted(date: .omitted, time: .shortened) } ?? ""
        let agentsHold = awakeMode == "agents" && !battery
        let on = awakeMode == "hours" || awakeMode == "on" || agentsHold || agentHold
        let lead: String? = switch awakeMode {
        case "hours": "Awake until " + time
        case "on": "Awake"
        case "agents" where agentsHold: "Awake · 1 agent"
        default: nil
        }
        let text = !on ? "" : lead.map { $0 + (agentHold ? " +1" : "") } ?? "Awake · release build"
        let mine: String? = switch awakeMode {
        case "hours": "by you until " + time
        case "on": "by you until you turn it off"
        default: nil
        }
        let detail: String = switch (on, awakeMode) {
        case (false, "agents"): battery ? "The Mac sleeps as usual: on battery, agents wait for power." : "The Mac sleeps as usual until an agent is running or waiting for you."
        case (false, _): "The Mac sleeps as usual."
        case (true, "agents") where !agentHold: "Kept awake while 1 agent works, on power."
        default: "Kept awake " + [mine, agentHold ? "by an agent's release build" : nil].compactMap { $0 }.joined(separator: " and ") + (mine == nil ? " until it ends, 20:40 at the latest." : ".")
        }
        let value: String = switch awakeMode {
        case "hours": "Until " + time
        case "agents": "While agents work"
        case "on": "Until turned off"
        default: "Off"
        }
        var holds: [JSONValue] = []
        if !awakeMode.isEmpty {
            holds.append(.object(["kind": .string(awakeMode == "agents" ? "rule" : "you"), "title": .string(awakeMode == "agents" ? "While agents work" : "You"), "trailing": .string(value)]))
        }
        if agentHold {
            holds.append(.object(["kind": .string("agent"), "id": .string("ah_1"), "title": .string("release build"), "trailing": .string("Ship 2.4 release · ≤ 20:40"), "session": sessions.first?["id"] ?? .null, "workspace": .string(workspace)]))
        }
        let options: [JSONValue] = [1, 2, 4, 8, 24].map { .object(["hours": .number(Double($0)), "title": .string($0 == 1 ? "1 Hour" : "\($0) Hours"), "short": .string("\($0) h")]) }
        let labels: JSONValue = .object([
            "section": .string("Keep Awake"),
            "picker": .string("Keep awake"),
            "hours": .object(["title": .string("For Hours"), "active": .string("For \(awakeHours) Hours"), "options": .array(options)]),
            "agents": .object(["title": .string("While Agents Work"), "subtitle": .string("Running or waiting for you")]),
            "on": .object(["title": .string("Until Turned Off")]),
            "off": .object(["title": .string("Turn Off")]),
        ])
        return .object(["on": .bool(on), "armed": .bool(awakeMode == "agents" && !on), "text": .string(text), "detail": .string(detail), "mode": .string(awakeMode), "hours": .number(Double(awakeHours)), "until": .number(awakeUntil.map { $0.timeIntervalSince1970.rounded() } ?? 0), "value": .string(value), "ends": .string(awakeMode == "hours" ? "until " + time : ""), "holds": .array(holds), "labels": labels, "laptop": .bool(battery), "onBattery": .bool(battery), "battery": .bool(false), "display": .bool(false)])
    }

    private var usageState: JSONValue {
        let state = FixtureFlags.string(forKey: "usage") ?? "none"
        guard state != "none" else { return .object(["windows": .object([:])]) }
        let now = Date.now.timeIntervalSince1970.rounded()
        let home = mac.id == FixtureMac.pro.id
        let five: (Double, String) = home ? (12, "allowed") : state == "warning" ? (91, "allowed_warning") : state == "reached" ? (100, "rejected") : (42, "allowed")
        let seven: (Double, String) = home ? (30, "allowed") : (81, "allowed")
        let window = { (used: Double, status: String, resets: Double) -> JSONValue in
            .object(["used": .number(used), "resetsAt": .number(now + resets), "status": .string(status)])
        }
        var out: [String: JSONValue] = [
            "account": .string(home ? "fx-home" : "fx-acme"),
            "accountEmail": .string(home ? "alex@home.example" : "alex@acme.example"),
            "windows": .object(["five_hour": window(five.0, five.1, home ? 4 * 3_600 : 2 * 3_600), "seven_day": window(seven.0, seven.1, home ? 4 * 86_400 : 2 * 86_400)]),
            "updatedAt": .number(now - (mac.id == FixtureMac.studio.id ? 120 : home ? 60 : 300)),
        ]
        if five.1 != "allowed" {
            out["alert"] = .object(["window": .string("five_hour"), "status": .string(five.1), "used": .number(five.0), "resetsAt": .number(now + 2 * 3_600)])
        }
        return .object(out)
    }

    private func askChanged(_ workspace: String) {
        guard let template = sessions.first(where: { $0["id"]?.stringValue == AskDocFixture.session }) else { return }
        let fresh = AskDocFixture.sessions(template, stamp: { Self.stamp(ago: $0) }, flow: askFlow)
        sessions = sessions.map { row in fresh.first { $0["id"] == row["id"] } ?? row }
        transcripts.merge(AskDocFixture.transcripts(flow: askFlow) { kind, id, text in Self.entry(kind, id, text: text) }) { $1 }
        publish("agents.changed", ["workspace": .string(workspace), "session": .string(AskDocFixture.session), "kind": .string("status")])
    }

    private func endHold(_ workspace: String, gen: Int) {
        Task {
            try? await Task.sleep(for: .seconds(AskDocFixture.hold))
            holdEnded(workspace, gen: gen)
        }
    }

    private func holdEnded(_ workspace: String, gen: Int) {
        guard askFlow.gen == gen, askFlow.apply("sendNow") else { return }
        askChanged(workspace)
    }

    private func publish(_ topic: String, _ payload: [String: JSONValue]) {
        seq += 1
        let event = Self.json(["seq": .number(Double(seq)), "topic": .string(topic), "workspace": .string(workspace), "payload": .object(payload)])
        let wire = Data("id: \(seq)\nevent: bus\ndata: ".utf8) + event + Data("\n\n".utf8)
        for subscriber in subscribers {
            subscriber.yield(wire)
        }
    }

    private static func compact(_ entry: JSONValue) -> JSONValue {
        guard case .object(var fields) = entry, let blocks = fields["content"]?.arrayValue else { return entry }
        fields["content"] = .array(blocks.map { block in
            guard case .object(var image) = block, image["type"] == .string("image") else { return block }
            image["data"] = .string("")
            return .object(image)
        })
        return .object(fields)
    }

    private static func slim(_ entry: JSONValue) -> JSONValue {
        guard case .object(var fields) = entry, fields["kind"] == .string("tool"), case .object(var tool) = fields["tool"] ?? .null, tool["content"] != nil || tool["rawInput"] != nil else { return entry }
        let content = tool["content"]?.arrayValue ?? []
        let diffs: [JSONValue] = content.compactMap { item in
            guard item["type"] == .string("diff"), let path = item["path"]?.stringValue else { return nil }
            let lines = LineDiff.lines(old: item["oldText"]?.stringValue ?? "", new: item["newText"]?.stringValue ?? "")
            return .object(["path": .string(path), "added": .number(Double(lines.filter { $0.kind == .added }.count)), "removed": .number(Double(lines.filter { $0.kind == .removed }.count))])
        }
        let output = content.compactMap { $0["type"] == .string("content") ? $0["content"]?["text"]?.stringValue : nil }.joined(separator: "\n")
        tool["content"] = nil
        let input = (tool["rawInput"]?.objectValue ?? [:]).filter { ["command", "description"].contains($0.key) }
        tool["rawInput"] = input.isEmpty ? nil : .object(input)
        fields["tool"] = .object(tool)
        fields["toolSummary"] = .object(["diffs": .array(diffs), "output": .bool(!output.isEmpty)])
        return .object(fields)
    }

    private static func voiceEntry(_ id: String, heard: String) -> JSONValue {
        let prompt: JSONValue = .object([
            "utterance": .string("vu_fixture"),
            "device": .string("phone"),
            "heard": .string(heard),
            "context": .object([
                "pointer": .object(["device": .string("phone"), "section": .string("agents"), "selection": .object(["session": .string("agt_0000000000000002")])]),
                "session": .object(["id": .string("agt_0000000000000002"), "title": .string("Explain the checkout flow"), "status": .string("waiting"), "question": .object(["text": .string("Should I add retries to the charge step?")])]),
                "workspace": .object(["name": .string("shop"), "branches": .array([.string("main"), .string("feat/checkout-retries")])]),
            ]),
        ])
        let text = (try? JSONEncoder().encode(prompt)).map { String(decoding: $0, as: UTF8.self) } ?? ""
        return .object(["kind": .string("user"), "id": .string(id), "turn": .number(1), "from": .string("voice"), "text": .string(text), "voice": .object(["heard": .string(heard), "utterance": .string("vu_fixture")])])
    }

    private func search(_ query: String, in workspace: String) -> [JSONValue] {
        let needle = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !needle.isEmpty else { return [] }
        let snippet = { (text: String) -> String in
            guard let range = text.lowercased().range(of: needle) else { return text }
            let start = text.index(range.lowerBound, offsetBy: -min(30, text.distance(from: text.startIndex, to: range.lowerBound)))
            let line = text[start...].replacingOccurrences(of: "\n", with: " ")
            return (start == text.startIndex ? "" : "…") + line.prefix(120)
        }
        return (workspace == self.workspace ? sessions + (OlderFixture.on ? olderRows : []) : others).compactMap { record in
            let id = record["id"]?.stringValue ?? ""
            let title = record["title"]?.stringValue ?? ""
            var hits: [JSONValue] = title.lowercased().contains(needle) ? [.object(["kind": .string("title"), "snippet": .string(title)])] : []
            for entry in transcripts[id]?["entries"]?.arrayValue ?? [] where hits.count < 3 {
                guard let kind = ["user": "prompt", "agent": "reply"][entry["kind"]?.stringValue ?? ""], let text = entry["text"]?.stringValue, text.lowercased().contains(needle) else { continue }
                hits.append(.object(["kind": .string(kind), "turn": entry["turn"] ?? .number(1), "snippet": .string(snippet(text))]))
            }
            guard !hits.isEmpty else { return nil }
            var result: [String: JSONValue] = ["session": .string(id), "title": .string(title), "status": record["status"] ?? .string("done"), "worktree": record["worktree"] ?? .string(""), "updatedAt": record["updatedAt"] ?? .null, "hits": .array(hits)]
            result["parentSession"] = record["parentSession"]
            result["older"] = record["older"]
            return .object(result)
        }
    }

    private static func entry(_ kind: String, _ id: String, text: String, docLinks: [String: String] = [:], docCards: [JSONValue] = [], images: [JSONValue] = [], imageLinks: [String: String] = [:], taskLinks: [String: String] = [:], cardLinks: [String: String] = [:]) -> JSONValue {
        var fields: [String: JSONValue] = ["kind": .string(kind), "id": .string(id), "turn": .number(1), "text": .string(text)]
        if !docLinks.isEmpty { fields["docLinks"] = .object(docLinks.mapValues(JSONValue.string)) }
        if !docCards.isEmpty { fields["docCards"] = .array(docCards) }
        if !images.isEmpty { fields["images"] = .array(images) }
        if !imageLinks.isEmpty { fields["imageLinks"] = .object(imageLinks.mapValues(JSONValue.string)) }
        if !taskLinks.isEmpty { fields["taskLinks"] = .object(taskLinks.mapValues(JSONValue.string)) }
        if !cardLinks.isEmpty { fields["cardLinks"] = .object(cardLinks.mapValues { .object(["id": .string($0), "title": .string("Add a login")]) }) }
        return .object(fields)
    }

    private static var longTranscript: [JSONValue] {
        let turns = FixtureFlags.integer(forKey: "longTranscriptTurns")
        return (1...(turns > 0 ? turns : 60)).flatMap { turn -> [JSONValue] in
            let lines = (1...(turn % 7 == 0 ? 60 : turn % 3 * 6 + 1)).map { "- step \(turn).\($0): reserve.go keeps the hold until the expiry job releases it" }
            return [
                entry("user", "long-prompt-\(turn)", text: "Turn \(turn): go on"),
                entry("agent", "long-reply-\(turn)", text: "Reply \(turn)\n\n" + lines.joined(separator: "\n")),
            ]
        } + [entry("agent", "long-last", text: "Last reply of the long session")]
    }

    private static func imageRef(_ path: String, width: Int? = nil, height: Int? = nil) -> JSONValue {
        var fields: [String: JSONValue] = ["path": .string(path), "rel": .string(path.replacingOccurrences(of: "/Users/me/src/shop/", with: ""))]
        if let width, let height {
            fields["width"] = .number(Double(width))
            fields["height"] = .number(Double(height))
        }
        return .object(fields)
    }

    private static func image(_ path: String, demo: Bool) -> Data? {
        switch URL(filePath: path).lastPathComponent {
        case "checkout-funnel.png":
            return funnel(CGSize(width: 1200, height: 750), bars: [1.0, 0.72, 0.51, 0.38])
        case "checkout.png":
            return funnel(CGSize(width: 780, height: 1688), bars: [0.9, 0.6, 0.3])
        case "old-flow.png" where demo:
            return funnel(CGSize(width: 1200, height: 750), bars: [0.8, 0.5, 0.3])
        case "icon.png":
            return checker(CGSize(width: 60, height: 40))
        case let name where name.hasPrefix("shot-"):
            return funnel(CGSize(width: 400, height: 300), bars: [])
        default:
            return nil
        }
    }

    private static func checker(_ size: CGSize) -> Data {
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        return UIGraphicsImageRenderer(size: size, format: format).pngData { context in
            UIColor(red: 1, green: 0.82, blue: 0.4, alpha: 1).setFill()
            context.fill(CGRect(origin: .zero, size: size))
            UIColor(red: 0.03, green: 0.23, blue: 0.3, alpha: 1).setFill()
            context.fill(CGRect(x: 0, y: 0, width: size.width / 2, height: size.height / 2))
            context.fill(CGRect(x: size.width / 2, y: size.height / 2, width: size.width / 2, height: size.height / 2))
        }
    }

    private static func funnel(_ size: CGSize, bars: [Double]) -> Data {
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        return UIGraphicsImageRenderer(size: size, format: format).pngData { context in
            UIColor(red: 0.16, green: 0.2, blue: 0.27, alpha: 1).setFill()
            context.fill(CGRect(origin: .zero, size: size))
            let inset = size.width * 0.08
            let slot = (size.height - inset * 2) / Double(bars.count)
            for (index, bar) in bars.enumerated() {
                UIColor(red: 0.65, green: 0.85, blue: 0.36, alpha: 1 - Double(index) * 0.18).setFill()
                let rect = CGRect(x: inset, y: inset + slot * Double(index) + slot * 0.15, width: (size.width - inset * 2) * bar, height: slot * 0.7)
                UIBezierPath(roundedRect: rect, cornerRadius: slot * 0.12).fill()
            }
        }
    }

    private static func questionEntry() -> JSONValue {
        let long = FixtureFlags.bool(forKey: "questionLong")
        let note = JSONValue.string("Type your own answer, or add a note to the option you chose above (optional).")
        let other: (String) -> JSONValue = { .object(["key": .string($0), "type": .string("text"), "title": .string("Other"), "description": note]) }
        let option: (String, String) -> JSONValue = { .object(["value": .string($0), "label": .string($0), "description": .string($1)]) }
        let single = FixtureFlags.bool(forKey: "questionSingle")
        let message = long && single ? "`reserve.go` holds stock with no end date, so a cart that is never paid keeps its items out of the shop for good. The expiry job I am adding needs one number before it can run: how long should a reservation hold stock before the job hands it back? The checkout page times out after ten minutes today, the payment provider allows up to thirty, and saved carts were promised to last a day in the spring release notes, so each choice breaks one of those promises." : "Please answer the following questions."
        let hold: [JSONValue] = long ? [
            option("10 minutes", "Same as the checkout timeout, so a shopper who leaves the payment page loses the items at the same moment the page gives up on them"),
            option("30 minutes", "Covers slow payment pages and the provider's own thirty minute window for bank confirmations, at the cost of stock sitting idle longer"),
            option("2 hours", "Long enough for a shopper who switches devices, short enough that a busy sale does not run dry on abandoned carts"),
            option("24 hours", "For saved carts, as the spring release notes promised; popular items could look sold out for a day during a sale"),
            option("Until the cart is emptied", "No expiry at all, which is today's behaviour; the job only reports how much stock is held, and someone releases it by hand"),
        ] : [
            option("10 minutes", "Same as the checkout timeout"),
            option("30 minutes", "Covers slow payment pages"),
            option("24 hours", "For saved carts"),
        ]
        let holdQuestion = long ? "How long should a reservation hold stock before the expiry job hands it back to the shop, given that the checkout page, the payment provider and the saved carts each promise something different?" : "How long should a reservation hold stock?"
        var entry: [String: JSONValue] = ["kind": .string("elicitation"), "id": .string("elicitation-1"), "turn": .number(1), "elicitation": .object([
            "mode": .string("form"),
            "message": .string(message),
            "needsAnswer": .bool(true),
            "fields": .array(([
                .object(["key": .string("question_0"), "type": .string("choice"), "title": .string("Hold"), "description": .string(holdQuestion), "options": .array(hold)]),
                other("question_0_custom"),
            ] as [JSONValue]) + (single ? [] : [
                .object(["key": .string("question_1"), "type": .string("multi"), "title": .string("Expiry"), "description": .string("What should happen when a reservation expires?"), "options": .array([
                    option("Email the shopper", "One reminder with a link back to the cart"),
                    option("Count it", "A metric for how many carts expire"),
                    option("Restock at once", "No grace period before the stock returns"),
                ])]),
                other("question_1_custom"),
            ])),
        ])]
        if !FixtureFlags.bool(forKey: "noAskDoc"), case .object(var request) = entry["elicitation"] {
            request["askDoc"] = .object([
                "id": .string("askdoc"), "label": .string("Ask in a doc"), "glyph": .string("doc.text"), "key": .string("opt+d"),
                "help": .string(single ? "Claude asks this again in a doc, with the diff and the numbers." : "Claude asks these 2 again in a doc, with the diff and the numbers."),
                "helpAnswered": .string("Your answer to {title} goes with it"), "helpAnsweredMany": .string("Your answers to {title} go with it"),
            ])
            entry["elicitation"] = .object(request)
        }
        if FixtureFlags.bool(forKey: "questionDocs") {
            entry["questionDocs"] = .array([.object(["path": .string("/Users/me/src/shop/docs/conversion.html"), "kind": .string("artifact"), "title": .string("Checkout conversion"), "rel": .string("docs/conversion.html")])])
        }
        return .object(entry)
    }

    private static let openSessions: [(id: String, title: String, ago: TimeInterval, report: String, items: [[String: JSONValue]])] = [
        ("agt_0000000000000021", "Rework the Send review sheet", 360, "**Not checked visually:** ⌘↩ in the sheet. Lists only keep a detail up to 6 em, so it gives way to the title. Fixing it means changing that rule for all lists or adding a new SDUI prop, so it's your call (#185). ①\n\nA session waiting for your review sits under Done today (#132). ②\n\nIf you want, I can also add a ⌘/ shortcuts screen. ③", [
            openDecision("oi-1", "Lists", "How should a long detail in a list row behave?", "Lists only keep a detail up to 6 em, so ⌘↩ gives way to the title.", [("Change the rule for all lists", "Every list changes"), ("Add an SDUI prop", "Only the sheet uses it")]),
            openDecision("oi-2", "Grouping", "Where does a session waiting for your review go?", "#132: today it sits under Done.", [("Done", "As today"), ("Needs you", "Counts in the badge"), ("Its own group", "“Review”, between Running and Done")]),
            openOffer("oi-3", "⌘/ shortcuts screen", "A sheet that lists every key of the section", "If you want, I can also add a ⌘/ shortcuts screen."),
            openOffer("oi-4", "Close #185", "Once the list rule is settled", "I can close #185 after that."),
            openOffer("oi-5", "Tag v0.0.16", "Cut a release with this", "Want me to tag a release?"),
        ]),
        ("agt_0000000000000024", "Port the very long cron detail pattern to every single plugin section in the whole app and check it on the phone", 900, "Done, with the rest left to you.", FixtureFlags.bool(forKey: "openStress") ? [
            openDecision("oi-1", "Timeout", "Should the push keep its thirty second timeout when the Mac is on a slow connection, or should it back off and retry a few times first?", "A long quote from the report that runs over a few lines so the context line wraps the way a real sentence of a real report does on a phone.", [("Keep it", "Thirty seconds, as today"), ("Back off", "Up to two minutes in total, which covers a phone on a train or on a slow hotel connection"), ("Retry once", "One more try after ten seconds"), ("Drop it", "No timeout at all")]),
            openDecision("oi-2", "Deadline", "When is it due?", "Q", [("Today", "End of day"), ("Friday", "End of week")]),
            openDecision("oi-3", "Owner", "Who owns it?", "Q", [("Me", "You"), ("Them", "Someone else")]),
            openOffer("oi-4", "One", "First offer", "Q"), openOffer("oi-5", "Two", "Second offer", "Q"), openOffer("oi-6", "Three", "Third offer", "Q"), openOffer("oi-7", "Four", "Fourth offer", "Q"),
        ] : []),
        ("agt_0000000000000022", "Bump ghostty to 1.2", 120, "Bumped ghostty to 1.2 and rebuilt the terminfo. The old cursor shader is gone, so it's up to you whether to keep the setting. ①", [
            openDecision("oi-1", "Cursor", "Keep the cursor shader setting?", "The old cursor shader is gone.", [("Keep it", "Off by default, ignored for now"), ("Remove it", "Users lose their value")]),
            openOffer("oi-2", "Note it in the changelog", "One line under Terminal", "I can add it to the changelog."),
        ]),
        ("agt_0000000000000023", "Tidy the notifier", 7_200, "Done. If you want, I can also split the file.", []),
    ]

    private static func countOpen(_ record: inout [String: JSONValue], _ items: [JSONValue]) {
        let count = { (n: Int) in n > 0 ? JSONValue.number(Double(n)) : nil }
        let offers = items.count { $0["kind"] == .string("offer") }
        record["openCount"] = count(items.count)
        record["openDecisions"] = count(items.count - offers)
        record["openOffers"] = count(offers)
    }

    private static func openDecision(_ id: String, _ header: String, _ question: String, _ quote: String, _ options: [(String, String)]) -> [String: JSONValue] {
        ["id": .string(id), "kind": .string("decision"), "header": .string(header), "question": .string(question), "quote": .string(quote), "state": .string("open"),
         "options": .array(options.map { .object(["label": .string($0.0), "description": .string($0.1)]) })]
    }

    private static func openOffer(_ id: String, _ label: String, _ description: String, _ quote: String) -> [String: JSONValue] {
        ["id": .string(id), "kind": .string("offer"), "label": .string(label), "description": .string(description), "quote": .string(quote), "state": .string("open")]
    }

    private static func openNumbered(_ items: [[String: JSONValue]]) -> [[String: JSONValue]] {
        let decisions = items.count { $0["kind"] == .string("decision") }
        var next = 0
        return items.map { item in
            guard item["kind"] == .string("decision") else { return item.merging(["number": .number(Double(decisions + 1))]) { $1 } }
            next += 1
            return item.merging(["number": .number(Double(next))]) { $1 }
        }
    }

    private static func openItem(_ fields: [String: JSONValue], at: JSONValue) -> JSONValue {
        .object(fields.merging(["at": at]) { $1 })
    }

    private static func docCard(_ path: String, kind: String, title: String, presented: Bool = false) -> JSONValue {
        .object(["path": .string(path), "kind": .string(kind), "title": .string(title), "rel": .string(path.replacingOccurrences(of: "/Users/me/src/shop/", with: "")), "presented": .bool(presented)])
    }

    private static func session(_ template: [String: JSONValue], id: String, title: String, status: String, ago: TimeInterval, activity: String? = nil) -> [String: JSONValue] {
        var fields = template
        for key in ["pending", "pendingSummary", "question", "parentSession", "needsYou", "needsYouSince"] { fields[key] = nil }
        if let activity { fields["activity"] = .object(["title": .string(activity), "at": stamp(ago: ago)]) }
        fields["id"] = .string(id)
        fields["title"] = .string(title)
        fields["status"] = .string(status)
        fields["asks"] = .bool(false)
        fields["createdAt"] = stamp(ago: ago)
        fields["updatedAt"] = stamp(ago: status == "running" ? 5 : ago)
        if status == "running" { fields["turnStartedAt"] = stamp(ago: ago) }
        regroup(&fields)
        if status == "error" {
            fields["error"] = .string("acp error -32603: exit status 1")
            fields["failure"] = .object(["word": .string("exit 1"), "badge": .string("Stopped · exit 1"), "line": .string("Claude exited with status 1."), "actions": .array([failureAction(id)])])
        }
        return fields
    }

    private static func regroup(_ fields: inout [String: JSONValue]) {
        let status = fields["status"]?.stringValue ?? ""
        let service = fields["service"] == .bool(true)
        let open = status == "done" && (fields["openCount"]?.numberValue ?? 0) > 0
        let group = status == "closed" ? "closed" : fields["needsYou"] == .bool(true) ? "needsYou" : service ? "service" : status == "running" ? "running" : open ? "open" : "done"
        fields["group"] = .string(group)
        fields["active"] = .bool(!service && (status == "running" || status == "waiting"))
        let id = fields["id"] ?? .null
        fields["reopen"] = status == "closed" && fields["handoffTo"] == nil ? .object(["id": .string("reopen"), "label": .string("Reopen"), "icon": .string("arrow.clockwise"), "command": .string("agents.resume"), "args": .object(["session": id])]) : nil
    }

    private static func failureAction(_ session: String) -> JSONValue {
        let args = JSONValue.object(["session": .string(session)])
        return switch FixtureFlags.string(forKey: "failureAction") {
        case "signin": .object(["id": .string("signin"), "label": .string("Sign in"), "icon": .string("person.badge.key")])
        case "continue": .object(["id": .string("continue"), "label": .string("Hand off to a new session"), "icon": .string("arrow.turn.down.right"), "command": .string("agents.handoff"), "args": args])
        default: .object(["id": .string("retry"), "label": .string("Retry"), "icon": .string("arrow.clockwise"), "command": .string("agents.resume"), "args": args])
        }
    }

    private static let homeWorktree = "/Users/me/src/shop"
    private static let choreWorktree = "/Users/me/src/shop/.worktrees/chore/cart-store"
    private var heldChange: Task<Void, Never>?
    private static let heldStart = Date.now

    private func scheduleHeldChange() {
        guard FixtureFlags.object(forKey: "holdFixture") != nil, heldChange == nil, let template = sessions.first else { return }
        let at = Self.heldStart.addingTimeInterval(max(FixtureFlags.double(forKey: "holdFixture"), 4))
        heldChange = Task {
            try? await Task.sleep(for: .seconds(max(at.timeIntervalSinceNow, 0)))
            self.applyHeldChange(template)
        }
    }

    private func applyHeldChange(_ template: [String: JSONValue]) {
        if let index = sessions.firstIndex(where: { $0["id"] == .string("agt_0000000000000004") }) {
            sessions[index]["status"] = .string("waiting")
            sessions[index]["activity"] = nil
            sessions[index]["pending"] = .array([.string("permission-9")])
            sessions[index]["pendingSummary"] = .object(["kind": .string("permission"), "text": .string("git fetch"), "tool": .string("execute"), "at": Self.stamp(ago: 0)])
            sessions[index]["needsYou"] = .bool(true)
            sessions[index]["needsYouSince"] = Self.stamp(ago: 0)
            Self.regroup(&sessions[index])
        }
        var nightly = Self.session(template, id: "agt_0000000000000041", title: "Nightly: deps audit", status: "running", ago: 0, activity: "Started by cron")
        nightly["worktree"] = .string(Self.homeWorktree)
        sessions.append(nightly)
        publish("agents.changed", ["workspace": .string(workspace), "session": .string("agt_0000000000000041"), "kind": .string("status")])
    }

    private static func olderRows(_ template: [String: JSONValue]?) -> [[String: JSONValue]] {
        guard OlderFixture.on, let template else { return [] }
        let titles = ["Fix the flaky checkout test", "Rename cart events", "Split the payments module", "Audit stock reservation logs", "Retry the charge step on 502", "Move coupons to their own table", "Draft the refund flow", "Clean up feature flags"]
        return (0..<OlderFixture.count).map { index in
            var fields = session(template, id: String(format: "agt_00000000000001%02x", index), title: titles[index % titles.count] + (index < titles.count ? "" : " (\(index / titles.count + 1))"), status: "closed", ago: 4 * 86_400 + Double(index) * 7_200)
            fields["worktree"] = .string(index % 3 == 0 ? choreWorktree : homeWorktree)
            fields["older"] = .bool(true)
            return fields
        }
    }

    private static func foldedWords(_ parent: [String: JSONValue], in list: [[String: JSONValue]]) -> JSONValue? {
        func below(_ id: String) -> [[String: JSONValue]] {
            let kids = list.filter { $0["parentSession"] == .string(id) && $0["id"] != .string(id) }
            return kids + kids.flatMap { below($0["id"]?.stringValue ?? "") }
        }
        let rows = below(parent["id"]?.stringValue ?? "")
        guard !rows.isEmpty else { return nil }
        let count = rows.count { $0["needsYou"] == .bool(true) }
        guard count > 0 else { return .string("") }
        if parent["needsYou"] == .bool(true) { return .string("\(AgentSession.asksWord) · \(count) below") }
        return .string(needWords(count))
    }

    private static func needWords(_ count: Int) -> String {
        count == 1 ? "1 needs you" : "\(count) need you"
    }

    private static func treeKeyed(_ list: [[String: JSONValue]]) -> [[String: JSONValue]] {
        let ids = Set(list.compactMap { $0["id"]?.stringValue })
        return list.map { fields in
            var fields = fields
            if FactoryFixture.owns(fields["id"]?.stringValue) { return fields }
            for key in ["inboxKey", "inboxTarget", "inboxWords", "rowWord", "rowLine", "rowTone", "rowFolded", "listOpen"] { fields[key] = nil }
            let worktree = fields["worktree"]?.stringValue ?? homeWorktree
            let home = worktree == homeWorktree
            if fields["kind"] == .string("gate") || fields["talk"] != nil {
                fields["listGroupKey"] = nil
                fields["listGroupLabel"] = nil
            } else {
                fields["listGroupKey"] = .string(home ? "0" : "1 " + worktree)
                fields["listGroupLabel"] = .string(home ? "main" : worktree.components(separatedBy: ".worktrees/").last ?? worktree)
            }
            fields["rowFolded"] = foldedWords(fields, in: list)
            let root = !["nestUnder", "rowUnder", "parentSession"].contains { fields[$0]?.stringValue.map(ids.contains) == true } && fields["hidden"] != .bool(true)
            let status = fields["status"]?.stringValue ?? ""
            let group = fields["group"]?.stringValue ?? ""
            guard root, status != "closed" else { return fields }
            let open = Int(fields["openCount"]?.numberValue ?? 0)
            let service = fields["service"] == .bool(true)
            if open > 0, !service { fields["listOpen"] = .number(Double(open)) }
            if !service, group == "needsYou", fields["kind"] != .string("gate") {
                fields["rowWord"] = .string(AgentSession.asksWord)
                fields["rowLine"] = .string(AgentSession.asksWord)
            } else if status == "error", fields["paused"] != .bool(true) {
                fields["rowWord"] = .string("failed")
                fields["rowLine"] = .string("failed")
                fields["rowTone"] = .string("danger")
            } else if case .object(let landing)? = fields["landing"], let words = landing["words"]?.stringValue, !words.isEmpty {
                fields["rowWord"] = .string(words)
                fields["rowLine"] = landing["line"] ?? .string(words)
                fields["rowTone"] = landing["tone"]
            } else if case .object(let words)? = fields["endWords"] {
                fields["rowLine"] = words["text"]
            }
            let id = fields["id"]?.stringValue ?? ""
            if !service, group == "needsYou" {
                fields["inboxKey"] = .string("0 " + (fields["needsYouSince"]?.stringValue ?? fields["updatedAt"]?.stringValue ?? "") + " " + id)
            } else if !service, group == "open" {
                fields["inboxKey"] = .string("1 " + (fields["openSince"]?.stringValue ?? "") + " " + id)
            }
            return fields
        }
    }

    private static func listGroups(_ rows: [[String: JSONValue]]) -> JSONValue {
        let open = rows.filter { $0["status"] != .string("closed") && $0["listGroupKey"]?.stringValue != nil }
        let groups = Dictionary(grouping: open) { $0["listGroupKey"]?.stringValue ?? "" }
        return .array(groups.sorted { $0.key < $1.key }.map { key, rows in
            let needs = rows.count { $0["needsYou"] == .bool(true) }
            var group: [String: JSONValue] = ["key": .string(key), "fold": rows[0]["worktree"] ?? .string(homeWorktree)]
            if needs > 0 {
                group["needs"] = .number(Double(needs))
                group["words"] = .string(needWords(needs))
            }
            return .object(group)
        })
    }

    private static func listKeyed(_ fields: [String: JSONValue]) -> [String: JSONValue] {
        guard let created = fields["createdAt"]?.stringValue, let id = fields["id"]?.stringValue else { return fields }
        let start = created.replacingOccurrences(of: "-", with: "").replacingOccurrences(of: ":", with: "").replacingOccurrences(of: "Z", with: ".000000000Z")
        return fields.merging(["listKey": .string(start + " " + id)]) { $1 }
    }

    private static func stamp(ago seconds: TimeInterval) -> JSONValue {
        .string(Date.now.addingTimeInterval(-seconds).formatted(.iso8601))
    }

    private static func json(_ value: [String: JSONValue]) -> Data {
        (try? JSONEncoder().encode(JSONValue.object(value))) ?? Data()
    }
}
extension FixtureServer {
    fileprivate static func perfTranscript(turns: Int, seed: Int) -> [JSONValue] {
        (1...turns).flatMap { turn -> [JSONValue] in
            let id = "perf-\(seed)-\(turn)"
            let tool = { (suffix: String, kind: String, title: String, path: String) -> JSONValue in
                .object(["kind": .string("tool"), "id": .string(id + suffix), "turn": .number(Double(turn)), "tool": .object([
                    "kind": .string(kind), "status": .string("completed"), "title": .string(title), "toolCallId": .string(id + suffix),
                    "locations": .array([.object(["path": .string(path)])]),
                ])])
            }
            let markdown = """
            ## Step \(turn): stock holds

            The hold in `reserve.go` stays until the **expiry job** frees it. See [the plan](https://example.com/plan/\(turn)).

            - `Reserve` writes the row with `expiresAt`
            - the job runs every *minute* and frees rows past `expiresAt`
            - a shopper who pays in time keeps the items

            ```go
            func expire(ctx context.Context, db *sql.DB, now time.Time) (int64, error) {
            \treturn db.ExecContext(ctx, "DELETE FROM holds WHERE expires_at < $1", now)
            }
            ```

            | case | result |
            |------|--------|
            | paid | kept |
            | late | freed |
            """
            var rows: [JSONValue] = [
                entry("user", id + "-u", text: "Turn \(turn): go on with the expiry job and keep the tests green"),
                .object(["kind": .string("thought"), "id": .string(id + "-t"), "turn": .number(Double(turn)), "text": .string("The expiry job needs an index on expires_at; reserve.go owns the write.")]),
                entry("agent", id + "-a", text: markdown),
                tool("-r", "read", "Read reserve.go", "/Users/me/src/shop/reserve.go"),
                tool("-e", "edit", "Edit reserve.go", "/Users/me/src/shop/reserve.go"),
                tool("-x", "execute", "go test ./...", "/Users/me/src/shop"),
                entry("agent", id + "-d", text: "Done with step \(turn) of \(seed). Tests pass."),
            ]
            if turn % 9 == 0 {
                rows.append(entry("agent", id + "-i", text: "Screenshot \(turn)", images: [imageRef("/Users/me/src/shop/build/shots/shot-\(turn).png", width: 400, height: 300)]))
            }
            return rows.map { row in
                guard case .object(var fields) = row else { return row }
                fields["turn"] = .number(Double(turn))
                return .object(fields)
            }
        }
    }
}

enum PerfFixture {
    static var on: Bool { FixtureFlags.bool(forKey: "perfFixture") }
    static var sessions: Int { value("perfSessions", 80) }
    static var turns: Int { value("perfTurns", 45) }
    static let long = 10
    static let streamed = 4
    static var stream: Int { FixtureFlags.integer(forKey: "perfStream") }

    private static func value(_ key: String, _ fallback: Int) -> Int {
        let set = FixtureFlags.integer(forKey: key)
        return set > 0 ? set : fallback
    }

    static func id(_ index: Int) -> String {
        String(format: "agt_%016x", 0x900 + index)
    }

    static func title(_ index: Int) -> String {
        ["Add stock reservation expiry", "Fix flaky cart test", "Refactor checkout totals", "Bump Go toolchain", "Draft release notes", "Split payment adapter", "Trace slow search"][index % 7] + " #\(index)"
    }
}

enum ResultFixture {
    static var on: Bool { FixtureFlags.bool(forKey: "resultFixture") }
}

enum OlderFixture {
    static var on: Bool { ClosedFixture.on || FixtureFlags.bool(forKey: "olderFixture") }
    static let count = 32
    static let page = 30
}
