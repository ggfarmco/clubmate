import Foundation
import Observation

import ClubmateKit

@MainActor
@Observable
final class CaptureField {
    static let id = "capture"
    static let visibleLines = 6

    let model: CaptureModel
    var cursor: Int?
    var boardsAt: Int?
    var caret = 0
    @ObservationIgnored private let voice: VoiceController

    init(model: CaptureModel, voice: VoiceController) {
        self.model = model
        self.voice = voice
    }

    var text: String {
        get { model.text }
        set {
            guard newValue != model.text else { return }
            cursor = nil
            boardsAt = nil
            if voice.target == Self.id, voice.phase == .error { voice.dismiss() }
            model.text = newValue
        }
    }

    var boards: [CaptureBoard] {
        guard let boards = model.rows.first(where: { $0.kind == .card })?.boards, boards.count > 1 else { return [] }
        return boards
    }

    func opened() {
        cursor = nil
        boardsAt = nil
        caret = model.text.count
        model.opened()
    }

    func closed() {
        if voice.target == Self.id {
            if voice.active { voice.finish() } else if voice.phase == .error { voice.dismiss() }
        }
        model.closed()
    }

    func insert(_ dictated: String) {
        let next = Dictation.insert(dictated, into: model.text, at: caret)
        caret = next.caret
        text = next.text
    }

    func pick(_ kind: CaptureKind) {
        cursor = nil
        boardsAt = nil
        model.pick(kind)
    }

    func move(_ delta: Int) {
        guard cursor == nil else {
            cursor = nil
            return
        }
        model.move(delta)
    }

    func step(_ delta: Int) {
        let next = (cursor ?? -1) + delta
        cursor = next < 0 ? nil : min(next, model.lines.count - 1)
    }

    func toggleBoards() {
        guard !boards.isEmpty else { return }
        boardsAt = boardsAt == nil ? boards.firstIndex { $0.id == model.board?.id } ?? 0 : nil
    }

    func stepBoards(_ delta: Int) {
        guard let at = boardsAt else { return }
        boardsAt = min(max(at + delta, 0), boards.count - 1)
    }

    func chooseBoard(_ index: Int) {
        guard boards.indices.contains(index) else { return }
        model.choose(board: boards[index].id)
        boardsAt = nil
        cursor = nil
    }
}
