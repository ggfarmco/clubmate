import Foundation
import Synchronization
import ClubmateProtocol

extension PairingLink {
    private struct Pair: Encodable {
        let code: String
        let device: DeviceIdentity
        let operation: UUID
        let replace: Bool
        let key: Data
        let sign: Data
    }

    private struct Receipt: Decodable {
        let token: String
        let relayTicket: String?
        let computer: ClientComputer
        let admission: LineAdmission
    }

    /// The caller suspends delivery before replacing a saved binding.
    @MainActor
    public func pair(in store: ComputerStore, identity: DeviceIdentity, device: LinkDevice,
                     replace: Bool = false, recovering selected: String? = nil, superseding pending: UUID? = nil,
                     policy: HostPolicy = .tailnet, probe: any NetworkProbe = SystemProbe(),
                     transport: any HTTPTransport = URLSessionTransport()) async throws -> Computer {
        guard kind == .own else { throw Problem.notAPairingLink }
        guard let key = publicKey else { throw Problem.badKey }
        guard expiresAt > .now else { throw Problem.expired }
        guard replace || store.trust(for: computerID) == nil else { throw AdmissionProblem.replaced }
        let direct = policy.directHosts(hosts)
        let route = device == .mac ? nil : relay
        guard !direct.isEmpty || route != nil else { throw Problem.noTailnetHost }
        let tunnel: TunnelTransport?
        if let route, let pairingTicket, policy.allowsRelay(route.url), route.macKey == key {
            tunnel = TunnelTransport(relay: route.url, macKey: key, ticket: pairingTicket, outer: transport)
        } else { tunnel = nil }
        var candidate = Computer(id: computerID, name: computerName, hosts: direct, port: port, relay: route)
        candidate.key = Tunnel.encodeKey(key)
        let attempt = try store.beginPairing(candidate, recovering: selected, superseding: pending)
        let sent = Mutex(false)
        do {
            let signer = try store.pairingSigner(attempt)
            let request: WebSocketChannel.Inner = { channel in
                try Task.checkCancellation()
                guard expiresAt > .now else { throw Problem.expired }
                let proof = try signer.signature(for: LineAccess.signed(channel.keys.h2, device: identity.id))
                var request = LineAccess.inner("/v2/pair")
                request.httpMethod = "POST"
                request.httpBody = try JSONEncoder().encode(Pair(code: code, device: identity,
                    operation: attempt.operation, replace: replace, key: signer.publicKey.rawRepresentation, sign: proof))
                guard sent.withLock({ if $0 { return false }; $0 = true; return true }) else { throw AdmissionProblem.pending }
                return request
            }
            let (body, response) = try await Self.exchange(direct, port, key, policy, probe, tunnel, sent, request)
            switch response.statusCode {
            case 200: break
            case 400, 401, 403, 404, 409, 410, 429:
                try store.refused(attempt)
                switch response.statusCode {
                case 409: throw AdmissionProblem.used
                case 410: throw AdmissionProblem.expired
                case 429: throw AdmissionProblem.retry
                default: throw AdmissionProblem.denied
                }
            default: throw AdmissionProblem.pending
            }
            let receipt = try JSONDecoder().decode(Receipt.self, from: body)
            guard receipt.computer.id == computerID, route == nil || receipt.relayTicket != nil else {
                throw AdmissionProblem.denied
            }
            try store.commit(attempt, proof: receipt.admission, hostKey: key, token: receipt.token, relayTicket: receipt.relayTicket)
            return candidate
        } catch {
            if !sent.withLock({ $0 }) { try store.refused(attempt) }
            throw error
        }
    }

