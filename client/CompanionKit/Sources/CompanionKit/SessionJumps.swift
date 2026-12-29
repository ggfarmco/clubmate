import Foundation

import ClubmateProtocol

public enum SessionJumps {
    public static let limit = 9

    public static func step(_ ids: [String], from current: String?, by: Int) -> String? {
        guard !ids.isEmpty, by != 0 else { return nil }
        guard let current, let at = ids.firstIndex(of: current) else { return by > 0 ? ids.first : ids.last }
        return ids[((at + by) % ids.count + ids.count) % ids.count]
    }
}
