import SwiftUI

import ClubmateKit

struct VoiceColumn: View {
    let voice: VoiceController
    let conversation: VoiceConversation
    let need: NeedsRow?
    let openNeed: (NeedsRow) -> Void
    let openSettings: () -> Void

    @Environment(\.theme) private var theme

    private var title: String {
        conversation.title.flatMap { $0.isEmpty ? nil : $0 } ?? "agent"
    }

    var body: some View {
        VStack(spacing: 0) {
            header
            theme.border.frame(height: 1)
            VoiceLog(entries: voice.log)
            VStack(alignment: .leading, spacing: theme.spacing.l) {
                if let need {
                    NeedLine(row: need) { openNeed(need) }
                }
                if voice.firstRunCard {
                    FirstRunCard(dismiss: voice.dismissFirstRun, openSettings: openSettings)
                }
                VoiceStage(voice: voice, conversation: conversation, title: title)
            }
            .padding(theme.spacing.xl)
            .background(theme.surface1)
            .overlay(alignment: .top) { theme.border.frame(height: 1) }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityIdentifier("voice.column")
    }

    private var header: some View {
        HStack(spacing: theme.spacing.m) {
            Text("Voice")
                .foregroundStyle(theme.muted)
                .fixedSize()
            Text("·")
                .foregroundStyle(theme.faint)
            Text(title)
                .font(theme.strong)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(title)
                .layoutPriority(1)
            Spacer(minLength: theme.spacing.m)
            Button {
                Task { _ = await voice.setConversation(session: nil, on: false) }
            } label: {
                Image(systemName: "xmark")
                    .foregroundStyle(theme.muted)
                    .frame(width: 16, height: 16)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help("Turn voice off (⌥⇧Space)")
            .accessibilityLabel("Turn voice mode off")
        }
        .font(theme.uiSmall)
        .padding(.horizontal, theme.gutter)
        .frame(height: theme.header)
    }
}

private struct VoiceLog: View {
    let entries: [VoiceLogEntry]

    @Environment(\.theme) private var theme

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: theme.spacing.l) {
                    ForEach(entries) { entry in
                        row(entry).id(entry.id)
                    }
                }
                .padding(theme.spacing.xl)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .defaultScrollAnchor(.bottom)
            .onChange(of: entries.last?.id) { _, last in
                guard let last else { return }
                proxy.scrollTo(last, anchor: .bottom)
            }
        }
        .frame(maxHeight: .infinity)
        .clipped()
    }

    @ViewBuilder
    private func row(_ entry: VoiceLogEntry) -> some View {
        switch entry.side {
        case .user:
            HStack(spacing: 0) {
                Spacer(minLength: theme.spacing.xxl)
                Text(entry.text)
                    .font(theme.ui)
                    .foregroundStyle(theme.foreground)
                    .padding(.horizontal, theme.spacing.l)
                    .padding(.vertical, theme.spacing.m)
                    .background(theme.surface2, in: RoundedRectangle(cornerRadius: theme.radius.l))
                    .textSelection(.enabled)
            }
        case .claude:
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                Text("Claude · spoken")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                Text(entry.text)
                    .font(theme.ui)
                    .foregroundStyle(theme.foreground)
                    .textSelection(.enabled)
            }
        }
    }
}

private struct VoiceStage: View {
    let voice: VoiceController
    let conversation: VoiceConversation
    let title: String

    @Environment(\.theme) private var theme

    var body: some View {
        let face = voice.face
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            HStack(alignment: .top, spacing: theme.spacing.xl) {
                VoiceShape(face: face, unit: 8, levels: voice.levels) { voice.undoRemaining(at: $0) }
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    Text(face.word)
                        .font(theme.heading)
                        .foregroundStyle(tone(face))
                        .lineLimit(1)
                    live(face)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            if face == .undo {
                UndoBar(voice: voice)
            }
            if face == .loading, let loading = conversation.loading {
                LoadBar(fraction: loading.fraction)
            }
            keys(face)
            if voice.ownsConversation, !voice.asleep || voice.muted {
                HStack(spacing: theme.spacing.s) {
                    VoiceMuteButton(voice: voice)
                    VoiceQuietButton(voice: voice)
                }
            }
            if face == .speaking, conversation.speakerBargeOff {
                CardButton(label: "Turn on voice interrupt", tone: .ghost, action: voice.allowSpeakerBarge)
                    .help("Works from the next answer on this Mac's speakers")
            }
        }
        .animation(nil, value: face)
        .testNode("voice.stage", role: "status", label: face.word)
    }

    private func tone(_ face: VoiceFace) -> Color {
        switch face.tone {
        case .mine: theme.accentInk
        case .voice: theme.foreground
        case .between: theme.text2
        case .closed: theme.muted
        case .broken: theme.dangerInk
        }
    }

