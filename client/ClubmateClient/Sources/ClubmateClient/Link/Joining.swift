import CryptoKit
import Foundation
import Observation
import Synchronization

import ClubmateProtocol

/// What a computer said no with. `code` is its word, or one of ours.
public struct JoinRefusal: Error, Codable, Equatable, Sendable {
    static let otherKey = JoinRefusal(code: "other-key", message: "")
    static let refused = "refused"
    static let unanswered = "unanswered"

    let code: String
    let message: String
}

/// What the invitation of a person gives, as the computer tells it before anything is asked.
public struct JoinOffer: Equatable, Sendable {
    public struct Part: Equatable, Sendable, Identifiable {
        public let title: String
        /// What the person can do there, in a sentence.
        public let words: String
        public var id: String { title + words }
    }

    public let link: PairingLink
    public let computer: String
    public let from: String
    public let workspace: String
    public let access: String
    public let parts: [Part]
    let preset: String
}

/// A request of this device to join, for the pages of Connections.
public struct JoinWait: Equatable, Sendable, Identifiable {
    public let id: UUID
    public let computerID: String
    public let computer: String
    public let from: String
    public let workspace: String
    public let access: String
    /// Both sides read it aloud. It is empty when this device cannot read its own key now.
    public let code: String
    /// The request is over, and this is why.
    public let failure: InvitationFailure?
    /// The computer does not answer now. The request stands.
    public let trouble: String?
}

/// The way of a guest from an invitation to a pairing. The Mac and the Companion show it and make no step of it themselves.
@MainActor
@Observable
public final class Joining {
    public private(set) var waits: [JoinWait] = []
    /// The owner let this device in: the store has the pairing, and its line can start.
    @ObservationIgnored public var admitted: ((_ computer: String) -> Void)?

    typealias Send = @Sendable (Computer, @escaping WebSocketChannel.Inner) async throws -> WebSocketChannel.Answer

    @ObservationIgnored private let store: ComputerStore
    @ObservationIgnored private let identity: DeviceIdentity
    @ObservationIgnored private let device: LinkDevice
    @ObservationIgnored private let send: Send
    @ObservationIgnored private var polls: [UUID: Task<Void, Never>] = [:]
    @ObservationIgnored private var troubles: [UUID: String] = [:]

    public convenience init(store: ComputerStore, identity: DeviceIdentity, device: LinkDevice, policy: HostPolicy = .tailnet) {
        self.init(store: store, identity: identity, device: device) { computer, inner in
            guard let key = computer.hostKey else { throw LinkFailure.unknownKey }
            return try await PairingLink.exchange(computer.hosts, computer.port, key, policy, SystemProbe(), nil, Mutex(false), inner)
        }
    }

    init(store: ComputerStore, identity: DeviceIdentity, device: LinkDevice, send: @escaping Send) {
        (self.store, self.identity, self.device, self.send) = (store, identity, device, send)
        show()
    }

    /// Asks for each request that waits, now. Call it at the start and at each return to the app.
    public func resume() {
        show()
        for attempt in store.joins where attempt.join?.refusal == nil { poll(attempt.operation) }
    }

    /// The request that came of this very link.
    public func wait(for link: PairingLink) -> JoinWait? {
        guard let attempt = store.joins.first(where: { $0.computer == link.computerID && (try? store.joinSecrets($0).code) == link.code }) else { return nil }
        return waits.first { $0.id == attempt.operation }
    }

    /// Spends nothing.
    public func look(_ link: PairingLink, recovering: Bool = false) async throws -> JoinOffer {
        let candidate = try Self.candidate(link)
        if store.damagedIDs.contains(link.computerID) {
            guard recovering else { throw AdmissionProblem.unknownKey }
        } else if let key = store.trust(for: link.computerID)?.currentKey, key != link.publicKey { throw JoinRefusal.otherKey }
        let body = try JSONEncoder().encode(["code": link.code])
        let reply: Look = try await ask(candidate, "/v3/invite/look") { _ in body }
        guard reply.computer.id == link.computerID else { throw LinkFailure.wrongKey }
        return reply.offer(link)
    }

