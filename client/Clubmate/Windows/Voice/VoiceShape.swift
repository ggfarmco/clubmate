import SwiftUI

import ClubmateKit

struct VoiceShape: View {
    let face: VoiceFace
    var unit: CGFloat = 8
    var levels: [Double] = []
    var undo: (Date) -> Double = { _ in 1 }

    @Environment(\.theme) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var born = Date()

    private static let gapRatio: CGFloat = 0.75
    private static let cells = 5

    var width: CGFloat {
        unit * CGFloat(Self.cells) + unit * Self.gapRatio * CGFloat(Self.cells - 1)
    }

    var height: CGFloat {
        unit * CGFloat(Self.cells)
    }

    var body: some View {
        Group {
            if animated {
                TimelineView(.animation(minimumInterval: 1.0 / 30)) { context in
                    canvas(at: context.date)
                }
            } else {
                canvas(at: born)
            }
        }
        .frame(width: width, height: height)
        .accessibilityElement()
        .accessibilityLabel("Voice: \(face.word)")
        .onChange(of: face) { born = Date() }
    }

    private var animated: Bool {
        guard !reduceMotion else { return false }
        switch face {
        case .loading, .listening, .undo, .working, .speaking: return true
        default: return false
        }
    }

    private var ink: Color {
        switch face.tone {
        case .mine: theme.accent
        case .voice: theme.foreground
        case .between: theme.text2
        case .closed: theme.faint
        case .broken: theme.dangerInk
        }
    }

    private func canvas(at date: Date) -> some View {
        let shapes = Self.shapes(face, levels: levels, elapsed: date.timeIntervalSince(born), remaining: face == .undo ? undo(date) : 1, motion: !reduceMotion)
        return Canvas { context, size in
            let gap = unit * Self.gapRatio
            for shape in shapes {
                let x = CGFloat(shape.index) * (unit + gap)
                let h = max(shape.height * size.height, 1.5)
                let y = shape.floor ? size.height - h : (size.height - h) / 2
                let rect = CGRect(x: x, y: y, width: unit, height: h)
                let color = (shape.alert ? theme.dangerInk : ink).opacity(shape.opacity)
                if shape.hollow {
                    context.stroke(Path(rect.insetBy(dx: 0.5, dy: 0.5)), with: .color(color), lineWidth: 1)
                } else {
                    context.fill(Path(rect), with: .color(color))
                }
            }
        }
    }

    struct Piece: Equatable {
        var index: Int
        var height: CGFloat
        var floor = false
        var hollow = false
        var opacity = 1.0
        var alert = false
    }

    static func shapes(_ face: VoiceFace, levels: [Double], elapsed: TimeInterval, remaining: Double, motion: Bool) -> [Piece] {
        let square: CGFloat = 1.0 / CGFloat(cells)
        let dash: CGFloat = 0.05
        let tall: CGFloat = 0.7
        let all = 0..<cells
        switch face {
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
        case .paused, .muted, .onPhone:
            return [Piece(index: 1, height: tall), Piece(index: 3, height: tall)]
        case .error:
            return all.map { $0 == 2 ? Piece(index: $0, height: tall, alert: true) : Piece(index: $0, height: dash, opacity: 0.6, alert: true) }
        }
    }
}

struct VoiceRowMark: View {
    let rowID: String

    @Environment(\.voice) private var voice

    var body: some View {
        if let voice, voice.ownsConversation, voice.conversation?.session == rowID {
            VoiceShape(face: voice.face, unit: 2.5, levels: voice.levels) { voice.undoRemaining(at: $0) }
                .fixedSize()
        }
    }
}
