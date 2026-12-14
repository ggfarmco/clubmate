import Foundation

public enum WindowFrameDefaults {
    public static let keyPrefix = "NSWindow Frame "
    public static let groupPrefix = "NSWindow Frame SwiftUI.WindowGroup<"

    public static func currentPrefix(groupType: Any.Type) -> String {
        keyPrefix + String(reflecting: groupType)
    }

    public static func staleKeys(in keys: [String], currentPrefix: String) -> [String] {
        keys.filter { $0.hasPrefix(groupPrefix) && !$0.hasPrefix(currentPrefix) }
    }

    public static func removeStale(applicationID: String? = nil, currentPrefix: String) {
        let id = applicationID.map { $0 as CFString } ?? kCFPreferencesCurrentApplication
        let keys = (CFPreferencesCopyKeyList(id, kCFPreferencesCurrentUser, kCFPreferencesAnyHost) as? [String]) ?? []
        let stale = staleKeys(in: keys, currentPrefix: currentPrefix)
        guard !stale.isEmpty else { return }
        CFPreferencesSetMultiple(nil, stale as CFArray, id, kCFPreferencesCurrentUser, kCFPreferencesAnyHost)
        CFPreferencesSynchronize(id, kCFPreferencesCurrentUser, kCFPreferencesAnyHost)
    }
}
