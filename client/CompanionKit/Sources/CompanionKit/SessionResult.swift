import Foundation

import ClubmateProtocol

public struct SessionResult: Decodable, Sendable, Equatable {
    public struct Line: Decodable, Sendable, Equatable {
        public let turn: Int
        public let caption: String
        public let subject: String
        public let node: SDUINode
        public let shots: SDUINode?
    }

    public let turn: Int
    public let turns: Int
    public let current: Bool
    public let foldable: Bool
    public let shown: Bool
    public let node: SDUINode?
    public let full: SDUINode?
    public let earlier: SDUINode?
    public let shots: SDUINode?
    public let lines: [Line]

    private enum CodingKeys: String, CodingKey {
        case turn, turns, current, foldable, shown, node, full, earlier, shots, lines
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        turn = try c.decode(Int.self, forKey: .turn)
        turns = try c.decodeIfPresent(Int.self, forKey: .turns) ?? 0
        node = try c.decodeIfPresent(SDUINode.self, forKey: .node)
        current = try c.decodeIfPresent(Bool.self, forKey: .current) == true && node != nil
        foldable = try c.decodeIfPresent(Bool.self, forKey: .foldable) == true && current
        shown = try c.decodeIfPresent(Bool.self, forKey: .shown) ?? false
        full = try c.decodeIfPresent(SDUINode.self, forKey: .full)
        earlier = try c.decodeIfPresent(SDUINode.self, forKey: .earlier)
        shots = try c.decodeIfPresent(SDUINode.self, forKey: .shots)
        lines = try c.decodeIfPresent([Line].self, forKey: .lines) ?? []
    }

    func rows() -> [(turn: Int, row: TranscriptRow)] {
        var rows = lines.map { (turn: $0.turn, row: TranscriptRow.resultLine($0)) }
        if current { rows.append((turn: turn, row: .result(self))) }
        return rows.sorted { $0.turn < $1.turn }
    }
}

public struct ResultFold: Sendable, Equatable {
    public private(set) var folded = false
    private var turn: Int?
    private var settled = false

    public init() {}

    public mutating func update(_ result: SessionResult?, fresh: Bool) {
        let foldable = result?.foldable == true
        if settled {
            if !foldable || result?.turn != turn { folded = false }
            return
        }
        folded = foldable && result?.shown == false
        turn = result?.turn
        settled = fresh
    }

    public mutating func choose(folded: Bool, of result: SessionResult?) {
        self.folded = folded && result?.foldable == true
        turn = result?.turn
        settled = true
    }

    public mutating func leave() {
        settled = false
    }
}
