import GameController
import SwiftUI

import CompanionKit

struct CaptureSheetItem: Identifiable, Hashable {
    let key: WorkspaceKey
    let kind: CaptureKind?

    var id: WorkspaceKey { key }
}

struct CaptureHost: ViewModifier {
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @Environment(VoiceSession.self) private var voice

    func body(content: Content) -> some View {
        @Bindable var navigation = navigation
        content
            .sheet(item: $navigation.captureSheet) { item in
                if let sender = sender(item.key), let connection = model.connection(item.key.computer) {
                    CaptureSheet(sender: sender, connection: connection)
                        .presentationDetents([.large])
                        .presentationSizing(CaptureSizing())
                } else {
                    Color.clear.onAppear { navigation.captureSheet = nil }
                }
            }
            .onChange(of: navigation.captureSheet) { old, new in
                if let old, new?.key != old.key {
                    if voice.composer == CaptureSender.composer { voice.finish() }
                    sender(old.key)?.closed()
                }
                if let new { sender(new.key)?.opened(picking: new.kind) }
            }
            .onChange(of: voice.dictated) {
                guard let dictated = voice.take(CaptureSender.composer) else { return }
                model.capture(computer: dictated.computer, workspace: dictated.workspace)?.insert(dictated.text)
            }
    }

    private func sender(_ key: WorkspaceKey) -> CaptureSender? {
        model.capture(computer: key.computer, workspace: key.workspace)
    }
}

private struct CaptureSizing: PresentationSizing {
    func proposedSize(for root: PresentationSizingRoot, context: PresentationSizingContext) -> ProposedViewSize {
        ProposedViewSize(width: 620, height: UIFontMetrics(forTextStyle: .body).scaledValue(for: 480))
    }
}

struct CaptureSheet: View {
    let sender: CaptureSender
    let connection: ComputerConnection

    @Environment(AppNavigation.self) private var navigation
    @Environment(VoiceSession.self) private var voice
    @Environment(\.colorScheme) private var scheme
    @Environment(\.openURL) private var openURL
    @Environment(\.verticalSizeClass) private var height
    @State private var hardwareKeys = GCKeyboard.coalesced != nil
    @State private var sent = 0
    @State private var failure: String?
    @ScaledMetric(relativeTo: .body) private var rowHeight = 58
    @ScaledMetric(relativeTo: .subheadline) private var lineHeight = 40
    @ScaledMetric(relativeTo: .body) private var iconWidth = 26
    @ScaledMetric(relativeTo: .title3) private var textLine = 26

    private let boardWidth: CGFloat = 130

    private static let lookEvery = Duration.seconds(5)
    private static let visibleLines = 3

