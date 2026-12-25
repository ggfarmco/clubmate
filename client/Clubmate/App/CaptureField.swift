import AppKit
import Observation

import ClubmateKit

@MainActor
@Observable
final class CaptureField {
    let prompt: QuickPrompt
    var caret = 0
    var selected = 0
    @ObservationIgnored private let voice: VoiceController

    init(prompt: QuickPrompt, voice: VoiceController) {
        self.prompt = prompt
        self.voice = voice
        caret = prompt.text.count
    }

    var text: String {
        get { prompt.text }
        set {
            guard newValue != prompt.text else { return }
            if voice.field == .quickField, voice.phase == .error { voice.dismiss() }
            prompt.text = newValue
        }
    }

    func closed() {
        if voice.field == .quickField {
            if voice.active { voice.finish() } else if voice.phase == .error { voice.dismiss() }
        }
        prompt.closed()
    }

    func insert(_ dictated: String) {
        let next = Dictation.insert(dictated, into: prompt.text, at: caret)
        caret = next.caret
        text = next.text
    }

    func putBack(_ held: CaptureHeld) {
        caret = held.text.count
        prompt.putBack(held.id)
    }
}
