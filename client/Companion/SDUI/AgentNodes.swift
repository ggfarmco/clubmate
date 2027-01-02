import SwiftUI

import ClubmateClient
import ClubmateShared
import CompanionKit

struct TranscriptNode: View {
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.sduiInScroll) private var inScroll

    @Environment(\.chatKeyboard) var keyboard
    @Environment(\.chatPanes) var panes
    @Environment(\.transcriptActive) var active
    @Environment(\.horizontalSizeClass) private var size
    @Environment(AppNavigation.self) var navigation
    @State var cursor: String?
    @State var jump: TranscriptJump?
    @State var page = TranscriptPage()
    @State var scope = UUID().uuidString
    var preview: Int { PadLayout.on(size) ? 3 : 0 }
    /// The space over the first row and under the last one.
    static let margin: CGFloat = 12

    enum Part: Identifiable {
        case node(SDUIChild)
        case tools([SDUIChild])

        var id: String {
            switch self {
            case .node(let child): child.id
            case .tools(let cards): "tools:" + (cards.first?.id ?? "")
            }
        }

        func contains(_ id: String) -> Bool {
            switch self {
            case .node(let child): child.id == id
            case .tools(let cards): cards.contains { $0.id == id }
            }
        }
    }

    private struct Anchor: Equatable {
        let id: String
        let rev: Int
    }

    /// The room that the chat has: its own height and what the bars and the field take of it.
    private struct Room: Equatable {
        let height: CGFloat
        let top: CGFloat
        let bottom: CGFloat
        let end: CGFloat

        func isSame(_ other: Room) -> Bool {
            abs(height - other.height) < 0.5 && abs(top - other.top) < 0.5 && abs(bottom - other.bottom) < 0.5
        }
    }

    /// Not observed: no view draws it.
    private final class Reading {
        var atEnd = true
        var scrolls = false
    }

    private static let end = "transcript.end"
    @State private var reading = Reading()
    @State private var scrolled: Anchor?
    @State private var position: String?
    @Environment(\.chatSeat) var seat
    @Environment(\.materialTarget) var target

    private var anchor: Anchor? {
        guard let id = node.string("anchor") else { return nil }
        return Anchor(id: id, rev: node.props["anchorRev"]?.numberValue.flatMap { Int(exactly: $0) } ?? 0)
    }

    private static func folds(_ node: SDUINode) -> Bool {
        node.type == "toolCard" && node.string("status") != "failed" && node.bool("standalone") != true
    }

    var parts: [Part] {
        var parts: [Part] = []
        var run: [SDUIChild] = []
        func close() {
            if run.count == 1 { parts.append(.node(run[0])) } else if run.count > 1 { parts.append(.tools(run)) }
            run = []
        }
        for child in node.identifiedChildren {
            if child.node.type == "toolCard", let group = child.node.string("group") {
                if run.first?.node.string("group") != group { close() }
                run.append(child)
            } else if Self.folds(child.node) {
                if run.first?.node.string("group") != nil { close() }
                run.append(child)
            } else {
                close()
                parts.append(.node(child))
            }
        }
        close()
        return parts
    }

    var body: some View {
        if inScroll {
            column
        } else {
            ScrollViewReader { proxy in
                ScrollView {
                    VStack {
                        edge(true)
                        column
                        edge(false)
                    }
                    .chatColumn()
                    .padding(.vertical, Self.margin)
                    .background { TranscriptViewport(page: page) }
                    Color.clear.frame(height: 0).id(Self.end)
                }
                .onScrollPhaseChange { _, phase in reading.scrolls = phase == .interacting || phase == .decelerating }
                .onScrollGeometryChange(for: Room.self) { chat in
                    Room(height: chat.containerSize.height, top: chat.contentInsets.top, bottom: chat.contentInsets.bottom,
                         end: (chat.contentSize.height + chat.contentInsets.bottom - chat.contentOffset.y - chat.containerSize.height).rounded())
                } action: { old, new in
                    // A row over the field or the keyboard takes room from below: who reads the end keeps it in view.
                    if old.isSame(new) || reading.scrolls { return reading.atEnd = new.end <= Self.margin }
                    if reading.atEnd, node.bool("top") != true { proxy.scrollTo(Self.end, anchor: .bottom) }
                }
                .background {
                    KeyCatcher(listens: active, settled: true, commands: []) { key($0, proxy: proxy) }
                        .accessibilityHidden(true)
                }
                .onChange(of: blocks, initial: true) { old, new in follow(old, new, proxy: proxy) }
                .task(id: jump) { [jump] in
                    guard let jump, let list = node.id, !Task.isCancelled else { return }
                    await more(jump.older)
                    // A failed/offline read must not start another request on a later frame.
                    guard !Task.isCancelled, self.jump == jump else { return }
                    let rows = seat?.drawn?.tree?.node(list)?.children
                    if (jump.older ? rows?.first : rows?.last)?.id == jump.boundary { self.jump = nil }
                }
                .onDisappear { jump = nil; FoldStore.shared.prune(scope: scope, keep: []) }
                .defaultScrollAnchor(node.bool("top") == true ? .top : .bottom)
                // The field gets its height after the first layout, and that must not take the chat from its row to the end.
                .defaultScrollAnchor(node.bool("top") == true || anchor != nil ? .top : .bottom, for: .initialOffset)
                .scrollPosition(id: $position, anchor: .top)
                .onChange(of: position) { _, row in
                    if let id = node.id { seat?.drawn?.readingRows[id] = row }
                }
                .task(id: [target?.wrappedValue, node.children.first?.id]) {
                    guard let id = target?.wrappedValue else { return }
                    if let part = parts.first(where: { $0.contains(id) }) {
                        proxy.scrollTo(part.id, anchor: .center)
                        target?.wrappedValue = nil
                    } else if node.bool("hasBefore") == true {
                        await more(true)
                    } else if node.bool("top") == true, let list = node.id {
                        seat?.send(list, "expand", nil)
                    } else {
                        seat?.problem = "This message is no longer available."
                        target?.wrappedValue = nil
                    }
                }
                .scrollDismissesKeyboard(.interactively)
                .environment(\.sduiInScroll, true)
                .onChange(of: anchor, initial: true) { _, anchor in
                    scroll(to: anchor, with: proxy)
                }
            }
        }
    }

    @ViewBuilder private func edge(_ older: Bool) -> some View {
        if node.bool(older ? "hasBefore" : "hasAfter") == true {
            Button(older ? "Show earlier messages" : "Show newer messages") {
                Task { await more(older) }
            }
        }
    }

    func more(_ older: Bool) async {
        guard let seat, let model = seat.drawn, let id = node.id,
              node.bool(older ? "hasBefore" : "hasAfter") == true else { return }
        await seat.screens.client.more(model.ref, list: id, older ? .older : .newer)
    }

    private func scroll(to anchor: Anchor?, with proxy: ScrollViewProxy) {
        guard let anchor, scrolled != anchor else { return }
        scrolled = anchor
        guard let part = parts.first(where: { $0.contains(anchor.id) }) else { return }
        Task { proxy.scrollTo(part.id, anchor: .top) }
    }

    private var column: some View {
        LazyVStack(alignment: .leading, spacing: 14) {
            ForEach(parts) { part in
                Group {
                    switch part {
                    case .node(let child): SDUINodeView(node: child.node, context: context)
                    case .tools(let cards): ToolCardGroup(cards: cards, context: context, rows: ToolGroupRows(cards, group: part.id, preview: preview))
                    }
                }
                .blockMark(part.id, selected: cursor)
                .id(part.id)
            }
        }
        .scrollTargetLayout()
        .environment(\.foldScope, scope)
        .environment(\.transcriptMark, cursor)
        .environment(\.chatAsideAction, node.string("asideAction"))
        .environment(\.chatAskPerson, node.askPerson == nil ? nil : SDUINode(type: node.type, id: node.id))
    }
}

