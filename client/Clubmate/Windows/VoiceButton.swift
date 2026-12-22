import AppKit
import SwiftUI

import ClubmateKit

private struct VoiceControllerKey: EnvironmentKey {
    static let defaultValue: VoiceController? = nil
}

extension EnvironmentValues {
    var voice: VoiceController? {
        get { self[VoiceControllerKey.self] }
        set { self[VoiceControllerKey.self] = newValue }
    }
}

struct VoiceButton: View {
    let voice: VoiceController

    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.s) {
            Button {} label: {
                HStack(spacing: theme.spacing.s) {
                    icon
                    if voice.conversing {
                        Text(modeTitle)
                            .font(theme.uiSmall)
                            .foregroundStyle(voice.asleep || voice.muted ? theme.muted : theme.accentInk)
                            .lineLimit(1)
                            .truncationMode(.tail)
                            .frame(maxWidth: 160, alignment: .leading)
                    }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(VoicePressStyle(
                press: {
                    if voice.muted, !voice.active { return voice.setMuted(false) }
                    voice.press(at: ProcessInfo.processInfo.systemUptime)
                },
                release: { voice.release(at: ProcessInfo.processInfo.systemUptime) }
            ))
            .help(help)
            .accessibilityLabel(voice.active ? (voice.dictating ? "Stop dictating" : "Stop listening") : voice.muted ? "Voice mode muted: \(modeTitle)" : voice.asleep ? "Voice mode asleep: \(modeTitle)" : voice.conversing ? "Voice mode: \(modeTitle)" : "Talk to Clubmate")
            if voice.conversing {
                Button {
                    Task { _ = await voice.setConversation(session: nil, on: false) }
                } label: {
                    Image(systemName: "xmark")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .frame(width: 14, height: 14)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help("Turn voice mode off (⌥⇧Space)")
                .accessibilityLabel("Turn voice mode off")
                .testNode("statusbar.voice-mode-off", role: "button", label: "Turn voice mode off")
            }
        }
    }

    private var modeTitle: String {
        voice.conversation?.title.flatMap { $0.isEmpty ? nil : $0 } ?? "Voice mode"
    }

    private var help: String {
        if voice.active { return voice.dictating ? "Stop dictating (⌥Space)" : "Stop listening (⌥Space)" }
        if voice.quiet { return "Voice mode for \(modeTitle) is text only: answers stay in the chat and are not read aloud. ⌥⇧Q turns the speech back on; × or ⌥⇧Space turns voice mode off" }
        if voice.muted { return "Voice mode for \(modeTitle) is muted. Click or ⌘D to open the microphone; × or ⌥⇧Space turns it off" }
        if voice.asleep {
            let why = voice.conversation?.asleepWhy == "call" ? "another app uses the microphone" : "the mic closed after 2 min with no speech"
            return "Voice mode for \(modeTitle) is asleep: \(why). Click or ⌥Space to wake it; × or ⌥⇧Space turns it off"
        }
        if voice.conversing { return "Voice mode is on for \(modeTitle): click or ⌥Space to skip the speech, open the mic or send; × or ⌥⇧Space turns it off\n\(app.voiceSettings.privacy)" }
        return "Talk to Clubmate: click, or hold ⌥Space; in a message field it dictates; ⌥⇧Space turns voice mode on for the agent session in view"
    }

    @ViewBuilder
    private var icon: some View {
        if voice.conversing, !voice.active || voice.inConversation {
            VoiceShape(face: voice.face, unit: 3, levels: voice.levels) { voice.undoRemaining(at: $0) }
                .fixedSize()
                .frame(minWidth: 24)
        } else {
            Image(systemName: voice.active ? "mic.fill" : "mic")
                .font(theme.uiSmall)
                .foregroundStyle(voice.active ? theme.accentInk : theme.muted)
                .frame(width: 16, height: 16)
                .background {
                    if voice.active {
                        Circle()
                            .stroke(theme.accent, lineWidth: 1.5)
                            .opacity(0.3 + 0.7 * voice.level)
                            .scaleEffect(1 + 0.3 * voice.level)
                            .animation(.easeOut(duration: 0.2), value: voice.level)
                    }
                }
        }
    }
}

struct VoicePressStyle: ButtonStyle {
    let press: () -> Void
    let release: () -> Void

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .onChange(of: configuration.isPressed) { _, pressed in
                pressed ? press() : release()
            }
    }
}

@MainActor
final class VoiceHotkeys {
    static let spaceKeyCode: UInt16 = 49
    static let escapeKeyCode: UInt16 = 53
    static let muteKeyCode: UInt16 = 46
    static let meetMuteKeyCode: UInt16 = 2
    static let quietKeyCode: UInt16 = 12

    private let target: @MainActor () -> VoiceController?
    private let conversation: @MainActor () -> VoiceController?
    private let toggle: @MainActor () -> Bool
    private var monitor: Any?
    private var held: VoiceController?
    private var toggleHeld = false

    init(
        target: @escaping @MainActor () -> VoiceController?,
        conversation: @escaping @MainActor () -> VoiceController? = { nil },
        toggle: @escaping @MainActor () -> Bool = { false }
    ) {
        self.target = target
        self.conversation = conversation
        self.toggle = toggle
    }

    func install() {
        guard monitor == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .keyUp]) { [weak self] event in
            MainActor.assumeIsolated { self?.handle(event) == true } ? nil : event
        }
        if TestMode.current { TestHarness.shared.voiceKeys = { [weak self] in self?.handle($0) == true } }
    }

    func handle(_ event: NSEvent) -> Bool {
        let modifiers = event.modifierFlags.intersection([.command, .control, .option, .shift])
        if event.keyCode == Self.escapeKeyCode {
            guard event.type == .keyDown, modifiers.isEmpty, let voice = conversation() else { return false }
            return voice.escape()
        }
        if (event.keyCode == Self.muteKeyCode && modifiers == [.option, .shift]) || (event.keyCode == Self.meetMuteKeyCode && modifiers == .command) {
            guard event.type == .keyDown, let voice = conversation() else { return false }
            return event.isARepeat || voice.toggleMute()
        }
        if event.keyCode == Self.quietKeyCode {
            guard event.type == .keyDown, modifiers == [.option, .shift], let voice = conversation() else { return false }
            return event.isARepeat || voice.toggleQuiet()
        }
        guard event.keyCode == Self.spaceKeyCode else { return false }
        if event.type == .keyUp {
            if toggleHeld {
                toggleHeld = false
                return true
            }
            guard let voice = held else { return false }
            held = nil
            voice.release(at: event.timestamp)
            return true
        }
        if held != nil || toggleHeld { return true }
        guard event.type == .keyDown, !event.isARepeat else { return false }
        if modifiers == [.option, .shift] {
            guard toggle() else { return false }
            toggleHeld = true
            return true
        }
        guard modifiers == .option, let voice = target() else { return false }
        held = voice
        voice.press(at: event.timestamp)
        return true
    }
}
