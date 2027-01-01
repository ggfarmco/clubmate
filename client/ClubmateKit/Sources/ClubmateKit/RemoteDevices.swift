import CoreGraphics
import Foundation
import Observation

import ClubmateProtocol

public struct RemoteStatus: Decodable, Sendable, Equatable {
    public enum State: Sendable, Equatable {
        case off
        case listening
        case starting
        case failed
    }

    public let enabled: Bool
    public let port: Int
    public let listening: [String]
    public let hosts: [String]
    public let error: String
    public let computer: RemoteComputer?
    public let systemName: String
    public let titleBarColour: Bool
    public let otherMacs: [RemoteOtherMac]
    public let titleDot: Bool
    public let relay: RemoteRelay?
    public let tunnel: RemoteTunnel?
    public let tailnet: RemoteTailnet?
    public let access: RemoteAccess?
    /// The address of the proxy that an invitation carries. Empty when none is set.
    public let https: String

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        enabled = try container.decodeIfPresent(Bool.self, forKey: .enabled) ?? false
        port = try container.decodeIfPresent(Int.self, forKey: .port) ?? 0
        listening = try container.decodeIfPresent([String].self, forKey: .listening) ?? []
        hosts = try container.decodeIfPresent([String].self, forKey: .hosts) ?? []
        error = try container.decodeIfPresent(String.self, forKey: .error) ?? ""
        computer = try container.decodeIfPresent(RemoteComputer.self, forKey: .computer)
        systemName = try container.decodeIfPresent(String.self, forKey: .systemName) ?? ""
        titleBarColour = try container.decodeIfPresent(Bool.self, forKey: .titleBarColour) ?? true
        otherMacs = try container.decodeIfPresent([RemoteOtherMac].self, forKey: .otherMacs) ?? []
        titleDot = try container.decodeIfPresent(Bool.self, forKey: .titleDot) ?? false
        relay = try container.decodeIfPresent(RemoteRelay.self, forKey: .relay)
        tunnel = try container.decodeIfPresent(RemoteTunnel.self, forKey: .tunnel)
        tailnet = try container.decodeIfPresent(RemoteTailnet.self, forKey: .tailnet)
        access = try container.decodeIfPresent(RemoteAccess.self, forKey: .access)
        https = try container.decodeIfPresent(String.self, forKey: .https) ?? ""
    }

    private enum CodingKeys: String, CodingKey {
        case enabled, port, listening, hosts, error, computer, systemName, titleBarColour, otherMacs, titleDot, relay, tunnel, tailnet, access, https
    }

    public var state: State {
        if !enabled { return .off }
        if !error.isEmpty { return .failed }
        return listening.isEmpty ? .starting : .listening
    }

    public var summary: String {
        switch state {
        case .off: "Off"
        case .failed: error
        case .starting: "Waiting for a Tailscale address"
        case .listening: "Listening on \(address)"
        }
    }

    private var address: String {
        guard let host = hosts.first else { return listening.first ?? "" }
        return host.contains(":") ? "[\(host)]:\(port)" : "\(host):\(port)"
    }
}

/// Whether the core accepted this computer as the one that the pairings were made for. No device connects before that.
public struct RemoteAccess: Decodable, Sendable, Equatable {
    public enum State: String, Decodable, Sendable {
        case ready, phone, waiting, retry, denied, nokey
    }

    public let state: State
    public let detail: String

    public init(state: State, detail: String = "") {
        self.state = state
        self.detail = detail
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        state = (try? container.decodeIfPresent(State.self, forKey: .state)) ?? .retry
        detail = try container.decodeIfPresent(String.self, forKey: .detail) ?? ""
    }

    private enum CodingKeys: String, CodingKey {
        case state, detail
    }
}

public struct RemoteTailnet: Decodable, Sendable, Equatable {
    public enum Severity: String, Decodable, Sendable {
        case ok, note, warn, error
    }

