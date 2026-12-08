import Foundation

public struct SlotViewCache: Sendable, Equatable {
    public static let defaultLimit = 24 << 20

    public let limit: Int
    private var order: [String] = []
    private var costs: [String: Int] = [:]

    public init(limit: Int = SlotViewCache.defaultLimit) {
        self.limit = limit
    }

    public static func keeps(_ slot: String) -> Bool {
        slot.hasPrefix(AgentsSection.sessionViewPrefix)
    }

    public var slots: [String] { order }

    public func holds(_ slot: String) -> Bool {
        order.contains(slot)
    }

    public mutating func keep(_ slot: String) {
        order.removeAll { $0 == slot }
        order.append(slot)
    }

    public mutating func fresh(_ slot: String) {
        order.removeAll { $0 == slot }
        costs[slot] = nil
    }

    public mutating func cost(_ slot: String, bytes: Int) -> [String] {
        guard holds(slot) else { return [] }
        costs[slot] = bytes
        var total = costs.values.reduce(0, +)
        var dropped: [String] = []
        while total > limit, order.count > 1 {
            let oldest = order.removeFirst()
            total -= costs.removeValue(forKey: oldest) ?? 0
            dropped.append(oldest)
        }
        return dropped
    }
}
