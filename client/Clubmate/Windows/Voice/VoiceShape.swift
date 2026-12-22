import SwiftUI

import ClubmateKit
import ClubmateShared

struct VoiceShape: View {
    let face: VoiceFace
    var unit: CGFloat = 8
    var levels: [Double] = []
    var undo: (Date) -> Double = { _ in 1 }

    @Environment(\.theme) private var theme

    var body: some View {
        VoiceMarkView(mark: mark, word: face.word, unit: unit, levels: levels, undo: undo, ink: ink, alert: theme.dangerInk)
    }

    private var mark: VoiceMark {
        switch face {
        case .off: .off
        case .loading: .loading
        case .asleep: .asleep
        case .listening: .listening
        case .hearing: .hearing
        case .undo: .undo
        case .sending: .sending
        case .working: .working
        case .speaking: .speaking
        case .interrupted: .interrupted
        case .paused, .muted, .onPhone: .paused
        case .error: .error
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
