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
        conversation.title.flatMap { $0.isEmpty ? nil : $0 } ?? "агент"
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
            Text("Голос")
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
            .help("Выключить голос (⌥⇧Space)")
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
                Text("Claude · вслух")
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
            keys(face)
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
        if conversation.confirmsCancel {
            line("Остановить агента? Скажите «да» / yes", ink: theme.text2)
        } else {
            switch face {
            case .off: line("Голос выключен", ink: theme.muted)
            case .loading: line("Запускаю модели речи", ink: theme.muted)
            case .asleep: line(conversation.asleepWhy == "call" ? "Другое приложение слушает · микрофон закрыт" : "2 мин без речи · микрофон закрыт", ink: theme.muted)
            case .listening: line("Говорите", ink: theme.text2)
            case .hearing:
                line("Слышу вас", ink: theme.text2)
                line(voice.partial.isEmpty ? voice.heard : voice.partial, ink: theme.foreground, lines: 4)
            case .undo: UndoLine(voice: voice)
            case .sending:
                line("Отправляю в сессию", ink: theme.text2)
                if !voice.heard.isEmpty { line(voice.heard, ink: theme.foreground, lines: 3) }
            case .working: line(voice.log.last { $0.side == .claude }?.text ?? "Агент работает", ink: theme.text2, lines: 3)
            case .speaking: line(conversation.barge ? "Перебейте голосом" : "Читаю вслух", ink: theme.text2)
            case .interrupted: line("Речь на паузе · решаю", ink: theme.text2)
            case .paused: line("Clubmate не активен · микрофон закрыт", ink: theme.muted)
            case .error: line(conversation.error ?? voice.failure ?? "Что-то пошло не так", ink: theme.dangerInk, lines: 3)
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
        if confirming { return [KeyHint(key: nil, text: "«да» остановит, молчание отменит")] }
        switch face {
        case .asleep: return [KeyHint(key: "⌥Space", text: "разбудить"), KeyHint(key: nil, text: "или микрофон в строке состояния")]
        case .listening: return [KeyHint(key: "⌥⇧Space", text: "выключить голос")]
        case .hearing: return [KeyHint(key: "⌥Space", text: "отправить сразу"), KeyHint(key: "Esc", text: "сбросить")]
        case .undo: return [KeyHint(key: "⌥Space", text: "сразу"), KeyHint(key: "Esc", text: "убрать"), KeyHint(key: nil, text: "говорите — допишу")]
        case .working: return [KeyHint(key: nil, text: "Говорите — добавлю к задаче"), KeyHint(key: nil, text: "«стоп»"), KeyHint(key: nil, text: "«останови агента»")]
        case .speaking: return barge ? [KeyHint(key: "⌥Space", text: "стоп")] : [KeyHint(key: "⌥Space", text: "перебить"), KeyHint(key: nil, text: "голосом — в наушниках")]
        case .paused: return [KeyHint(key: nil, text: "Вернитесь в Clubmate — продолжу")]
        case .interrupted: return [KeyHint(key: nil, text: "Кашель или «ага» — продолжу")]
        case .off, .loading, .sending, .error: return []
        }
    }
}

private struct UndoLine: View {
    let voice: VoiceController

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            TimelineView(.animation(minimumInterval: 0.1)) { context in
                let left = voice.undoRemaining(at: context.date) * VoiceController.undoGrace
                Text("Отправлю через \(String(format: "%.1f", left).replacingOccurrences(of: ".", with: ",")) с")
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
                Text("Ждёт вас")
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
        .help("Открыть в основной панели; голос остаётся здесь")
    }
}

private struct FirstRunCard: View {
    let dismiss: () -> Void
    let openSettings: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            Text(VoiceFirstRun.words)
                .font(theme.ui)
                .foregroundStyle(theme.foreground)
                .fixedSize(horizontal: false, vertical: true)
            HStack(spacing: theme.spacing.m) {
                CardButton(label: "Понятно", tone: .primary, action: dismiss)
                CardButton(label: "Settings → Voice", tone: .ghost, action: openSettings)
            }
        }
        .padding(theme.spacing.l)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(theme.surface2, in: RoundedRectangle(cornerRadius: theme.radius.m))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(theme.border))
        .testNode("voice.first-run", role: "card", label: VoiceFirstRun.words)
    }
}