    private var model: CaptureModel { sender.model }
    private var low: Bool { height == .compact }
    private var fewest: Int { min(sender.lines.count, 1) }

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                input
                    .frame(minHeight: low ? textLine : textLine * 2, maxHeight: .infinity)
                    .padding(.horizontal, 22)
                    .padding(.top, low ? 0 : 8)
                if !low {
                    ViewThatFits(in: .vertical) {
                        ForEach(Array(stride(from: min(sender.lines.count, Self.visibleLines), through: fewest, by: -1)), id: \.self) { shown in
                            VStack(spacing: 0) {
                                news(shown)
                                card { ForEach(model.rows) { row in choice(row, words: true) } }
                            }
                        }
                        VStack(spacing: 0) {
                            news(fewest)
                            card { ForEach(model.rows) { row in choice(row, words: false) } }
                        }
                        VStack(spacing: 0) {
                            news(fewest)
                            strip(notes: false)
                        }
                        strip(notes: true)
                    }
                    .layoutPriority(1)
                }
                foot
            }
            .background(Color.ground)
            .navigationTitle("New")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close", systemImage: "xmark", action: close)
                        .accessibilityIdentifier("capture.close")
                }
            }
        }
        .task {
            while !Task.isCancelled {
                await model.refresh()
                try? await Task.sleep(for: Self.lookEvery)
            }
        }
        .onChange(of: connection.queues, initial: true) { _, queues in
            model.offline = queues
            if !queues { Task { await model.refresh() } }
        }
        .onChange(of: said != nil, initial: true) { _, talking in
            model.occupied = talking
            if !talking { Task { sender.adopt() } }
        }
        .onReceive(NotificationCenter.default.publisher(for: .GCKeyboardDidConnect)) { _ in hardwareKeys = true }
        .onReceive(NotificationCenter.default.publisher(for: .GCKeyboardDidDisconnect)) { _ in hardwareKeys = GCKeyboard.coalesced != nil }
        .sensoryFeedback(.impact(weight: .medium), trigger: sent)
        .actionFailure($failure)
    }

    private var said: String? {
        guard voice.composer == CaptureSender.composer, voice.visible else { return nil }
        if voice.active { return voice.heard }
        switch voice.phase {
        case .loading, .listening, .sending, .thinking: return voice.heard
        default: return nil
        }
    }

    private var voiceError: String? {
        guard voice.composer == CaptureSender.composer, voice.visible, voice.phase == .error else { return nil }
        return voice.error
    }

    private var ready: Bool {
        model.ready && said == nil
    }

    private var input: some View {
        ZStack(alignment: .topLeading) {
            CaptureTextView(sender: sender, locked: said != nil, keys: CaptureKeys(send: enter, move: model.move, nextBoard: nextBoard, close: escape))
                .opacity(said == nil ? 1 : 0)
            if let said {
                spoken(said)
            } else if model.text.isEmpty {
                Text("Write or dictate a thought")
                    .foregroundStyle(Color.captionInk)
                    .allowsHitTesting(false)
                    .accessibilityHidden(true)
            }
        }
        .font(.title3)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    private func spoken(_ said: String) -> some View {
        let text = model.text
        let at = text.index(text.startIndex, offsetBy: min(sender.caret ?? text.count, text.count))
        let gap = at > text.startIndex && !text[text.index(before: at)].isWhitespace ? " " : ""
        let words = said.isEmpty && text.isEmpty ? "Speak…" : said
        return ScrollView {
            Text("\(Text(text[..<at]))\(Text(gap + words).foregroundStyle(Color.captionInk))\(Text("▏").foregroundStyle(.tint))\(Text(text[at...]))")
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityIdentifier("capture.said")
        }
        .defaultScrollAnchor(.bottom, for: .sizeChanges)
        .scrollBounceBehavior(.basedOnSize)
    }

    @ViewBuilder private func news(_ shown: Int) -> some View {
        lines(shown)
        if let trouble = model.draft.trouble { troubleLine(trouble) }
        if let voiceError { voiceLine(voiceError) }
    }

    private func card(@ViewBuilder rows: () -> some View) -> some View {
        VStack(spacing: 0, content: rows)
            .background(chipGround)
            .clipShape(.rect(cornerRadius: 26))
            .padding(.horizontal, 12)
            .padding(.top, 8)
    }

    private func strip(notes: Bool) -> some View {
        ScrollViewReader { proxy in
            ScrollView(.horizontal) {
                HStack(spacing: 8) {
                    if notes, !sender.lines.isEmpty || model.draft.trouble != nil { notesMenu }
                    ForEach(model.rows) { row in
                        chip(row).id(row.id)
                        if row.kind == .card, model.kind == .card, !boards.isEmpty {
                            boardMenu
                                .padding(.horizontal, 14)
                                .background(chipGround, in: .capsule)
                        }
                    }
                }
                .padding(.horizontal, 12)
            }
            .scrollIndicators(.hidden)
            .onChange(of: model.kind, initial: true) { _, kind in
                if let kind { proxy.scrollTo(kind) }
            }
        }
        .fixedSize(horizontal: false, vertical: true)
    }

    private var chipGround: Color {
        scheme == .dark ? .surface2 : .surface1
    }

    private func putBack(_ id: String) {
        attempt($failure) { try sender.putBack(id) }
    }

    private var stuck: [CaptureHeld] {
        sender.lines.compactMap { if case .held(let held) = $0 { held } else { nil } }
    }

    private var notesMenu: some View {
        let failed = !stuck.isEmpty || model.draft.trouble != nil
        return Menu {
            if let trouble = model.draft.trouble {
                Section(trouble.text) {
                    if let place = trouble.open { Button(place.label) { open(place) } }
                }
            }
            ForEach(stuck) { held in
                Section(held.trouble?.short ?? "Set aside") {
                    Button("Put back “\(CaptureText.title(held.text))”", systemImage: "arrow.uturn.backward") { putBack(held.id) }
                }
            }
            Section("Sent") {
                ForEach(model.sent) { sent in
                    Button(sent.line, systemImage: sent.kind.icon) { if let place = sent.open { open(place) } }
                }
            }
        } label: {
            Image(systemName: failed ? "exclamationmark.triangle" : "checkmark")
                .foregroundStyle(failed ? Color.dangerInk : Color.captionInk)
                .frame(minWidth: 44, minHeight: 44)
                .background(chipGround, in: .capsule)
                .contentShape(.capsule)
        }
        .accessibilityLabel(failed ? "Not sent" : "Sent")
        .accessibilityIdentifier("capture.notes")
    }

    private func chip(_ row: CaptureRow) -> some View {
        let selected = row.kind == model.kind
        let blocked = blocked(row)
        return Button { model.pick(row.kind) } label: {
            Label(row.label, systemImage: row.icon)
                .lineLimit(1)
                .foregroundStyle(blocked ? Color.captionInk : Color.text)
                .padding(.horizontal, 16)
                .frame(minHeight: 44)
                .background(selected ? (ready ? Color.selectedRow : Color.chipFill) : chipGround, in: .capsule)
                .contentShape(.capsule)
        }
        .buttonStyle(.plain)
        .disabled(blocked)
        .accessibilityAddTraits(selected ? .isSelected : [])
        .accessibilityIdentifier("capture.row." + row.kind.rawValue)
    }

    @ViewBuilder private func lines(_ shown: Int) -> some View {
        let lines = sender.lines
        if shown > 0 {
            ScrollView {
                VStack(spacing: 0) {
                    ForEach(Array(lines.enumerated()), id: \.element.id) { index, line in
                        CaptureLineRow(line: line, queued: model.offline, height: lineHeight, iconWidth: iconWidth, open: open, putBack: putBack)
                            .accessibilityIdentifier("capture.line.\(index)")
                    }
                }
            }
            .defaultScrollAnchor(.bottom)
            .scrollBounceBehavior(.basedOnSize)
            .frame(height: lineHeight * CGFloat(shown))
            .padding(.top, 8)
        }
    }

    private func troubleLine(_ trouble: CaptureTrouble) -> some View {
        alert(trouble.text) {
            if let place = trouble.open { textButton(place.label) { open(place) } }
        }
        .accessibilityIdentifier("capture.trouble")
    }

    private func voiceLine(_ text: String) -> some View {
        alert(text) {
            if voice.micDenied, let settings = URL(string: UIApplication.openSettingsURLString) {
                textButton("Open Settings") { openURL(settings) }
            }
        }
    }

    private func alert(_ text: String, @ViewBuilder action: () -> some View) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 14) {
            Image(systemName: "exclamationmark.triangle")
                .frame(width: iconWidth)
            Text(text)
                .frame(maxWidth: .infinity, alignment: .leading)
            action()
        }
        .font(.footnote)
        .foregroundStyle(Color.dangerInk)
        .padding(.horizontal, 18)
        .padding(.vertical, 8)
    }

    private func textButton(_ title: String, action: @escaping () -> Void) -> some View {
        Button(title, action: action)
            .buttonStyle(.plain)
            .font(.subheadline.weight(.semibold))
            .foregroundStyle(Color.text)
            .fixedSize()
            .contentShape(.rect.inset(by: -12))
    }

    private func blocked(_ row: CaptureRow) -> Bool {
        !model.pickable.contains(row.kind)
    }

    private func words(_ row: CaptureRow) -> String? {
        if row.blocked == true, let words = row.words { return words }
        if model.offline { return row.kind == .card ? "\(connection.computer.name) is offline" : "Goes out when \(connection.computer.name) is back" }
        guard row.kind == .card, let board = model.board else { return row.words }
        return boards.isEmpty ? board.words : board.shortWords
    }

    private var boards: [CaptureBoard] {
        guard !model.offline, let boards = model.rows.first(where: { $0.kind == .card })?.boards, boards.count > 1 else { return [] }
        return boards
    }

    private func choice(_ row: CaptureRow, words shown: Bool) -> some View {
        let selected = row.kind == model.kind
        let blocked = blocked(row)
        return HStack(spacing: 14) {
            Button { model.pick(row.kind) } label: {
                HStack(spacing: 14) {
                    Image(systemName: row.icon)
                        .font(.body.weight(.medium))
                        .frame(width: iconWidth)
                        .foregroundStyle(blocked ? Color.faint : Color.text)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(row.label)
                            .foregroundStyle(blocked ? Color.captionInk : Color.text)
                        if shown, let words = words(row) {
                            Text(words)
                                .font(.footnote)
                                .foregroundStyle(Color.captionInk)
                                .lineLimit(2)
                        }
                    }
                    Spacer(minLength: 0)
                }
                .padding(.vertical, shown ? 0 : 6)
                .frame(minHeight: shown ? rowHeight : 44)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .disabled(blocked)
            .accessibilityAddTraits(selected ? .isSelected : [])
            .accessibilityIdentifier("capture.row." + row.kind.rawValue)
            if row.kind == .card, !boards.isEmpty { boardMenu }
            if hardwareKeys { keyGlyph(row.kind, selected: selected) }
        }
        .padding(.horizontal, 18)
        .background(selected ? (ready ? Color.selectedRow : Color.chipFill) : .clear)
        .overlay(alignment: .top) {
            if row.id != model.rows.first?.id { Divider().padding(.leading, 18 + iconWidth + 14) }
        }
    }

    private var boardMenu: some View {
        Menu {
            Picker("Board", selection: Binding(get: { model.board?.id ?? "" }, set: { model.choose(board: $0) })) {
                ForEach(boards) { board in Text(board.title).tag(board.id) }
            }
        } label: {
            HStack(spacing: 4) {
                Text(model.board?.title ?? "Board")
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .frame(maxWidth: boardWidth)
                    .fixedSize(horizontal: true, vertical: false)
                Image(systemName: "chevron.down")
                    .font(.caption.weight(.semibold))
            }
            .font(.subheadline)
            .foregroundStyle(Color.captionInk)
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .accessibilityLabel("Board: \(model.board?.title ?? "")")
        .accessibilityIdentifier("capture.board")
    }

    private func keyGlyph(_ kind: CaptureKind, selected: Bool) -> some View {
        Image(systemName: selected ? "return" : "arrow.right.to.line")
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .opacity(selected ? (ready ? 1 : 0) : kind == model.next ? 1 : 0)
            .accessibilityHidden(true)
    }

    private var foot: some View {
        HStack(spacing: 10) {
            if said != nil {
                if voice.active {
                    LevelMeter(levels: voice.levels)
                    Text(voice.hint)
                        .font(.subheadline)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                } else {
                    ProgressView()
                    Text("Cleaning up")
                        .font(.subheadline)
                        .foregroundStyle(Color.captionInk)
                }
                Spacer(minLength: 8)
                footButton("Cancel") { voice.cancel() }
                    .accessibilityIdentifier("capture.cancelDictation")
            } else {
                if let kind = model.kind, kind != .card {
                    footButton("Options") { options(kind) }
                        .accessibilityIdentifier("capture.options")
                }
                if low { strip(notes: true) } else { Spacer(minLength: 8) }
            }
            ComposerMic(into: CaptureSender.composer)
                .accessibilityIdentifier("capture.mic")
            if said == nil {
                Button(action: submit) {
                    Image(systemName: "arrow.up")
                        .font(.body.weight(.bold))
                        .frame(width: 30, height: 30)
                }
                .buttonStyle(.glassProminent)
                .buttonBorderShape(.circle)
                .disabled(!ready)
                .accessibilityLabel("Send")
                .accessibilityIdentifier("capture.send")
            }
        }
        .frame(minHeight: 44)
        .padding(.horizontal, 12)
        .padding(.vertical, low ? 4 : 8)
    }

    private func footButton(_ title: String, action: @escaping () -> Void) -> some View {
        Button(title, action: action)
            .buttonStyle(.plain)
            .foregroundStyle(Color.text)
            .padding(.horizontal, 10)
            .frame(minHeight: 44)
            .contentShape(.rect)
    }

    private func submit() {
        guard ready else { return }
        sent += 1
        sender.submit()
    }

    private func enter() {
        guard said != nil else { return submit() }
        if voice.active { voice.finish() }
    }

    private func escape() {
        guard said != nil else { return close() }
        voice.cancel()
    }

    private func close() {
        navigation.captureSheet = nil
    }

    private func nextBoard() {
        guard let at = boards.firstIndex(where: { $0.id == model.board?.id }) else { return }
        model.choose(board: boards[(at + 1) % boards.count].id)
    }

    private func open(_ place: CaptureOpen) {
        close()
        navigation.open(place)
    }

    private func options(_ kind: CaptureKind) {
        sender.handOver()
        close()
        navigation.openOptions(kind)
    }
}

