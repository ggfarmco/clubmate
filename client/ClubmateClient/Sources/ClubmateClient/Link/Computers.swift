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
        guard let data = try? Tunnel.decodeKey(key), TrustStore.validKey(data), Tunnel.encodeKey(data) == key, Tunnel.keyID(data) == kid else { return nil }
        return data
    }
}

public enum PathChoice: String, Codable, Sendable, CaseIterable {
    case auto
    case https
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
        relay = c.contains(.relay) ? try c.decode(RelayRoute.self, forKey: .relay) : nil
        path = (try? c.decodeIfPresent(PathChoice.self, forKey: .path)) ?? .auto
        key = c.contains(.key) ? try c.decode(String.self, forKey: .key) : nil
        answered = try? c.decodeIfPresent(NetworkPath.self, forKey: .answered)
        replacing = try c.decodeIfPresent(Replacing.self, forKey: .replacing)
    }

    var hostKey: Data? {
        if let key {
            guard let bytes = try? Tunnel.decodeKey(key), TrustStore.validKey(bytes),
                  Tunnel.encodeKey(bytes) == key else { return nil }
            return bytes
        }
        return relay?.macKey
    }

    public var symbol: String {
        switch model {
        case "laptop": "laptopcomputer"
        case Self.server: "server.rack"
        default: "desktopcomputer"
        }
    }

    private static let server = "server"

    /// What the texts call this computer: "the Mac", "the server".
    public var word: String { model == Self.server ? "server" : "Mac" }

    /// The same word at the start of a line.
    public var titleWord: String { model == Self.server ? "Server" : "Mac" }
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

    private(set) var state = TrustStore()
    private(set) var bindings: [String: Binding] = [:]
    private var revision: Data?
    public var damagedIDs: Set<String> {
        state.damaged.union(bindings.compactMap { $0.value.quarantine == nil ? nil : $0.key })
    }
    public var unidentifiedRows: Int { state.unidentified }

    @discardableResult
    public func read() -> Bool {
        guard !isRead, let file else {
            isRead = true
            return true
        }
        do {
            let bytes: Data
            do { bytes = try Data(contentsOf: file) }
            catch let error as CocoaError where error.code == .fileReadNoSuchFile {
                isRead = true
                return true
            }
            let snapshot = try TrustStore.load(bytes)
            revision = bytes
            if snapshot.original == bytes {
                try persist(snapshot)
            } else {
                publish(snapshot)
            }
            isRead = true
            return true
        } catch { return false }
    }

    func writable() throws {
        guard isRead else { throw CocoaError(.fileReadUnknown) }
        try checkRevision()
    }

    private func checkRevision() throws {
        guard let file else { return }
        let current: Data?
        do { current = try Data(contentsOf: file) }
        catch let error as CocoaError where error.code == .fileReadNoSuchFile { current = nil }
        guard current == revision else { throw AdmissionProblem.replaced }
    }

    public static func relayKey(_ id: String) -> String { id + "#relay" }
    static func deviceKey(_ id: String) -> String { id + "#device" }
    static func codeKey(_ id: String) -> String { id + "#code" }

    public func trust(for id: String) -> TrustRecord? { bindings[id]?.trust }

    private func active(_ id: String) throws -> Binding {
        try writable()
        guard let row = bindings[id], !row.blocked else { throw AdmissionProblem.pending }
        return row
    }

    public func verify(_ id: String, key: Data) throws {
        let row = try active(id)
        guard row.trust.currentKey == key else { throw AdmissionProblem.unknownKey }
    }

    public func witnessKey(for id: String) throws -> Data {
        let row = try active(id)
        guard let key = row.trust.historicalKey, row.trust.activeBundle == nil, key == row.trust.currentKey else {
            throw AdmissionProblem.missingProof
        }
        return key
    }

    public func recoverMissingKey(_ key: Data, for id: String, confirmedID: String) throws {
        let row = try active(id)
        guard id == confirmedID, row.trust.source == .missing, row.trust.currentKey == nil,
              TrustStore.validKey(key) else { throw AdmissionProblem.unknownKey }
        try updateKey(row, key)
    }

    /// Imported rows have a local placeholder generation until the first
    /// authenticated sign-in. Never learn a second generation this way.
    func acceptSignIn(_ proof: LineAdmission, for id: String, authenticatedBy key: Data, current: Data?) throws {
        var row = try active(id)
        guard row.trust.currentKey == key, !proof.operation.isEmpty,
              !proof.machineGeneration.isEmpty, !proof.deviceGeneration.isEmpty,
              row.trust.operation == UUID(uuidString: proof.operation) else { throw LinkFailure.replaced }
        let first = row.trust.machineGeneration == nil
        if first {
            row.trust.machineGeneration = proof.machineGeneration
            row.trust.generation = proof.deviceGeneration
            row.trust.importedOperation = proof.operation
        } else {
            // A new key of the computer comes with a new generation. Only the channel of the saved key can bring both.
            let rotated = current.map { $0 != key && TrustStore.validKey($0) } ?? false
            guard row.trust.machineGeneration == proof.machineGeneration || rotated,
                  row.trust.generation == proof.deviceGeneration,
                  row.trust.importedOperation == nil || row.trust.importedOperation == proof.operation else {
                throw LinkFailure.replaced
            }
            row.trust.machineGeneration = proof.machineGeneration
        }
        if let current, current != key {
            guard TrustStore.validKey(current) else { throw LinkFailure.wrongKey }
            try updateKey(row, current)
        } else if first {
            try saveBinding(row)
        }
    }

    private func updateKey(_ binding: Binding, _ key: Data) throws {
        var row = binding
        row.computer.key = Tunnel.encodeKey(key)
        row.trust.currentKey = key
        if let route = row.computer.relay {
            row.computer.relay = RelayRoute(url: route.url, key: Tunnel.encodeKey(key), kid: Tunnel.keyID(key))
        }
        try saveBinding(row)
    }

    typealias Signer = Curve25519.Signing.PrivateKey

    func readSigner(bundle: String, expected: Data?) throws -> Signer {
        guard let text = try vault.token(for: Self.deviceKey(bundle)), let raw = Data(base64Encoded: text),
              raw.base64EncodedString() == text else { throw CocoaError(.coderReadCorrupt) }
        let key = try Signer(rawRepresentation: raw)
        guard expected == nil || key.publicKey.rawRepresentation == expected else { throw AdmissionProblem.replaced }
        return key
    }

    func writeSigner(_ key: Signer, bundle: String) throws {
        try vault.setToken(key.rawRepresentation.base64EncodedString(), for: Self.deviceKey(bundle))
    }

    /// Probe can use an existing signer but cannot create or pin one.
    func existingSigner(for id: String) throws -> Signer {
        let trust = try active(id).trust
        return try readSigner(bundle: trust.activeBundle ?? id, expected: trust.signerKey)
    }

    func signer(for id: String) throws -> Signer {
        var row = try active(id)
        let bundle = row.trust.activeBundle ?? id
        if row.trust.signerKey == nil {
            if try vault.token(for: Self.deviceKey(bundle)) == nil {
                let fresh = Signer()
                try writeSigner(fresh, bundle: bundle)
                row.trust.signerKey = fresh.publicKey.rawRepresentation
            }
            let key = try readSigner(bundle: bundle, expected: row.trust.signerKey)
            row.trust.signerKey = key.publicKey.rawRepresentation
            try saveBinding(row)
            return key
        }
        return try readSigner(bundle: bundle, expected: row.trust.signerKey)
    }

    public func token(for id: String) throws -> String? {
        let bundle = try active(id).trust.activeBundle ?? id
        let token = try vault.token(for: bundle)
        return token?.isEmpty == true ? nil : token
    }

    public func relayTicket(for id: String) throws -> String? {
        let trust = try active(id).trust
        guard trust.hasTicket != false else { return nil }
        let ticket = try vault.token(for: Self.relayKey(trust.activeBundle ?? id))
        return ticket?.isEmpty == true ? nil : ticket
    }

    public func keys(for id: String) -> PairingKeys {
        do {
            guard let token = try token(for: id) else { return .missing }
            return .ready(token: token, relayTicket: try relayTicket(for: id))
        } catch { return .unreadable }
    }

    func stage(_ token: String, ticket: String?, bundle: String) throws {
        try vault.setToken(token, for: bundle)
        if let ticket { try vault.setToken(ticket, for: Self.relayKey(bundle)) }
        guard try vault.token(for: bundle) == token, try vault.token(for: Self.relayKey(bundle)) == ticket else {
            throw CocoaError(.coderReadCorrupt)
        }
    }

    /// Compatibility for first-time imports. A replacement needs the operation
    /// and proof from beginPairing, even if the id and host key are unchanged.
    public func save(_ computer: Computer, token: String, relayTicket: String? = nil) throws {
        try writable()
        let id = computer.id
        guard TrustStore.valid(id), bindings[id] == nil, !state.damaged.contains(id),
              !token.isEmpty, relayTicket?.isEmpty != true, computer.replacing == nil else {
            throw AdmissionProblem.denied
        }
        var row = Binding(computer, importing: false)
        let bundle = TrustStore.bundle(id, UUID())
        let key = Signer()
        try writeSigner(key, bundle: bundle)
        try stage(token, ticket: relayTicket, bundle: bundle)
        row.trust.signerKey = key.publicKey.rawRepresentation
        _ = try readSigner(bundle: bundle, expected: row.trust.signerKey)
        row.trust.activeBundle = bundle
        row.trust.hasTicket = relayTicket != nil
        try saveBinding(row)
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
        guard let key = relay.macKey, HostPolicy.tailnet.allowsRelay(relay.url) else { throw AdmissionProblem.unknownKey }
        try verify(id, key: key)
        try change(id) { $0.relay = relay }
    }

    public func setPath(_ path: PathChoice, for id: String) throws {
        try change(id) { $0.path = path }
    }

    /// The mark while it explains a refusal of the token.
    public func replacing(_ id: String) -> Replacing? {
        computer(id).flatMap { computer in computer.replacing.flatMap { $0.explainsRefusal(lastSeen: computer.lastSeen) ? $0 : nil } }
    }

    /// Legacy callers can block a line. Only a scoped operation may release it.
    public func openReplacing(_ id: String, now: Date = .now) throws -> Replacing? {
        let before = computer(id)?.replacing
        try change(id) { $0.replacing = Replacing(since: max(now, $0.lastSeen ?? now), isOpen: true) }
        return before
    }

    /// An id and a timestamp do not prove which attempt was refused.
    public func putBack(_ before: Replacing?, for id: String) throws {
        throw AdmissionProblem.pending
    }

    public func closeReplacing(_ id: String) throws {
        if computer(id)?.replacing != nil { throw AdmissionProblem.pending }
    }

    func setKey(_ key: Data, for id: String) throws {
        try verify(id, key: key)
    }

    func setAnswered(_ path: NetworkPath, for id: String) throws {
        try change(id) { $0.answered = path }
    }

    public func remove(_ id: String) throws {
        try writable()
        if bindings[id] != nil || state.damaged.contains(id) { try discard(id) }
        try cleanUp(id)
    }

    func discard(_ id: String, restoringDamage: Bool = false) throws {
        guard TrustStore.valid(id) else { throw AdmissionProblem.denied }
        let row = bindings[id]
        var next = state
        if restoringDamage, let input = row?.quarantine {
            next.restoreDamage(id, input)
        } else {
            try next.remove(id)
            if state.damaged.contains(id) || row?.quarantine != nil {
                // Only legacy accounts can be derived from the validated id.
                next.cleanup[id, default: []].insert(id)
            } else if let row, !row.provisional {
                next.cleanup[id, default: []].insert(row.trust.activeBundle ?? id)
            }
        }
        if let pending = row?.attempt { next.cleanup[id, default: []].insert(pending.pendingBundle) }
        try persist(next)
    }

    /// A failed delete cannot undo a switch. Keep its references for a retry.
    public func cleanUp(_ id: String) throws {
        try writable()
        guard let bundles = state.cleanup[id], TrustStore.valid(id) else { return }
        var next = state
        for bundle in bundles {
            // After refusal the selected id is still damaged. Only discard
            // separate, locally generated attempt slots from the cleanup log.
            if state.damaged.contains(id) && bundle == id { continue }
            guard bundle == id || TrustStore.validBundle(bundle, id),
                  bindings[id]?.attempt?.pendingBundle != bundle,
                  bindings[id].map({ ($0.trust.activeBundle ?? id) != bundle }) ?? true else {
                throw AdmissionProblem.denied
            }
            for account in [bundle, Self.relayKey(bundle), Self.deviceKey(bundle), Self.codeKey(bundle)] {
                try vault.removeToken(for: account)
            }
            next.cleanup[id]?.remove(bundle)
        }
        if next.cleanup[id]?.isEmpty == true { next.cleanup[id] = nil }
        if next.cleanup[id] != bundles { try persist(next) }
    }

    private func computer(_ id: String) -> Computer? { computers.first { $0.id == id } }

    private func change(_ id: String, _ edit: (inout Computer) -> Void) throws {
        guard var row = bindings[id], row.attempt == nil else { throw AdmissionProblem.pending }
        edit(&row.computer)
        if row.computer != computer(id) { try saveBinding(row) }
    }

    func saveBinding(_ binding: Binding, retiring bundle: String? = nil) throws {
        try writable()
        var next = state
        try next.put(binding)
        if let bundle { next.cleanup[binding.computer.id, default: []].insert(bundle) }
        try persist(next)
    }

    private func publish(_ snapshot: TrustStore) {
        state = snapshot
        bindings = [:]
        computers = snapshot.order.compactMap { id in
            guard let row = try? snapshot.binding(id) else { return nil }
            bindings[id] = row
            var computer = row.computer
            if row.attempt != nil {
                computer.replacing = Replacing(since: computer.pairedAt, isOpen: true)
            }
            return computer
        }
    }

    func persist(_ snapshot: TrustStore) throws {
        try checkRevision()
        if let file {
            let bytes = try JSONEncoder().encode(snapshot)
            try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
            try bytes.write(to: file, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
            revision = bytes
        }
        publish(snapshot)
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
