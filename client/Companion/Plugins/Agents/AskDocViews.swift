import SwiftUI
import UIKit

import ClubmateDocument
import CompanionKit

private struct OpenAskDocKey: EnvironmentKey {
    static let defaultValue: Opener? = nil
}

extension EnvironmentValues {
    var openAskDoc: Opener? {
        get { self[OpenAskDocKey.self] }
        set { self[OpenAskDocKey.self] = newValue }
    }
}

struct AskDocAct: Equatable {
    let key: String
    let run: @MainActor (String, AskAction) -> Void

    @MainActor func callAsFunction(_ request: String, _ action: AskAction) {
        run(request, action)
    }

    static func == (a: Self, b: Self) -> Bool {
        a.key == b.key
    }
}

extension EnvironmentValues {
    @Entry var askDocAct: AskDocAct?
}

struct AskAsideSpot: Equatable {
    let doc: Destination
    let aside: String
}

struct AskDots: View {
    let bars: [AskBarMark]

    var body: some View {
        HStack(spacing: 3) {
            ForEach(Array(bars.enumerated()), id: \.offset) { _, mark in
                Capsule()
                    .fill(fill(mark))
                    .frame(width: 6, height: 6)
            }
        }
        .accessibilityHidden(true)
    }

    private func fill(_ mark: AskBarMark) -> Color {
        switch mark {
        case .answered: Color.successInk
        case .skipped: Color.captionInk
        case .open: Color.captionInk.opacity(0.35)
        }
    }
}

struct AskDocEntryView: View {
    let entry: AskDocEntry
    @Environment(\.openAskDoc) private var openAskDoc
    @Environment(\.askDocAct) private var act

    var body: some View {
        if let card = entry.card {
            AskDocCardView(card: card) { openAskDoc?(entry.request) }
        } else if let record = entry.record {
            AskDocRecordView(record: record, act: act.map { act in { act(entry.request, $0) } }) { openAskDoc?(entry.request) }
        }
    }
}

struct AskDocCardView: View {
    let card: AskDocEntry.Card
    let open: () -> Void

    var body: some View {
        DockCard {
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 12) {
                    DockBadge(symbol: "questionmark.bubble.fill")
                    Text(card.head)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Color.warningInk)
                        .lineLimit(1)
                }
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(card.title)
                        .font(.headline)
                        .lineLimit(2)
                        .layoutPriority(1)
                    Spacer(minLength: 4)
                    AskDots(bars: card.bars)
                    Text(card.count)
                        .font(.footnote.weight(.semibold))
                        .monospacedDigit()
                        .fixedSize()
                }
                Text(card.line)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(2)
                Button(action: open) {
                    Label(card.open, systemImage: "doc.text")
                        .font(.subheadline.weight(.semibold))
                        .frame(maxWidth: .infinity, minHeight: 44)
                }
                .buttonStyle(.glassProminent)
                .accessibilityIdentifier("askdoc.card.open")
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("askdoc.card")
    }
}