    @ViewBuilder
    private func live(_ face: VoiceFace) -> some View {
        if voice.active, voice.dictating {
            line(voice.state?.send == true ? "Dictating into the message field · sent when you stop" : "Dictating into the message field · the agent does not hear it", ink: theme.text2)
        } else if conversation.confirmsCancel {
            line("Stop the agent? Say «да» / yes", ink: theme.text2)
        } else {
            switch face {
            case .off: line("Voice is off", ink: theme.muted)
            case .loading where voice.micOpening && conversation.phase != .loading: line(VoiceController.openingMessage, ink: theme.muted)
            case .loading:
                line(conversation.loading == nil ? "Starting the speech models" : "Downloading the voice, once", ink: theme.muted)
                if let loading = conversation.loading { line(loading.line, ink: theme.text2) }
            case .asleep: line(conversation.asleepWhy == "call" ? "Another app is listening · microphone closed, nothing is read aloud" : "2 min without speech · microphone closed", ink: theme.muted)
            case .listening: line(voice.quiet ? "Text only · answers stay in the chat" : voice.callQuiet ? "In a call · answers stay in the chat" : "Speak", ink: theme.text2)
            case .hearing:
                line("Hearing you", ink: theme.text2)
                line(voice.partial.isEmpty ? voice.heard : voice.partial, ink: theme.foreground, lines: 4)
            case .undo: UndoLine(voice: voice)
            case .sending:
                line("Sending to the session", ink: theme.text2)
                if !voice.heard.isEmpty { line(voice.heard, ink: theme.foreground, lines: 3) }
            case .working: line(voice.log.last { $0.side == .claude }?.text ?? "The agent is working", ink: theme.text2, lines: 3)
            case .speaking: line(conversation.barge ? "Interrupt by voice" : conversation.speakerBargeOff ? "Interrupting by voice is off" : "Reading aloud", ink: theme.text2)
            case .interrupted: line("Speech paused · deciding", ink: theme.text2)
            case .paused: line("Clubmate is not active · microphone closed", ink: theme.muted)
            case .muted: line(voice.quiet || voice.callQuiet ? "Microphone closed · text only, answers stay in the chat" : "Microphone closed · answers are still read aloud", ink: theme.muted)
            case .onPhone: line("Voice is on your phone · this Mac neither listens nor speaks", ink: theme.muted)
            case .error: line(conversation.error ?? voice.failure ?? "Something went wrong", ink: theme.dangerInk, lines: 3)
            }
        }
    }

    private func line(_ text: String, ink: Color, lines: Int = 2) -> some View {
        Text(text)
            .font(theme.ui)
            .foregroundStyle(ink)
            .lineLimit(lines)
            .truncationMode(.head)
            .help(text)
    }

    @ViewBuilder
    private func keys(_ face: VoiceFace) -> some View {
        let items = Self.keys(face, confirming: conversation.confirmsCancel, barge: conversation.barge)
        if !items.isEmpty {
            FlowLayout(spacing: theme.spacing.m) {
                ForEach(Array(items.enumerated()), id: \.offset) { index, item in
                    HStack(spacing: theme.spacing.s) {
                        if index > 0 {
                            Text("·")
                                .font(theme.uiSmall)
                                .foregroundStyle(theme.faint)
                                .padding(.trailing, theme.spacing.xs)
                        }
                        if let key = item.key { KeyCap(text: key) }
                        Text(item.text)
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.muted)
                            .lineLimit(1)
                    }
                    .fixedSize()
                }
            }
        }
    }

    struct KeyHint {
        let key: String?
        let text: String
    }

    static func keys(_ face: VoiceFace, confirming: Bool, barge: Bool = true) -> [KeyHint] {
        if confirming { return [KeyHint(key: nil, text: "«да» / yes stops it, silence cancels")] }
        switch face {
        case .asleep: return [KeyHint(key: "⌥Space", text: "wake"), KeyHint(key: nil, text: "or the microphone in the status bar")]
        case .listening: return [KeyHint(key: "⌥⇧Space", text: "turn voice off")]
        case .hearing: return [KeyHint(key: "⌥Space", text: "send now"), KeyHint(key: "Esc", text: "drop")]
        case .undo: return [KeyHint(key: "⌥Space", text: "send now"), KeyHint(key: "Esc", text: "drop"), KeyHint(key: nil, text: "keep talking to add")]
        case .working: return [KeyHint(key: nil, text: "Speak to add"), KeyHint(key: nil, text: "«стоп» / stop"), KeyHint(key: nil, text: "«отмена» / cancel")]
        case .speaking: return barge ? [KeyHint(key: "⌥Space", text: "stop")] : [KeyHint(key: "⌥Space", text: "interrupt")]
        case .paused: return [KeyHint(key: nil, text: "Come back to Clubmate to continue")]
        case .interrupted: return [KeyHint(key: nil, text: "A cough or «ага»: speech continues")]
        case .onPhone: return [KeyHint(key: "⌥⇧Space", text: "take it back to this Mac")]
        case .muted: return [KeyHint(key: "⌥⇧Space", text: "turn voice off")]
        case .off, .loading, .sending, .error: return []
        }
    }
}

