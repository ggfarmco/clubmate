import Foundation
import Observation

import ClubmateProtocol

public enum ResolveResult: Sendable, Equatable {
    case addresses([String])
    case failed(String)
}

public enum ConnectResult: Sendable, Equatable {
    case open
    case refused
    case timedOut
    case localNetworkDenied
    case failed(String)
}

public protocol NetworkProbe: Sendable {
    func tailnetAddresses() -> [String]
    func resolve(_ name: String) async -> ResolveResult
    func connect(host: String, port: Int, timeout: Duration) async -> ConnectResult
}

public struct CheckStep: Identifiable, Sendable, Equatable {
    public enum Verdict: Sendable, Equatable {
        case running
        case pass
        case fail
        case skipped
    }

    public let id: String
    public var title: String
    public var verdict: Verdict
    public var detail: String?
    public var hint: String?

    public init(id: String, title: String, verdict: Verdict = .running, detail: String? = nil, hint: String? = nil) {
        self.id = id
        self.title = title
        self.verdict = verdict
        self.detail = detail
        self.hint = hint
    }
}

@MainActor
@Observable
public final class ConnectionCheck {
    public struct Relay: Sendable, Equatable {
        public let url: URL
        public let macKey: Data
        public let kid: String
        public let ticket: String
        public let computer: String

        public init(url: URL, macKey: Data, kid: String, ticket: String, computer: String) {
            self.url = url
            self.macKey = macKey
            self.kid = kid
            self.ticket = ticket
            self.computer = computer
        }
    }

    public nonisolated static let connectTimeout: Duration = .seconds(4)
    public nonisolated static let streamTimeout: Duration = .seconds(5)
    public nonisolated static let resolveTimeout: Duration = .seconds(5)

    public private(set) var steps: [CheckStep] = []
    public private(set) var running = false
    public private(set) var finishedAt: Date?

    /// Whether this client draws a page of the plugin with Restart on it.
    @ObservationIgnored public var hasRestart: @MainActor (ClientPlugin) -> Bool = { $0.page != false }
    @ObservationIgnored private let local: Bool
    @ObservationIgnored private let hosts: [String]
    @ObservationIgnored private let port: Int
    @ObservationIgnored private let transport: any HTTPTransport
    @ObservationIgnored private let policy: HostPolicy
    @ObservationIgnored private let probe: any NetworkProbe
    @ObservationIgnored private let talker: any CheckTalker
    @ObservationIgnored private let relay: Relay?
    @ObservationIgnored private let unreachable: LinkFailure
    @ObservationIgnored private let computer: String
    @ObservationIgnored private let device: LinkDevice
    @ObservationIgnored private let first: NetworkPath
    @ObservationIgnored private let passed: @MainActor () -> Void
    @ObservationIgnored private var plugins: [ClientPlugin]?
    @ObservationIgnored private var anotherWorks = false

    public init(hosts: [String], port: Int, transport: any HTTPTransport, policy: HostPolicy, probe: any NetworkProbe, talker: any CheckTalker, relay: Relay? = nil, unreachable: LinkFailure = .noAddress, computer: String, device: LinkDevice, first: NetworkPath = .tailnet, passed: @escaping @MainActor () -> Void = {}) {
        local = false
        self.hosts = hosts
        self.port = port
        self.transport = transport
        self.policy = policy
        self.probe = probe
        self.talker = talker
        self.relay = relay
        self.unreachable = unreachable
        self.computer = computer
        self.device = device
        self.first = first
        self.passed = passed
    }

    init(local computer: String, talker: any CheckTalker, passed: @escaping @MainActor () -> Void) {
        local = true
        hosts = []
        port = 0
        transport = URLSessionTransport()
        policy = .tailnet
        probe = SystemProbe()
        self.talker = talker
        relay = nil
        unreachable = .noAddress
        self.computer = computer
        device = .mac
        first = .local
        self.passed = passed
    }

    public var failed: Bool {
        steps.contains { $0.verdict == .fail }
    }

    public var footer: String {
        guard let finishedAt else {
            return local ? "Checks each step to Clubmate on this Mac and says what to fix." : "Checks each step between this \(device.name) and \(computer) and says what to fix."
        }
        let good = local ? "Everything answered." : "Everything answered. Reconnecting now."
        return (failed ? "Something's off — see the steps above." : good) + " Checked at " + LinkStatus.clock(finishedAt) + "."
    }

    /// What Copy as Text and a problem report hold.
    public func report(_ status: LinkStatus, path: NetworkPath?, choice: PathChoice? = nil, log: ConnectionLog) -> String {
        let parts = [
            status.line + (local ? "" : " · port \(port)") + " · path " + (path?.rawValue ?? "none") + (choice.map { " (\($0.rawValue))" } ?? ""),
            steps.isEmpty ? nil : "Check\n" + text,
            "Recent attempts\n" + (log.attempts.isEmpty ? "none" : log.text),
        ]
        return parts.compactMap { $0 }.joined(separator: "\n\n")
    }

