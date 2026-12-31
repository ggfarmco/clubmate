import Foundation
import CryptoKit
import ClubmateProtocol

public struct TrustRecord: Codable, Sendable, Equatable {
    public enum Source: String, Codable, Sendable { case direct, relay, missing, damaged, recovered }
    public let computer: String
    public let historicalKey: Data?
    public let source: Source
    public var currentKey: Data?
    public var generation: String
    public var machineGeneration: String?
    public var operation: UUID?
    var importedOperation: String?
    public var activeBundle: String?
    var signerKey: Data?
    var hasTicket: Bool?

    init(_ row: Computer, importing: Bool) {
        computer = row.id
        currentKey = row.hostKey
        historicalKey = importing ? currentKey : nil
        if currentKey != nil {
            source = importing ? (row.key == nil ? .relay : .direct) : .recovered
        } else {
            source = row.key == nil && row.relay == nil ? .missing : .damaged
        }
        generation = UUID().uuidString
    }
}

struct Binding: Codable {
    var computer: Computer
    var trust: TrustRecord
    var attempt: PairingAttempt?
    var provisional = false

    // A legacy row is already retained in original. A modern row is opaque
    // until refusal restores it. Neither supplies trust or vault accounts.
    enum Quarantine: Codable {
        case legacy
        case saved(JSONValue)
    }
    var quarantine: Quarantine?

    init(_ computer: Computer, importing: Bool) {
        self.computer = computer
        trust = TrustRecord(computer, importing: importing)
    }

    var blocked: Bool { attempt != nil || computer.replacing != nil || provisional }

    func validate(_ id: String) throws {
        guard TrustStore.valid(id), computer.id == id, trust.computer == id,
              trust.currentKey == computer.hostKey, !trust.generation.isEmpty,
              (trust.source == .direct || trust.source == .relay) == (trust.historicalKey != nil),
              trust.historicalKey.map(TrustStore.validKey) ?? true,
              quarantine == nil || provisional,
              !provisional || attempt != nil else { throw CocoaError(.coderReadCorrupt) }
        if let bundle = trust.activeBundle {
            guard TrustStore.validBundle(bundle, id), trust.signerKey?.count == 32, trust.hasTicket != nil else {
                throw CocoaError(.coderReadCorrupt)
            }
        }
        if let operation = trust.operation {
            guard trust.activeBundle == TrustStore.bundle(id, operation),
                  trust.machineGeneration?.isEmpty == false else { throw CocoaError(.coderReadCorrupt) }
        }
        if let attempt {
            guard attempt.computer == id, attempt.previousBundle == trust.activeBundle,
                  attempt.pendingBundle == TrustStore.bundle(id, attempt.operation),
                  attempt.pendingBundle != trust.activeBundle,
                  attempt.candidate?.id == id, attempt.candidate?.hostKey != nil,
                  attempt.publicKey?.count == 32 else { throw CocoaError(.coderReadCorrupt) }
        }
    }
}

/// Each binding has its own decoder. A write to another row never re-encodes
/// an unreadable binding. The upgrade keeps the exact input for recovery.
struct TrustStore: Codable {
    var version = 1
    var original: Data?
    var order: [String] = []
    var rows: [String: JSONValue] = [:]
    var damaged: Set<String> = []
    var unidentified = 0
    var cleanup: [String: Set<String>] = [:]
    /// The requests to join as a guest. They stand beside the pairings: each one has its own bundle and holds no line back.
    var joins: [PairingAttempt]?

    static func valid(_ id: String) -> Bool {
        !id.isEmpty && !id.contains("#") && !id.contains("\0")
    }

    static func validKey(_ data: Data) -> Bool {
        data.count == 32 && data.contains { $0 != 0 }
    }

    static func bundle(_ id: String, _ operation: UUID) -> String {
        id + "#pair/" + operation.uuidString
    }

    static func validBundle(_ value: String, _ id: String) -> Bool {
        guard let uuid = UUID(uuidString: String(value.suffix(36))) else { return false }
        return value == bundle(id, uuid)
    }

    // An id alone cannot authorize a dial. Connection must supply its store and pin.
    @MainActor
    static func verify(_ computer: String, in store: ComputerStore? = nil, key: Data? = nil) throws {
        guard let store, let key else { throw AdmissionProblem.pending }
        try store.verify(computer, key: key)
    }

    mutating func put(_ binding: Binding) throws {
        let id = binding.computer.id
        try binding.validate(id)
        if binding.quarantine != nil { damaged.remove(id) }
        if rows[id] == nil { order.append(id) }
        let bytes = try JSONEncoder().encode(binding)
        // Detect a torn or edited row even when the missing field was optional
        // (e.g. activeBundle or attempt). This is not an authenticity proof.
        rows[id] = .string((Data(SHA256.hash(data: bytes)) + bytes).base64EncodedString())
    }

    func binding(_ id: String) throws -> Binding {
        guard !damaged.contains(id), case let .string(text) = rows[id],
              let packed = Data(base64Encoded: text), packed.count > SHA256.Digest.byteCount else {
            throw AdmissionProblem.denied
        }
        let bytes = packed.dropFirst(SHA256.Digest.byteCount)
        guard SHA256.hash(data: bytes).elementsEqual(packed.prefix(SHA256.Digest.byteCount)) else {
            throw CocoaError(.coderReadCorrupt)
        }
        let row = try JSONDecoder().decode(Binding.self, from: bytes)
        try row.validate(id)
        return row
    }

    mutating func restoreDamage(_ id: String, _ input: Binding.Quarantine) {
        damaged.insert(id)
        switch input {
        case .legacy:
            rows[id] = nil
            order.removeAll { $0 == id }
        case .saved(let value):
            rows[id] = value
        }
    }

    mutating func remove(_ id: String) throws {
        damaged.remove(id)
        rows[id] = nil
        order.removeAll { $0 == id }
        if let original {
            guard let legacy = try JSONSerialization.jsonObject(with: original) as? [Any] else {
                throw CocoaError(.coderReadCorrupt)
            }
            let kept = legacy.filter { ($0 as? [String: Any])?["id"] as? String != id }
            if kept.count != legacy.count { self.original = try JSONSerialization.data(withJSONObject: kept) }
        }
    }

    static func load(_ data: Data) throws -> TrustStore {
        let json = try JSONSerialization.jsonObject(with: data)
        guard let legacy = json as? [Any] else {
            var state = try JSONDecoder().decode(Self.self, from: data)
            guard state.version == 1, Set(state.order) == Set(state.rows.keys),
                  state.order.count == state.rows.count else { throw CocoaError(.coderReadCorrupt) }
            for id in state.order {
                do { _ = try state.binding(id) }
                catch { state.damaged.insert(id) }
            }
            return state
        }
        var state = Self(original: data)
        for value in legacy {
            guard let object = value as? [String: Any], let id = object["id"] as? String, valid(id) else {
                state.unidentified += 1
                continue
            }
            guard state.rows[id] == nil, !state.damaged.contains(id) else {
                state.damaged.insert(id)
                continue
            }
            do {
                let bytes = try JSONSerialization.data(withJSONObject: object)
                let computer = try JSONDecoder.clubmate.decode(Computer.self, from: bytes)
                try state.put(Binding(computer, importing: true))
            } catch {
                state.damaged.insert(id)
            }
        }
        return state
    }
}
