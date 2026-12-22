import SwiftUI

import ClubmateShared
import CompanionKit

struct VoiceShapeView: View {
    let face: VoiceModeScreen.Face
    var unit: CGFloat = 9
    var undo: (Date) -> Double = { _ in 1 }

    var body: some View {
        VoiceMarkView(mark: mark, word: VoiceModeScreen.wordFor(face), unit: unit, undo: undo, ink: ink, alert: Color.dangerInk)
    }

    private var mark: VoiceMark {
        switch face {
        case .loading: .loading
        case .asleep: .asleep
        case .listening: .listening
        case .hearing: .hearing
        case .undo: .undo
        case .sending: .sending
        case .working: .working
        case .speaking: .speaking
        case .interrupted: .interrupted
        case .muted, .call, .lost: .paused
        case .error: .error
        }
    }

    private var ink: Color {
        switch VoiceModeScreen.toneFor(face) {
        case .mine: Color.accent
        case .voice: .primary
        case .between: .secondary
        case .closed: Color.captionInk
        case .broken: Color.dangerInk
        }
    }
}