struct MessageNode: View {
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.sduiInset) private var inset

    @Environment(\.chatAsideAction) private var asideAction
    @Environment(\.chatAskPerson) private var askPerson

    @State private var rewinding = false
    @Environment(\.chatSeat) private var seat

    private var attachments: [String] {
        (node.props["attachments"]?.arrayValue ?? []).compactMap { value in
            guard let path = value["path"]?.stringValue, value["kind"]?.stringValue != "image" || node.images.isEmpty else { return nil }
            guard value["kind"]?.stringValue == "selection", let start = value["startLine"]?.numberValue, let end = value["endLine"]?.numberValue else { return path }
            return "\(path) · lines \(Int(start))–\(Int(end))"
        }
    }

    private var thought: String {
        guard let seconds = node.props["seconds"]?.numberValue else { return "Thinking" }
        let value = max(Int(seconds), 1)
        return value < 60 ? "Thought for \(value) s" : "Thought for \(value / 60) min"
    }

    private var session: String {
        guard let id = node.id, let range = id.range(of: "/msg/") else { return "" }
        return String(id[..<range.lowerBound])
    }

    private var entry: String {
        guard let id = node.id, let range = id.range(of: "/msg/") else { return "" }
        return String(id[range.upperBound...])
    }

    private var gate: GateMessage? {
        guard MessageRole(node.string("role")) == .user, let value = node.props["gate"], let data = try? JSONEncoder().encode(value) else { return nil }
        return (try? JSONDecoder().decode(GateMessage.self, from: data)).flatMap { $0.groups.isEmpty ? nil : $0 }
    }

    var body: some View {
        let text = node.string("text") ?? ""
        let gate = self.gate
        Group {
            switch MessageRole(node.string("role")) {
            case .user:
                if let gate {
                    GateMessageBubble(message: gate)
                } else {
                    SentTimeStamp(at: node.sentAt, key: node.id, edge: .trailing) {
                        UserBubble(text: text, fromAgent: node.string("from")?.isEmpty == false, spoken: node.bool("spoken") == true, images: [], refs: node.images, entry: entry, files: attachments, key: node.id)
                            .environment(\.imageSession, session)
                    }
                }
            case .thought: ThoughtView(key: node.id, text: text, title: thought, open: node.bool("open") == true)
            case .agent:
                if let to = node.props["handoff"]?.objectValue.map({ $0["to"]?.stringValue ?? "" }), let id = node.id {
                    HandoffRow(key: id, title: Handoff.title(to: to, text: text)) { agent(text) }
                } else {
                    SentTimeStamp(at: node.sentAt, key: node.id, edge: .leading) { agent(text) }
                }
            }
        }
        .padding(.horizontal, inset)
        .contextMenu {
            if let asideAction, !text.isEmpty {
                Button("Ask aside", systemImage: "bubble.left") {
                    context.run { await $0.fire(node, .named(asideAction, .object(["quote": .string(text)]))) }
                }
            }
            if let askPerson, !text.isEmpty {
                AskPersonButton(node: askPerson, context: context, quote: text)
            }
            Button("Copy", systemImage: "doc.on.doc") { UIPasteboard.general.string = text }
            ShareLink(item: text)
            if node.props["rewind"]?.numberValue != nil {
                Button("Rewind", role: .destructive) { rewinding = true }
                    .disabled(seat?.screens.computer.line == nil)
            }
        }
        .confirmationDialog("Rewind to this message?", isPresented: $rewinding) {
            if let turn = node.props["rewind"] {
                Button("Rewind", role: .destructive) {
                    context.run { await $0.fire(node, .named("rewind", .object(["turn": turn]))) }
                }
            }
        }
    }

    private func agent(_ text: String) -> some View {
        AgentMessage(cards: node.docCards, entry: entry, images: node.images) { MarkdownView(text: text, docLinks: node.docLinks, imageLinks: node.imageLinks, taskLinks: node.taskLinks, cardLinks: node.cardLinks) }
            .environment(\.openDoc, Opener(key: node.id ?? "") { target in
                context.run { await $0.fire(node, .named("openDoc", .string(target))) }
            })
            .environment(\.imageSession, session)
    }
}