    public func join(_ offer: JoinOffer, recovering: Bool = false) async throws -> JoinWait.ID {
        var candidate = try Self.candidate(offer.link)
        candidate.name = offer.computer
        let join = PairingAttempt.Join(from: offer.from, workspace: offer.workspace, preset: offer.preset, since: .now, recovers: recovering)
        let id = try store.beginJoin(candidate, join, code: offer.link.code).operation
        await step(id)
        show()
        if let refusal = store.joins.first(where: { $0.operation == id })?.join?.refusal {
            try store.dropJoin(id)
            show()
            throw refusal
        }
        poll(id, now: false)
        return id
    }

    /// This device stops to wait. The computer keeps its request until somebody answers it or it gets too old.
    public func cancel(_ id: JoinWait.ID) throws {
        polls.removeValue(forKey: id)?.cancel()
        troubles[id] = nil
        try store.dropJoin(id)
        show()
    }

    private static func candidate(_ link: PairingLink) throws -> Computer {
        guard link.kind == .person, let key = link.publicKey else { throw PairingLink.Problem.notAPairingLink }
        guard link.expiresAt > .now else { throw PairingLink.Problem.personExpired }
        var computer = Computer(id: link.computerID, name: link.computerName, hosts: link.hosts, port: link.port)
        computer.key = Tunnel.encodeKey(key)
        return computer
    }

    static func pause(after age: TimeInterval) -> Duration { age < 120 ? .seconds(3) : .seconds(30) }

    private func poll(_ id: UUID, now: Bool = true) {
        polls[id]?.cancel()
        polls[id] = Task { [weak self] in
            if now { await self?.step(id) }
            while let since = self?.waiting(id)?.join?.since {
                guard (try? await Task.sleep(for: Self.pause(after: Date.now.timeIntervalSince(since)))) != nil else { return }
                await self?.step(id)
            }
        }
    }

    private func waiting(_ id: UUID) -> PairingAttempt? {
        store.joins.first { $0.operation == id && $0.join?.refusal == nil }
    }

    /// One question to the computer. An answer that got lost comes again: the same secrets and operation find the same request.
    private func step(_ id: UUID) async {
        guard let attempt = waiting(id), let computer = attempt.candidate, let join = attempt.join else { return }
        do {
            let reply = try await request(attempt, computer, join)
            guard waiting(id) != nil, !Task.isCancelled else { return }
            troubles[id] = nil
            if join.request == nil { try store.update(attempt) { $0.request = reply.request } }
            switch reply.state {
            case "allowed":
                guard let proof = reply.admission else { break }
                try store.admit(attempt, proof)
                show()
                admitted?(attempt.computer)
                return
            case "refused": try store.update(attempt) { $0.refusal = JoinRefusal(code: JoinRefusal.refused, message: "") }
            default: break
            }
        } catch let refusal as JoinRefusal {
            guard waiting(id) != nil else { return }
            let late = join.request != nil && refusal.code == "expired"
            try? store.update(attempt) { $0.refusal = late ? JoinRefusal(code: JoinRefusal.unanswered, message: "") : refusal }
        } catch {
            guard waiting(id) != nil, !Task.isCancelled, !(error is CancellationError) else { return }
            troubles[id] = InvitationFailure(error, computer: computer.name, device: device, from: join.from).title
        }
        show()
    }

    private func request(_ attempt: PairingAttempt, _ computer: Computer, _ join: PairingAttempt.Join) async throws -> Reply {
        let (signer, token, ticket, code) = try store.joinSecrets(attempt), identity = identity
        let key = signer.publicKey.rawRepresentation
        if let request = join.request {
            return try await ask(computer, "/v3/invite/status") { sign in
                try JSONEncoder().encode(Status(request: request, device: identity.id, key: key, sign: sign(signer, identity.id)))
            }
        }
        return try await ask(computer, "/v3/invite/join") { sign in
            try JSONEncoder().encode(Join(code: code, operation: attempt.operation.uuidString, device: identity,
                                          tokenHash: Self.hash(token), ticketHash: Self.hash(ticket), key: key, sign: sign(signer, identity.id)))
        }
    }

    private typealias Sign = (Curve25519.Signing.PrivateKey, String) throws -> Data

