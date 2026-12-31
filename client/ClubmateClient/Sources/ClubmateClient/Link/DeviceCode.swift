import CryptoKit
import Foundation

extension Tunnel {
    private static let codeAlphabet = Array("0123456789ABCDEFGHJKMNPQRSTVWXYZ")

    /// What the owner and the new device compare on a call: `tunnel.DeviceCode` of the core, with the same vectors.
    /// A key that somebody put in between gives another code on one side.
    static func deviceCode(computer: Data, device: Data) -> String {
        let sum = SHA256.hash(data: Data("clubmate device code v1".utf8) + computer + device)
        let bits = sum.prefix(8).reduce(UInt64(0)) { $0 << 8 | UInt64($1) }
        return (0..<3).map { group in
            String((0..<4).map { codeAlphabet[Int(bits >> UInt64(59 - 5 * (group * 4 + $0)) & 31)] })
        }.joined(separator: "-")
    }
}