struct PlanNode: View {
    let node: SDUINode
    @Environment(\.sduiInset) private var inset

    var body: some View {
        PlanCard(items: (node.props["entries"]?.arrayValue ?? []).map(PlanItem.init), key: node.id)
            .padding(.horizontal, inset)
    }
}

struct ToolCardNode: View {
    let node: SDUINode
    let context: SDUIContext
    @Fold private var expanded: Bool
    init(node: SDUINode, context: SDUIContext) {
        self.node = node
        self.context = context
        _expanded = Fold(node.id)
    }
    @Environment(\.sduiInset) private var inset

    var body: some View {
        ToolCardLine(node: node, context: context, expanded: $expanded)
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .background(Color.surface1, in: .rect(cornerRadius: 20))
            .overlay {
                if node.failedCall {
                    RoundedRectangle(cornerRadius: 20).strokeBorder(Color.danger.opacity(0.5), lineWidth: 1)
                }
            }
            .padding(.horizontal, inset)
    }
}

/// What a group of calls shows, for the view and for the cursor of the keyboard. A wide iPad has no header: the first calls
/// stand alone, and a row under them shows the rest.
struct ToolGroupRows {
    private let cards: [SDUIChild]
    private let preview: Int
    /// The id of the header or of the row under the calls: its fold, its mark and its place in the scroll.
    let id: String

    init(_ cards: [SDUIChild], group: String, preview: Int) {
        self.cards = cards
        self.preview = preview
        id = preview > 0 ? "more:" + group : group
    }

    var headed: Bool { preview == 0 }
    var folds: Bool { cards.count > preview }

    func shown(_ open: Bool) -> ArraySlice<SDUIChild> { cards.prefix(open || !folds ? cards.count : preview) }

    var hidden: ArraySlice<SDUIChild> { cards.dropFirst(folds ? preview : cards.count) }
}

struct ToolCardGroup: View {
    let cards: [SDUIChild]
    let context: SDUIContext
    let rows: ToolGroupRows
    @Fold private var expanded: Bool
    @Environment(\.foldScope) private var scope
    @Environment(\.transcriptMark) private var mark

    init(cards: [SDUIChild], context: SDUIContext, rows: ToolGroupRows) {
        self.cards = cards
        self.context = context
        self.rows = rows
        _expanded = Fold(rows.id)
    }
    @Environment(\.sduiInset) private var inset

    private func running(_ cards: some BidirectionalCollection<SDUIChild>) -> SDUINode? {
        cards.last { ToolStatus($0.node.string("status") ?? "pending").isOpen }?.node
    }

    private var failed: Int { rows.hidden.count { $0.node.failedCall } }

    @ViewBuilder private func runningIcon(_ running: SDUINode?) -> some View {
        if let icon = running?.string("statusIcon") {
            Image(systemName: icon).foregroundStyle(Color.captionInk)
        } else if running != nil {
            ProgressView().controlSize(.small)
        }
    }

    private var arrow: some View {
        Image(systemName: "chevron.right")
            .font(.caption.weight(.semibold))
            .foregroundStyle(Color.faint)
            .rotationEffect(.degrees(expanded ? 90 : 0))
    }