    public func run() async {
        guard !running else { return }
        running = true
        finishedAt = nil
        steps = []
        plugins = nil
        anotherWorks = false
        defer {
            running = false
            finishedAt = .now
        }
        for path in local ? [NetworkPath.local] : first == .relay ? [.relay, .tailnet] : [.tailnet, .relay] {
            let answered = switch path {
            case .local: await checkAnswers(.local, prefix: "")
            case .tailnet: hosts.isEmpty && relay != nil ? false : await checkTailnet()
            case .relay: if let relay { await checkRelay(relay) } else { false }
            }
            if answered { anotherWorks = true }
        }
        for plugin in plugins ?? [] { checkPlugin(plugin) }
        if !Task.isCancelled, anotherWorks { passed() }
    }

    private func checkTailnet() async -> Bool {
        guard !hosts.isEmpty else {
            steps.append(CheckStep(id: "tcp", title: "Reach " + computer))
            fail("tcp", unreachable)
            skipAnswers("", unreachable)
            return false
        }
        checkTailscale()
        if steps.last?.verdict == .fail, !policy.allowLoopback {
            for name in hosts.filter(Self.isName) { skip("dns:" + name, "Find " + name, .tailscaleOff) }
            for host in hosts { skip("tcp:" + host, "Reach " + host, .tailscaleOff) }
            skipAnswers("", .noAddress)
            return false
        }
        await checkNames()
        guard let host = await checkPorts().first else {
            skipAnswers("", .noAddress)
            return false
        }
        update("tailscale") { step in
            step.verdict = .pass
            step.detail = "Connected."
            step.hint = nil
        }
        return await checkAnswers(.host(host), prefix: "")
    }

    private func checkRelay(_ relay: Relay) async -> Bool {
        steps.append(CheckStep(id: "relay", title: "Reach the relay"))
        var health = URLRequest(url: relay.url.appending(path: "healthz"), timeoutInterval: TimeInterval(Self.connectTimeout.components.seconds))
        health.httpMethod = "GET"
        let answer = try? await transport.send(health)
        let atRelay = computer + " at the relay"
        guard answer?.1.statusCode == 200 else {
            fail("relay", .relayDown)
            skip("relay-mac", atRelay, .relayDown)
            skip("relay-key", Self.keyTitle, .relayDown)
            skipAnswers(Self.relayPrefix, .relayDown)
            return false
        }
        update("relay") { $0.verdict = .pass; $0.detail = "The relay answered." }
        steps.append(CheckStep(id: "relay-mac", title: atRelay))
        let tunnel = TunnelTransport(relay: relay.url, macKey: relay.macKey, ticket: relay.ticket, outer: transport)
        let opened = await tunnel.checkOpen()
        let missing: LinkFailure? = switch opened {
        case .open, .badKey: nil
        case .macOffline: .notAtRelay
        case .relayUnreachable: .relayDown
        case .revoked: .relayRevoked
        case .silent: .noAnswer(nil)
        case .failed(let why): .other(why)
        }
        if let missing {
            fail("relay-mac", missing)
            skip("relay-key", Self.keyTitle, missing)
            skipAnswers(Self.relayPrefix, missing)
            return false
        }
        update("relay-mac") { $0.verdict = .pass; $0.detail = computer + " is connected." }
        steps.append(CheckStep(id: "relay-key", title: Self.keyTitle, verdict: .pass, detail: "Key verified."))
        if opened == .badKey {
            fail("relay-key", .wrongKey)
            skipAnswers(Self.relayPrefix, .wrongKey)
            return false
        }
        return await checkAnswers(.relay(tunnel), prefix: Self.relayPrefix)
    }

    private static let keyTitle = "The Mac's key"
    private static let relayPrefix = "relay-"

    private func titles(_ prefix: String) -> (answers: String, live: String) {
        let through = prefix.isEmpty ? "" : " through the relay"
        return ("Clubmate answers" + through, "Live updates" + through)
    }

    private func checkAnswers(_ route: CheckRoute, prefix: String) async -> Bool {
        let (answers, live) = (prefix + "hello", prefix + "events")
        steps.append(CheckStep(id: answers, title: titles(prefix).answers))
        let talk: any CheckTalk
        do {
            talk = try await talker.open(route)
        } catch {
            let why = LinkFailure.from(error)
            fail(answers, why)
            skip(live, titles(prefix).live, why)
            return false
        }
        update(answers) { $0.verdict = .pass; $0.detail = computer + " answered." }
        steps.append(CheckStep(id: live, title: titles(prefix).live, detail: "Waiting for the first update."))
        do {
            let found = try await talk.live()
            plugins = plugins ?? found
            update(live) { $0.verdict = .pass; $0.detail = "Updates are arriving." }
            await talk.close()
            return true
        } catch {
            await talk.close()
            let why = LinkFailure.from(error)
            switch why {
            case .appTooOld, .computerTooOld, .revoked, .relayRevoked:
                fail(answers, why)
                steps.removeAll { $0.id == live }
                skip(live, titles(prefix).live, why)
            default:
                fail(live, why)
            }
            return false
        }
    }

