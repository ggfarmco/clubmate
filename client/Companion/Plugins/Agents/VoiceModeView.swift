import SwiftUI

import CompanionKit

struct VoiceModeView: View {
    let title: String
    let computer: String
    let request: PermissionRequest?
    var column = false
    let answer: (PermissionRequest, PermissionOption) -> Void
    let minimise: () -> Void

    @Environment(VoiceMode.self) private var mode

    private var screen: VoiceModeScreen {
        VoiceModeScreen(status: mode.status, conversation: mode.conversation, muted: mode.muted, partial: mode.partial, failure: mode.failure, firstRunSeen: mode.firstRunSeen)
    }

    var body: some View {
        VStack(spacing: 0) {
            header
            captions
            stage
            actions
            controls
        }
        .padding(.horizontal, 16)
        .padding(.bottom, 12)
        .frame(maxWidth: column ? 400 : .infinity, maxHeight: .infinity)
        .background(column ? AnyShapeStyle(.bar) : AnyShapeStyle(.background))
        .accessibilityIdentifier("voice.mode")
    }

    private var header: some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.headline)
                    .lineLimit(1)
                Text(computer)
                    .font(.caption)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
            }
            Spacer()
            if !column {
                Button("Minimise", systemImage: "chevron.down", action: minimise)
                    .labelStyle(.iconOnly)
                    .buttonStyle(.glass)
                    .buttonBorderShape(.circle)
                    .accessibilityIdentifier("voice.minimise")
            }
        }
        .frame(minHeight: 56)
    }

    private var captions: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 10) {
                ForEach(mode.log.suffix(6)) { line in
                    Text(line.text)
                        .font(line.side == .agent ? .body : .callout)
                        .foregroundStyle(line.side == .agent ? Color.primary : Color.captionInk)
                        .frame(maxWidth: .infinity, alignment: line.side == .agent ? .leading : .trailing)
                }
            }
            .padding(.vertical, 8)
        }
        .defaultScrollAnchor(.bottom)
        .frame(maxHeight: .infinity)
        .accessibilityIdentifier("voice.captions")
    }

    private var stage: some View {
        VStack(spacing: 12) {
            VoiceShapeView(face: screen.face, unit: 14) { date in
                guard let end = mode.conversation?.sendDate else { return 1 }
                return max(0, min(1, end.timeIntervalSince(date) / (mode.conversation?.undoSeconds ?? 1.5)))
            }
            Text(screen.word)
                .font(.title3.weight(.semibold))
                .accessibilityIdentifier("voice.word")
            Text(screen.line)
                .font(.callout)
                .foregroundStyle(Color.captionInk)
                .multilineTextAlignment(.center)
                .lineLimit(4)
                .frame(minHeight: 44, alignment: .top)
            if screen.face == .undo, let end = mode.conversation?.sendDate {
                TimelineView(.animation(minimumInterval: 0.1)) { context in
                    ProgressView(value: max(0, min(1, end.timeIntervalSince(context.date) / (mode.conversation?.undoSeconds ?? 1.5))))
                        .progressViewStyle(.linear)
                        .frame(maxWidth: 200)
                }
            }
            if screen.firstRunCard {
                Text(VoiceModeScreen.firstRunWords)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .padding(12)
                    .glassEffect(.regular, in: .rect(cornerRadius: 16))
                    .accessibilityIdentifier("voice.firstRun")
            }
        }
        .padding(.vertical, 12)
    }

    @ViewBuilder
    private var actions: some View {
        VStack(spacing: 8) {
            if let request {
                VStack(spacing: 8) {
                    Text(request.toolCall.title)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(2)
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 8) { optionButtons(request) }
                        VStack(spacing: 8) { optionButtons(request) }
                    }
                }
                .accessibilityIdentifier("voice.request")
            }
            if let action = screen.action {
                if request == nil {
                    Button(action == .unmute ? "Unmute" : "Wake") { mode.wake() }
                        .buttonStyle(.glassProminent)
                        .accessibilityIdentifier("voice.wake")
                } else {
                    Button(action == .unmute ? "Unmute" : "Wake") { mode.wake() }
                        .buttonStyle(.glass)
                        .accessibilityIdentifier("voice.wake")
                }
            } else if mode.status == .linkLost {
                Button("Continue") { mode.continueAfterLoss() }
                    .buttonStyle(.glassProminent)
                    .accessibilityIdentifier("voice.continue")
            }
        }
        .padding(.bottom, 12)
    }

    @ViewBuilder
    private func optionButtons(_ request: PermissionRequest) -> some View {
        let ordered = PermissionOption.ordered(request.options)
        let once = ordered.filter { $0.kind == .allowOnce || $0.kind == .rejectOnce }
        ForEach(once.count == 2 ? once : ordered) { option in
            if option.kind == .allowOnce {
                Button(option.name) { answer(request, option) }
                    .buttonStyle(.glassProminent)
            } else {
                Button(option.name) { answer(request, option) }
                    .buttonStyle(.glass)
            }
        }
    }

    private var controls: some View {
        HStack(spacing: 12) {
            Button {
                mode.setMuted(!mode.muted)
            } label: {
                Label(mode.muted ? "Unmute" : "Mute", systemImage: mode.muted ? "mic.slash.fill" : "mic.fill")
                    .frame(maxWidth: .infinity, minHeight: 44)
            }
            .buttonStyle(.glass)
            .accessibilityIdentifier("voice.mute")
            if mode.quietAvailable {
                Button {
                    mode.setQuiet(!mode.quiet)
                } label: {
                    Label(mode.quiet ? "Speak" : "Text only", systemImage: mode.quiet ? "speaker.wave.2.fill" : "speaker.slash.fill")
                        .frame(maxWidth: .infinity, minHeight: 44)
                }
                .buttonStyle(.glass)
                .accessibilityIdentifier("voice.quiet")
            }
            Button(role: .destructive) {
                Task { await mode.stop() }
            } label: {
                Label("End", systemImage: "phone.down.fill")
                    .frame(maxWidth: .infinity, minHeight: 44)
            }
            .buttonStyle(.glassProminent)
            .tint(Color.dangerInk)
            .accessibilityIdentifier("voice.end")
        }
    }
}

struct VoiceModeEntry: View {
    let session: String

    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @Environment(VoiceMode.self) private var mode

    var body: some View {
        if let target = navigation.voiceTarget(model), !mode.running, model.connection(target.computer)?.voiceModeAvailable == true {
            Button {
                navigation.voiceCall = true
                Task { await mode.start(computer: target.computer, workspace: target.workspace, session: session) }
            } label: {
                Image(systemName: "waveform")
                    .font(.body.weight(.semibold))
                    .frame(width: VoiceButton.inComposer, height: VoiceButton.inComposer)
                    .glassEffect(.regular.interactive(), in: .circle)
                    .contentShape(.circle)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Start voice mode")
            .accessibilityIdentifier("voice.mode.start")
        }
    }
}
