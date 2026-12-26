import CryptoKit
import Foundation

struct LineAccess: Sendable {
    static let path = "/v2/stream"
    static let upPath = "/v2/up"
    static let keyPath = "/v2/key"
    static let lineHeader = "X-Clubmate-Line"
    static let seqHeader = "X-Clubmate-Seq"
    static let keyHeader = "X-Clubmate-Host-Key"
    static let maxFrame = (1 << 20) + (128 << 10)

    let token: String
    let device: String
    let signer: Curve25519.Signing.PrivateKey
    var isReplaced = false
    var probe = false

    private struct Opening: Encodable {
        let key: Data
        let sign: Data
    }

    func request(on channel: TunnelChannel) throws -> URLRequest {
        var request = Self.inner(Self.path + (probe ? "?probe=1" : ""))
        request.setValue("Bearer " + token, forHTTPHeaderField: "Authorization")
        request.httpBody = try JSONEncoder().encode(Opening(key: signer.publicKey.rawRepresentation, sign: signer.signature(for: Self.signed(channel.keys.h2, device: device))))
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

    static func proof(token: String, nonce: Data, key: Data) -> Data {
        Data(HMAC<SHA256>.authenticationCode(for: nonce + key, using: SymmetricKey(data: SHA256.hash(data: Data(token.utf8)))))
    }

    func accept(_ response: HTTPURLResponse) throws {
        switch response.statusCode {
        case 200: return
        case 401: throw isReplaced ? LinkFailure.replaced : LinkFailure.revoked
        case 403: throw LinkFailure.unrecognised
        case 404: throw LinkFailure.computerTooOld
        case 500...504: throw LinkFailure.noAnswer(nil)
        default: throw LinkFailure.other("HTTP \(response.statusCode)")
        }
    }

    static func hostKey(_ response: HTTPURLResponse) -> Data? {
        response.value(forHTTPHeaderField: keyHeader).flatMap { try? Tunnel.decodeKey($0) }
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

    private struct KeyAnswer: Decodable {
        let key: Data
        let proof: Data
    }

    func askKey(_ host: String, port: Int, transport: any HTTPTransport, seconds: Int) async throws -> Data {
        let nonce = SymmetricKey(size: .bits256).withUnsafeBytes { Data($0) }
        let query = [URLQueryItem(name: "device", value: device), URLQueryItem(name: "nonce", value: Tunnel.encodeKey(nonce))]
        guard let url = Self.url(host, port: port, path: Self.keyPath, query: query) else { throw LinkFailure.noAddress }
        let (data, response) = try await transport.send(URLRequest(url: url, timeoutInterval: TimeInterval(seconds)))
        if response.statusCode == 503 { throw LinkFailure.keyLocked }
        // The question names the device only: it says nothing about the token.
        if response.statusCode == 401 { throw LinkFailure.unrecognised }
        try accept(response)
        guard let answer = try? JSONDecoder().decode(KeyAnswer.self, from: data), answer.key.count == Tunnel.keySize, answer.proof == Self.proof(token: token, nonce: nonce, key: answer.key) else { throw LinkFailure.wrongKey }
        return answer.key
    }
}
