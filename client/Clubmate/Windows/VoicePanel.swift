import AppKit
import SwiftUI

import ClubmateKit

struct VoicePanel: View {
    static let hideAfter = Duration.seconds(4)
    static let minWidth: CGFloat = 420
    static let privacySettings = URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone")!

    let voice: VoiceController
    var inColumn = false
    let openSession: (String) -> Void

    static func showsConversation(_ conversation: VoiceConversation, error: String?) -> Bool {
        let quiet = conversation.muted ? ![.speaking, .sending].contains(conversation.phase) : [.waiting, .asleep].contains(conversation.phase) && !(conversation.phase == .waiting && conversation.working)
        return !quiet || conversation.confirmsCancel
            || !(conversation.error ?? "").isEmpty || !(error ?? "").isEmpty
    }

    static func width(row: CGFloat) -> CGFloat {
        min(max(minWidth, row * 0.6), max(row - 32, 0))
    }

    @Environment(\.theme) private var theme
    @State private var keyFocus = false

    var body: some View {
        if voice.ownsConversation, let conversation = voice.conversation, !voice.visible {
            if !inColumn, Self.showsConversation(conversation, error: voice.error) {
                ConversationPanel(voice: voice, conversation: conversation, openSession: openSession)
            }
        } else if voice.visible, let phase = voice.phase {
            VStack(alignment: .leading, spacing: theme.spacing.m) {
                header(phase)
                heard(phase)
                if phase == .sending {
                    SendCountdown(voice: voice)
                }
                if let plan = voice.state?.plan, !plan.isEmpty {
                    Text(plan)
                        .foregroundStyle(theme.text2)
                        .lineLimit(3)
                        .help(plan)
                }
                if phase == .confirm, let confirm = voice.state?.confirm {
                    confirmation(confirm)
                }
                if phase == .done, let result = voice.state?.result, !result.isEmpty {
                    Text("✓ \(result)")
                        .foregroundStyle(theme.successInk)
                        .lineLimit(2)
                        .help(result)
                }
                if phase == .error, let error = voice.error {
                    failure(error)
                }
            }
            .font(theme.ui)
            .padding(theme.spacing.xl)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(theme.surface3)
            .clipShape(RoundedRectangle(cornerRadius: theme.radius.xl))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.xl).stroke(theme.borderStrong, lineWidth: 1))
            .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
            .background(ConfirmKeys(active: voice.acceptsConfirmKeys || voice.acceptsCancelKey, focused: $keyFocus) { approve, time in voice.confirmKey(approve, at: time) })
            .task(id: phase) {
                guard phase == .done || phase == .cancelled else { return }
                try? await Task.sleep(for: Self.hideAfter)
                if voice.phase == phase { voice.dismiss() }
            }
        }
    }

    private func header(_ phase: VoiceState.Phase) -> some View {
        HStack(spacing: theme.spacing.m) {
            Image(systemName: voice.active ? "mic.fill" : "mic")
                .foregroundStyle(voice.active ? theme.accentInk : theme.muted)
            Text("\(voice.title) · \(voice.status)")
                .foregroundStyle(theme.muted)
                .lineLimit(1)
            if let hint = voice.sendHint {
                LevelMeter(levels: voice.levels)
                Text(hint)
                    .foregroundStyle(theme.muted)
                    .lineLimit(1)
            }
            Spacer(minLength: theme.spacing.m)
            if voice.acceptsCancelKey {
                Text("Esc to cancel")
                    .foregroundStyle(theme.muted)
                    .lineLimit(1)
            }
            if let session = voice.state?.session, !voice.active {
                Button("Open Voice session") { openSession(session) }
                    .buttonStyle(.plain)
                    .foregroundStyle(theme.accentInk)
                    .lineLimit(1)
                    .help("Show the Voice session's transcript in Agents")
            }
            Button {
                voice.close()
            } label: {
                Image(systemName: "xmark")
                    .foregroundStyle(theme.muted)
                    .frame(width: 16, height: 16)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(voice.closeCancels ? "Cancel" : "Close")
        }
        .font(theme.uiSmall)
    }

    @ViewBuilder
    private func heard(_ phase: VoiceState.Phase) -> some View {
        let text = voice.heard
        if text.isEmpty {
            if voice.active {
                Text(phase == .loading ? "Keep talking, nothing is lost" : voice.micOpening ? "Wait for the microphone…" : "Speak…")
                    .foregroundStyle(theme.faint)
            }
        } else {
            Text(text)
                .foregroundStyle(theme.foreground)
                .lineLimit(4)
                .truncationMode(.head)
                .help(text)
        }
    }

    private func confirmation(_ confirm: VoiceState.Confirm) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            Text(confirm.title)
                .font(theme.strong)
                .foregroundStyle(theme.foreground)
                .lineLimit(2)
                .help(confirm.title)
            ScrollView(.vertical) {
                Text(confirm.line)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.text2)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, theme.spacing.l)
                    .padding(.vertical, theme.spacing.s)
            }
            .frame(maxHeight: theme.rowHeight * 6)
            .fixedSize(horizontal: false, vertical: true)
            .clipped()
            .help(confirm.line)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(theme.background))
                .overlay(RoundedRectangle(cornerRadius: theme.radius.m).stroke(theme.border, lineWidth: 1))
            HStack(spacing: theme.spacing.m) {
                CardButton(label: "Yes", shortcut: "↩", tone: .primary, disabled: !voice.acceptsConfirmKeys) { voice.confirmKey(true, at: ProcessInfo.processInfo.systemUptime) }
                    .overlay {
                        if keyFocus {
                            RoundedRectangle(cornerRadius: theme.radius.m + 2)
                                .stroke(theme.accent, lineWidth: theme.focusRing)
                                .padding(-3)
                        }
                    }
                CardButton(label: "No", shortcut: "esc", disabled: !voice.acceptsConfirmKeys) { voice.confirm(false) }
            }
        }
    }

    private func failure(_ error: String) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            Text(error)
                .foregroundStyle(theme.dangerInk)
                .lineLimit(3)
                .textSelection(.enabled)
                .help(error)
            if voice.micDenied {
                CardButton(label: "Open Privacy Settings") { NSWorkspace.shared.open(Self.privacySettings) }
            }
        }
    }
}