struct VoiceMuteButton: View {
    let voice: VoiceController

    private var label: String { voice.muted ? "Unmute" : "Mute" }

    var body: some View {
        CardButton(label: label, icon: voice.muted ? "mic.slash.fill" : "mic.fill", shortcut: "⌘D", tone: voice.muted ? .primary : .plain) { _ = voice.toggleMute() }
            .help(voice.muted ? "Open the microphone (⌘D or ⌥⇧M)" : "Close the microphone, voice mode stays on (⌘D or ⌥⇧M)")
            .testNode("voice.mute", role: "button", label: label)
    }
}

struct VoiceQuietButton: View {
    let voice: VoiceController

    private var label: String { voice.quiet ? "Speak" : "Text only" }

    var body: some View {
        CardButton(label: label, icon: voice.quiet ? "speaker.wave.2.fill" : "speaker.slash.fill", shortcut: "⌥⇧Q", tone: voice.quiet ? .primary : .plain) { _ = voice.toggleQuiet() }
            .help(voice.quiet ? "Read answers aloud again (⌥⇧Q)" : "Answer in the chat only, nothing is read aloud (⌥⇧Q)")
            .testNode("voice.quiet", role: "button", label: label)
    }
}

private struct UndoLine: View {
    let voice: VoiceController

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            TimelineView(.animation(minimumInterval: 0.1)) { context in
                let left = voice.undoRemaining(at: context.date) * voice.undoLength
                Text("Sending in \(String(format: "%.1f", left)) s")
                    .font(theme.ui)
                    .foregroundStyle(theme.text2)
                    .monospacedDigit()
            }
            Text(voice.heard)
                .font(theme.ui)
                .foregroundStyle(theme.foreground)
                .lineLimit(3)
                .truncationMode(.head)
                .help(voice.heard)
        }
    }
}

private struct UndoBar: View {
    let voice: VoiceController

    @Environment(\.theme) private var theme

    var body: some View {
        TimelineView(.animation) { context in
            GeometryReader { geometry in
                Capsule()
                    .fill(theme.accent)
                    .frame(width: geometry.size.width * voice.undoRemaining(at: context.date))
            }
        }
        .frame(height: 3)
        .background(Capsule().fill(theme.border))
        .accessibilityHidden(true)
    }
}

private struct LoadBar: View {
    let fraction: Double

    @Environment(\.theme) private var theme

    var body: some View {
        GeometryReader { geometry in
            Capsule()
                .fill(theme.accent)
                .frame(width: geometry.size.width * fraction)
        }
        .frame(height: 3)
        .background(Capsule().fill(theme.border))
        .accessibilityHidden(true)
    }
}

private struct KeyCap: View {
    let text: String

    @Environment(\.theme) private var theme

    var body: some View {
        Text(text)
            .font(theme.monoSmall)
            .foregroundStyle(theme.text2)
            .padding(theme.spacing.badge)
            .overlay(RoundedRectangle(cornerRadius: theme.radius.s).strokeBorder(theme.borderStrong))
    }
}

private struct NeedLine: View {
    let row: NeedsRow
    let open: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: open) {
            HStack(spacing: theme.spacing.m) {
                Text("Needs you")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.warningInk)
                    .fixedSize()
                Text(row.title)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.tail)
                if let detail = row.detail, !detail.isEmpty {
                    Text("· \(detail)")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                Spacer(minLength: 0)
            }
            .padding(.horizontal, theme.spacing.l)
            .padding(.vertical, theme.spacing.m)
            .background(theme.toneBg(theme.warningInk), in: RoundedRectangle(cornerRadius: theme.radius.m))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.toneBorder(theme.warningInk)))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help("Open in the main pane; voice stays here")
    }
}

private struct FirstRunCard: View {
    let dismiss: () -> Void
    let openSettings: () -> Void

    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            Text(app.voiceSettings.privacy)
                .font(theme.ui)
                .foregroundStyle(theme.foreground)
                .fixedSize(horizontal: false, vertical: true)
            HStack(spacing: theme.spacing.m) {
                CardButton(label: "Got it", tone: .primary, action: dismiss)
                CardButton(label: "Settings › Voice", tone: .ghost, action: openSettings)
            }
        }
        .padding(theme.spacing.l)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(theme.surface2, in: RoundedRectangle(cornerRadius: theme.radius.m))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.border))
        .testNode("voice.first-run", role: "card", label: app.voiceSettings.privacy)
    }
}