struct AskDocRecordView: View {
    let record: AskDocEntry.Record
    var act: ((AskAction) -> Void)?
    let open: () -> Void
    @State private var showingPrompt = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                headline
                    .font(.subheadline.weight(.semibold))
                    .lineLimit(2)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if let act {
                    ForEach(record.actions) { action in
                        Button(action.label, systemImage: AskActionGlyph.symbol(action.op)) { act(action) }
                            .font(.footnote.weight(.semibold))
                            .buttonStyle(.glass)
                            .controlSize(.small)
                            .lineLimit(1)
                            .fixedSize()
                            .accessibilityIdentifier("askdoc.record." + action.op)
                    }
                }
            }
            if let subhead = record.subhead {
                Text(subhead)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .accessibilityIdentifier("askdoc.record.subhead")
            }
            if let reason = record.reason {
                Text("“\(reason)”")
                    .font(.footnote)
            }
            ForEach(record.rows) { row in
                VStack(alignment: .leading, spacing: 2) {
                    (Text("\(row.number) \(row.header)  ").foregroundStyle(Color.captionInk) + Text(row.prefix.map { $0 + " " } ?? "").foregroundStyle(Color.captionInk) + Text(row.text))
                        .font(.footnote)
                        .lineLimit(3)
                    if let note = row.note {
                        Label(note, systemImage: "note.text")
                            .font(.caption)
                            .foregroundStyle(Color.captionInk)
                            .lineLimit(2)
                    }
                }
            }
            if let comments = record.comments {
                Text(comments)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(2)
            }
            if let note = record.docNote {
                Text(note)
                    .font(.footnote)
                    .lineLimit(3)
            }
            if let sent = record.sent {
                Text(sent)
                    .font(.caption)
                    .foregroundStyle(Color.captionInk)
            }
            HStack(spacing: 16) {
                Button(record.open, action: open)
                    .font(.footnote.weight(.semibold))
                    .accessibilityIdentifier("askdoc.record.open")
                if record.prompt != nil, !record.promptLink.isEmpty {
                    Button(record.promptLink) { showingPrompt = true }
                        .font(.footnote)
                        .accessibilityIdentifier("askdoc.record.prompt")
                }
            }
            .frame(minHeight: 44)
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.surface1, in: .rect(cornerRadius: 16))
        .overlay(RoundedRectangle(cornerRadius: 16).strokeBorder(Color.surface2, lineWidth: 1))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("askdoc.record")
        .sheet(isPresented: $showingPrompt) {
            NavigationStack {
                ScrollView {
                    Text(record.prompt ?? "")
                        .font(.mono(.footnote))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(16)
                }
                .navigationTitle(record.promptLink)
                .toolbarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { showingPrompt = false }
                    }
                }
            }
            .presentationDetents([.medium, .large])
        }
    }
}

enum AskActionGlyph {
    static func symbol(_ op: String) -> String {
        switch op {
        case "undo": "arrow.uturn.backward"
        case "change": "pencil"
        case "reopen": "doc.text"
        default: "circle"
        }
    }
}

extension AskDocRecordView {
    @ViewBuilder fileprivate var headline: some View {
        if record.held {
            TimelineView(.periodic(from: .now, by: 1)) { timeline in
                Label(record.headline(now: timeline.date), systemImage: "paperplane")
                    .monospacedDigit()
            }
        } else if record.state == "rejected" {
            Label(record.headline(now: .now), systemImage: "xmark.circle")
        } else {
            Text(record.headline(now: .now))
        }
    }
}

struct AskDockView: View {
    let dock: AskDock
    let keys: Bool
    let undoKey: Bool
    let act: (AskAction) -> Void
    let next: (String) -> Void
    let close: () -> Void

    var body: some View {
        ViewThatFits(in: .horizontal) {
            row(wide: true)
            row(wide: false)
        }
        .font(.subheadline.weight(.semibold))
        .padding(.leading, 14)
        .padding(.trailing, 8)
        .frame(minHeight: 56)
        .glassEffect(.regular, in: .capsule)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("askdoc.dock." + dock.kind.rawValue)
    }

    private func row(wide: Bool) -> some View {
        HStack(spacing: 10) {
            lead
            lines(wide: wide)
                .layoutPriority(1)
            Spacer(minLength: 4)
            if let target = dock.next, wide || dock.kind != .held {
                nextButton(target, wide: wide)
            }
            ForEach(dock.actions) { action in
                actionButton(action, wide: wide)
            }
            if dock.close {
                Button("Close", systemImage: "xmark", action: close)
                    .labelStyle(.iconOnly)
                    .buttonStyle(.plain)
                    .frame(width: 36, height: 36)
                    .contentShape(.rect)
                    .accessibilityIdentifier("askdoc.dock.close")
            }
        }
    }

    @ViewBuilder private var lead: some View {
        switch dock.kind {
        case .held:
            TimelineView(.animation(minimumInterval: 1.0 / 15)) { timeline in
                ZStack {
                    Circle().stroke(Color.accentLineSoft, lineWidth: 3)
                    Circle()
                        .trim(from: 0, to: dock.left(now: timeline.date))
                        .stroke(Color.accent, style: StrokeStyle(lineWidth: 3, lineCap: .round))
                        .rotationEffect(.degrees(-90))
                }
                .frame(width: 20, height: 20)
            }
            .accessibilityHidden(true)
        case .sent:
            Image(systemName: "checkmark")
                .foregroundStyle(Color.successInk)
                .accessibilityHidden(true)
        case .reason, .other:
            Image(systemName: "xmark.circle")
                .foregroundStyle(Color.captionInk)
                .accessibilityHidden(true)
        }
    }

