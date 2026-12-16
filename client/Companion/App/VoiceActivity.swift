import ActivityKit

import CompanionKit

@MainActor
final class VoiceActivity {
    private var activityID: String?

    func update(_ mode: VoiceMode, title: String) {
        guard mode.running, ActivityAuthorizationInfo().areActivitiesEnabled else {
            end()
            return
        }
        let screen = VoiceModeScreen(status: mode.status, conversation: mode.conversation, muted: mode.muted, partial: mode.partial, failure: mode.failure)
        let state = VoiceActivityAttributes.ContentState(
            word: screen.word,
            line: screen.face == .hearing ? "" : screen.line,
            tone: Self.tone(screen.tone),
            muted: screen.face == .muted,
            paused: screen.face == .call || screen.face == .lost
        )
        let content = ActivityContent(state: state, staleDate: nil)
        if let id = activityID {
            Task { await Self.push(id, content) }
        } else {
            activityID = (try? ActivityKit.Activity.request(attributes: VoiceActivityAttributes(title: title), content: content))?.id
        }
    }

    func end() {
        guard let id = activityID else { return }
        activityID = nil
        Task { await Self.finish(id) }
    }

    private nonisolated static func push(_ id: String, _ content: ActivityContent<VoiceActivityAttributes.ContentState>) async {
        await ActivityKit.Activity<VoiceActivityAttributes>.activities.first { $0.id == id }?.update(content)
    }

    private nonisolated static func finish(_ id: String) async {
        await ActivityKit.Activity<VoiceActivityAttributes>.activities.first { $0.id == id }?.end(nil, dismissalPolicy: .immediate)
    }

    private static func tone(_ tone: VoiceModeScreen.Tone) -> String {
        switch tone {
        case .mine: "mine"
        case .voice: "voice"
        case .between: "between"
        case .closed: "closed"
        case .broken: "broken"
        }
    }
}

struct VoiceActivityKey: Equatable, Sendable {
    let running: Bool
    let status: VoiceMode.Status
    let phase: String?
    let muted: Bool
    let partial: Bool
    let hold: Bool
    let title: String
}
