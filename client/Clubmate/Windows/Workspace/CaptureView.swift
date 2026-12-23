import AppKit
import SwiftUI

import ClubmateKit

extension View {
    func captureField(_ session: WorkspaceSession) -> some View {
        overlay(alignment: .top) {
            if session.overlay == .capture {
                CaptureView(session: session)
                    .padding(.top, Theme.fallback.spacing.overlay)
                    .padding(.horizontal, Theme.fallback.spacing.xl)
            }
        }
    }
}

private struct PickerFrame: PreferenceKey {
    static let defaultValue: Anchor<CGRect>? = nil

    static func reduce(value: inout Anchor<CGRect>?, nextValue: () -> Anchor<CGRect>?) {
        value = value ?? nextValue()
    }
}

struct CaptureView: View {
    let session: WorkspaceSession

    @State private var height: CGFloat = 0
    @State private var menu: CGRect?
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private static let width: CGFloat = 640
    private static let maxLines: CGFloat = 8
    private static let lookEvery = Duration.seconds(5)
    private static let menuWidth: CGFloat = 220

    private var field: CaptureField { session.capture }
    private var model: CaptureModel { session.capture.model }

    var body: some View {
        panel
            .overlayPreferenceValue(PickerFrame.self) { anchor in
                GeometryReader { proxy in
                    if let anchor, let at = field.boardsAt {
                        let frame = menuFrame(proxy[anchor], in: proxy.size)
                        boardMenu(at)
                            .frame(width: frame.width, height: frame.height)
                            .offset(x: frame.minX, y: frame.minY)
                            .onAppear { menu = frame }
                            .onDisappear { menu = nil }
                    }
                }
            }
            .frame(maxWidth: Self.width)
            .onClickOutside(or: menu) { session.close(.capture) }
            .task {
                while !Task.isCancelled {
                    await model.refresh()
                    try? await Task.sleep(for: Self.lookEvery)
                }
            }
            .onChange(of: said != nil, initial: true) { _, talking in model.occupied = talking }
            .onDisappear { model.occupied = false }
            .testNode("capture", role: "panel")
            .environment(\.sduiParent, "capture")
    }

    private var panel: some View {
        VStack(spacing: 0) {
            input
            theme.border.frame(height: 1)
            if let trouble = model.draft.trouble {
                troubleLine(trouble)
                theme.border.frame(height: 1)
            }
            VStack(spacing: 0) {
                ForEach(model.rows) { row($0) }
            }
            .padding(.vertical, theme.spacing.s)
            if !model.lines.isEmpty {
                theme.border.frame(height: 1)
                sentLines
            }
            if said != nil {
                theme.border.frame(height: 1)
                sayingLine
            } else if let failure {
                theme.border.frame(height: 1)
                note(failure).testNode("capture.voice-error", role: "text", label: failure)
            }
        }
        .modifier(PickerChrome())
    }

    private var lineHeight: CGFloat { ((theme.uiSize + 1) * 20 / 13).rounded() }

    private var voice: VoiceController? {
        app.voiceSettings.isOn ? session.voice : nil
    }

    private var said: String? {
        guard let voice, voice.target == CaptureField.id else { return nil }
        if voice.active { return voice.heard }
        switch voice.phase {
        case .loading, .listening, .sending, .thinking: return voice.heard
        default: return nil
        }
    }

    private var failure: String? {
        guard let voice, voice.target == CaptureField.id, voice.visible, voice.phase == .error else { return nil }
        return voice.error
    }

    private var input: some View {
        HStack(alignment: .top, spacing: theme.spacing.l) {
            ZStack(alignment: .topLeading) {
                CaptureTextArea(field: field, lineHeight: lineHeight, key: key) { height = $0 }
                    .frame(height: min(max(height, lineHeight), lineHeight * Self.maxLines))
                    .opacity(said == nil ? 1 : 0)
                if let said {
                    spoken(said)
                } else if model.text.isEmpty {
                    Text("Write or dictate a thought")
                        .foregroundStyle(theme.muted)
                        .frame(height: lineHeight)
                        .allowsHitTesting(false)
                }
            }
            .font(theme.entry)
            .frame(maxWidth: .infinity, alignment: .topLeading)
            .testNode("capture.text", role: "editor", label: model.text)
            if voice != nil { microphone }
        }
        .padding(.horizontal, theme.gutter * 1.5)
        .padding(.vertical, theme.spacing.m)
    }