private struct ConversationPanel: View {
    let voice: VoiceController
    let conversation: VoiceConversation
    let openSession: (String) -> Void

    @Environment(\.theme) private var theme

    private var title: String {
        conversation.title.flatMap { $0.isEmpty ? nil : $0 } ?? "the agent"
    }

    private var listening: Bool {
        voice.conversationListening
    }

    private var hint: String? {
        switch conversation.phase {
        case .speaking: conversation.barge ? "⌥Space or Esc to skip" : "⌥Space to interrupt"
        case .waiting, .asleep: "⌥Space to talk"
        default: nil
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            header
            content
            if conversation.confirmsCancel {
                Text("Stop the agent? Say «да» / yes")
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
            }
            ForEach(errors, id: \.self) { error in
                Text(error)
                    .foregroundStyle(theme.dangerInk)
                    .lineLimit(2)
                    .textSelection(.enabled)
                    .help(error)
            }
        }
        .font(theme.ui)
        .padding(theme.spacing.xl)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(theme.surface3)
        .clipShape(RoundedRectangle(cornerRadius: theme.radius.xl))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.xl).stroke(theme.borderStrong, lineWidth: 1))
        .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
        .accessibilityIdentifier("voice.conversation")
    }

    private var errors: [String] {
        Array(Set([conversation.error, voice.error].compactMap { $0 }.filter { !$0.isEmpty })).sorted()
    }

    private var header: some View {
        HStack(spacing: theme.spacing.m) {
            Image(systemName: listening ? "mic.fill" : "waveform")
                .foregroundStyle(theme.accentInk)
            Text("Voice mode ·")
                .foregroundStyle(theme.muted)
                .lineLimit(1)
                .fixedSize()
            Button {
                if let session = conversation.session { openSession(session) }
            } label: {
                Text(title)
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }
            .buttonStyle(.plain)
            .layoutPriority(1)
            .help("Show \(title) in Agents")
            if listening {
                LevelMeter(levels: voice.levels)
            }
            Spacer(minLength: theme.spacing.m)
            if let hint {
                Text(hint)
                    .foregroundStyle(theme.muted)
                    .lineLimit(1)
                    .fixedSize()
            }
            VoiceMuteButton(voice: voice)
            VoiceQuietButton(voice: voice)
            Button {
                Task { _ = await voice.setConversation(session: nil, on: false) }
            } label: {
                Image(systemName: "xmark")
                    .foregroundStyle(theme.muted)
                    .frame(width: 16, height: 16)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help("Turn voice mode off (⌥⇧Space)")
            .accessibilityLabel("Turn voice mode off")
        }
        .font(theme.uiSmall)
    }

    @ViewBuilder
    private var content: some View {
        switch conversation.phase {
        case .loading:
            Text("Loading the voice…")
                .foregroundStyle(theme.muted)
        case .speaking:
            if let text = conversation.speech?.text, !text.isEmpty {
                Text(text)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(5)
                    .help(text)
            } else {
                Text("Speaking…")
                    .foregroundStyle(theme.muted)
            }
        case .listening:
            heard(voice.partial.isEmpty ? voice.heard : voice.partial, empty: voice.active ? "Speak…" : "Opening the mic…")
            if voice.active { sendKeys }
        case .sending where conversation.undoWindow:
            heard(voice.heard, empty: "Sending…")
            UndoCountdown(voice: voice)
            if voice.active { sendKeys }
        case .sending:
            heard(voice.heard, empty: "Sending…")
        case .waiting where conversation.working:
            Text("Agent is working")
                .foregroundStyle(theme.muted)
                .lineLimit(1)
        case .waiting, .off, .asleep:
            Text("Waiting for \(title)")
                .foregroundStyle(theme.muted)
                .lineLimit(1)
                .truncationMode(.tail)
                .help("Waiting for \(title)")
        }
    }

    private var sendKeys: some View {
        Text("⌥Space sends now · Esc cancels")
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .lineLimit(1)
    }

    @ViewBuilder
    private func heard(_ text: String, empty: String) -> some View {
        if text.isEmpty {
            Text(empty)
                .foregroundStyle(theme.faint)
        } else {
            Text(text)
                .foregroundStyle(theme.foreground)
                .lineLimit(4)
                .truncationMode(.head)
                .help(text)
        }
    }
}

