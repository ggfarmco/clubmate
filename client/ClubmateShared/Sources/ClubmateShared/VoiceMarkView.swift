import SwiftUI

public enum VoiceMark: Equatable, Sendable {
    case off, loading, asleep, listening, hearing, undo, sending, working, speaking, interrupted, paused, error
}

public struct VoiceMarkView: View {
    private let mark: VoiceMark
    private let word: String
    private let unit: CGFloat
    private let levels: [Double]?
    private let undo: (Date) -> Double
    private let ink: Color
    private let alert: Color

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var born = Date()

    private static let gapRatio: CGFloat = 0.75
    private static let cells = 5

    public init(mark: VoiceMark, word: String, unit: CGFloat, levels: [Double]? = nil, undo: @escaping (Date) -> Double, ink: Color, alert: Color) {
        self.mark = mark
        self.word = word
        self.unit = unit
        self.levels = levels
        self.undo = undo
        self.ink = ink
        self.alert = alert
    }

    public var body: some View {
        Group {
            if animated {
                TimelineView(.animation(minimumInterval: 1.0 / 30)) { canvas(at: $0.date) }
            } else {
                canvas(at: born)
            }
        }
        .frame(width: unit * CGFloat(Self.cells) + unit * Self.gapRatio * CGFloat(Self.cells - 1), height: unit * CGFloat(Self.cells))
        .accessibilityElement()
        .accessibilityLabel("Voice: \(word)")
        .onChange(of: mark) { born = Date() }
    }

    private var animated: Bool {
        guard !reduceMotion else { return false }
        switch mark {
        case .loading, .listening, .undo, .working, .speaking: return true
        case .hearing: return levels == nil
        default: return false
        }
    }

    private func canvas(at date: Date) -> some View {
        let pieces = Self.pieces(mark, levels: levels, elapsed: date.timeIntervalSince(born), remaining: mark == .undo ? undo(date) : 1, motion: !reduceMotion)
        return Canvas { context, size in
            let gap = unit * Self.gapRatio
            for piece in pieces {
                let x = CGFloat(piece.index) * (unit + gap)
                let h = max(piece.height * size.height, 1.5)
                let y = piece.floor ? size.height - h : (size.height - h) / 2
                let rect = CGRect(x: x, y: y, width: unit, height: h)
                let color = (piece.alert ? alert : ink).opacity(piece.opacity)
                if piece.hollow {
                    context.stroke(Path(rect.insetBy(dx: 0.5, dy: 0.5)), with: .color(color), lineWidth: 1)
                } else {
                    context.fill(Path(rect), with: .color(color))
                }
            }
        }
    }

    private struct Piece {
        var index: Int
        var height: CGFloat
        var floor = false
        var hollow = false
        var opacity = 1.0
        var alert = false
    }

    private static func pieces(_ mark: VoiceMark, levels: [Double]?, elapsed: TimeInterval, remaining: Double, motion: Bool) -> [Piece] {
        let square: CGFloat = 1.0 / CGFloat(cells)
        let dash: CGFloat = 0.05
        let tall: CGFloat = 0.7
        let all = 0..<cells
        switch mark {
        case .off:
            return []
        case .loading:
            let filled = motion ? min(cells - 1, 1 + Int(elapsed / 3)) : 1
            return all.map { Piece(index: $0, height: square, hollow: $0 >= filled, opacity: $0 >= filled ? 0.6 : 1) }
        case .asleep:
            return all.map { Piece(index: $0, height: dash) }
        case .listening:
            let breath = motion ? 0.875 + 0.125 * cos(2 * .pi * elapsed / 4) : 1
            return all.map { Piece(index: $0, height: square, opacity: breath) }
        case .hearing:
            guard let levels else {
                return all.map { index in
                    let wave = motion ? abs(sin(elapsed * 5 + Double(index) * 1.3)) : 0.5
                    return Piece(index: index, height: 0.15 + 0.85 * CGFloat(wave), floor: true)
                }
            }
            let recent = Array((Array(repeating: 0, count: cells) + levels).suffix(cells))
            return all.map { Piece(index: $0, height: 0.15 + 0.85 * CGFloat(recent[$0]), floor: true) }
        case .undo:
            let filled = Int((remaining * Double(cells)).rounded(.up))
            return all.map { Piece(index: $0, height: square, hollow: $0 >= filled, opacity: $0 >= filled ? 0.5 : 1) }
        case .sending:
            return all.map { Piece(index: $0, height: square, hollow: $0 < cells - 1, opacity: $0 < cells - 1 ? 0.35 : 1) }
        case .working:
            let on = !motion || elapsed.truncatingRemainder(dividingBy: 1.2) < 0.6
            return on ? [Piece(index: 0, height: tall)] : []
        case .speaking:
            return all.map { index in
                let wave = motion ? abs(sin(elapsed * 4.2 + Double(index) * 0.9)) : 0.5
                return Piece(index: index, height: 0.2 + 0.6 * CGFloat(wave))
            }
        case .interrupted:
            let frozen: [CGFloat] = [0.35, 0.7, 0.5, 0.8, 0.4]
            return all.map { Piece(index: $0, height: frozen[$0], hollow: true) }
        case .paused:
            return [Piece(index: 1, height: tall), Piece(index: 3, height: tall)]
        case .error:
            return all.map { $0 == 2 ? Piece(index: $0, height: tall, alert: true) : Piece(index: $0, height: dash, opacity: 0.6, alert: true) }
        }
    }
}
