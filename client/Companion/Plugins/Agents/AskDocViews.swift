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

    var body: some View {
        if let card = entry.card {
            AskDocCardView(card: card) { openAskDoc?(entry.request) }
        } else if let record = entry.record {
            AskDocRecordView(record: record) { openAskDoc?(entry.request) }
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
    let open: () -> Void
    @State private var showingPrompt = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(record.head)
                .font(.subheadline.weight(.semibold))
                .lineLimit(2)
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
                if wide, footer.canSkip, let skip = footer.skip {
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
                AskDots(bars: footer.bars)
                if let second = wide || urgent ? footer.second(urgent: urgent) : footer.comments {
                    Text(second)
                        .font(.caption)
                        .foregroundStyle(urgent ? Color.warningInk : Color.captionInk)
                        .lineLimit(1)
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
    @State private var ask = DocumentAsk()
    @State private var urgent = false
    @State private var sheetAside: AsideItem?
    @State private var failure: String?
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

    var body: some View {
        HStack(spacing: 0) {
            content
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
        .navigationTitle(page?.title ?? "")
        .toolbarTitleDisplayMode(.inline)
        .toolbar(removing: .title)
        .toolbar {
            if page != nil, !chip {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Find", systemImage: "magnifyingglass") { find.show() }
                }
            }
            if let state = page?.state, chip || state.nextAside != nil || !state.menuItems.isEmpty {
                ToolbarItem(placement: .topBarTrailing) {
                    Menu("More", systemImage: "ellipsis") {
                        if chip {
                            Button("Find in Page", systemImage: "magnifyingglass") { find.show() }
                        }
                        if let aside = state.nextAside {
                            Button(aside.label, systemImage: AsideGlyph.symbol) { show(aside: aside.session) }
                        }
                        ForEach(state.menuItems, id: \.op) { item in
                            Button(item.label, role: item.danger ? .destructive : nil) { ask.menu(item.op) }
                        }
                    }
                    .accessibilityIdentifier("askdoc.more")
                }
            }
        }
        .background {
            Button("Back to the Session") { navigation.pop() }
                .keyboardShortcut("q", modifiers: .option)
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
        var theme = DocumentTheme.system(dark: scheme == .dark)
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
                        AskAnswerBar(footer: footer, urgent: urgent, wide: pad, busy: inFlight > 0, next: next, send: send, skip: { post(AskEvent.json(["op": "skipRest"])) }, nextSession: openNext, back: { navigation.pop() })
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

    private func openNext() {
        guard let id = page?.state.footer?.sent?.next?.session else { return }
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
            navigation.pop()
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
        Task {
            do {
                try await store.askEvent(key, json)
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
                await store.loadAskDoc(key)
            }
            inFlight -= 1
        }
    }

    private func show(aside id: String) {
        if navigation.askColumnFits {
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
