import Foundation

public enum TreeSelection {
    public struct Row: Sendable, Equatable {
        public let id: String
        public let target: String
        public let mirror: Bool

        public init(id: String, target: String, mirror: Bool) {
            self.id = id
            self.target = target
            self.mirror = mirror
        }
    }

    public static func primary(_ rows: [Row], selected: String?, origin: String?) -> String? {
        guard let selected else { return nil }
        let copies = rows.filter { $0.target == selected }
        if let origin, copies.contains(where: { $0.id == origin }) { return origin }
        return (copies.first { !$0.mirror } ?? copies.first)?.id
    }
}