    private func spoken(_ said: String) -> some View {
        let text = model.text
        let at = text.index(text.startIndex, offsetBy: min(field.caret, text.count))
        let gap = at > text.startIndex && !text[text.index(before: at)].isWhitespace ? " " : ""
        let empty = said.isEmpty && text.isEmpty
        return Text("\(Text(text[..<at]))\(Text(gap + (empty ? "Speak…" : said)).foregroundStyle(empty ? theme.muted : theme.text2))\(Text("▏").foregroundStyle(theme.accentInk))\(Text(text[at...]))")
            .foregroundStyle(theme.foreground)
            .lineSpacing(theme.spacing.xs)
            .lineLimit(Int(Self.maxLines))
            .truncationMode(.head)
            .frame(maxWidth: .infinity, minHeight: lineHeight, alignment: .leading)
            .testNode("capture.said", role: "text", label: said)
    }

    @ViewBuilder private var microphone: some View {
        if let voice {
            HStack(spacing: theme.spacing.m) {
                if voice.active, said != nil {
                    LevelMeter(levels: voice.levels)
                } else if said == nil {
                    KeyCapLabel(label: "⌥Space")
                }
                Button {} label: {
                    Image(systemName: voice.active && said != nil ? "mic.fill" : "mic")
                        .foregroundStyle(voice.active && said != nil ? theme.accentInk : theme.muted)
                        .frame(width: 16, height: lineHeight)
                        .contentShape(Rectangle())
                }
                .buttonStyle(VoicePressStyle(
                    press: { voice.press(at: ProcessInfo.processInfo.systemUptime, into: CaptureField.id) },
                    release: { voice.release(at: ProcessInfo.processInfo.systemUptime) }
                ))
                .help(voice.active ? "Stop dictating (⌥Space)" : "Dictate: click, or hold ⌥Space")
                .accessibilityLabel(voice.active ? "Stop dictating" : "Dictate")
            }
            .frame(height: lineHeight)
            .fixedSize()
        }
    }

    private func troubleLine(_ trouble: CaptureTrouble) -> some View {
        HStack(spacing: theme.spacing.m) {
            alertText(trouble.text)
            Spacer(minLength: theme.spacing.m)
            if let open = trouble.open { link(open.label) { session.open(open) } }
        }
        .foot(theme)
        .testNode("capture.trouble", role: "text", label: trouble.text)
    }

    private func note(_ text: String) -> some View {
        HStack(spacing: theme.spacing.m) {
            alertText(text)
            Spacer(minLength: 0)
        }
        .foot(theme)
    }

    @ViewBuilder private func alertText(_ text: String) -> some View {
        Image(systemName: "exclamationmark.triangle")
            .foregroundStyle(theme.dangerInk)
        Text(text)
            .foregroundStyle(theme.dangerInk)
            .lineLimit(1)
            .truncationMode(.tail)
            .help(text)
    }

    private var sayingLine: some View {
        HStack(spacing: theme.spacing.m) {
            if voice?.active == true {
                Text(voice?.holding == true ? "Release to insert" : "⌥Space to insert")
                Spacer(minLength: theme.spacing.m)
                Text("Esc to cancel")
            } else {
                Text("Cleaning up")
                Spacer(minLength: 0)
            }
        }
        .foregroundStyle(theme.text2)
        .lineLimit(1)
        .foot(theme)
    }

    private func link(_ label: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(label)
                .underline()
                .lineLimit(1)
                .foregroundStyle(theme.foreground)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .font(theme.uiSmall)
        .fixedSize()
    }

    private var ready: Bool {
        model.ready && said == nil && field.cursor == nil
    }

