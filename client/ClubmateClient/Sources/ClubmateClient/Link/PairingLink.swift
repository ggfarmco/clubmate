import Foundation
import ClubmateProtocol

public struct PairingLink: Sendable, Equatable {
    public enum Problem: Error, Equatable, Sendable {
        case notAPairingLink
        case unsupportedVersion(String)
        case missing(String)
        case badPort
        case expired
        case noTailnetHost
        case badRelay
        case badKey

        public var message: String {
            switch self {
            case .notAPairingLink: "This isn't a Clubmate pairing link."
            case .unsupportedVersion(let version): "This pairing link is version \(version); update the app to use it."
            case .missing(let field): "The pairing link has no \(field)."
            case .badPort: "The pairing link has an invalid port."
            case .expired: "This pairing code has expired. Ask Clubmate for a new one."
            case .noTailnetHost: "This link has no Tailscale address. Make sure Tailscale is running on the Mac, then show a new code."
            case .badRelay: "The pairing link has a relay address this app can't use."
            case .badKey: "The pairing link has an invalid computer key. Show a new code on the Mac."
            }
        }
    }

    public static let scheme = "clubmate"
    public static let defaultPort = 47621

    public private(set) var publicKey: Data?
    public let code: String
    public let hosts: [String]
    public let port: Int
    public let computerID: String
    public let computerName: String
    public let expiresAt: Date
    public let relay: RelayRoute?
    public let pairingTicket: String?

    public init(code: String, hosts: [String], port: Int, computerID: String, computerName: String, expiresAt: Date, relay: RelayRoute? = nil, pairingTicket: String? = nil) {
        self.code = code
        self.hosts = hosts
        self.port = port
        self.computerID = computerID
        self.computerName = computerName
        self.expiresAt = expiresAt
        self.relay = relay
        self.pairingTicket = pairingTicket
    }

    public static func isPairingURL(_ url: URL) -> Bool {
        url.scheme?.lowercased() == scheme && url.host()?.lowercased() == "pair"
    }

    public static func parse(_ text: String, policy: HostPolicy = .tailnet, now: Date = .now) throws(Problem) -> PairingLink {
        guard let url = URL(string: text.trimmingCharacters(in: .whitespacesAndNewlines), encodingInvalidCharacters: false) else { throw .notAPairingLink }
        return try parse(url, policy: policy, now: now)
    }

    public static func parse(_ url: URL, policy: HostPolicy = .tailnet, now: Date = .now) throws(Problem) -> PairingLink {
        let fields = try Fields(url, kind: "pair", allowed: ["v","c","h","p","id","n","e","k","r","kid","pt"])
        guard let v = fields["v"] else { throw .missing("version") }
        guard v == String(OwnerInvitation.currentVersion) else { throw .unsupportedVersion(v.count == 1 && v.allSatisfy(\.isNumber) ? v : "?") }
        guard let id = fields["id"], TrustStore.valid(id) else { throw .missing("computer id") }
        guard let code = fields["c"] else { throw .missing("code") }
        guard let seconds = fields["e"].flatMap(Int64.init) else { throw .missing("expiry") }
        let expiry = Date(timeIntervalSince1970: Double(seconds))
        guard expiry > now, expiry.timeIntervalSince(now) <= OwnerInvitation.lifetime else { throw .expired }
        let key = try fields.key()
        let port = try fields.port()
        let hosts = policy.directHosts(fields.hosts)
        guard hosts.count == fields.hosts.count else { throw .noTailnetHost }
        var relay: RelayRoute?
        if fields["r"] != nil || fields["kid"] != nil || fields["pt"] != nil {
            guard let address = fields["r"], let url = URL(string: address), policy.allowsRelay(url),
                  let kid = fields["kid"], kid == Tunnel.keyID(key), fields["pt"] != nil else { throw .badRelay }
            relay = RelayRoute(url: url, key: Tunnel.encodeKey(key), kid: kid)
        }
        guard !hosts.isEmpty || relay != nil else { throw .missing("host") }
        var link = PairingLink(code: code, hosts: hosts, port: port, computerID: id, computerName: fields["n"] ?? "Mac",
                               expiresAt: expiry, relay: relay, pairingTicket: fields["pt"])
        link.publicKey = key
        return link
    }

    struct Fields {
        private var values: [String: String] = [:]
        private(set) var hosts: [String] = []
        subscript(_ name: String) -> String? { values[name] }

        init(_ url: URL, kind: String, allowed: Set<String>) throws(Problem) {
            guard let parts = URLComponents(url: url, resolvingAgainstBaseURL: false),
                  parts.scheme?.lowercased() == scheme, parts.host == kind, parts.path.isEmpty,
                  parts.user == nil, parts.password == nil, parts.port == nil, parts.fragment == nil,
                  let items = parts.queryItems else { throw .notAPairingLink }
            for item in items {
                guard allowed.contains(item.name), let value = item.value, !value.isEmpty,
                      value.rangeOfCharacter(from: .controlCharacters) == nil else { throw .notAPairingLink }
                if item.name == "h", kind == "pair" { hosts.append(value) }
                else if values.updateValue(value, forKey: item.name) != nil { throw .notAPairingLink }
            }
        }

        func key() throws(Problem) -> Data {
            guard let text = self["k"], let key = try? Tunnel.decodeKey(text), TrustStore.validKey(key),
                  text == Tunnel.encodeKey(key) else { throw .badKey }
            return key
        }

        func port() throws(Problem) -> Int {
            guard let text = self["p"] else { return defaultPort }
            guard let port = Int(text), (1...65535).contains(port) else { throw .badPort }
            return port
        }
    }

}

public struct PairingReview: Sendable, Equatable, Identifiable {
    public let link: PairingLink
    public let existing: Computer?

    public init(link: PairingLink, existing: [Computer]) {
        self.link = link
        self.existing = existing.first { $0.id == link.computerID }
    }

    public var id: String {
        link.computerID + "/" + String(link.expiresAt.timeIntervalSince1970)
    }

    public var replacesExisting: Bool {
        existing != nil
    }

    public var addedHosts: [String] {
        guard let existing else { return [] }
        return link.hosts.filter { !existing.hosts.contains($0) }
    }

    public var removedHosts: [String] {
        guard let existing else { return [] }
        return existing.hosts.filter { !link.hosts.contains($0) }
    }

    public var previousPort: Int? {
        guard let existing, existing.port != link.port else { return nil }
        return existing.port
    }

    public var changesAddress: Bool {
        !addedHosts.isEmpty || !removedHosts.isEmpty || previousPort != nil
    }

    public var changesRelay: Bool {
        guard let existing else { return false }
        return existing.relay?.url != link.relay?.url
    }

    public var changesKey: Bool {
        guard let existing else { return false }
        return existing.hostKey != link.publicKey
    }

    public func needsConfirmation(scanned: Bool) -> Bool {
        !scanned || replacesExisting || changesAddress || changesRelay || changesKey
    }
}