    @ViewBuilder private func lines(wide: Bool) -> some View {
        if dock.kind == .held {
            VStack(alignment: .leading, spacing: 2) {
                TimelineView(.periodic(from: .now, by: 1)) { timeline in
                    Text(dock.headline(now: timeline.date, narrow: !wide))
                        .monospacedDigit()
                        .lineLimit(2)
                }
                if let line = dock.line {
                    secondLine(line)
                        .lineLimit(2)
                }
            }
        } else {
            let parts = dock.title.components(separatedBy: " · ")
            let rest = parts.count > 1 ? parts.dropFirst().joined(separator: " · ") : nil
            VStack(alignment: .leading, spacing: 2) {
                Text(parts.first ?? "")
                    .lineLimit(1)
                if let second = dock.next?.line ?? rest {
                    secondLine(second)
                        .lineLimit(1)
                }
            }
        }
    }

    private func secondLine(_ text: String) -> some View {
        Text(text)
            .font(.caption)
            .foregroundStyle(Color.captionInk)
            .accessibilityIdentifier("askdoc.dock.line")
    }

    @ViewBuilder private func nextButton(_ target: AskDock.Next, wide: Bool) -> some View {
        let button = Button { next(target.session) } label: {
            if wide, dock.kind == .held {
                Text(target.label)
            } else {
                Label("Next", systemImage: "arrow.right")
                    .labelStyle(TrailingIcon())
            }
        }
        .lineLimit(1)
        .fixedSize()
        .keyboardShortcut("n", modifiers: .option)
        .accessibilityLabel(target.label)
        .accessibilityIdentifier("askdoc.dock.next")
        if dock.kind == .sent {
            button.buttonStyle(.glassProminent)
        } else {
            button.buttonStyle(.glass)
        }
    }

    @ViewBuilder private func actionButton(_ action: AskAction, wide: Bool) -> some View {
        switch action.op {
        case "undo":
            Button { act(action) } label: {
                HStack(spacing: 6) {
                    Label(action.label, systemImage: AskActionGlyph.symbol(action.op))
                    if keys, let key = action.key {
                        Text(key)
                            .font(.caption)
                            .foregroundStyle(Color.captionInk)
                            .accessibilityHidden(true)
                    }
                }
            }
            .buttonStyle(.glass)
            .lineLimit(1)
            .fixedSize()
            .keyboardShortcut(undoKey ? KeyboardShortcut("z", modifiers: .command) : nil)
            .accessibilityLabel(action.label)
            .accessibilityIdentifier("askdoc.dock.undo")
        case "reopen":
            Button(action.label) { act(action) }
                .buttonStyle(.glass)
                .lineLimit(1)
                .fixedSize()
                .accessibilityIdentifier("askdoc.dock.reopen")
        default:
            Button(action.label) { act(action) }
                .buttonStyle(.plain)
                .lineLimit(1)
                .fixedSize()
                .padding(.horizontal, 6)
                .frame(minHeight: 36)
                .accessibilityIdentifier("askdoc.dock." + action.op)
        }
    }
}

struct AskDocBarView: View {
    let bar: AskBar
    let open: () -> Void

