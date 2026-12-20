import Foundation

import ClubmateProtocol

public struct SDUIBoardCursor: Sendable, Equatable {
    public enum Move: Sendable {
        case up
        case down
        case left
        case right
    }

    public private(set) var column: String
    public private(set) var card: String?

    public init(_ board: SDUIBoard) {
        let home = board.columns.first { $0.cards.contains { $0.id == board.selected } }
            ?? board.columns.first { $0.id == board.focusColumn }
            ?? board.columns.first { !$0.cards.isEmpty }
            ?? board.columns.first
        column = home?.id ?? ""
        card = home.flatMap { column in
            column.displayCards.first { $0.id == board.selected }?.id ?? column.displayCards.first?.id
        }
    }

    public func resolved(in board: SDUIBoard) -> SDUIBoardCursor {
        guard let home = board.columns.first(where: { $0.id == column }) else { return SDUIBoardCursor(board) }
        var next = self
        if card.map({ id in home.cards.contains { $0.id == id } }) != true { next.card = home.displayCards.first?.id }
        return next
    }

    public mutating func move(_ move: Move, in board: SDUIBoard) {
        self = resolved(in: board)
        guard let index = board.columns.firstIndex(where: { $0.id == column }) else { return }
        let cards = board.columns[index].displayCards
        let row = cards.firstIndex { $0.id == card } ?? 0
        switch move {
        case .up: card = cards.indices.contains(row - 1) ? cards[row - 1].id : card
        case .down: card = cards.indices.contains(row + 1) ? cards[row + 1].id : card
        case .left, .right:
            let target = index + (move == .left ? -1 : 1)
            guard board.columns.indices.contains(target) else { return }
            let next = board.columns[target]
            column = next.id
            let nextCards = next.displayCards
            card = nextCards.isEmpty ? nil : nextCards[min(row, nextCards.count - 1)].id
        }
    }

    public mutating func point(at card: String, in column: String) {
        self.column = column
        self.card = card
    }

    public mutating func enter(_ column: String, in board: SDUIBoard) {
        self = resolved(in: board)
        guard column != self.column, let next = board.columns.first(where: { $0.id == column }) else { return }
        self.column = column
        card = next.displayCards.first?.id
    }
}