    private var header: some View {
        let running = running(cards)
        return Button {
            Motion.disclose { expanded.toggle() }
        } label: {
            HStack(spacing: 12) {
                Image(systemName: "square.stack.3d.up")
                    .foregroundStyle(Color.captionInk)
                    .frame(width: 22)
                VStack(alignment: .leading, spacing: 2) {
                    Text("\(cards.count) actions")
                        .font(.callout)
                    if !expanded {
                        Text((running ?? cards.last?.node)?.callTitle(.footnote) ?? "")
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                }
                Spacer(minLength: 6)
                runningIcon(running)
                arrow
            }
            .frame(minHeight: 36)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
    }

    private var more: some View {
        let running = running(rows.hidden)
        return Button {
            Motion.disclose { expanded.toggle() }
        } label: {
            HStack(spacing: 12) {
                Text(expanded ? "Show less" : "Show all \(cards.count)")
                    .font(.callout)
                    .foregroundStyle(Color.accent)
                Spacer(minLength: 6)
                if !expanded {
                    if failed > 0 {
                        Text("\(failed) failed").foregroundStyle(Color.dangerInk)
                    }
                    if running != nil {
                        HStack(spacing: 6) {
                            runningIcon(running)
                            Text("Running").foregroundStyle(Color.captionInk)
                        }
                    }
                }
                arrow
            }
            .font(.footnote)
            // Under the titles of the calls.
            .padding(.leading, 30)
            .frame(minHeight: 36)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("tools.more")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if rows.headed { header }
            ForEach(rows.shown(expanded)) { card in
                ToolCardLine(node: card.node, context: context, expanded: Binding(
                    get: { FoldStore.shared.isOpen(card.id, false, scope: scope) },
                    set: { FoldStore.shared.set(card.id, $0, scope: scope) }
                ))
                .blockMark(card.id, selected: mark)
                .id(card.id)
            }
            if !rows.headed, rows.folds {
                more
                    .blockMark(rows.id, selected: mark)
                    .id(rows.id)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .background(Color.surface1, in: .rect(cornerRadius: 20))
        .overlay {
            if !rows.headed, failed > 0 {
                RoundedRectangle(cornerRadius: 20).strokeBorder(Color.danger.opacity(0.5), lineWidth: 1)
            }
        }
        .padding(.horizontal, inset)
    }
}

extension SDUINode {
    /// A call that failed by itself. One with a line of its own state says there what happened.
    var failedCall: Bool { string("status") == "failed" && string("statusLine") == nil }

    /// The title of a call, with the words between backticks as code.
    func callTitle(_ style: Font.TextStyle) -> AttributedString {
        let title = string("title") ?? ""
        guard ToolKind(string("kind")) != .execute else {
            // The whole title is a command, so a backtick inside it belongs to the shell.
            let whole = title.count > 2 && title.first == "`" && title.last == "`" && title.count(where: { $0 == "`" }) == 2
            return AttributedString(whole ? String(title.dropFirst().dropLast()) : title)
        }
        let parts = title.split(separator: "`", omittingEmptySubsequences: false)
        var text = AttributedString()
        for (index, part) in parts.enumerated() {
            if index.isMultiple(of: 2) {
                text += AttributedString(part)
            } else if index == parts.count - 1 || part.isEmpty {
                text += AttributedString("`" + part + (index == parts.count - 1 ? "" : "`"))
            } else {
                var code = AttributedString(part)
                code.font = .mono(style)
                code.backgroundColor = .surface2
                text += code
            }
        }
        return text
    }
}

struct ToolCardLine: View {
    let node: SDUINode
    let context: SDUIContext
    @Binding var expanded: Bool
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.chatSeat) private var seat
    @State private var output: Output?
    @State private var failure: String?

    private struct Output: Identifiable {
        let id = UUID()
        let lines: [String]
    }

    private struct Action: Identifiable {
        let action: String
        let label: String
        let icon: String?
        let value: JSONValue

        var id: String { action }
    }

    private var kind: ToolKind { ToolKind(node.string("kind")) }
    private var status: ToolStatus { ToolStatus(node.string("status") ?? "pending") }
    private var statusLine: String? { node.string("statusLine") }
    private var format: String? { node.props["body"]?["format"]?.stringValue }
    private var text: String { node.props["body"]?["text"]?.stringValue ?? "" }

    private var actions: [Action] {
        (node.props["actions"]?.arrayValue ?? []).compactMap { value in
            guard let action = value["action"]?.stringValue, let label = value["label"]?.stringValue else { return nil }
            return Action(action: action, label: label, icon: value["icon"]?.stringValue, value: value["value"] ?? .null)
        }
    }

    private var hasDetails: Bool {
        !text.isEmpty || !actions.isEmpty
    }

    private func header(word: String?) -> some View {
        HStack(spacing: 10) {
            Image(systemName: kind.symbol)
                .foregroundStyle(Color.captionInk)
                .frame(width: 20)
            Text(node.callTitle(.callout))
                .font(kind == .execute ? .mono(.callout) : .callout)
                .lineLimit(1)
                .truncationMode(.middle)
                .foregroundStyle(node.failedCall ? Color.danger : status == .cancelled ? Color.captionInk : .primary)
                // The command gives way to the status word, down to this width.
                .frame(minWidth: 0, idealWidth: word == nil ? nil : 120, alignment: .leading)
            Spacer(minLength: 6)
            if format == "diff" {
                ChangeCounts(changes: SDUIDiff.changes(text))
            }
            if let word {
                HStack(spacing: 4) {
                    if let icon = node.string("statusIcon") { Image(systemName: icon) }
                    Text(word).lineLimit(1)
                }
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .fixedSize()
            } else if statusLine != nil {
                if let icon = node.string("statusIcon") {
                    Image(systemName: icon).foregroundStyle(Color.captionInk)
                }
            } else {
                ToolStatusIcon(status: status)
            }
            if hasDetails {
                Image(systemName: "chevron.right")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(Color.faint)
                    .rotationEffect(.degrees(expanded ? 90 : 0))
            }
        }
        .frame(minHeight: 28)
        .contentShape(.rect)
    }

    @ViewBuilder
    private var slotLine: some View {
        if let statusLine {
            UnitLine(text: statusLine)
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .padding(.leading, 30)
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                guard hasDetails else { return }
                Motion.disclose { expanded.toggle() }
            } label: {
                if statusLine != nil, sizeClass == .regular, let word = node.string("statusWord") {
                    ViewThatFits(in: .horizontal) {
                        header(word: word)
                        VStack(alignment: .leading, spacing: 8) {
                            header(word: nil)
                            slotLine
                        }
                        .contentShape(.rect)
                    }
                } else {
                    header(word: nil)
                }
            }
            .buttonStyle(.plain)
            if sizeClass != .regular {
                slotLine
            }
            if expanded {
                if let held = node.props["slotHeld"]?.objectValue, let title = held["title"]?.stringValue {
                    Text((["Held by " + title] + [held["rest"]?.stringValue].compactMap { $0 }).joined(separator: " · "))
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
                if let wait = node.string("slotWait") {
                    Text(wait)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
                if format == "diff" {
                    SDUIDiff(text: text)
                } else if !text.isEmpty {
                    CodeBlock(text: text)
                }
                if node.bool("truncated") == true {
                    Text("Output truncated")
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
                if let failure {
                    Text(failure)
                        .font(.footnote)
                        .foregroundStyle(Color.danger)
                }
                if !actions.isEmpty {
                    FlowLayout(spacing: 8) {
                        ForEach(actions) { action in
                            Button {
                                if action.action == "showAll", let ref = action.value.stringValue, ref.hasPrefix("blob:"), seat?.drawn != nil {
                                    showAll(ref)
                                } else {
                                    context.run { await $0.fire(node, .named(action.action, action.value)) }
                                }
                            } label: {
                                Label(action.label, systemImage: action.icon ?? "arrow.up.right")
                                    .font(.footnote.weight(.semibold))
                                    .padding(.horizontal, 14)
                                    .frame(minHeight: 36)
                                    .background(Color.surface2, in: .capsule)
                                    .frame(minHeight: 44)
                                    .contentShape(.rect)
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
            }
        }
        .sheet(item: $output) { output in
            NavigationStack {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(Array(output.lines.enumerated()), id: \.offset) { _, line in
                            Text(line.isEmpty ? " " : line)
                                .font(.mono(.footnote))
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                    }
                    .textSelection(.enabled)
                    .padding()
                }
                .navigationTitle("Output")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { self.output = nil }
                    }
                }
            }
        }
    }

    private func showAll(_ ref: String) {
        guard let seat, let page = seat.drawn?.ref else { return }
        failure = nil
        Task {
            do {
                let data = try await seat.screens.client.blob(ref, of: page).data
                output = Output(lines: String(decoding: data, as: UTF8.self).components(separatedBy: "\n"))
            } catch { failure = error.localizedDescription }
        }
    }
}

struct PermissionCardNode: View {
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.chatSeat) private var seat
    @Environment(\.verticalSizeClass) private var height
    @Environment(\.horizontalSizeClass) private var size
    @Environment(\.dockRoom) private var room
    /// The height of the foot with Allow once on a row of its own.
    @State private var tallFoot: CGFloat = 0
    @State private var titleHeight: CGFloat = 0
    @State private var lineHeight: CGFloat = 0
    @State private var codeHeight: CGFloat = 0
    @State private var always: Option?
    @Environment(\.chatKeyboard) private var keyboard
    private var requestKey: String? {
        guard let seat, seat.screens.computer.line != nil, outcome == nil, node.bool("disabled") != true,
              let request = node.string("request"), !request.isEmpty,
              seat.drawn?.tree?.children.contains(where: { $0.id == node.id && $0.type == "permissionCard" }) == true else { return nil }
        return request
    }
    @State private var showingAll = false
    @Environment(\.sduiInset) private var inset

    struct Option: Identifiable {
        let id: String
        let label: String
        let kind: PermissionKind
        let menu: Bool
        let rule: String?
        let scope: String?
        let confirmTitle: String?
        let confirmText: String?
    }

    private var options: [Option] {
        (node.props["options"]?.arrayValue ?? []).compactMap { value in
            guard let id = value["id"]?.stringValue, let label = value["label"]?.stringValue else { return nil }
            return Option(id: id, label: label, kind: PermissionKind(value["kind"]?.stringValue), menu: value["menu"]?.boolValue == true, rule: value["rule"]?.stringValue, scope: value["scope"]?.stringValue, confirmTitle: value["confirmTitle"]?.stringValue, confirmText: value["confirmText"]?.stringValue)
        }
    }

    private var outcome: String? {
        node.string("outcome").flatMap { $0.isEmpty ? nil : $0 }
    }

    private static let around: CGFloat = 32
    private static let spacing: CGFloat = 12

    private var cut: CardCommand? {
        guard node.string("title") != nil, let command = node.string("command"), !command.isEmpty else { return nil }
        return CardCommand(command)
    }

    /// The height of the title and the whole command, when the card shows all of it and it has to be read before an answer.
    private var whole: CGFloat? {
        guard let cut, cut.hidden == nil, outcome == nil, codeHeight > 0 else { return nil }
        return titleHeight + Self.spacing + codeHeight
    }

    /// A phone on its side has height for one row only. An iPad takes one row when two would hide a part of the command.
    private var oneRow: Bool {
        height == .compact || PadLayout.on(size) && room?.fits(foot: tallFoot, around: Self.around + DockRoom.gap, text: whole) == false
    }

    var body: some View {
        let options = options
        let cut = cut
        let menu = options.filter(\.menu)
        DockCard {
            PinnedAnswers(around: Self.around, start: cut == nil ? nil : titleHeight + Self.spacing + lineHeight,
                          whole: whole) {
                VStack(alignment: .leading, spacing: Self.spacing) {
                    HStack(spacing: 12) {
                        DockBadge(symbol: "hand.raised.fill")
                        Text(node.string("title") ?? node.string("text") ?? "")
                            .font(.title3.weight(.semibold))
                            .lineLimit(3)
                        Spacer(minLength: 0)
                        if !menu.isEmpty, outcome == nil {
                            Menu {
                                ForEach(menu) { option in
                                    Button(option.label, systemImage: option.kind.rejects ? "hand.raised.slash" : "checkmark", role: option.kind.rejects ? .destructive : nil) { tap(option) }
                                }
                            } label: {
                                Image(systemName: "ellipsis")
                                    .font(.body.weight(.semibold))
                                    .foregroundStyle(Color.captionInk)
                                    .frame(width: 44, height: 44)
                                    .contentShape(.rect)
                            }
                            .tint(Color.captionInk)
                            .accessibilityLabel("More Answers")
                        }
                    }
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { titleHeight = $0 }
                    if let cut {
                        CodeBlock(text: cut.shown, wraps: true)
                            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { codeHeight = $0 }
                            .background {
                                CodeBlock.firstLine
                                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { lineHeight = $0 }
                                    .hidden()
                            }
                    } else if let title = node.string("title"), let text = node.string("text"), !text.isEmpty, text != title {
                        Text(text).fixedSize(horizontal: false, vertical: true)
                    }
                    if let caption = node.string("caption"), !caption.isEmpty {
                        Text(caption)
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                            .lineLimit(2)
                    }
                    if let outcome {
                        Label(outcome == "cancelled" ? "Cancelled" : options.first { $0.id == outcome }?.label ?? outcome, systemImage: outcome == "cancelled" ? "xmark" : "checkmark")
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                    } else if let note = node.string("note"), !note.isEmpty {
                        PermissionNote(text: note)
                    }
                }
            } foot: { isCut in
                if outcome == nil || cut?.hidden != nil {
                    foot(options.filter { !$0.menu }, hidden: cut?.hidden ?? (isCut ? "part of the command" : nil), oneRow: oneRow)
                        .background {
                            // Measured also while it is not on the screen, so the choice does not depend on what it shows.
                            if outcome == nil, room != nil, PadLayout.on(size) {
                                foot(options.filter { !$0.menu }, hidden: cut?.hidden, oneRow: false)
                                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { tallFoot = $0 }
                                    .hidden()
                            }
                        }
                }
            }
        }
        .padding(.horizontal, inset)
        .task(id: requestKey) {
            guard let request = requestKey, let keyboard else { return }
            try? await Task.sleep(for: .milliseconds(600))
            guard !Task.isCancelled else { return }
            var keyed: [Int: ChatKeyboard.Choice] = [:]
            for item in node.props["options"]?.arrayValue ?? [] {
                guard let option = options.first(where: { $0.id == item["id"]?.stringValue }),
                      let digit = (1...3).first(where: { item["shortcut"]?.stringValue == "opt+\($0)" }) else { continue }
                keyed[digit] = .init(id: option.id, label: option.label, kind: option.kind)
            }
            keyboard.options = keyed
            keyboard.armed = request
        }
        .onChange(of: requestKey) { old, _ in
            if let old, keyboard?.armed == old { keyboard?.armed = nil }
        }
        .onDisappear { if keyboard?.armed == node.string("request") { keyboard?.armed = nil } }
        .onChange(of: keyboard?.answer) { _, answer in
            guard let answer, requestKey == answer.request, let option = options.first(where: { $0.id == answer.option }) else { return }
            keyboard?.answer = nil
            tap(option)
        }
        .sheet(isPresented: $showingAll) {
            WholeRequestSheet(title: node.string("title") ?? "", command: node.string("command") ?? "")
        }
        .alert(always?.confirmTitle ?? "Always allow?", isPresented: Binding(get: { always != nil }, set: { if !$0 { always = nil } }), presenting: always) { option in
            Button(option.label) { pick(option) }
            Button("Cancel", role: .cancel) {}
        } message: { option in
            Text(option.confirmText ?? [option.rule ?? option.label, option.scope].compactMap { $0 }.joined(separator: "\n"))
        }
        .disabled(node.bool("disabled") == true || (seat != nil && seat?.screens.computer.line == nil))
        if outcome == nil, let seat, seat.screens.computer.line == nil {
            Text("Connect to answer.").font(.footnote).foregroundStyle(Color.captionInk)
        }
    }

    /// What the card does not show of the command stands over the answers, so nobody allows it unseen.
    private func foot(_ buttons: [Option], hidden: String?, oneRow: Bool) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            if let hidden {
                ShowHiddenButton(hidden: hidden) { showingAll = true }
            }
            if outcome == nil {
                let first = ForEach(buttons.prefix(1)) { option in
                    Button { tap(option) } label: {
                        Text(option.label)
                            .font(.headline)
                            .lineLimit(1)
                            .frame(maxWidth: .infinity, minHeight: 50)
                            .foregroundStyle(Color.onAccent)
                            .background(Color.accentColor, in: .capsule)
                            .contentShape(.capsule)
                    }
                    .buttonStyle(.plain)
                }
                let others = ForEach(buttons.dropFirst()) { option in
                    PlainCapsule(title: option.label, tint: option.kind.rejects ? Color.danger : .primary) { tap(option) }
                }
                ViewThatFits(in: .horizontal) {
                    if oneRow { HStack(spacing: 10) { first; others } }
                    VStack(spacing: 10) {
                        first
                        HStack(spacing: 10) { others }
                    }
                    VStack(spacing: 10) { first; others }
                }
            }
        }
        .fixedSize(horizontal: false, vertical: true)
    }

    private func tap(_ option: Option) {
        if option.kind == .allowAlways { always = option } else { pick(option) }
    }

    private func pick(_ option: Option) {
        guard node.bool("disabled") != true else { return }
        let request = node.string("request") ?? ""
        context.run { await $0.fire(node, .permission(request: request, option: option.id)) }
    }
}

struct ComposerNode: View {
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.chatSeat) private var seat
    @State private var attachments: [ComposerAttachment] = []
    @Environment(\.chatEditorFocus) private var editorFocus
    @Environment(\.chatPanes) private var panes
    @Environment(AppNavigation.self) private var navigation
    @State private var focused = false
    @State private var caret = ComposerCaret()
    @State private var uploading = false
    @State private var failure: String?
    @State private var failures = AttachmentFailures()

    private var running: Bool { node.bool("running") == true }
    private var files: [JSONValue] { node.props["draftFiles"]?.arrayValue ?? [] }

    private func live(_ model: ScreenModel, _ id: String) -> some View {
        let session = model.chatSession
        let draft = Binding<String>(
            get: { model.tree?.node(id)?.string("text") ?? "" },
            set: { model.set(id, .string($0)) }
        )
        let offline = seat?.screens.computer.line == nil
        let sending = uploading || model.acting == id
        let stepOut: (() -> Void)? = panes.map { _ in { navigation.stepOut() } }
        return VStack(alignment: .leading, spacing: 6) {
            if !files.isEmpty {
                ScrollView(.horizontal) {
                    HStack {
                        ForEach(Array(files.enumerated()), id: \.offset) { index, file in
                            Button {
                                var left = files
                                left.remove(at: index)
                                model.set(ScreenModel.composerFiles(id), .array(left))
                            } label: {
                                Label(file["name"]?.stringValue ?? "File", systemImage: "xmark.circle")
                            }
                        }
                    }
                }
            }
            if let lead = node.props["lead"], let text = lead["text"]?.stringValue, let action = lead["action"]?.stringValue {
                AskComposerChip(text: text) { context.run { await $0.fire(node, .named(action, .null)) } }
                    .disabled(offline)
            }
            if let label = node.string("continue"), !label.isEmpty, draft.wrappedValue.isEmpty,
               let dock = model.tree?.children.first(where: { $0.id?.hasPrefix("ask:") == true && $0.id?.hasSuffix("/dock") == true }),
               let key = dock.id {
                Button(label) { seat?.send(key, "submit", nil) }.disabled(offline)
            }
            if node.string("continue") == nil, let suggestion = node.string("suggestion"), !suggestion.isEmpty, draft.wrappedValue.isEmpty {
                SuggestedPrompt(text: suggestion) { draft.wrappedValue = suggestion }
            }
            ComposerView(draft: draft, dictation: session ?? id, attachments: $attachments, focused: editorFocus ?? $focused, caret: caret,
                         session: nil, liveSession: session, sendTitle: node.string("sendLabel") ?? (running && node.bool("steers") != true ? "Queue" : "Send"),
                         hasFiles: !files.isEmpty, enabled: true, blocked: failure ?? failures.text, note: node.string("caption") ?? (running && node.bool("steers") != true ? "Sends after the current turn" : nil),
                         canSend: node.bool("disabled") != true, sending: sending,
                         edge: PadLayout.phoneRow(navigation.layout) ? 0 : 12, hint: node.string("placeholder"), offline: offline,
                         escape: stepOut, go: panes?.go) {
                guard !sending else { return }
                if !attachments.isEmpty { upload(model, id); return }
                let text = draft.wrappedValue
                var fields: [String: JSONValue] = ["text": .string(text)]
                if !files.isEmpty { fields["attachments"] = .array(files) }
                if let page = wikiPage {
                    fields = ChatPage(id: page, title: page).added(to: fields)
                }
                model.set(id, .string(text))
                seat?.send(id, "submit", .object(fields))
            }
        }
        .onChange(of: attachments) { old, items in
            if items.isEmpty { failure = nil }
            failures.keep(items)
            if items.count > old.count && !uploading { upload(model, id) }
        }

    }

    private func upload(_ model: ScreenModel, _ id: String) {
        guard seat?.screens.computer.line != nil else { failure = "Connect to upload attachments."; return }
        let items = attachments
        (failure, failures) = (nil, AttachmentFailures())
        uploading = true
        Task {
            defer { uploading = false }
            guard let upload = try? await AttachmentUpload.send(items, on: { seat?.screens.computer.line }), seat?.drawn === model else { return }
            let current = model.tree?.node(id)
            let previous = current?.props["draftFiles"]?.arrayValue ?? []
            let added = upload.sent.flatMap { item, refs in
                refs.map { JSONValue.object(["ref": .string($0), "name": .string(item.fileName ?? "Photo.jpg"), "kind": .string(item.fileName == nil ? "image" : "file")]) }
            }
            if !added.isEmpty { model.set(ScreenModel.composerFiles(id), .array(previous + added)) }
            let text = current?.string("text") ?? ""
            let annotated = ComposerAttachment.promptText(text, upload.sent.map(\.item))
            if text != annotated {
                // The note of a video goes after the text, and the user goes on at the same place.
                if !text.isEmpty { caret.requested = caret.selection }
                model.set(id, .string(annotated))
            }
            let new = attachments.dropFirst(min(items.count, attachments.count))
            failures = upload.failures
            attachments = upload.failures.items + new
            if !new.isEmpty { Task { self.upload(model, id) } }
        }
    }

    private var wikiPage: String? {
        guard let seat, let drawn = seat.drawn, drawn.behaves.beside, case let ref = drawn.ref, ref.params["owner"] == WikiPluginInfo.id,
              let page = seat.screens.place?.current?.chatPage, ref.params["ref"] == page else { return nil }
        return page
    }

    private var chips: [ContextChip] {
        let source = wikiPage.map { ChatPage(id: $0, title: ($0 as NSString).lastPathComponent).added(to: node) } ?? node
        return (source.props["attachments"]?.arrayValue ?? []).compactMap { value in
            guard value["context"]?.boolValue == true, let kind = value["kind"]?.stringValue, let label = value["path"]?.stringValue else { return nil }
            return ContextChip(id: value["id"]?.stringValue, kind: kind, label: kind == "file" ? (label as NSString).lastPathComponent : label, removable: value["removable"]?.boolValue == true)
        }
    }

    private var contextLabel: String? { node.string("context").flatMap { $0.isEmpty ? nil : $0 } }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if !chips.isEmpty || contextLabel != nil {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(chips, id: \.key) { chip in
                            ContextChipView(chip: chip, open: {
                                if chip.id != ChatPage.chip { context.run { await $0.fire(node, .named("context", chip.openValue)) } }
                            }, remove: { id in
                                if id == ChatPage.chip { seat?.screens.place?.removeChatPage() }
                                else { context.run { await $0.fire(node, .named("detach", .string(id))) } }
                            })
                        }
                        if let contextLabel {
                            ContextToggleView(label: contextLabel) { context.run { await $0.fire(node, .named("context", .null)) } }
                        }
                    }
                }
            }
            if let model = seat?.drawn, let id = node.id {
                live(model, id).id(id)
            }
        }
        .padding(.horizontal, 12)
        .padding(.bottom, 8)
    }
}