    public let state: String
    public let severity: Severity
    public let detail: String

    public init(state: String, severity: Severity, detail: String) {
        self.state = state
        self.severity = severity
        self.detail = detail
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        state = try container.decodeIfPresent(String.self, forKey: .state) ?? ""
        severity = (try? container.decodeIfPresent(Severity.self, forKey: .severity)) ?? .error
        detail = try container.decodeIfPresent(String.self, forKey: .detail) ?? ""
    }

    private enum CodingKeys: String, CodingKey {
        case state, severity, detail
    }
}

public struct RemoteRelay: Decodable, Sendable, Equatable {
    public let mode: String
    public let url: String
    public let state: String
    public let detail: String

    public init(mode: String, url: String, state: String, detail: String) {
        self.mode = mode
        self.url = url
        self.state = state
        self.detail = detail
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        mode = try container.decodeIfPresent(String.self, forKey: .mode) ?? ""
        url = try container.decodeIfPresent(String.self, forKey: .url) ?? ""
        state = try container.decodeIfPresent(String.self, forKey: .state) ?? ""
        detail = try container.decodeIfPresent(String.self, forKey: .detail) ?? ""
    }

    private enum CodingKeys: String, CodingKey {
        case mode, url, state, detail
    }

    public var host: String {
        URL(string: url)?.host ?? url
    }
}

public struct RemoteTunnel: Decodable, Sendable, Equatable {
    public let on: Bool
    public let url: String
    public let connected: Bool
    public let error: String
    public let channels: Int
    public let state: String
    public let detail: String

    public init(on: Bool, url: String = "", connected: Bool = false, error: String = "", channels: Int = 0, state: String = "", detail: String = "") {
        self.on = on
        self.url = url
        self.connected = connected
        self.error = error
        self.channels = channels
        self.state = state
        self.detail = detail
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        on = try container.decodeIfPresent(Bool.self, forKey: .on) ?? false
        url = try container.decodeIfPresent(String.self, forKey: .url) ?? ""
        connected = try container.decodeIfPresent(Bool.self, forKey: .connected) ?? false
        error = try container.decodeIfPresent(String.self, forKey: .error) ?? ""
        channels = try container.decodeIfPresent(Int.self, forKey: .channels) ?? 0
        state = try container.decodeIfPresent(String.self, forKey: .state) ?? ""
        detail = try container.decodeIfPresent(String.self, forKey: .detail) ?? ""
    }

    private enum CodingKeys: String, CodingKey {
        case on, url, connected, error, channels, state, detail
    }
}

public struct RemoteComputer: Decodable, Sendable, Equatable {
    public let id: String
    public let name: String
    public let colour: String

    public init(id: String, name: String, colour: String) {
        self.id = id
        self.name = name
        self.colour = colour
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try container.decodeIfPresent(String.self, forKey: .name) ?? ""
        colour = try container.decodeIfPresent(String.self, forKey: .colour) ?? ""
    }

    private enum CodingKeys: String, CodingKey {
        case id, name, colour
    }
}

public struct RemoteOtherMac: Decodable, Sendable, Equatable {
    public let name: String
    public let colour: String
    public let devices: [String]

    public init(name: String, colour: String, devices: [String]) {
        self.name = name
        self.colour = colour
        self.devices = devices
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        name = try container.decodeIfPresent(String.self, forKey: .name) ?? ""
        colour = try container.decodeIfPresent(String.self, forKey: .colour) ?? ""
        devices = try container.decodeIfPresent([String].self, forKey: .devices) ?? []
    }

    private enum CodingKeys: String, CodingKey {
        case name, colour, devices
    }
}

public struct RemoteDevice: Decodable, Sendable, Equatable, Identifiable {
    public let id: String
    public let name: String
    public let model: String
    public let pairedAt: Date
    public let lastSeen: Date?
    public let connected: Bool
    /// Whose device it is. Empty: the owner's own.
    public let person: String
    /// What that person may do here. An older core says neither.
    public let role: String