    var body: some View {
        DockCard {
            HStack(spacing: 12) {
                DockBadge(symbol: "questionmark.bubble.fill")
                VStack(alignment: .leading, spacing: 2) {
                    Text(bar.title)
                        .font(.subheadline.weight(.semibold))
                        .lineLimit(1)
                    Text(bar.line)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                }
                .layoutPriority(1)
                Spacer(minLength: 8)
                Button(action: open) {
                    Text(bar.open)
                        .font(.subheadline.weight(.semibold))
                        .lineLimit(1)
                        .fixedSize()
                        .padding(.horizontal, 6)
                        .frame(minHeight: 36)
                }
                .buttonStyle(.glassProminent)
                .keyboardShortcut("q", modifiers: .option)
                .accessibilityIdentifier("askdoc.bar.open")
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("askdoc.bar")
    }
}

struct AskAnswerBar: View {
    let footer: AskFooter
    let urgent: Bool
    let wide: Bool
    let busy: Bool
    let next: () -> Void
    let send: () -> Void
    let skip: () -> Void
    let nextSession: () -> Void
    let back: () -> Void
    var change: AskDocState.Change?
    var cancel: () -> Void = {}

    var body: some View {
        ViewThatFits(in: .horizontal) {
            if wide { row(wide: true) }
            row(wide: false)
        }
        .font(.subheadline.weight(.semibold))
        .padding(.leading, 18)
        .padding(.trailing, 8)
        .frame(minHeight: 60)
        .glassEffect(.regular, in: .capsule)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("askdoc.answer")
    }

    private func row(wide: Bool) -> some View {
        HStack(spacing: 10) {
            if let sent = footer.sent {
                sentLines(sent, wide: wide)
                Spacer(minLength: 4)
                if wide || sent.next == nil {
                    Button(sent.next == nil && !wide ? "Done" : "Back", action: back)
                        .buttonStyle(.glass)
                        .accessibilityIdentifier("askdoc.answer.back")
                }
                if sent.next != nil {
                    Button(action: nextSession) {
                        Label("Next", systemImage: "arrow.right")
                            .labelStyle(TrailingIcon())
                    }
                    .buttonStyle(.glassProminent)
                    .fixedSize()
                    .accessibilityIdentifier("askdoc.answer.nextSession")
                }
            } else {
                openLines(wide: wide)
                    .layoutPriority(1)
                Spacer(minLength: 4)
                if wide, change == nil, footer.canSkip, let skip = footer.skip {
                    Button(skip, action: self.skip)
                        .buttonStyle(.plain)
                        .font(.subheadline)
                        .accessibilityIdentifier("askdoc.answer.skip")
                }
                if let step = footer.next {
                    Button(action: next) {
                        if wide {
                            Label(step.label, systemImage: "arrow.down")
                        } else {
                            Image(systemName: "arrow.down")
                        }
                    }
                    .buttonStyle(.glass)
                    .lineLimit(1)
                    .fixedSize()
                    .accessibilityLabel(step.label)
                    .accessibilityIdentifier("askdoc.answer.next")
                }
                if let change {
                    Button(action: cancel) {
                        HStack(spacing: 6) {
                            Text(change.cancel)
                            if wide, let key = change.cancelKey {
                                Text(key)
                                    .font(.caption)
                                    .foregroundStyle(Color.captionInk)
                            }
                        }
                    }
                    .buttonStyle(.glass)
                    .lineLimit(1)
                    .fixedSize()
                    .disabled(busy)
                    .keyboardShortcut(.cancelAction)
                    .accessibilityLabel(change.cancel)
                    .accessibilityIdentifier("askdoc.answer.cancel")
                }
                if let button = footer.send {
                    Button(button.label, action: send)
                        .buttonStyle(.glassProminent)
                        .lineLimit(1)
                        .fixedSize()
                        .opacity(button.ready ? 1 : 0.45)
                        .disabled(busy)
                        .accessibilityLabel(button.a11y)
                        .accessibilityIdentifier("askdoc.answer.send")
                }
            }
        }
    }

    private func openLines(wide: Bool) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(wide ? footer.head : footer.count)
                .font(.subheadline.weight(.semibold))
                .lineLimit(1)
            HStack(spacing: 6) {
                if wide || change == nil {
                    AskDots(bars: footer.bars)
                }
                if let second = wide || urgent ? footer.second(urgent: urgent) : footer.short ?? footer.comments {
                    Text(second)
                        .font(.caption)
                        .foregroundStyle(urgent ? Color.warningInk : Color.captionInk)
                        .lineLimit(change == nil || wide ? 1 : 2)
                        .accessibilityIdentifier("askdoc.answer.left")
                }
            }
        }
    }

