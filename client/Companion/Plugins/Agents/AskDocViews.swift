import SwiftUI
import UIKit

import ClubmateDocument
import ClubmateClient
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
                        .wholeText()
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
                    .wholeText()
                Button(action: open) {
                    Label(card.open, systemImage: "doc.text")
                        .prominentInk()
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
                    .wholeText()
                if let next = dock.next?.line {
                    secondLine(next)
                        .lineLimit(1)
                } else if let rest {
                    secondLine(rest)
                        .wholeText()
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
                let label = Label("Next", systemImage: "arrow.right")
                    .labelStyle(TrailingIcon())
                if dock.kind == .sent { label.prominentInk() } else { label }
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
                Label(action.label, systemImage: AskActionGlyph.symbol(action.op))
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
                    UnitLine(text: bar.line)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
                .layoutPriority(1)
                Spacer(minLength: 8)
                Button(action: open) {
                    Text(bar.open)
                        .prominentInk()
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
            if wide { row(wide: true).modifier(BarGround(radius: 30)) }
            row(wide: false).modifier(BarGround(radius: 30))
            VStack(spacing: 6) {
                if footer.sent == nil { openLines(wide: false) }
                row(wide: false, separate: true)
            }
            .padding(.vertical, 8)
            .modifier(BarGround(radius: 22))
        }
        .font(.subheadline.weight(.semibold))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("askdoc.answer")
    }

    /// The document runs under the bar, so its text must not show through the count.
    private struct BarGround: ViewModifier {
        let radius: CGFloat

        func body(content: Content) -> some View {
            content
                .padding(.leading, 18)
                .padding(.trailing, 8)
                .frame(maxWidth: .infinity, minHeight: 60)
                .background(Color.surface1, in: .rect(cornerRadius: radius))
                .overlay { RoundedRectangle(cornerRadius: radius).strokeBorder(Color.border, lineWidth: 1) }
        }
    }

    private func row(wide: Bool, separate: Bool = false) -> some View {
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
                            .prominentInk()
                    }
                    .buttonStyle(.glassProminent)
                    .fixedSize()
                    .accessibilityIdentifier("askdoc.answer.nextSession")
                }
            } else {
                if !separate {
                    openLines(wide: wide).layoutPriority(1)
                    Spacer(minLength: 4)
                }
                if wide, change == nil, footer.canSkip, let skip = footer.skip {
                    Button(skip, action: self.skip).disabled(busy)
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
                    Button(change.cancel, action: cancel)
                    .buttonStyle(.glass)
                    .lineLimit(1)
                    .fixedSize()
                    .disabled(busy)
                    .keyboardShortcut(.cancelAction)
                    .accessibilityLabel(change.cancel)
                    .accessibilityIdentifier("askdoc.answer.cancel")
                }
                if let button = footer.send {
                    Button(action: send) {
                        Group {
                            if separate {
                                Text(button.label).lineLimit(2).minimumScaleFactor(0.75)
                            } else { Text(button.label) }
                        }
                        .prominentInk()
                    }
                        .buttonStyle(.glassProminent)
                        .fixedSize(horizontal: !separate, vertical: true)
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
                .wholeText()
            HStack(spacing: 6) {
                if wide || change == nil {
                    AskDots(bars: footer.bars)
                }
                if let second = wide || urgent ? footer.second(urgent: urgent) : footer.short ?? footer.comments {
                    UnitLine(text: second)
                        .font(.caption)
                        .foregroundStyle(urgent ? Color.warningInk : Color.captionInk)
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
                UnitLine(text: wide ? sent.line : sent.short ?? String(sent.line.prefix { $0 != "·" }).trimmingCharacters(in: .whitespaces))
            }
            .font(.subheadline.weight(.semibold))
            Text(sent.next.map { sent.nextLabel + " " + $0.label.trimmingCharacters(in: CharacterSet(charactersIn: "→ ")) } ?? sent.none)
                .font(.caption)
                .foregroundStyle(Color.captionInk)
                // The next session has a title of its own; the rest are our words.
                .lineLimit(sent.next == nil ? nil : 1)
                .fixedSize(horizontal: false, vertical: true)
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

struct LiveAskDocument: View {
    let node: SDUINode
    let context: SDUIContext
    @State private var ask = DocumentAsk()
    @State private var urgent = false
    @State private var barHeight = 120.0
    @State private var figure: DocumentFigure?
    @Environment(\.chatSeat) private var seat
    @Environment(\.canCloseDecisionDoc) private var close
    @Environment(\.objectQueue) private var queue
    @Environment(\.horizontalSizeClass) private var size
    @Environment(\.colorScheme) private var scheme
    @Environment(\.openURL) private var openURL
    @Environment(AppNavigation.self) private var navigation

    private var pad: Bool { PadLayout.on(size) }
    private var online: Bool { seat?.screens.computer.line != nil }
    private var state: AskDocState? {
        guard let raw = node.string("ask") else { return nil }
        return try? JSONDecoder().decode(AskDocState.self, from: Data(raw.utf8))
    }

    private var drafts: [String] {
        guard state?.readOnly == false else { return [] }
        return (node.props["draftEdits"]?.objectValue ?? [:]).sorted { $0.key < $1.key }.compactMap { $0.value.stringValue }
    }

    private var typed: [String] {
        (node.props["typedEdits"]?.objectValue ?? [:]).values.compactMap(\.stringValue)
    }

    private var preview: String? {
        guard let id = node.id, let raw = node.string("ask"),
              var body = (try? JSONDecoder().decode(JSONValue.self, from: Data(raw.utf8)))?.objectValue else { return nil }
        let queued = queue.filter { $0.act.node == id }.compactMap { $0.act.value?.stringValue }
        body["queuedEdits"] = .array(queued.compactMap { DocumentEdit(id, $0)?.event })
        body["localEdits"] = .array(drafts.compactMap { DocumentEdit(id, $0)?.event })
        let encoder = JSONEncoder()
        encoder.outputFormatting = .sortedKeys
        return (try? encoder.encode(body)).map { String(decoding: $0, as: UTF8.self) }
    }

    private var theme: DocumentTheme {
        var theme = DocumentTheme.phone(dark: scheme == .dark)
        if pad {
            theme.top = 0
            theme.inset = PadLayout.margin
            theme.column = PadLayout.measure
        }
        theme.bottom = barHeight
        theme.nativeChrome = true
        return theme
    }

    var body: some View {
        let content = DocumentContent(path: node.string("path") ?? "", html: node.string("html") ?? "",
                                      rev: Int(node.props["rev"]?.numberValue ?? 1), anchor: node.string("anchor"),
                                      kind: .ask, remote: true, ask: preview)
        DocumentWebView(content: content, theme: theme, size: .fill, find: seat?.find,
                        onAsk: handle, ask: ask, typed: typed, onEnlarge: { figure = $0 }, menuItem: context.askPersonItem(node), onLink: follow)
            .ignoresSafeArea(.container, edges: [.top, .bottom])
            .background(Color.plainGround.ignoresSafeArea())
            .navigationDestination(item: $figure) { FigureScreen(figure: $0) }
            .toolbar {
                let items = state?.menuItems ?? []
                if !items.isEmpty || node.askPerson != nil {
                    ToolbarItem(placement: .topBarTrailing) {
                        Menu {
                            if node.askPerson != nil { AskPersonButton(node: node, context: context) }
                            ForEach(items, id: \.op) { item in
                                Button(item.label, role: item.danger ? .destructive : nil) { ask.menu(item.op) }
                            }
                            .disabled(!online)
                        } label: { Label("Document", systemImage: "ellipsis") }
                        .disabled(!online && node.askPerson == nil)
                    }
                }
            }
            .safeAreaInset(edge: .bottom) {
                VStack(spacing: 8) {
                    QueueRows(entries: queue, bordered: true)
                    if !online {
                        Text("Connect to send answers.")
                            .font(.footnote)
                            .modifier(QueueGround(bordered: true))
                    }
                    if !navigation.typing, let draft = drafts.first {
                        let fields = AskEvent.fields(draft)
                        HStack {
                            Text(fields["text"] ?? "").lineLimit(2)
                            Spacer()
                            Button("Send") { handle(draft) }
                                .disabled((!online && ["other", "text"].contains(fields["op"])) || seat?.drawn?.acting != nil)
                        }
                        .modifier(QueueGround(bordered: true))
                    } else if !navigation.typing, let state, let footer = state.footer {
                        AskAnswerBar(footer: footer, urgent: urgent, wide: pad, busy: !online || seat?.drawn?.acting != nil,
                                     next: { if let target = footer.next?.target { ask.focus(target) } },
                                     send: {
                            Task {
                                let saved = await ask.commit()
                                if footer.send?.ready == true { post("send") }
                                else if !saved, let target = footer.next?.target { urgent = true; ask.focus(target, urgent: true) }
                            }
                        }, skip: {
                            Task {
                                _ = await ask.commit()
                                post("skipRest")
                            }
                        }, nextSession: {
                            if let id = footer.sent?.next?.session { navigation.openSession(id, in: seat?.screens.key) }
                        }, back: { if close == nil { navigation.pop() } }, change: state.change, cancel: { post("cancelChange") })
                    }
                }
                .frame(maxWidth: pad ? PadLayout.measure : .infinity)
                .padding(.horizontal, pad ? PadLayout.margin : 12)
                .frame(maxWidth: .infinity, alignment: .leading) // the text of the document starts at the left margin
                .onGeometryChange(for: Double.self) { $0.size.height } action: { height in
                    // The bar is away while the user types. The place under the text stays, so the text does not move.
                    if !navigation.typing { barHeight = height }
                }
            }
    }

    private func post(_ op: String) { handle(AskEvent.json(["op": op])) }

    private func handle(_ json: String) {
        let fields = AskEvent.fields(json)
        let op = fields["op"] ?? ""
        let edit = node.id.flatMap { DocumentEdit($0, json) }
        if let edit, edit.isTyped {
            context.draft?(edit.key, edit.isDropped ? .null : .string(json))
            return
        }
        if op == "copy" { UIPasteboard.general.string = fields["text"]; return }
        if op == "back" { if close == nil { navigation.pop() }; return }
        if op == "asideOpen", let id = fields["session"] { navigation.openSession(id, in: seat?.screens.key); return }
        let action: String
        switch op {
        case "comment": action = "submit"
        case "note", "docNote": action = "tap"
        default: action = "change"
        }
        if let edit {
            context.draft?(edit.key, .string(json))
            if action == "change" && !online { return }
        }
        ask.post(json) {
            guard let seat, let id = node.id else { return false }
            if action == "change" && !online {
                seat.problem = "Connect to send answers."
                return false
            }
            if DecisionAskDoc.closes(op), close?() == false { return false }
            seat.send(id, action, .string(json))
            return true
        }
    }

    private func follow(_ link: DocumentLink) {
        switch link {
        case .doc(let path, let anchor):
            context.run { await $0.fire(node, .named("openDoc", .string(anchor.map { "\(path)#\($0)" } ?? path))) }
        case .external(let url): openURL(url)
        case .file, .anchor, .ignore: break
        }
    }
}