    public init(id: String, name: String, model: String, pairedAt: Date, lastSeen: Date?, connected: Bool, person: String = "", role: String = "") {
        self.id = id
        self.name = name
        self.model = model
        self.pairedAt = pairedAt
        self.lastSeen = lastSeen
        self.connected = connected
        self.person = person
        self.role = role
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(String.self, forKey: .id)
        name = try container.decodeIfPresent(String.self, forKey: .name) ?? ""
        model = try container.decodeIfPresent(String.self, forKey: .model) ?? ""
        pairedAt = try container.decode(Date.self, forKey: .pairedAt)
        lastSeen = try container.decodeIfPresent(Date.self, forKey: .lastSeen).flatMap { $0.timeIntervalSinceReferenceDate > 0 ? $0 : nil }
        connected = try container.decodeIfPresent(Bool.self, forKey: .connected) ?? false
        person = try container.decodeIfPresent(String.self, forKey: .person) ?? ""
        role = try container.decodeIfPresent(String.self, forKey: .role) ?? ""
    }

    private enum CodingKeys: String, CodingKey {
        case id, name, model, pairedAt, lastSeen, connected, person, role
    }

    public var owner: String { person.isEmpty ? "You" : person }

    public func access(to computer: String) -> String {
        let role = person.isEmpty ? "Owner" : role
        return "Access to \(computer)" + (role.isEmpty ? "" : " · \(role)")
    }

    public var title: String {
        name.isEmpty ? (model.isEmpty ? id : model) : name
    }

    public func presence(now: Date, locale: Locale = .autoupdatingCurrent) -> String {
        if connected { return "Connected" }
        guard let lastSeen else { return "Never connected" }
        if now.timeIntervalSince(lastSeen) < 60 { return "Last seen just now" }
        let formatter = RelativeDateTimeFormatter()
        formatter.locale = locale
        formatter.unitsStyle = .full
        return "Last seen \(formatter.localizedString(for: lastSeen, relativeTo: now))"
    }

    public static func sorted(_ devices: [RemoteDevice]) -> [RemoteDevice] {
        devices.sorted { ($0.pairedAt, $1.title, $0.id) > ($1.pairedAt, $0.title, $1.id) }
    }

    public static func newlyPaired(from old: [RemoteDevice], to new: [RemoteDevice]) -> RemoteDevice? {
        new.first { device in !old.contains { $0.id == device.id && $0.pairedAt == device.pairedAt } }
    }
}

/// One QR code of this computer. The link is a secret of the owner: it goes to the screen and the clipboard only.
public struct RemoteCode: Sendable, Equatable {
    public enum Kind: Sendable, Equatable {
        /// Pairs one new device.
        case invite
        /// A phone that was paired before confirms this computer.
        case confirm
        /// Gives a paired phone the public key of this computer again.
        case key

        var command: String { self == .invite ? "remote.invite" : "remote.recover" }
    }

    public let kind: Kind
    public let link: String
    /// Nil: the code has no end.
    public let expiresAt: Date?

    public init(kind: Kind, link: String, expiresAt: Date?) {
        self.kind = kind
        self.link = link
        self.expiresAt = expiresAt
    }

    public func isExpired(now: Date) -> Bool { expiresAt.map { $0 <= now } ?? false }

    public func countdown(now: Date) -> String? {
        guard let expiresAt else { return nil }
        let left = Int(expiresAt.timeIntervalSince(now).rounded(.up))
        guard left > 0 else { return nil }
        return "\(left / 60):\(String(format: "%02d", left % 60))"
    }
}

private struct RemoteLink: Decodable {
    let link: String
    let expiresAt: Date?
}

@MainActor
@Observable
public final class RemoteDevicesModel: BusFollower {
    public enum Phase: Sendable, Equatable {
        case loading
        case ready
        case unavailable(String)
    }