    static func exchange(_ hosts: [String], _ port: Int, _ key: Data, _ policy: HostPolicy,
                                 _ probe: any NetworkProbe, _ relay: TunnelTransport?, _ sent: borrowing Mutex<Bool>,
                                 _ request: @escaping WebSocketChannel.Inner) async throws -> WebSocketChannel.Answer {
        var failure = LinkFailure.noAddress
        for host in hosts {
            try Task.checkCancellation()
            do {
                return try await within(LineDial.hostTimeout, or: .noAnswer(4)) {
                    let url = try await policy.endpoint(host, port: port, probe: probe)
                    return try await WebSocketChannel.call(url, key: key, inner: request)
                }
            } catch {
                try Task.checkCancellation()
                failure = .from(error)
                guard !sent.withLock({ $0 }), failure.fallsOver else { throw failure }
            }
        }
        guard let relay else { throw failure }
        return try await within(LineDial.relayTimeout, or: .noAnswer(10)) {
            try await relay.protectedCall(request)
        }
    }
}

public struct RecoveryLink: Sendable {
    private let id: String
    private let key: Data

    public init(_ url: URL) throws {
        let fields = try PairingLink.Fields(url, kind: "recover", allowed: ["id", "k"])
        guard let id = fields["id"], TrustStore.valid(id) else { throw PairingLink.Problem.missing("computer id") }
        self.id = id
        key = try fields.key()
    }

    @MainActor
    public func recover(in store: ComputerStore, selected: String) throws {
        try store.recoverMissingKey(key, for: selected, confirmedID: id)
    }
}

public struct WitnessAddress: Sendable {
    private let host: String
    private let port: Int

    public init(_ url: URL) throws {
        let fields = try PairingLink.Fields(url, kind: "witness", allowed: ["h", "p"])
        guard let host = fields["h"], HostPolicy.tailnet.numeric(host), fields["p"] != nil else {
            throw PairingLink.Problem.noTailnetHost
        }
        self.host = host
        port = try fields.port()
    }

    private struct Proof: Encodable {
        let computer, check, device: String
        let publicKey, signature: Data
        let ticket: String?
    }

    private struct Challenge: Decodable {
        let computer, check: String
    }

    static func answer(_ body: Data, on channel: TunnelChannel, selected: String,
                       access: LineAccess) throws -> URLRequest {
        guard let challenge = try? JSONDecoder().decode(Challenge.self, from: body),
              challenge.computer == selected, !challenge.check.isEmpty else { throw AdmissionProblem.denied }
        let signature = try access.signer.signature(for: LineAccess.signed(channel.keys.h2, device: access.device))
        let proof = Proof(computer: selected, check: challenge.check, device: access.device,
                          publicKey: access.signer.publicKey.rawRepresentation, signature: signature, ticket: access.relayTicket)
        var request = challengeRequest()
        request.setValue("Bearer " + access.token, forHTTPHeaderField: "Authorization")
        request.httpBody = try JSONEncoder().encode(proof)
        return request
    }

    static func challengeRequest() -> URLRequest {
        var request = LineAccess.inner("/v3/witness")
        request.httpMethod = "POST"
        return request
    }

    @MainActor
    public func witness(in store: ComputerStore, selected: String, identity: DeviceIdentity) async throws {
        let key = try store.witnessKey(for: selected)
        guard let url = LineAccess.url(host, port: port, path: LineAccess.path, scheme: "ws") else { throw LinkFailure.noAddress }
        let (body, head) = try await within(LineDial.hostTimeout, or: .noAnswer(4)) {
            try await WebSocketChannel.call(url, key: key) { _ in Self.challengeRequest() }
        }
        guard head.statusCode == 428, try store.witnessKey(for: selected) == key,
              let token = try store.token(for: selected) else { throw AdmissionProblem.missingProof }
        let access = try LineAccess(token: token, device: identity.id, signer: store.signer(for: selected),
                                    relayTicket: store.relayTicket(for: selected))
        try await within(LineDial.relayTimeout, or: .noAnswer(10)) {
            let (_, response) = try await WebSocketChannel.call(url, key: key) { channel in
                try Self.answer(body, on: channel, selected: selected, access: access)
            }
            guard response.statusCode == 204 else { throw AdmissionProblem.denied }
        }
    }
}
