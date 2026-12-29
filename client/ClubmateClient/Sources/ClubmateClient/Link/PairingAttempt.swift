import CryptoKit
import Foundation
import ClubmateProtocol

public struct PairingAttempt: Sendable, Codable, Equatable {
    public let computer: String
    public let operation: UUID
    let previousBundle: String?
    let pendingBundle: String
    public internal(set) var candidate: Computer?
    var publicKey: Data?
    /// Only for a request to join as a guest: the owner answers it later, and a restart keeps it.
    var join: Join?

    struct Join: Codable, Equatable, Sendable {
        let from: String
        let workspace: String
        let preset: String
        let since: Date
        /// Nil until the computer said that it has the request.
        var request: String?
        var refusal: JoinRefusal?
        /// The user picked the pairing that cannot be read, so this one may take its place.
        let recovers: Bool
    }

    // A detached operation, even with a matching id, carries no proof.
    @MainActor
    func commit(in store: ComputerStore? = nil, proof: LineAdmission? = nil, hostKey: Data? = nil,
                token: String? = nil, relayTicket: String? = nil) throws {
        guard let store, let proof, let hostKey, let token else { throw AdmissionProblem.pending }
        try store.commit(self, proof: proof, hostKey: hostKey, token: token, relayTicket: relayTicket)
    }
}

extension ComputerStore {
    public func attempt(for id: String) -> PairingAttempt? { bindings[id]?.attempt }

    /// Stop delivery before calling this. The signer may be used on the wire
    /// only after the attempt and its public key are durable.
    public func beginPairing(_ candidate: Computer, recovering selectedID: String? = nil,
                             superseding pending: UUID? = nil) throws -> PairingAttempt {
        try Task.checkCancellation()
        try writable()
        let id = candidate.id
        guard TrustStore.valid(id), let key = candidate.hostKey,
              candidate.replacing == nil, candidate.relay == nil || candidate.relay?.macKey == key else {
            throw AdmissionProblem.unknownKey
        }
        var row = bindings[id] ?? Binding(candidate, importing: false)
        // Require an explicit selection independent of the scanned id.
        if state.damaged.contains(id) {
            guard selectedID == id else { throw AdmissionProblem.unknownKey }
            row.quarantine = state.rows[id].map(Binding.Quarantine.saved) ?? .legacy
        } else if let selectedID {
            guard selectedID == id, row.quarantine != nil else { throw AdmissionProblem.denied }
        }
        guard row.attempt?.operation == pending else { throw AdmissionProblem.pending }
        let operation = UUID()
        let signer = Curve25519.Signing.PrivateKey()
        let attempt = PairingAttempt(computer: id, operation: operation, previousBundle: row.trust.activeBundle,
                                     pendingBundle: TrustStore.bundle(id, operation), candidate: candidate,
                                     publicKey: signer.publicKey.rawRepresentation)
        let abandoned = row.attempt?.pendingBundle
        if abandoned != nil && !row.provisional {
            row.computer.replacing = Replacing(since: .now, isOpen: true)
        }
        row.provisional = bindings[id] == nil || row.provisional
        row.attempt = attempt
        try saveBinding(row, retiring: abandoned)
        try writeSigner(signer, bundle: attempt.pendingBundle)
        _ = try pairingSigner(attempt)
        return attempt
    }

    private func pendingRow(_ attempt: PairingAttempt) throws -> Binding {
        try writable()
        guard let row = bindings[attempt.computer], row.attempt == attempt else { throw AdmissionProblem.replaced }
        return row
    }

    public func pairingSigner(_ attempt: PairingAttempt) throws -> Curve25519.Signing.PrivateKey {
        _ = try pendingRow(attempt)
        return try readSigner(bundle: attempt.pendingBundle, expected: attempt.publicKey)
    }

    /// Only for a definite refusal or cancellation before transmission.
    /// On timeout or cancellation after send leave the attempt open.
    public func refused(_ attempt: PairingAttempt) throws {
        var row = try pendingRow(attempt)
        if row.provisional {
            try discard(row.computer.id, restoringDamage: true)
        } else {
            row.attempt = nil
            try saveBinding(row, retiring: attempt.pendingBundle)
        }
    }

    /// The caller obtains proof inside the authenticated pairing channel.
    public func commit(_ attempt: PairingAttempt, proof: LineAdmission, hostKey: Data,
                       token: String, relayTicket: String? = nil) throws {
        try Task.checkCancellation()
        var row = try pendingRow(attempt)
        guard let candidate = attempt.candidate, candidate.hostKey == hostKey,
              UUID(uuidString: proof.operation) == attempt.operation,
              !proof.machineGeneration.isEmpty, !proof.deviceGeneration.isEmpty,
              !token.isEmpty, relayTicket?.isEmpty != true else { throw AdmissionProblem.denied }
        _ = try pairingSigner(attempt)
        try stage(token, ticket: relayTicket, bundle: attempt.pendingBundle)
        _ = try pairingSigner(attempt)
        try Task.checkCancellation()
        let old = row.provisional && row.quarantine == nil ? nil : (row.trust.activeBundle ?? row.computer.id)
        row.quarantine = nil
        row.computer = candidate
        row.provisional = false
        row.take(attempt, proof, key: hostKey, hasTicket: relayTicket != nil)
        row.attempt = nil
        try saveBinding(row, retiring: old)
    }
}