    private func checkPlugin(_ plugin: ClientPlugin) {
        let what: String
        switch plugin.state {
        case "backoff": what = " crashed, restarting"
        case "starting" where !plugin.lastError.isEmpty: what = " crashed, restarting"
        case "failed", "stopped": what = " stopped"
        default: return
        }
        let name = plugin.name ?? plugin.id
        let place = hasRestart(plugin) ? name : local ? "Settings › Plugins" : "Settings › Plugins on " + computer
        let detail = plugin.lastError.split(whereSeparator: \.isNewline).prefix(3).joined(separator: "\n")
        steps.append(CheckStep(id: "plugin:" + plugin.id, title: name + what, verdict: .fail, detail: detail.isEmpty ? nil : detail, hint: "Open \(place) and choose Restart."))
    }

    public var text: String {
        steps.map { step in
            let mark = switch step.verdict {
            case .running: "…"
            case .pass: "✓"
            case .fail: "✗"
            case .skipped: "–"
            }
            return ([mark + " " + step.title] + [step.detail, step.hint].compactMap { $0.map { "  " + $0 } }).joined(separator: "\n")
        }.joined(separator: "\n")
    }

    private func checkTailscale() {
        steps.append(CheckStep(id: "tailscale", title: "Tailscale on this " + device.name, verdict: .pass, detail: "Connected."))
        guard probe.tailnetAddresses().isEmpty else { return }
        fail("tailscale", .tailscaleOff)
        if anotherWorks { update("tailscale") { $0.hint = "Turn on Tailscale to connect directly." } }
    }

    private func checkNames() async {
        for name in hosts.filter(Self.isName) {
            let id = "dns:" + name
            steps.append(CheckStep(id: id, title: "Find " + name))
            switch await resolve(name) {
            case .addresses(let found) where !found.isEmpty:
                update(id) { $0.verdict = .pass; $0.detail = found.joined(separator: ", ") }
            case .addresses:
                update(id) { $0.verdict = .fail; $0.detail = "No address."; $0.hint = dnsHint }
            case .failed(let reason):
                update(id) { $0.verdict = .fail; $0.detail = reason; $0.hint = dnsHint }
            }
        }
    }

    private func resolve(_ name: String) async -> ResolveResult {
        await withTaskGroup(of: ResolveResult?.self) { group in
            group.addTask { [probe] in await probe.resolve(name) }
            group.addTask {
                try? await Task.sleep(for: Self.resolveTimeout)
                return nil
            }
            let first = await group.next() ?? nil
            group.cancelAll()
            return first ?? .failed("No answer from DNS in \(Int(Self.resolveTimeout.components.seconds)) s.")
        }
    }

    private var dnsHint: String {
        "Turn on MagicDNS (Use Tailscale DNS) in the Tailscale app, or check that \(computer) is still on your tailnet."
    }

    private func checkPorts() async -> [String] {
        for host in hosts {
            steps.append(CheckStep(id: "tcp:" + host, title: "Reach " + host))
        }
        let results = await withTaskGroup(of: (String, ConnectResult).self) { group in
            for host in hosts {
                group.addTask { [probe, port] in (host, await probe.connect(host: host, port: port, timeout: Self.connectTimeout)) }
            }
            var results: [String: ConnectResult] = [:]
            for await (host, result) in group {
                results[host] = result
                show(result, "tcp:" + host)
            }
            return results
        }
        return hosts.filter { results[$0] == .open }
    }

    private func show(_ result: ConnectResult, _ id: String) {
        switch result {
        case .open: update(id) { $0.verdict = .pass; $0.detail = "Connection opened." }
        case .refused: fail(id, .refused(port))
        case .timedOut: fail(id, .noAnswer(Int(Self.connectTimeout.components.seconds)))
        case .localNetworkDenied: fail(id, .localNetworkDenied)
        case .failed(let reason): fail(id, .other(reason))
        }
    }

    private func fail(_ id: String, _ failure: LinkFailure) {
        let words = failure.words(computer: computer, device: device)
        update(id) { $0.verdict = .fail; $0.detail = words.detail; $0.hint = words.hint }
    }

    private func skipAnswers(_ prefix: String, _ failure: LinkFailure) {
        skip(prefix + "hello", titles(prefix).answers, failure)
        skip(prefix + "events", titles(prefix).live, failure)
    }

    private func skip(_ id: String, _ title: String, _ failure: LinkFailure) {
        steps.append(CheckStep(id: id, title: title, verdict: .skipped, detail: "Skipped — " + failure.words(computer: computer, device: device).skip + "."))
    }

    private func update(_ id: String, _ change: (inout CheckStep) -> Void) {
        guard let index = steps.firstIndex(where: { $0.id == id }) else { return }
        change(&steps[index])
    }

    static func isName(_ host: String) -> Bool {
        !host.contains(":") && host.split(separator: ".").contains { $0.contains(where: \.isLetter) }
    }
}
