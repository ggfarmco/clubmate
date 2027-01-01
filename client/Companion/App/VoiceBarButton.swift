import SwiftUI

import CompanionKit

struct VoiceBarButton: View {
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation

    var body: some View {
        if let target = navigation.assistantTarget(model) {
            VoiceButton(size: VoiceButton.inBar, online: model.connection(target.computer)?.state == .online, bar: true)
                .environment(\.computerWord, model.connection(target.computer)?.computer.word ?? "computer")
        }
    }
}

extension Destination {
    var hasOwnMic: Bool {
        switch self {
        case .session, .decide: return true
        case .section(let id, _) where id == AgentsPluginInfo.newSession: return true
        default: return false
        }
    }
}
