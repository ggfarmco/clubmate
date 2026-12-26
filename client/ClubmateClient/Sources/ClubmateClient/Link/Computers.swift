import CryptoKit
import Foundation
import Synchronization

import ClubmateProtocol

public struct RelayRoute: Codable, Sendable, Equatable, Hashable {
    public let url: URL
    public let key: String
    public let kid: String

    public init(url: URL, key: String, kid: String) {
        self.url = url
        self.key = key
        self.kid = kid
    }

    public var macKey: Data? {
        guard let data = try? Tunnel.decodeKey(key), Tunnel.keyID(data) == kid else { return nil }
        return data
    }
}

public enum PathChoice: String, Codable, Sendable, CaseIterable {
    case auto
    case tailnet
    case relay
}

/// This device asked the computer for a new token, and the pairing that came of it is not saved. Until it is, the computer can refuse the token that is here because of that.
public struct Replacing: Codable, Sendable, Equatable, Hashable {
    /// The computer takes a pairing code for 5 minutes: when it is heard this long after, no request of ours is still at work.
    static let doubt: TimeInterval = 3600

    public let since: Date
    /// The request can still be on its way, or the waiting work does not ask yet: no line may start.
    public var isOpen: Bool

    func explainsRefusal(lastSeen: Date?) -> Bool {
        isOpen || (lastSeen.map { $0.timeIntervalSince(since) <= Self.doubt } ?? true)
    }
}

public struct Computer: Codable, Sendable, Equatable, Identifiable, Hashable {
    public let id: String
    public var name: String
    public var hosts: [String]
    public var port: Int
    public var pairedAt: Date
    public var lastSeen: Date?
    public var colour: String?
    public var model: String?
    public var relay: RelayRoute?
    public var path: PathChoice
    public var key: String?
    public var answered: NetworkPath?
    public internal(set) var replacing: Replacing?

    public init(id: String, name: String, hosts: [String], port: Int, pairedAt: Date = .now, lastSeen: Date? = nil, colour: String? = nil, model: String? = nil, relay: RelayRoute? = nil, path: PathChoice = .auto) {
        self.id = id
        self.name = name
        self.hosts = hosts
        self.port = port
        self.pairedAt = pairedAt
        self.lastSeen = lastSeen
        self.colour = colour
        self.model = model
        self.relay = relay
        self.path = path
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.decode(String.self, forKey: .name)
        hosts = try c.decode([String].self, forKey: .hosts)
        port = try c.decode(Int.self, forKey: .port)
        pairedAt = try c.decode(Date.self, forKey: .pairedAt)
        lastSeen = try c.decodeIfPresent(Date.self, forKey: .lastSeen)
        colour = try c.decodeIfPresent(String.self, forKey: .colour)
        model = try? c.decodeIfPresent(String.self, forKey: .model)
        relay = try? c.decodeIfPresent(RelayRoute.self, forKey: .relay)
        path = (try? c.decodeIfPresent(PathChoice.self, forKey: .path)) ?? .auto
        key = try? c.decodeIfPresent(String.self, forKey: .key)
        answered = try? c.decodeIfPresent(NetworkPath.self, forKey: .answered)
        replacing = try? c.decodeIfPresent(Replacing.self, forKey: .replacing)
    }

    var hostKey: Data? {
        key.flatMap { try? Tunnel.decodeKey($0) } ?? relay?.macKey
    }

    public var symbol: String {
        model == "laptop" ? "laptopcomputer" : "desktopcomputer"
    }
}

public protocol TokenVault: Sendable {
    /// Nil when there is no such key. It throws when the key cannot be read now: that says nothing about the key.
    func token(for computerID: String) throws -> String?
    func setToken(_ token: String, for computerID: String) throws
    func removeToken(for computerID: String) throws
}

public final class MemoryTokenVault: TokenVault {
    private let tokens = Mutex<[String: String]>([:])

    public init() {}

    public func token(for computerID: String) -> String? {
        tokens.withLock { $0[computerID] }
    }

    public func setToken(_ token: String, for computerID: String) {
        tokens.withLock { $0[computerID] = token }
    }

    public func removeToken(for computerID: String) {
        tokens.withLock { $0[computerID] = nil }
    }
}

public enum PairingKeys: Sendable, Equatable {
    case ready(token: String, relayTicket: String?)
    case missing
    case unreadable
}

@MainActor
public final class ComputerStore {
    public static let seenEvery: TimeInterval = 60

    public private(set) var computers: [Computer] = []
    /// False while the file is there and cannot be read, before the first unlock of the phone: nothing is written then, since that would lose the pairings in it.
    public private(set) var isRead = false
    public let vault: any TokenVault
    private let file: URL?

    public init(file: URL?, vault: any TokenVault) {
        self.file = file
        self.vault = vault
        read()
    }

    /// Reads the pairings, until it worked once. A file that nobody can read is set aside.
    @discardableResult
    public func read() -> Bool {
        guard !isRead, let file else {
            isRead = true
            return true
        }
        do {
            computers = try JSONDecoder.clubmate.decode([Computer].self, from: Data(contentsOf: file))
        } catch is DecodingError {
            let aside = file.deletingLastPathComponent().appending(path: "computers-unread-\(Int(Date.now.timeIntervalSince1970)).json")
            guard (try? FileManager.default.moveItem(at: file, to: aside)) != nil else { return false }
        } catch let error as CocoaError where error.code == .fileReadNoSuchFile {
        } catch {
            return false
        }
        isRead = true
        return true
    }