struct ContextChip {
    let id: String?
    let kind: String
    let label: String
    let removable: Bool

    var key: String { id ?? kind + label }
    var openValue: JSONValue { id.map { .string($0) } ?? .null }
    var symbol: String {
        switch kind {
        case "review": "checklist"
        case "page": "book"
        default: "doc.text"
        }
    }
}

struct ContextToggleView: View {
    let label: String
    let toggle: () -> Void

    var body: some View {
        Button(action: toggle) {
            Text(label)
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .padding(.horizontal, 12)
                .frame(minHeight: 32)
                .overlay(Capsule().strokeBorder(Color.captionInk.opacity(0.5), style: StrokeStyle(lineWidth: 1, dash: [3, 2])))
                .contentShape(.capsule)
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("composer.context")
    }
}

struct ContextChipView: View {
    let chip: ContextChip
    let open: () -> Void
    let remove: (String) -> Void

    var body: some View {
        HStack(spacing: 6) {
            Button(action: open) {
                Label(chip.label, systemImage: chip.symbol)
                    .font(.footnote)
                    .lineLimit(1)
                    .foregroundStyle(Color.captionInk)
                    .padding(.leading, 12)
                    .padding(.trailing, chip.removable ? 0 : 12)
                    .frame(minHeight: 32)
                    .contentShape(.rect)
            }
            .buttonStyle(.plain)
            if chip.removable, let id = chip.id {
                Button { remove(id) } label: {
                    Image(systemName: "xmark")
                        .font(.caption2.weight(.bold))
                        .foregroundStyle(Color.captionInk)
                        .frame(width: 32, height: 32)
                        .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Leave out \(chip.label)")
            }
        }
        .background(Color.surface2, in: .capsule)
        .accessibilityIdentifier("composer.chip.\(chip.kind)")
    }
}

struct SuggestedPrompt: View {
    let text: String
    let use: () -> Void

    var body: some View {
        Button(action: use) {
            Text("Try \"\(text)\"")
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .multilineTextAlignment(.leading)
                .wholeText()
                .frame(minHeight: 44, alignment: .leading)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .padding(.leading, 4)
        .accessibilityHint("Puts the prompt in the message")
    }
}