    public struct Ask: Sendable, Equatable {
        public let message: String
        public var detail = ""
        public let action: String
        public let destructive: Bool
    }

    public typealias Run = @MainActor (CommandInvocation) async -> Result<JSONValue, ClubmateError>

    public static let topic = "remote.changed"
    public static let rotate = Ask(message: "Make a new relay key? Phones switch to it when they next connect.", action: "Make New Key", destructive: false)
    public static let missingPlugin = "The remote plugin is not installed or not running."
    public static let settingsPresenter = "settings"
    static let qrSide = 720

    public private(set) var phase = Phase.loading
    public private(set) var status: RemoteStatus?
    public private(set) var devices: [RemoteDevice] = []
    public private(set) var code: RemoteCode?
    /// What the sheet shows or waits for.
    public private(set) var asked = RemoteCode.Kind.invite
    public private(set) var presenter: String?
    public private(set) var qr: CGImage?
    public private(set) var notice: String?
    public private(set) var error: String?
    public private(set) var busy = false

    public var access: RemoteAccess.State? { status.map { $0.access?.state ?? .retry } }
    public var pairReady: Bool { phase == .ready && access == .ready }

    /// Why no device can be invited now.
    public var pairHint: String {
        if case .unavailable(let detail) = phase { return detail }
        return switch access {
        case .ready: ""
        case .phone, .waiting: "Confirm this Mac with a phone that was paired before, or set it up as a new computer. Then invite a device."
        case .denied, .nokey: "Set this Mac up as a new computer. Then invite a device."
        case .retry: "Clubmate couldn’t verify this Mac. Check again. Then invite a device."
        case nil: "Clubmate is verifying this Mac. Try again in a moment."
        }
    }

    public var macName: String {
        for name in [status?.computer?.name, status?.systemName] {
            if let name, !name.isEmpty { return name }
        }
        return "this Mac"
    }

    /// A new code takes the place of the one on the screen: its sheet stays open until the reply.
    private var renews = false
    @ObservationIgnored private let run: Run
    @ObservationIgnored private let confirm: @MainActor (Ask) async -> Bool
    @ObservationIgnored private var baseline: [RemoteDevice] = []
    /// Counts the codes that were asked for. A reply for an older one changes nothing on the screen.
    @ObservationIgnored private var turn = 0
    @ObservationIgnored private var loads = 0
    @ObservationIgnored private var applied = 0
    /// The core can answer two calls in any order, and a late cancel would end the next code.
    @ObservationIgnored private var last: Task<Void, Never>?

    public init(run: @escaping Run, confirm: @escaping @MainActor (Ask) async -> Bool) {
        self.run = run
        self.confirm = confirm
    }

    public func load() async {
        loads += 1
        let load = loads, shown = turn, before = code
        let status: RemoteStatus
        var devices: [RemoteDevice] = []
        do {
            status = try await call("remote.status")
            if status.access?.state == .ready {
                devices = RemoteDevice.sorted(try await call("remote.devices") as [RemoteDevice]? ?? [])
            }
        } catch {
            if load > applied { phase = .unavailable(Self.unavailable(error)) }
            return
        }
        guard load > applied else { return }
        applied = load
        if let before, turn == shown, code == before { settle(before, status, devices) }
        if status != self.status { self.status = status }
        if devices != self.devices { self.devices = devices }
        if phase != .ready { phase = .ready }
    }

    /// A code that did its work, or that cannot work any more, leaves the screen.
    private func settle(_ code: RemoteCode, _ status: RemoteStatus, _ devices: [RemoteDevice]) {
        let ready = status.access?.state == .ready
        switch code.kind {
        case .invite:
            if ready, let device = RemoteDevice.newlyPaired(from: baseline, to: devices) {
                close()
                notice = "Paired \(device.title)"
            } else if !ready || !status.enabled {
                close()
            }
        case .confirm where ready:
            close()
            notice = "This Mac is confirmed. Your devices can connect again."
        case .confirm, .key: break
        }
    }

