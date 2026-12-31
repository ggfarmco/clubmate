import AppKit
import SwiftUI

import ClubmateKit

@MainActor
final class DictationBubble {
    enum Content {
        case voice(VoiceController)
        case note(String)
    }

    static let shared = DictationBubble()
    static let width: CGFloat = 320
    private static let gap: CGFloat = 12
    private static let follow = Duration.milliseconds(100)
    private static let noteFor = Duration.seconds(3)

    var settings: AppSettings?
    private var panel: BubblePanel?
    private var following: Task<Void, Never>?

    func show(_ content: Content, over window: NSWindow?, anchor: @escaping @MainActor () async -> NSRect?) {
        hide()
        guard let settings, let window else { return }
        let panel = BubblePanel()
        let host = NSHostingView(rootView: DictationBubbleView(content: content).modifier(SettingsTheme(settings: settings)))
        panel.contentView = host
        self.panel = panel
        let end = ContinuousClock.now + Self.noteFor
        following = Task { [weak self] in
            var over = window
            var last: NSRect?
            var early = true
            while !Task.isCancelled {
                let shown = switch content {
                case .voice(let voice): voice.visible && voice.dictating || voice.inserting || voice.notInserted != nil
                case .note: ContinuousClock.now < end
                }
                guard shown else { break }
                if !over.isVisible, !over.isMiniaturized, !NSApp.isHidden, let next = NSApp.keyWindow { over = next }
                last = await anchor() ?? last
                guard !Task.isCancelled else { return }
                if last != nil || !early {
                    panel.place(BubblePanel.frame(host.fittingSize, by: last ?? over.frame, in: over.root.frame, gap: Self.gap), over: over)
                }
                early = false
                try? await Task.sleep(for: Self.follow)
            }
            guard !Task.isCancelled else { return }
            self?.hide()
        }
    }

    private func hide() {
        following?.cancel()
        following = nil
        panel?.close()
        panel = nil
    }
}

private extension NSWindow {
    var root: NSWindow { (sheetParent ?? parent)?.root ?? self }
}

/// A panel beside a text field that never takes the keyboard from it.
final class BubblePanel: NSPanel {
    private static let edge: CGFloat = 8

    /// Over the field, else under it, inside `bounds`.
    static func frame(_ size: NSSize, by field: NSRect, in bounds: NSRect, gap: CGFloat) -> NSRect {
        let above = field.maxY + gap, below = field.minY - gap - size.height
        let top = bounds.maxY - edge - size.height
        let y = above <= top ? above : below >= bounds.minY + edge ? below : top
        let x = max(min(field.minX, bounds.maxX - edge - size.width), bounds.minX + edge)
        return NSRect(origin: NSPoint(x: x, y: max(y, bounds.minY + edge)), size: size)
    }

    init() {
        super.init(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
        isReleasedWhenClosed = false
        isOpaque = false
        backgroundColor = .clear
        hasShadow = true
        hidesOnDeactivate = false
        animationBehavior = .none
    }

    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }

    func place(_ frame: NSRect, over window: NSWindow) {
        if self.frame != frame { setFrame(frame, display: true) }
        guard parent !== window else { return }
        parent?.removeChildWindow(self)
        window.addChildWindow(self, ordered: .above)
    }

    override func close() {
        parent?.removeChildWindow(self)
        super.close()
    }
}

private struct DictationBubbleView: View {
    let content: DictationBubble.Content

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.s) {
            switch content {
            case .note(let text): warning(text)
            case .voice(let voice): VoiceLines(voice: voice, warning: warning)
            }
        }
        .font(theme.ui)
        .foregroundStyle(theme.text2)
        .padding(.horizontal, theme.spacing.l)
        .padding(.vertical, theme.spacing.m)
        .frame(width: DictationBubble.width, alignment: .leading)
        .background(theme.surface3)
        .clipShape(RoundedRectangle(cornerRadius: theme.radius.xl))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.xl).strokeBorder(theme.borderStrong, lineWidth: 1))
        .fixedSize()
        .testNode("dictation", role: "panel")
    }

    private func warning(_ text: String) -> AnyView {
        AnyView(HStack(spacing: theme.spacing.m) {
            Image(systemName: "exclamationmark.circle").foregroundStyle(theme.warningInk)
            Text(text)
                .lineLimit(3)
                .help(text)
                .testNode("dictation.note", role: "text", label: text)
        })
    }
}

private struct VoiceLines: View {
    let voice: VoiceController
    let warning: (String) -> AnyView

    @Environment(\.theme) private var theme

    private var failed: String? {
        guard voice.phase == .error else { return nil }
        return voice.micDenied ? "Clubmate cannot use the microphone" : voice.error ?? voice.status
    }

    var body: some View {
        if !voice.dictationRuns, let text = voice.notInserted {
            closable("Not inserted: focus moved", close: voice.dropNotInserted)
            words(text)
            CardButton(label: "Copy", icon: "doc.on.doc") {
                Clipboard.copy(text)
                voice.dropNotInserted()
            }
            .fixedSize()
            .testNode("dictation.copy", role: "button", label: "Copy")
        } else if let failed {
            closable(failed, close: voice.dismiss)
            if voice.micDenied {
                CardButton(label: "Open Privacy Settings") { NSWorkspace.shared.open(VoicePanel.privacySettings) }
                    .fixedSize()
            }
            Color.clear.frame(height: 0).task {
                guard !voice.micDenied else { return }
                try? await Task.sleep(for: VoicePanel.hideAfter)
                if !Task.isCancelled { voice.dismiss() }
            }
        } else {
            progress
            if voice.heard.isEmpty { words(voice.speakHint, ink: theme.muted) } else { words(voice.heard) }
        }
    }

    private var progress: some View {
        HStack(spacing: theme.spacing.m) {
            if let hint = voice.sendHint {
                LevelMeter(levels: voice.levels)
                line(hint)
            } else {
                ProgressView().controlSize(.mini)
                line(VoiceController.cleaningUp)
            }
            Spacer(minLength: theme.spacing.m)
            if voice.fieldHeld {
                Text(VoiceController.escHint)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .lineLimit(1)
            }
        }
    }

    private func line(_ text: String) -> some View {
        Text(text)
            .lineLimit(1)
            .testNode("dictation.state", role: "text", label: text)
    }

    private func words(_ text: String, ink: Color? = nil) -> some View {
        Text(text)
            .foregroundStyle(ink ?? theme.foreground)
            .lineLimit(3)
            .truncationMode(.head)
            .frame(maxWidth: .infinity, alignment: .leading)
            .testNode("dictation.words", role: "text", label: text)
    }

    private func closable(_ text: String, close: @escaping () -> Void) -> some View {
        HStack(spacing: theme.spacing.m) {
            warning(text)
            Spacer(minLength: theme.spacing.m)
            Button(action: close) {
                Image(systemName: "xmark")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .frame(width: 16, height: 16)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help("Close")
            .accessibilityLabel("Close")
            .testNode("dictation.close", role: "button", label: "Close")
        }
    }
}