    private func writable() throws {
        guard isRead else { throw CocoaError(.fileReadUnknown) }
    }

    public static func relayKey(_ id: String) -> String {
        id + "#relay"
    }

    static func deviceKey(_ id: String) -> String {
        id + "#device"
    }

    func signer(for id: String) throws -> Curve25519.Signing.PrivateKey {
        // The Mac keeps the first key of this device: a new one in place of a key that is there would lose the pairing.
        if let text = try vault.token(for: Self.deviceKey(id)) {
            guard let raw = Data(base64Encoded: text) else { throw CocoaError(.coderReadCorrupt) }
            return try Curve25519.Signing.PrivateKey(rawRepresentation: raw)
        }
        let key = Curve25519.Signing.PrivateKey()
        try vault.setToken(key.rawRepresentation.base64EncodedString(), for: Self.deviceKey(id))
        return key
    }

    public func token(for id: String) throws -> String? {
        try vault.token(for: id)
    }

    public func relayTicket(for id: String) throws -> String? {
        try vault.token(for: Self.relayKey(id))
    }

    public func keys(for id: String) -> PairingKeys {
        do {
            guard let token = try token(for: id) else { return .missing }
            return .ready(token: token, relayTicket: try relayTicket(for: id))
        } catch {
            return .unreadable
        }
    }

    public func save(_ computer: Computer, token: String, relayTicket: String? = nil) throws {
        try writable()
        try vault.removeToken(for: Self.deviceKey(computer.id))
        try vault.setToken(token, for: computer.id)
        if let relayTicket {
            try vault.setToken(relayTicket, for: Self.relayKey(computer.id))
        } else {
            try vault.removeToken(for: Self.relayKey(computer.id))
        }
        // Last, and in one write with the end of `replacing`: a stop before it leaves the old record with the mark.
        var next = computers
        if let index = next.firstIndex(where: { $0.id == computer.id }) {
            next[index] = computer
        } else {
            next.append(computer)
        }
        try persist(next)
    }

    public func seen(_ id: String, at date: Date) throws {
        if let saved = computer(id)?.lastSeen, date.timeIntervalSince(saved) < Self.seenEvery { return }
        try change(id) { $0.lastSeen = date }
    }

    public func identify(_ id: String, as info: ComputerInfo) throws {
        try change(id) { computer in
            computer.name = info.name
            computer.colour = info.colour ?? computer.colour
            computer.model = info.model ?? computer.model
        }
    }

    public func setRelay(_ relay: RelayRoute, for id: String) throws {
        guard computer(id)?.relay != relay else { return }
        try change(id) { ($0.relay, $0.key) = (relay, nil) }
    }

    public func setPath(_ path: PathChoice, for id: String) throws {
        try change(id) { $0.path = path }
    }

    /// The mark while it explains a refusal of the token.
    public func replacing(_ id: String) -> Replacing? {
        computer(id).flatMap { computer in computer.replacing.flatMap { $0.explainsRefusal(lastSeen: computer.lastSeen) ? $0 : nil } }
    }

    /// Gives back the mark of an earlier try, for `putBack`.
    public func openReplacing(_ id: String, now: Date = .now) throws -> Replacing? {
        let before = computer(id)?.replacing
        try change(id) { $0.replacing = Replacing(since: max(now, $0.lastSeen ?? now), isOpen: true) }
        return before
    }

    /// The computer surely did not replace the token at this try. An earlier one can still have done it.
    public func putBack(_ before: Replacing?, for id: String) throws {
        try change(id) { $0.replacing = before }
    }

    public func closeReplacing(_ id: String) throws {
        try change(id) { $0.replacing?.isOpen = false }
    }

    func setKey(_ key: Data, for id: String) throws {
        guard computer(id)?.hostKey != key else { return }
        try change(id) { $0.key = Tunnel.encodeKey(key) }
    }

    func setAnswered(_ path: NetworkPath, for id: String) throws {
        try change(id) { $0.answered = path }
    }

    public func remove(_ id: String) throws {
        try writable()
        computers.removeAll { $0.id == id }
        try vault.removeToken(for: id)
        try vault.removeToken(for: Self.relayKey(id))
        try vault.removeToken(for: Self.deviceKey(id))
        try persist(computers)
    }

    private func computer(_ id: String) -> Computer? {
        computers.first { $0.id == id }
    }

    private func change(_ id: String, _ edit: (inout Computer) -> Void) throws {
        guard let index = computers.firstIndex(where: { $0.id == id }) else { return }
        var next = computers
        edit(&next[index])
        if next != computers { try persist(next) }
    }

    /// What the disk did not take is not in memory: the next write would carry it.
    private func persist(_ next: [Computer]) throws {
        try writable()
        guard let file else { return computers = next }
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        try encoder.encode(next).write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        computers = next
    }
}

public struct DeviceIdentity: Sendable, Equatable, Codable {
    public static let defaultsKey = "companion.deviceID"

    public let id: String
    public let name: String
    public let model: String

    public init(id: String, name: String, model: String) {
        self.id = id
        self.name = name
        self.model = model
    }

    public static func stable(defaults: UserDefaults, name: String, model: String) -> DeviceIdentity {
        let id = defaults.string(forKey: defaultsKey) ?? {
            let fresh = UUID().uuidString.lowercased()
            defaults.set(fresh, forKey: defaultsKey)
            return fresh
        }()
        return DeviceIdentity(id: id, name: name, model: model)
    }
}