private struct SendCountdown: View {
    let voice: VoiceController

    @Environment(\.theme) private var theme

    var body: some View {
        TimelineView(.animation) { context in
            GeometryReader { geometry in
                Capsule()
                    .fill(theme.accent)
                    .frame(width: geometry.size.width * voice.sendRemaining(at: context.date))
            }
        }
        .frame(height: 3)
        .background(Capsule().fill(theme.border))
        .accessibilityHidden(true)
    }
}

private struct UndoCountdown: View {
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

private struct LevelMeter: View {
    let levels: [Double]

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .center, spacing: 2) {
            ForEach(Array(levels.enumerated()), id: \.offset) { _, level in
                Capsule()
                    .fill(theme.accent)
                    .frame(width: 2, height: 2 + 10 * level)
            }
        }
        .frame(height: 12)
        .animation(.easeOut(duration: 0.15), value: levels)
        .accessibilityHidden(true)
    }
}

private struct ConfirmKeys: NSViewRepresentable {
    let active: Bool
    @Binding var focused: Bool
    let answer: @MainActor (Bool, TimeInterval) -> Void

    func makeNSView(context: Context) -> ConfirmKeyView {
        ConfirmKeyView()
    }

    func updateNSView(_ view: ConfirmKeyView, context: Context) {
        view.answer = answer
        view.focusChanged = { value in Task { @MainActor in focused = value } }
        view.active = active
    }
}

final class ConfirmKeyView: NSView {
    static let returnKeys: Set<UInt16> = [36, 76]
    static let escapeKey: UInt16 = 53

    var answer: (@MainActor (Bool, TimeInterval) -> Void)?
    var focusChanged: (@MainActor (Bool) -> Void)?
    var active = false {
        didSet {
            guard active != oldValue else { return }
            active ? take() : giveBack()
        }
    }

    private weak var previous: NSResponder?

    override var acceptsFirstResponder: Bool { active }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        if active { take() }
    }

    override func mouseDown(with event: NSEvent) {
        guard active else { return super.mouseDown(with: event) }
        window?.makeFirstResponder(self)
    }

    override func becomeFirstResponder() -> Bool {
        focusChanged?(true)
        return true
    }

    override func resignFirstResponder() -> Bool {
        focusChanged?(false)
        return true
    }

    override func keyDown(with event: NSEvent) {
        let plain = event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty
        guard active, plain else { return super.keyDown(with: event) }
        if Self.returnKeys.contains(event.keyCode) {
            if !event.isARepeat { answer?(true, event.timestamp) }
        } else if event.keyCode == Self.escapeKey {
            answer?(false, event.timestamp)
        } else {
            super.keyDown(with: event)
        }
    }

    private func take() {
        guard let window, window.firstResponder !== self else { return }
        previous = window.firstResponder
        window.makeFirstResponder(self)
    }

    private func giveBack() {
        guard let window, window.firstResponder === self else { return }
        if let previous, (previous as? NSView)?.window === window {
            window.makeFirstResponder(previous)
        } else {
            window.makeFirstResponder(nil)
        }
        previous = nil
    }
}
