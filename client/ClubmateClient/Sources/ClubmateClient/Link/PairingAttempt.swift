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
        row.trust.currentKey = hostKey
        row.trust.generation = proof.deviceGeneration
        row.trust.machineGeneration = proof.machineGeneration
        row.trust.operation = attempt.operation
        row.trust.importedOperation = nil
        row.trust.activeBundle = attempt.pendingBundle
        row.trust.signerKey = attempt.publicKey
        row.trust.hasTicket = relayTicket != nil
        row.attempt = nil
        try saveBinding(row, retiring: old)
    }
}