private struct CaptureLineRow: View {
    let line: CaptureLine
    let queued: Bool
    let height: CGFloat
    let iconWidth: CGFloat
    let open: (CaptureOpen) -> Void
    let putBack: (String) -> Void

    var body: some View {
        HStack(spacing: 14) {
            Image(systemName: icon)
                .foregroundStyle(trouble == nil ? Color.captionInk : Color.dangerInk)
                .frame(width: iconWidth)
            VStack(alignment: .leading, spacing: 0) {
                Text(title)
                    .foregroundStyle(Color.captionInk)
                if let trouble {
                    Text(trouble)
                        .font(.caption)
                        .foregroundStyle(Color.dangerInk)
                }
            }
            .lineLimit(1)
            .truncationMode(.tail)
            Spacer(minLength: 8)
            switch line {
            case .held(let held): button("Put back") { putBack(held.id) }
            case .sending: Text(queued ? "Queued" : "Sending…").foregroundStyle(Color.captionInk)
            case .sent(let sent): if let place = sent.open { button(place.label) { open(place) } }
            }
        }
        .font(.subheadline)
        .padding(.horizontal, 18)
        .frame(height: height)
    }

    private func button(_ title: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title)
                .fontWeight(.semibold)
                .foregroundStyle(Color.text)
                .frame(maxHeight: .infinity)
                .padding(.leading, 12)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .fixedSize(horizontal: true, vertical: false)
    }

    private var trouble: String? {
        if case .held(let held) = line { held.trouble?.short } else { nil }
    }

    private var icon: String {
        switch line {
        case .held(let held): held.trouble == nil ? "arrow.uturn.backward" : "exclamationmark.triangle"
        case .sending(let thought): thought.kind.icon
        case .sent(let sent): sent.kind.icon
        }
    }

    private var title: String {
        switch line {
        case .held(let held): CaptureText.title(held.text)
        case .sending(let thought): thought.title
        case .sent(let sent): sent.line
        }
    }
}