    public func receive(_ value: JSONValue) async {
        await load()
    }

    public func setEnabled(_ enabled: Bool) async {
        await act { self.status = try await self.call("remote.enable", ["enabled": .bool(enabled)]) }
    }

    public func setColour(_ colour: String) async {
        await act { self.status = try await self.call("remote.set-colour", ["colour": .string(colour)]) }
    }

    @discardableResult
    public func setName(_ name: String) async -> Bool {
        await act { self.status = try await self.call("remote.set-name", ["name": .string(name)]) }
        return error == nil
    }

    public func setTitleBarColour(_ enabled: Bool) async {
        await act { self.status = try await self.call("remote.set-title-bar-colour", ["enabled": .bool(enabled)]) }
    }

    public func setTunnel(_ on: Bool) async {
        await act { self.status = try await self.call("remote.set-tunnel", ["on": .bool(on)]) }
    }

    public func rotateRelayKey() async {
        guard await confirm(Self.rotate) else { return }
        await act { self.status = try await self.call("remote.tunnel-rotate") }
    }

    public func pair(in presenter: String = settingsPresenter) async { await show(.invite, in: presenter) }

    public func show(_ kind: RemoteCode.Kind, in presenter: String = settingsPresenter) async {
        let open = presents(in: presenter)
        close()
        let mine = turn
        self.presenter = presenter
        asked = kind
        renews = open
        defer { if turn == mine { shown(in: presenter) } }
        error = nil
        notice = nil
        if status == nil || kind == .invite && !pairReady { await load() }
        guard turn == mine else { return }
        guard kind != .invite || pairReady else {
            error = pairHint
            return
        }
        busy = true
        defer { busy = false }
        baseline = devices
        do {
            let reply: RemoteLink = try await inTurn { try await self.call(kind.command) }
            guard turn == mine else {
                // A newer code ends this one itself.
                if self.presenter == nil { await cancel(kind) }
                return
            }
            qr = QRCode.image(reply.link, minSide: Self.qrSide)
            code = RemoteCode(kind: kind, link: reply.link, expiresAt: reply.expiresAt)
            await load()
        } catch {
            guard turn == mine else { return }
            self.error = Self.unavailable(error)
        }
    }

    public func presents(in presenter: String?) -> Bool {
        guard let presenter, self.presenter == presenter else { return false }
        return presenter != Self.settingsPresenter || code != nil || renews
    }

    /// Settings shows an error on the page. Its sheet goes away without `done`, which would take the error with it.
    private func shown(in presenter: String) {
        renews = false
        if presenter == Self.settingsPresenter, code == nil { self.presenter = nil }
    }

    /// The code stops working when its sheet closes.
    public func done(in presenter: String) async {
        guard self.presenter == presenter else { return }
        let kind = code?.kind
        close()
        error = nil
        if let kind { await cancel(kind) }
    }

    private func cancel(_ kind: RemoteCode.Kind) async {
        guard kind != .key else { return }
        do {
            let _: JSONValue = try await inTurn { try await self.call("remote.cancel-invite") }
        } catch {
            self.error = "The code may still work for up to 5 minutes: \(Self.unavailable(error))"
        }
        await load()
    }

    /// Asks the core again whether this is the computer that the pairings were made for.
    public func verify() async {
        notice = nil
        await act { self.status = try await self.call("remote.verify") }
        await load()
        // The card of the access says the reason in words.
        if let access = status?.access, access.state != .ready, error == access.detail { error = nil }
    }

    public func reset() async {
        let ask = Ask(message: "Set up \(macName) as a new computer?", detail: "Every phone and computer that was paired with it must be paired again. Its name, colour and port start again. Your workspaces and sessions stay here.", action: "Set up as new", destructive: true)
        guard await confirm(ask) else { return }
        close()
        await act { self.status = try await self.call("remote.reset") }
        await load()
        if error == nil, pairReady { notice = "This Mac is a new computer now. Invite your devices again." }
    }