    private func row(_ row: CaptureRow) -> some View {
        let selected = row.kind == model.kind
        let live = selected && ready
        let blocked = row.blocked == true
        return HStack(spacing: theme.spacing.m) {
            Image(systemName: row.icon)
                .foregroundStyle(live ? theme.text2 : theme.muted)
                .frame(width: 14)
            Text(row.label)
                .foregroundStyle(blocked ? theme.muted : theme.foreground)
                .layoutPriority(1)
            Spacer(minLength: theme.gutter)
            words(row, live: live)
                .font(theme.uiSmall)
                .foregroundStyle(live ? theme.text2 : theme.muted)
            keyCap(row.kind, live: live)
                .frame(width: 28, alignment: .trailing)
        }
        .captureRow(theme, live: live, idle: selected && !live)
        .contentShape(Rectangle())
        .onTapGesture { field.pick(row.kind) }
        .testRow(row.kind.rawValue, label: [row.label, row.kind == .card ? model.board?.words ?? row.words ?? "" : row.words ?? ""].joined(separator: " · "), selected: selected, focused: live)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    @ViewBuilder private func words(_ row: CaptureRow, live: Bool) -> some View {
        if row.kind == .card, !field.boards.isEmpty, let board = model.board {
            HStack(spacing: theme.spacing.m) {
                Text(board.before)
                Button { field.toggleBoards() } label: {
                    HStack(spacing: theme.spacing.xs) {
                        Text(board.title).truncationMode(.tail).frame(maxWidth: theme.labelMaxWidth).fixedSize(horizontal: true, vertical: false)
                        Image(systemName: "chevron.down").imageScale(.small)
                    }
                    .foregroundStyle(theme.foreground)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help("Choose the board (⌥B)")
                .anchorPreference(key: PickerFrame.self, value: .bounds) { $0 }
                .testNode("capture.board", role: "button", label: board.title)
                KeyCapLabel(label: "⌥B")
                Text(board.after)
            }
            .lineLimit(1)
        } else if let words = row.kind == .card ? model.board?.words ?? row.words : row.words {
            Text(words)
                .lineLimit(1)
                .truncationMode(.label)
                .help(words)
        }
    }

    @ViewBuilder private func keyCap(_ kind: CaptureKind, live: Bool) -> some View {
        if live {
            Button { submit() } label: { KeyCapLabel(label: "↩") }
                .buttonStyle(.plain)
                .accessibilityLabel("Send")
                .testNode("capture.send", role: "button")
        } else if kind == (field.cursor == nil ? model.next : model.kind) {
            KeyCapLabel(label: "⇥")
        }
    }

    private var sentLines: some View {
        let lines = Array(model.lines.enumerated())
        let row = theme.rowHeight + 2
        return ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(spacing: 0) {
                    ForEach(lines, id: \.element.id) { index, line in sentLine(line, at: index).id(line.id) }
                }
            }
            .frame(height: row * CGFloat(min(lines.count, CaptureField.visibleLines)))
            .clipped()
            .onChange(of: field.cursor) { _, cursor in
                if let cursor, model.lines.indices.contains(cursor) { proxy.scrollTo(model.lines[cursor].id) }
            }
        }
        .padding(.vertical, theme.spacing.s)
    }

    private func sentLine(_ line: CaptureLine, at index: Int) -> some View {
        let live = field.cursor == index
        let words = Self.words(line)
        let trouble = if case .held(let held) = line { held.trouble != nil } else { false }
        return HStack(spacing: theme.spacing.m) {
            Image(systemName: Self.icon(line))
                .foregroundStyle(trouble ? theme.dangerInk : theme.muted)
                .frame(width: 14)
            Text("\(Text(words.number).foregroundStyle(theme.muted))\(Text(words.title))")
                .foregroundStyle(trouble || live || index == 0 ? theme.foreground : theme.text2)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(words.title)
            Spacer(minLength: theme.gutter)
            Text(words.state)
                .font(theme.uiSmall)
                .foregroundStyle(trouble ? theme.dangerInk : theme.muted)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(words.state)
                .layoutPriority(trouble ? 0 : 1)
            if let label = Self.action(line), live || index == 0 || label == Self.putBack {
                link(label) { act(line) }
            }
            if live { KeyCapLabel(label: "↩").frame(width: 28, alignment: .trailing) }
        }
        .captureRow(theme, live: live, idle: false)
        .contentShape(Rectangle())
        .onTapGesture { act(line) }
        .testRow("line.\(index)", label: words.number + words.title + " · " + words.state, selected: live)
    }

    private static let putBack = "Put back"

    private static func icon(_ line: CaptureLine) -> String {
        switch line {
        case .held(let held): held.trouble == nil ? "arrow.uturn.backward" : "exclamationmark.triangle"
        case .sending(let thought): thought.kind.icon
        case .sent(let sent): sent.kind.icon
        }
    }

    private static func words(_ line: CaptureLine) -> (number: String, title: String, state: String) {
        switch line {
        case .held(let held): ("", CaptureText.title(held.text), held.trouble?.short ?? "Set aside")
        case .sending(let thought): ("", thought.title, "Sending…")
        case .sent(let sent): (sent.number.map { "#\($0) " } ?? "", sent.title, sent.kind.thing)
        }
    }