extension AppNavigation {
    func canCapture(_ model: CompanionModel) -> Bool {
        guard captureSheet == nil, connectionSheet == nil, reportSheet == nil, usageSheet == nil, !showingAddComputer else { return false }
        return captureKey(model) != nil
    }

    private func captureKey(_ model: CompanionModel) -> WorkspaceKey? {
        guard let computer, let connection = model.connection(computer), connection.canWrite, connection.supports(CaptureAsk.look), let workspace = workspace(for: connection) else { return nil }
        return WorkspaceKey(computer: computer, workspace: workspace.id)
    }

    @discardableResult
    func capture(_ model: CompanionModel, picking kind: CaptureKind? = nil) -> Bool {
        guard canCapture(model), let key = captureKey(model) else { return false }
        captureSheet = CaptureSheetItem(key: key, kind: kind)
        return true
    }

    func open(_ place: CaptureOpen) {
        switch place.kind {
        case .card:
            openFactoryPage(place.place ? "board:" + place.id : CardEntry.page(of: place.id))
        case .task:
            switchTab(.backlog)
            select(place.place ? nil : place.id, tab: .backlog)
        case .session:
            switchTab(.agents)
            select(place.place ? nil : place.id, tab: .agents)
        }
    }

    func openOptions(_ kind: CaptureKind) {
        if kind == .task {
            switchTab(.backlog)
            select(BacklogPluginInfo.newTask, tab: .backlog)
        } else {
            switchTab(.agents)
            select(AgentsPluginInfo.newSession, tab: .agents)
        }
    }
}