    private func ask<R: Decodable & Sendable>(_ computer: Computer, _ path: String, _ body: @escaping @Sendable (Sign) throws -> Data) async throws -> R {
        let (data, head) = try await send(computer) { channel in
            var request = LineAccess.inner(path)
            request.httpMethod = "POST"
            request.httpBody = try body { try $0.signature(for: LineAccess.signed(channel.keys.h2, device: $1)) }
            return request
        }
        if head.statusCode == 200 { return try JSONDecoder().decode(R.self, from: data) }
        let refusal = (try? JSONDecoder().decode(Refused.self, from: data))?.error
        switch head.statusCode {
        case 404 where refusal?.code != "gone": throw LinkFailure.computerTooOld
        case 429: throw AdmissionProblem.retry
        case 500...: throw LinkFailure.noAnswer(nil)
        default: throw refusal ?? JoinRefusal(code: "", message: "")
        }
    }

    private nonisolated static func hash(_ secret: String) -> String { SHA256.hash(data: Data(secret.utf8)).map { String(format: "%02x", $0) }.joined() }

    private func show() {
        let next = store.joins.compactMap { attempt -> JoinWait? in
            guard let join = attempt.join, let computer = attempt.candidate, let key = computer.hostKey else { return nil }
            return JoinWait(id: attempt.operation, computerID: attempt.computer, computer: computer.name, from: join.from, workspace: join.workspace,
                            access: AccessWords.preset(join.preset), code: attempt.publicKey.map { Tunnel.deviceCode(computer: key, device: $0) } ?? "",
                            failure: join.refusal.map { InvitationFailure($0, computer: computer.name, device: device, from: join.from) },
                            trouble: troubles[attempt.operation])
        }
        if waits != next { waits = next }
    }
}

extension Joining {
    private struct Join: Encodable {
        let code, operation: String
        let device: DeviceIdentity
        let tokenHash, ticketHash: String
        let key, sign: Data
    }

    private struct Status: Encodable {
        let request, device: String
        let key, sign: Data
    }

    private struct Reply: Decodable {
        let request, state: String
        let admission: LineAdmission?
    }

    private struct Refused: Decodable {
        let error: JoinRefusal
    }

    private struct Look: Decodable {
        struct Named: Decodable { let id, name: String }
        struct Boards: Decodable {
            let all: [String]?
            let of: [String: [String]]?
        }

        let computer: Named
        let from, workspace, preset: String
        let rights: [String]?
        let boards: Boards
        let boardTitles: [String: String]?

        func offer(_ link: PairingLink) -> JoinOffer {
            var parts = [JoinOffer.Part(title: "Across \(workspace)", words: AccessWords.sentence(rights ?? []))]
            let named = (boards.of ?? [:]).map { JoinOffer.Part(title: boardTitles?[$0].map { "\($0) board" } ?? "A board", words: AccessWords.sentence($1)) }
            parts += named.sorted { ($0.title, $0.words) < ($1.title, $1.words) }
            if let all = boards.all, !all.isEmpty { parts.append(.init(title: named.isEmpty ? "All boards" : "All other boards", words: AccessWords.sentence(all))) }
            return JoinOffer(link: link, computer: computer.name, from: from, workspace: workspace, access: AccessWords.preset(preset), parts: parts, preset: preset)
        }
    }
}

enum AccessWords {
    /// The computer names the right that is missing, in words for a developer. Its other refusals are for people as they are.
    static func refused(_ what: String, _ message: String) -> String {
        message.hasPrefix("denied: ") ? "Your access here does not include \(what). Ask an owner of the workspace." : message
    }

    private static let words = [
        ("work.see", "read code and sessions"), ("agent.prompt", "run agents"), ("land", "merge changes"), ("admin", "invite people and change the settings"),
        ("board.watch", "view cards"), ("board.act", "reply and make decisions"), ("board.build", "edit the workflow"),
    ]

    /// With no right there the words are those of the page People.
    static func sentence(_ rights: [String]) -> String {
        let known = words.filter { rights.contains($0.0) }.map(\.1)
        guard !known.isEmpty else { return "No access" }
        let list = known.count == 2 && known[1].contains(" and ") ? known.joined(separator: ", and ") : known.formatted(.list(type: .and).locale(Locale(identifier: "en_US")))
        return "You can \(list)."
    }

    static func preset(_ name: String) -> String {
        name.isEmpty ? "Custom access" : name.prefix(1).uppercased() + name.dropFirst()
    }
}