    public func revoke(_ device: RemoteDevice) async {
        let rest = devices.count > 1 ? " Your other devices will stay connected." : ""
        let ask = Ask(message: "Revoke access for \(device.title)?", detail: "\(device.title) will lose access to every workspace on \(macName).\(rest)", action: "Revoke access", destructive: true)
        guard await confirm(ask) else { return }
        notice = nil
        await act { let _: JSONValue = try await self.call("remote.revoke", ["device": .string(device.id)]) }
        await load()
    }

    private func close() {
        turn += 1
        renews = false
        presenter = nil
        code = nil
        qr = nil
        baseline = []
    }

    private func inTurn<T: Sendable>(_ body: @escaping @MainActor () async throws -> T) async throws -> T {
        let before = last
        let task = Task { @MainActor in
            await before?.value
            return try await body()
        }
        last = Task { _ = try? await task.value }
        return try await task.value
    }

    private func act(_ body: @MainActor () async throws -> Void) async {
        busy = true
        defer { busy = false }
        do {
            try await body()
            error = nil
        } catch {
            self.error = Self.unavailable(error)
        }
    }

    private func call<T: Decodable>(_ id: String, _ args: [String: JSONValue] = [:]) async throws -> T {
        try await reply(id, args, run)
    }

    static func unavailable(_ error: any Error) -> String {
        guard let error = error as? ClubmateError else { return "unexpected reply: \(error)" }
        if case .rpc(_, let message) = error, message.contains("unknown command") { return missingPlugin }
        return error.commandText
    }
}

@MainActor
private func reply<T: Decodable>(_ id: String, _ args: [String: JSONValue], _ run: RemoteDevicesModel.Run) async throws -> T {
    switch await run(CommandInvocation(id: id, args: .object(args))) {
    case .success(let value):
        return try value.decode(T.self)
    case .failure(let failure):
        throw failure
    }
}

@MainActor
@Observable
public final class PushRules {
    public struct Rule: Equatable, Sendable {
        public var on: Bool?
        public var busy = false
        public var error: String?
    }

    public typealias Run = @MainActor (CommandInvocation, _ workspace: String) async -> Result<JSONValue, ClubmateError>

    private struct State: Decodable {
        let on: Bool
    }

    private static let command = "remote.push-rule"

    public private(set) var rules: [String: Rule] = [:]
    @ObservationIgnored private var reads: [String: Int] = [:]

    public init() {}

    public func rule(_ workspace: String) -> Rule {
        rules[workspace] ?? Rule()
    }

    public func load(_ workspaces: [String], run: @escaping Run) async {
        await withDiscardingTaskGroup { group in
            for workspace in workspaces {
                group.addTask { await self.read(workspace, run) }
            }
        }
    }

    public func set(_ workspace: String, _ on: Bool, run: @escaping Run) async {
        guard !rule(workspace).busy else { return }
        reads[workspace, default: 0] += 1
        rules[workspace] = Rule(on: on, busy: true)
        do {
            let state: State = try await reply(Self.command, ["on": .bool(on)]) { await run($0, workspace) }
            rules[workspace] = Rule(on: state.on)
        } catch {
            rules[workspace] = Rule()
            await read(workspace, run)
            rules[workspace, default: Rule()].error = RemoteDevicesModel.unavailable(error)
        }
    }

    private func read(_ workspace: String, _ run: @escaping Run) async {
        guard !rule(workspace).busy else { return }
        reads[workspace, default: 0] += 1
        let read = reads[workspace]
        let next: Rule
        do {
            let state: State = try await reply(Self.command, [:]) { await run($0, workspace) }
            next = Rule(on: state.on)
        } catch {
            next = Rule(on: rule(workspace).on, error: RemoteDevicesModel.unavailable(error))
        }
        guard reads[workspace] == read else { return }
        rules[workspace] = next
    }
}
