import CryptoKit
import Foundation
import ClubmateProtocol

struct LineAccess: Sendable {
    static let path = "/v2/stream"
    static let upPath = "/v2/up"
    static let lineHeader = "X-Clubmate-Line"
    static let seqHeader = "X-Clubmate-Seq"
    static let keyHeader = "X-Clubmate-Host-Key"
    static let maxFrame = (1 << 20) + (128 << 10)

    let token: String
    let device: String
    let signer: Curve25519.Signing.PrivateKey
    var isReplaced = false
    var probe = false
    var clientProtocol = ClientProtocol.version

    // Only the retry on a new authenticated channel may carry this value.
    var relayTicket: String?

    struct Opening: Codable {
        let relayTicket: String?
        let `protocol`: Int?
        let key: Data
        let sign: Data
    }

    func request(on channel: TunnelChannel) throws -> URLRequest {
        var request = Self.inner(probe ? "/v3/probe" : Self.path)
        if probe { request.httpMethod = "POST" }
        request.setValue("Bearer " + token, forHTTPHeaderField: "Authorization")
        let opening = Opening(relayTicket: probe ? nil : relayTicket, protocol: probe ? clientProtocol : nil,
            key: signer.publicKey.rawRepresentation,
            sign: try signer.signature(for: Self.signed(channel.keys.h2, device: device)))
        request.httpBody = try JSONEncoder().encode(opening)
        return request
    }

    static func inner(_ path: String) -> URLRequest {
        URLRequest(url: URL(string: "http://line" + path)!)
    }

    static func signed(_ h2: Data, device: String) -> Data {
        Data("clubmate stream v1".utf8) + h2 + Data(device.utf8)
    }

    static func socketChannel(_ msg1: Data) -> String {
        "ws_" + SHA256.hash(data: msg1).prefix(12).map { String(format: "%02x", $0) }.joined()
    }

    func accept(_ response: HTTPURLResponse) throws {
        switch response.statusCode {
        case 200: return
        case 401: throw isReplaced ? LinkFailure.replaced : LinkFailure.revoked
        case AdmissionProblem.proofRequiredStatus:
            throw !probe && relayTicket == nil ? AdmissionProblem.proofRequired : AdmissionProblem.denied
        case 403: throw LinkFailure.unrecognised
        case 404: throw LinkFailure.computerTooOld
        case 500...504: throw LinkFailure.noAnswer(nil)
        default: throw LinkFailure.other("HTTP \(response.statusCode)")
        }
    }

    static func hostKey(_ response: HTTPURLResponse, fallback: Data) throws -> Data {
        guard let value = response.value(forHTTPHeaderField: keyHeader) else { return fallback }
        guard let key = try? Tunnel.decodeKey(value), TrustStore.validKey(key), Tunnel.encodeKey(key) == value else {
            throw LinkFailure.wrongKey
        }
        return key
    }

    static func url(_ host: String, port: Int, path: String, scheme: String = "http", query: [URLQueryItem] = []) -> URL? {
        var parts = URLComponents()
        parts.scheme = scheme
        parts.host = host.contains(":") ? "[\(host)]" : host
        parts.port = port
        parts.path = path
        if !query.isEmpty { parts.queryItems = query }
        return parts.url
    }

}
