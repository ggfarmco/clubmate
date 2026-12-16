import ActivityKit
import AppIntents
import SwiftUI
import WidgetKit

@main
struct VoiceWidgets: WidgetBundle {
    var body: some Widget {
        VoiceLiveActivity()
    }
}

struct VoiceGlyph: View {
    let tone: String

    var body: some View {
        HStack(spacing: 2) {
            ForEach(0..<5, id: \.self) { index in
                RoundedRectangle(cornerRadius: 1)
                    .fill(ink)
                    .frame(width: 3, height: height(index))
            }
        }
        .frame(height: 16)
    }

    private var ink: Color {
        switch tone {
        case "mine": .green
        case "broken": .red
        case "closed": .secondary
        default: .primary
        }
    }

    private func height(_ index: Int) -> CGFloat {
        switch tone {
        case "closed": index == 1 || index == 3 ? 12 : 2
        case "mine": 5
        default: [6, 12, 8, 14, 7][index]
        }
    }
}

struct VoiceControls: View {
    let muted: Bool
    let paused: Bool

    var body: some View {
        HStack(spacing: 10) {
            if !paused {
                Button(intent: MuteVoiceIntent()) {
                    Label(muted ? "Unmute" : "Mute", systemImage: muted ? "mic.slash.fill" : "mic.fill")
                }
            }
            Button(intent: EndVoiceIntent()) {
                Label("End", systemImage: "phone.down.fill")
            }
            .tint(.red)
        }
        .buttonStyle(.bordered)
        .font(.footnote)
    }
}

struct VoiceLiveActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: VoiceActivityAttributes.self) { context in
            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 10) {
                    VoiceGlyph(tone: context.state.tone)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(context.attributes.title)
                            .font(.subheadline.weight(.semibold))
                            .lineLimit(1)
                        Text(context.state.word)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                }
                Text(context.state.line)
                    .font(.footnote)
                    .lineLimit(2)
                VoiceControls(muted: context.state.muted, paused: context.state.paused)
            }
            .padding(14)
        } dynamicIsland: { context in
            DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    VoiceGlyph(tone: context.state.tone)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    Text(context.state.word)
                        .font(.caption)
                }
                DynamicIslandExpandedRegion(.center) {
                    Text(context.attributes.title)
                        .font(.subheadline.weight(.semibold))
                        .lineLimit(1)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    VoiceControls(muted: context.state.muted, paused: context.state.paused)
                }
            } compactLeading: {
                VoiceGlyph(tone: context.state.tone)
            } compactTrailing: {
                Text(context.state.word)
                    .font(.caption2)
            } minimal: {
                VoiceGlyph(tone: context.state.tone)
            }
        }
    }
}