    private func sentLines(_ sent: AskFooter.Sent, wide: Bool) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 4) {
                Image(systemName: "checkmark")
                    .foregroundStyle(Color.successInk)
                    .accessibilityHidden(true)
                Text(wide ? sent.line : sent.short ?? String(sent.line.prefix { $0 != "·" }).trimmingCharacters(in: .whitespaces))
                    .lineLimit(1)
            }
            .font(.subheadline.weight(.semibold))
            Text(sent.next.map { sent.nextLabel + " " + $0.label.trimmingCharacters(in: CharacterSet(charactersIn: "→ ")) } ?? sent.none)
                .font(.caption)
                .foregroundStyle(Color.captionInk)
                .lineLimit(1)
        }
    }
}

private struct TrailingIcon: LabelStyle {
    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 4) {
            configuration.title
            configuration.icon
        }
    }
}

struct AskDocPageView: View {
    let context: PluginContext
    let store: AgentsStore
    let session: String
    let request: String
    var close: ((String) async throws -> Void)?
    @State private var ask = DocumentAsk()
    @State private var urgent = false
    @State private var sheetAside: AsideItem?
    @State private var failure: String?
    @State private var notice: String?
    @State private var inFlight = 0
    @State private var find = DocumentFind()
    @State private var figure: DocumentFigure?
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.backChipShown) private var chip
    @Environment(\.colorScheme) private var scheme
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.openURL) private var openURL
    @Environment(\.demoMode) private var demoMode

    private var key: AskDocKey { AskDocKey(session: session, request: request) }
    private var page: AskDocPage? { store.askPages[key] }
    private var destination: Destination { .askDoc(session: session, request: request) }
    private var pad: Bool { PadLayout.on(sizeClass) }
    private var inFlow: Bool { close != nil }

    var body: some View {
        HStack(spacing: 0) {
            content
                .holdsScreen(when: page?.state.footer.map { $0.sent == nil && $0.bars.contains(.answered) } ?? false)
            if let aside = columnAside {
                Divider()
                NavigationStack {
                    SessionDetailView(context: context, store: store, sessionID: aside, role: .asideSheet)
                }
                .frame(width: AppNavigation.askColumnWidth)
                .transition(.move(edge: .trailing))
                .id(aside)
                .accessibilityIdentifier("askdoc.asideColumn")
            }
        }
        .animation(.easeInOut(duration: 0.3), value: columnAside)
        .modifier(AskDocTitle(title: page?.title ?? "", shown: !inFlow))
        .toolbar {
            if pad, let reject = page?.state.reject {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { post(AskEvent.json(["op": "reject"])) } label: {
                        HStack(spacing: 6) {
                            Image(systemName: "xmark.circle")
                            Text(reject.label)
                                .lineLimit(1)
                            if let key = reject.key {
                                Text(key)
                                    .font(.caption)
                                    .foregroundStyle(Color.captionInk)
                            }
                        }
                    }
                    .keyboardShortcut("x", modifiers: .option)
                    .disabled(inFlight > 0)
                    .accessibilityLabel(reject.label)
                    .accessibilityIdentifier("askdoc.reject")
                }
            }
            if page != nil, !chip, !inFlow {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Find", systemImage: "magnifyingglass") { find.show() }
                }
            }
            if let state = page?.state, chip || inFlow || state.nextAside != nil || !state.menuItems.isEmpty || state.change != nil {
                ToolbarItem(placement: .topBarTrailing) {
                    Menu("More", systemImage: "ellipsis") {
                        ForEach(state.firstMenuItems, id: \.op) { item in
                            Button(item.label, systemImage: "xmark.circle") { ask.menu(item.op) }
                        }
                        if chip || inFlow {
                            Button("Find in Page", systemImage: "magnifyingglass") { find.show() }
                        }
                        if let aside = state.nextAside {
                            Button(aside.label, systemImage: AsideGlyph.symbol) { show(aside: aside.session) }
                        }
                        ForEach(state.otherMenuItems, id: \.op) { item in
                            Button(item.label, role: item.danger ? .destructive : nil) { ask.menu(item.op) }
                        }
                        if let change = state.change {
                            Button(change.cancel, systemImage: "xmark", action: cancelChange)
                        }
                    }
                    .menuOrder(.fixed)
                    .accessibilityIdentifier("askdoc.more")
                }
            }
        }
        .background {
            Button("Back to the Session") { navigation.pop() }
                .keyboardShortcut("q", modifiers: .option)
                .disabled(inFlow)
                .opacity(0)
                .accessibilityHidden(true)
        }
        .sheet(item: Binding(get: { sheetAside.flatMap { liveAside($0.id) ? $0 : nil } }, set: { sheetAside = $0 })) { item in
            NavigationStack {
                SessionDetailView(context: context, store: store, sessionID: item.id, role: .asideSheet)
            }
            .presentationDetents([.large])
            .presentationDragIndicator(.visible)
        }
        .onChange(of: navigation.askColumnFits) { _, fits in
            guard let spot = navigation.askAside, spot.doc == destination else { return }
            if !fits {
                navigation.askAside = nil
                sheetAside = AsideItem(id: spot.aside)
            }
        }
        .task(id: key) { await store.loadAskDoc(key) }
        .onChange(of: navigation.askAside.map { $0.doc == destination && !liveAside($0.aside) }, initial: true) { _, closed in
            if closed == true { navigation.askAside = nil }
        }
        .onChange(of: sheetAside.map { liveAside($0.id) }) { _, live in
            if live == false { sheetAside = nil }
        }
        .onChange(of: navigation.askAsideRequest, initial: true) { _, spot in
            guard let spot, spot.doc == destination else { return }
            navigation.askAsideRequest = nil
            show(aside: spot.aside)
        }
        .onChange(of: store.transcripts[session]?.cursor) {
            Task { await store.loadAskDoc(key) }
        }
        .onChange(of: store.transcripts[session]?.askNotice, initial: true) { _, next in
            guard let next, store.askOnce.take("notice/" + next.id) else { return }
            notice = next.text
        }
        .onChange(of: page?.state.footer?.left) { _, left in
            if left == nil { urgent = false }
        }
    }

    private var columnAside: String? {
        guard navigation.askColumn, let spot = navigation.askAside, spot.doc == destination, liveAside(spot.aside) else { return nil }
        return spot.aside
    }

    private func liveAside(_ id: String) -> Bool {
        store.asideOpen(id)
    }

    private var theme: DocumentTheme {
        var theme = DocumentTheme.phone(dark: scheme == .dark)
        if pad {
            theme.top = 0
            theme.inset = PadLayout.margin
            theme.column = PadLayout.measure
        }
        theme.bottom = AskDocPageView.barRoom
        theme.nativeChrome = true
        return theme
    }

    static let barRoom = 120.0

    @ViewBuilder
    private var content: some View {
        if let page {
            ZStack(alignment: .bottom) {
                DocumentWebView(content: DocumentContent(path: page.path, html: page.html, rev: 1, kind: .ask, remote: !demoMode, ask: page.stateJSON), theme: theme, size: .fill, find: find, onAsk: handle, ask: ask, onEnlarge: { figure = $0 }, onLink: follow)
                    .ignoresSafeArea(.container, edges: [.top, .bottom])
                    .navigationDestination(item: $figure) { FigureScreen(figure: $0) }
                VStack(spacing: 8) {
                    if let notice {
                        Text(notice)
                            .font(.footnote.weight(.semibold))
                            .lineLimit(2)
                            .padding(.horizontal, 16)
                            .padding(.vertical, 10)
                            .glassEffect(.regular, in: .capsule)
                            .accessibilityIdentifier("askdoc.notice")
                            .task(id: notice) {
                                try? await Task.sleep(for: .seconds(4))
                                self.notice = nil
                            }
                    }
                    if let failure {
                        Label(failure, systemImage: "exclamationmark.triangle")
                            .font(.footnote)
                            .foregroundStyle(Color.dangerInk)
                            .lineLimit(2)
                            .padding(.horizontal, 16)
                            .padding(.vertical, 10)
                            .glassEffect(.regular, in: .capsule)
                            .task(id: failure) {
                                try? await Task.sleep(for: .seconds(4))
                                self.failure = nil
                            }
                    }
                    if !navigation.typing, let footer = page.state.footer {
                        AskAnswerBar(footer: footer, urgent: urgent, wide: pad, busy: inFlight > 0, next: next, send: send, skip: { post(AskEvent.json(["op": "skipRest"])) }, nextSession: openNext, back: { if !inFlow { navigation.pop() } }, change: page.state.change, cancel: cancelChange)
                            .transition(.move(edge: .bottom).combined(with: .opacity))
                    }
                }
                .frame(maxWidth: pad ? PadLayout.measure : .infinity)
                .padding(.horizontal, pad ? PadLayout.margin : 12)
                .padding(.bottom, 8)
                .animation(.snappy, value: navigation.typing)
            }
        } else if let error = store.askErrors[key] {
            ContentUnavailableView("Can't Open the Doc", systemImage: "doc.questionmark", description: Text(error))
        } else {
            ProgressView()
        }
    }

    private func next() {
        guard let target = page?.state.footer?.next?.target else { return }
        ask.focus(target)
    }

    private func send() {
        guard let footer = page?.state.footer, let button = footer.send else { return }
        if button.ready {
            post(AskEvent.json(["op": "send"]))
            return
        }
        urgent = true
        if let target = footer.next?.target { ask.focus(target, urgent: true) }
    }

    private func cancelChange() {
        post(AskEvent.json(["op": "cancelChange"]))
    }

    private func openNext() {
        guard !inFlow, let id = page?.state.footer?.sent?.next?.session else { return }
        navigation.openSession(id)
    }

    private func handle(_ json: String) {
        let fields = AskEvent.fields(json)
        switch fields["op"] {
        case "copy":
            UIPasteboard.general.string = fields["text"] ?? ""
        case "openFile":
            break
        case "back":
            if !inFlow { navigation.pop() }
        case "next":
            openNext()
        case "asideOpen":
            if let id = fields["session"] { show(aside: id) }
        case "aside":
            guard let anchor = AskEvent.asideAnchor(request: request, event: json) else { return }
            Task {
                do {
                    show(aside: try await store.askAside(session, anchor: anchor))
                } catch {
                    failure = (error as? RemoteError)?.message ?? error.localizedDescription
                }
            }
        default:
            post(json)
        }
    }

    private func post(_ json: String) {
        inFlight += 1
        ask.post(json) {
            defer { inFlight -= 1 }
            do {
                if let close, DecisionAskDoc.closes(AskEvent.op(json)) {
                    try await close(json)
                } else {
                    try await store.askEvent(key, json)
                    leaveAfter(AskEvent.op(json))
                }
                return true
            } catch is CancellationError {
                return false
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
                await store.loadAskDoc(key)
                return false
            }
        }
    }

    private func leaveAfter(_ op: String?) {
        let held = store.askPages[key]?.state.held == true || store.transcripts[session]?.askDock?.request == request
        guard !inFlow, op == "reject" || op == "cancelChange" || op == "send" && held, navigation.path.last?.destination == destination else { return }
        if op == "reject" { store.askFocus = session }
        navigation.pop()
    }

    private func show(aside id: String) {
        if navigation.askColumnFits, !inFlow {
            navigation.askAside = AskAsideSpot(doc: destination, aside: id)
        } else {
            sheetAside = AsideItem(id: id)
        }
    }

    private func follow(_ link: DocumentLink) {
        switch link {
        case .doc(let target, let fragment):
            navigation.openLink(target, anchor: fragment, from: Origin(tab: .agents, title: page?.title ?? ""))
        case .external(let url):
            openURL(url)
        case .file, .anchor, .ignore:
            break
        }
    }
}

private struct AskDocTitle: ViewModifier {
    let title: String
    let shown: Bool

    func body(content: Content) -> some View {
        if shown {
            content
                .navigationTitle(title)
                .toolbarTitleDisplayMode(.inline)
                .toolbar(removing: .title)
        } else {
            content
        }
    }
}
