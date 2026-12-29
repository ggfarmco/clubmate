import Foundation
import Security

/// The tokens of the computers that this device connects to. They never leave its Keychain.
public struct KeychainTokenVault: TokenVault {
    enum Failure: LocalizedError {
        case status(OSStatus)
        case unreadable

        var errorDescription: String? {
            switch self {
            case .status(let status):
                let text = SecCopyErrorMessageString(status, nil) as String? ?? "unknown error"
                return "Couldn't store the access token in the Keychain (\(status): \(text))."
            case .unreadable: return "Couldn't read the access token in the Keychain."
            }
        }
    }

    /// Another name loses every saved pairing.
    let service: String
    /// When the item can be read, a `kSecAttrAccessible` value. Nil leaves the choice to the system.
    let accessible: String?

    public init(service: String, accessible: String? = nil) {
        self.service = service
        self.accessible = accessible
    }

    public func token(for computerID: String) throws -> String? {
        var query = base(computerID)
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &item)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let data = item as? Data, let text = String(data: data, encoding: .utf8) else { throw Failure.unreadable }
        return text
    }

    public func setToken(_ token: String, for computerID: String) throws {
        var update: [String: Any] = [kSecValueData as String: Data(token.utf8)]
        if let accessible { update[kSecAttrAccessible as String] = accessible }
        let status = SecItemUpdate(base(computerID) as CFDictionary, update as CFDictionary)
        if status == errSecSuccess { return }
        guard status == errSecItemNotFound else { throw Failure.status(status) }
        let added = SecItemAdd(base(computerID).merging(update) { $1 } as CFDictionary, nil)
        guard added == errSecSuccess else { throw Failure.status(added) }
    }

    public func removeToken(for computerID: String) throws {
        let status = SecItemDelete(base(computerID) as CFDictionary)
        guard status == errSecSuccess || status == errSecItemNotFound else { throw Failure.status(status) }
    }

    private func base(_ computerID: String) -> [String: Any] {
        [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service, kSecAttrAccount as String: computerID]
    }
}
