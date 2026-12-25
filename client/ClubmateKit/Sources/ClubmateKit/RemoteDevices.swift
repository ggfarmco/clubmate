import CoreGraphics
import CoreImage
import CoreImage.CIFilterBuiltins
import Foundation
import Observation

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
    public let pairReady: Bool?
    public let pairHint: String
    public let companion: RemoteCompanion?

    public init(enabled: Bool, port: Int, listening: [String], hosts: [String], error: String, computer: RemoteComputer? = nil, systemName: String = "", titleBarColour: Bool = true, otherMacs: [RemoteOtherMac] = [], titleDot: Bool = false, relay: RemoteRelay? = nil, tunnel: RemoteTunnel? = nil, tailnet: RemoteTailnet? = nil, pairReady: Bool? = nil, pairHint: String = "", companion: RemoteCompanion? = nil) {
        self.enabled = enabled
        self.port = port
        self.listening = listening
        self.hosts = hosts
        self.error = error
        self.computer = computer
        self.systemName = systemName
        self.titleBarColour = titleBarColour
        self.otherMacs = otherMacs
        self.titleDot = titleDot
        self.relay = relay
        self.tunnel = tunnel
        self.tailnet = tailnet
        self.pairReady = pairReady
        self.pairHint = pairHint
        self.companion = companion
    }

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
        pairReady = try container.decodeIfPresent(Bool.self, forKey: .pairReady)
        pairHint = try container.decodeIfPresent(String.self, forKey: .pairHint) ?? ""
        companion = try? container.decodeIfPresent(RemoteCompanion.self, forKey: .companion)
    }

    private enum CodingKeys: String, CodingKey {
        case enabled, port, listening, hosts, error, computer, systemName, titleBarColour, otherMacs, titleDot, relay, tunnel, tailnet, pairReady, pairHint, companion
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

public struct RemoteCompanion: Decodable, Sendable, Equatable {
    public enum State: String, Decodable, Sendable {
        case unpaired, offer, dismissed, paired
    }

    public enum Via: String, Decodable, Sendable {
        case tailscale, relay
    }

    public let state: State
    public let via: Via?
    public let host: String

    public init(state: State, via: Via? = nil, host: String = "") {
        self.state = state
        self.via = via
        self.host = host
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        state = (try? container.decodeIfPresent(State.self, forKey: .state)) ?? .unpaired
        via = try? container.decodeIfPresent(Via.self, forKey: .via)
        host = try container.decodeIfPresent(String.self, forKey: .host) ?? ""
    }

    private enum CodingKeys: String, CodingKey {
        case state, via, host
    }

    public var route: (label: String, detail: String)? {
        switch via {
        case .tailscale: ("Connects over Tailscale", host)
        case .relay: ("Tailscale off on this Mac", "the phone connects through the relay")
        case nil: nil
        }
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

    public init(id: String, name: String, model: String, pairedAt: Date, lastSeen: Date?, connected: Bool) {
        self.id = id
        self.name = name
        self.model = model
        self.pairedAt = pairedAt
        self.lastSeen = lastSeen
        self.connected = connected
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(String.self, forKey: .id)
        name = try container.decodeIfPresent(String.self, forKey: .name) ?? ""
        model = try container.decodeIfPresent(String.self, forKey: .model) ?? ""
        pairedAt = try container.decode(Date.self, forKey: .pairedAt)
        lastSeen = try container.decodeIfPresent(Date.self, forKey: .lastSeen).flatMap { $0.timeIntervalSinceReferenceDate > 0 ? $0 : nil }
        connected = try container.decodeIfPresent(Bool.self, forKey: .connected) ?? false
    }

    private enum CodingKeys: String, CodingKey {
        case id, name, model, pairedAt, lastSeen, connected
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

public struct RemotePairing: Decodable, Sendable, Equatable {
    public let link: String
    public let code: String
    public let expiresAt: Date
    public let relay: Bool

    public init(link: String, code: String, expiresAt: Date, relay: Bool = false) {
        self.link = link
        self.code = code
        self.expiresAt = expiresAt
        self.relay = relay
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        link = try container.decode(String.self, forKey: .link)
        code = try container.decode(String.self, forKey: .code)
        expiresAt = try container.decode(Date.self, forKey: .expiresAt)
        relay = try container.decodeIfPresent(Bool.self, forKey: .relay) ?? false
    }

    private enum CodingKeys: String, CodingKey {
        case link, code, expiresAt, relay
    }

    public var computerName: String {
        URLComponents(string: link)?.queryItems?.first { $0.name == "n" }?.value ?? ""
    }

    public func countdown(now: Date) -> String? {
        let left = Int(expiresAt.timeIntervalSince(now).rounded(.up))
        guard left > 0 else { return nil }
        return "\(left / 60):\(String(format: "%02d", left % 60))"
    }
}

public enum QRCode {
    public static func image(_ text: String, minSide: Int) -> CGImage? {
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        filter.correctionLevel = "M"
        guard let output = filter.outputImage, output.extent.width > 0 else { return nil }
        let scale = max(1, (CGFloat(minSide) / output.extent.width).rounded(.up))
        let scaled = output.samplingNearest().transformed(by: CGAffineTransform(scaleX: scale, y: scale))
        return CIContext().createCGImage(scaled, from: scaled.extent)
    }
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
        public let action: String
        public let destructive: Bool
    }

    public typealias Run = @MainActor (CommandInvocation) async -> Result<JSONValue, ClubmateError>

    public static let topic = "remote.changed"
    public static let revoke = Ask(message: "Revoke this device's access to Clubmate?", action: "Revoke", destructive: true)
    public static let rotate = Ask(message: "Make a new relay key? Phones switch to it when they next connect.", action: "Make New Key", destructive: false)
    public static let tailscaleHint = "Companion devices connect over Tailscale. Start Tailscale on this Mac and sign in to the same tailnet as your iPhone or iPad."
    public static let missingPlugin = "The remote plugin is not installed or not running."
    public static let settingsPresenter = "settings"
    static let qrSide = 720

    public private(set) var phase = Phase.loading
    public private(set) var status: RemoteStatus?
    public private(set) var devices: [RemoteDevice] = []
    public private(set) var pairing: RemotePairing?
    public private(set) var presenter: String?
    public private(set) var qr: CGImage?
    public private(set) var notice: String?
    public private(set) var error: String?
    public private(set) var busy = false

    public var pairReady: Bool {
        guard let status else { return true }
        return status.pairReady ?? !(status.state == .failed || status.state == .starting)
    }

    public var pairHint: String {
        guard !pairReady else { return "" }
        return status?.pairReady == nil ? Self.tailscaleHint : status?.pairHint ?? ""
    }

    @ObservationIgnored private let run: Run
    @ObservationIgnored private let confirm: @MainActor (Ask) async -> Bool
    @ObservationIgnored private var baseline: [RemoteDevice]?

    public init(run: @escaping Run, confirm: @escaping @MainActor (Ask) async -> Bool) {
        self.run = run
        self.confirm = confirm
    }

    public func load() async {
        let status: RemoteStatus
        let devices: [RemoteDevice]
        do {
            status = try await call("remote.status")
            devices = RemoteDevice.sorted(try await call("remote.devices") as [RemoteDevice]? ?? [])
        } catch {
            phase = .unavailable(Self.unavailable(error))
            return
        }
        if pairing != nil, let baseline, let device = RemoteDevice.newlyPaired(from: baseline, to: devices) {
            close()
            notice = "Paired \(device.title)"
        }
        if pairing != nil, !status.enabled { close() }
        if status != self.status { self.status = status }
        if devices != self.devices { self.devices = devices }
        if phase != .ready { phase = .ready }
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

    public func pair(in presenter: String? = nil) async {
        if pairing == nil { baseline = devices }
        if let presenter { self.presenter = presenter } else if self.presenter == nil { self.presenter = Self.settingsPresenter }
        notice = nil
        await act {
            let pairing: RemotePairing = try await self.call("remote.pair")
            self.pairing = pairing
            self.qr = QRCode.image(pairing.link, minSide: Self.qrSide)
        }
        await load()
    }

    public func presents(in presenter: String?) -> Bool {
        guard let presenter, self.presenter == presenter else { return false }
        return presenter != Self.settingsPresenter || pairing != nil
    }

    public func done(in presenter: String) async {
        guard self.presenter == presenter else { return }
        await done()
    }

    public func done() async {
        presenter = nil
        guard pairing != nil else { return }
        close()
        _ = await run(CommandInvocation(id: "remote.cancel-pair", args: .object([:])))
    }

    public func revoke(_ device: RemoteDevice) async {
        guard await confirm(Self.revoke) else { return }
        await act { let _: JSONValue = try await self.call("remote.revoke", ["device": .string(device.id)]) }
        await load()
    }

    private func close() {
        presenter = nil
        pairing = nil
        qr = nil
        baseline = nil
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