    private static func action(_ line: CaptureLine) -> String? {
        switch line {
        case .held: putBack
        case .sending: nil
        case .sent(let sent): sent.open?.label
        }
    }

    private func act(_ line: CaptureLine) {
        switch line {
        case .held(let held):
            field.cursor = nil
            field.caret = held.text.count
            model.putBack(held.id)
        case .sending: break
        case .sent(let sent): if let open = sent.open { session.open(open) }
        }
    }

    private func submit() {
        guard ready else { return }
        model.submit()
    }

    private func key(_ event: NSEvent, _ view: CaptureTextView) -> Bool {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        if let at = field.boardsAt, flags.isEmpty {
            switch event.keyCode {
            case 125: field.stepBoards(1)
            case 126: field.stepBoards(-1)
            case 36, 76: field.chooseBoard(at)
            case 53: field.boardsAt = nil
            default:
                field.boardsAt = nil
                return false
            }
            return true
        }
        switch (event.keyCode, flags) {
        case (36, []), (76, []): enter()
        case (36, .shift), (76, .shift): view.insertNewlineIgnoringFieldEditor(nil)
        case (48, []): field.move(1)
        case (48, .shift): field.move(-1)
        case (11, .option):
            guard !field.boards.isEmpty else { return false }
            field.toggleBoards()
        case (125, []):
            guard field.cursor != nil || view.caretOnLastLine && !model.lines.isEmpty else { return false }
            field.step(1)
        case (126, []):
            guard field.cursor != nil else { return false }
            field.step(-1)
        case (53, []): escape()
        default: return false
        }
        return true
    }

    private func enter() {
        if let cursor = field.cursor {
            if model.lines.indices.contains(cursor) { act(model.lines[cursor]) }
        } else if said != nil {
            if voice?.active == true { voice?.finish() }
        } else {
            submit()
        }
    }

    private func escape() {
        if said != nil {
            voice?.cancel()
        } else {
            session.close(.capture)
        }
    }

    private var menuRow: CGFloat { theme.rowHeight + 4 }

    private func menuFrame(_ picker: CGRect, in size: CGSize) -> CGRect {
        let width = min(Self.menuWidth, size.width)
        let height = menuRow * CGFloat(min(field.boards.count, Int(Self.maxLines))) + theme.spacing.s * 2
        return CGRect(x: max(min(picker.minX - 28, size.width - width), 0), y: picker.maxY + theme.spacing.s, width: width, height: height)
    }

    private func boardMenu(_ at: Int) -> some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(spacing: 0) {
                    ForEach(Array(field.boards.enumerated()), id: \.element.id) { index, board in
                        HStack(spacing: theme.spacing.m) {
                            Image(systemName: "checkmark")
                                .imageScale(.small)
                                .opacity(board.id == model.board?.id ? 1 : 0)
                                .frame(width: 12)
                            Text(board.title)
                                .truncationMode(.tail)
                                .layoutPriority(1)
                            Spacer(minLength: theme.spacing.m)
                            Text(board.shortBefore)
                                .font(theme.uiSmall)
                                .foregroundStyle(theme.muted)
                        }
                        .font(theme.ui)
                        .foregroundStyle(theme.foreground)
                        .lineLimit(1)
                        .padding(.horizontal, theme.spacing.m)
                        .frame(height: menuRow)
                        .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(index == at ? theme.selected : .clear))
                        .contentShape(Rectangle())
                        .onTapGesture { field.chooseBoard(index) }
                        .testRow("board.\(index)", label: board.title, selected: index == at)
                        .id(index)
                    }
                }
            }
            .onChange(of: at) { _, at in proxy.scrollTo(at) }
        }
        .padding(theme.spacing.s)
        .modifier(PickerChrome())
    }
}

private extension View {
    func captureRow(_ theme: Theme, live: Bool, idle: Bool) -> some View {
        font(theme.ui)
            .lineLimit(1)
            .padding(.horizontal, theme.gutter * 1.5)
            .frame(height: theme.rowHeight + 2)
            .background(live ? theme.selected : idle ? theme.selectedIdle : .clear, ignoresSafeAreaEdges: [])
            .overlay(alignment: .leading) {
                if live { theme.accent.frame(width: 2) }
            }
    }

    func foot(_ theme: Theme) -> some View {
        font(theme.uiSmall)
            .padding(.horizontal, theme.gutter * 1.5)
            .frame(height: theme.rowHeight + 6)
    }
}