extension Binding {
    fileprivate mutating func take(_ attempt: PairingAttempt, _ proof: LineAdmission, key: Data, hasTicket: Bool) {
        trust.currentKey = key
        trust.generation = proof.deviceGeneration
        trust.machineGeneration = proof.machineGeneration
        trust.operation = attempt.operation
        trust.importedOperation = nil
        trust.activeBundle = attempt.pendingBundle
        trust.signerKey = attempt.publicKey
        trust.hasTicket = hasTicket
    }
}

extension ComputerStore {
    var joins: [PairingAttempt] { state.joins ?? [] }

    func joinSecrets(_ attempt: PairingAttempt) throws -> (signer: Signer, token: String, ticket: String, code: String) {
        let bundle = attempt.pendingBundle
        guard let token = try vault.token(for: bundle), let ticket = try vault.token(for: Self.relayKey(bundle)),
              let code = try vault.token(for: Self.codeKey(bundle)) else { throw CocoaError(.coderReadCorrupt) }
        return (try readSigner(bundle: bundle, expected: attempt.publicKey), token, ticket, code)
    }

    /// The secrets and the request are on the disk before anything goes out, so each step can go again after a restart.
    /// A computer that knows this device already takes only the key and the secrets of that pairing.
    func beginJoin(_ candidate: Computer, _ join: PairingAttempt.Join, code: String) throws -> PairingAttempt {
        try writable()
        let id = candidate.id, operation = UUID()
        guard TrustStore.valid(id), let key = candidate.hostKey, join.recovers || !damagedIDs.contains(id) else { throw AdmissionProblem.unknownKey }
        var signer = Signer(), token = Self.secret("cmt_"), ticket = Self.secret("cmk_")
        if let row = bindings[id], row.quarantine == nil {
            guard row.trust.currentKey == key else { throw JoinRefusal.otherKey }
            if !row.blocked, let saved = try self.token(for: id) {
                (signer, token) = (try self.signer(for: id), saved)
                ticket = try relayTicket(for: id) ?? ticket
            }
        }
        var attempt = PairingAttempt(computer: id, operation: operation, previousBundle: nil, pendingBundle: TrustStore.bundle(id, operation),
                                     candidate: candidate, publicKey: signer.publicKey.rawRepresentation)
        attempt.join = join
        try writeSigner(signer, bundle: attempt.pendingBundle)
        try stage(token, ticket: ticket, bundle: attempt.pendingBundle)
        try vault.setToken(code, for: Self.codeKey(attempt.pendingBundle))
        // A request that is over says nothing any more once the person asks again.
        let over = joins.filter { $0.computer == id && $0.join?.refusal != nil }
        try change(joins: joins.filter { !over.contains($0) } + [attempt], retiring: over)
        if !over.isEmpty { try? cleanUp(id) }
        return attempt
    }

    func update(_ attempt: PairingAttempt, _ edit: (inout PairingAttempt.Join) -> Void) throws {
        try change(joins: joins.map { row in
            guard row.operation == attempt.operation, var join = row.join else { return row }
            var row = row
            edit(&join)
            row.join = join
            return row
        })
    }

    func dropJoin(_ operation: UUID) throws {
        guard let attempt = joins.first(where: { $0.operation == operation }) else { return }
        try change(joins: joins.filter { $0.operation != operation }, retiring: [attempt])
        try? cleanUp(attempt.computer)
    }

    /// The owner let the device in. When it was in already, its pairing stays as it is and only its rights grew.
    func admit(_ attempt: PairingAttempt, _ proof: LineAdmission) throws {
        try writable()
        let id = attempt.computer
        guard joins.contains(where: { $0.operation == attempt.operation }), let candidate = attempt.candidate, let key = candidate.hostKey,
              !proof.machineGeneration.isEmpty, !proof.deviceGeneration.isEmpty, let operation = UUID(uuidString: proof.operation) else { throw AdmissionProblem.denied }
        if let trust = bindings[id]?.trust, trust.operation == operation, trust.generation == proof.deviceGeneration { return try dropJoin(attempt.operation) }
        guard operation == attempt.operation else { throw AdmissionProblem.denied }
        _ = try joinSecrets(attempt)
        var next = state
        var row = bindings[id] ?? Binding(candidate, importing: false)
        if damagedIDs.contains(id) {
            guard attempt.join?.recovers == true else { throw AdmissionProblem.unknownKey }
            try next.remove(id)
            next.cleanup[id, default: []].insert(id)
            row = Binding(candidate, importing: false)
        } else if let old = bindings[id] {
            guard old.trust.currentKey == key else { throw JoinRefusal.otherKey }
            next.cleanup[id, default: []].formUnion([old.trust.activeBundle ?? id, old.attempt?.pendingBundle].compactMap(\.self))
            (row.computer.hosts, row.computer.port, row.computer.replacing) = (candidate.hosts, candidate.port, nil)
        }
        row.provisional = false
        row.attempt = nil
        row.take(attempt, proof, key: key, hasTicket: true)
        next.joins = joins.filter { $0.operation != attempt.operation }
        try next.put(row)
        try persist(next)
        try? cleanUp(id)
    }

    private func change(joins: [PairingAttempt], retiring over: [PairingAttempt] = []) throws {
        try writable()
        var next = state
        next.joins = joins.isEmpty ? nil : joins
        for attempt in over { next.cleanup[attempt.computer, default: []].insert(attempt.pendingBundle) }
        try persist(next)
    }

    private static func secret(_ prefix: String) -> String {
        prefix + Tunnel.encodeKey(SymmetricKey(size: .bits256).withUnsafeBytes { Data($0) })
    }
}
