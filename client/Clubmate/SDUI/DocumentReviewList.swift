import AppKit
import SwiftUI

import ClubmateClient
import ClubmateDocument
import ClubmateKit
import ClubmateProtocol

extension EnvironmentValues {
    @Entry var documentThreads: DocumentThreads?
}

/// A line of the page: a thread with its first words and its count, or a question that is not sent and has lost its place.
struct ThreadPlace: Decodable {
    let thread: String
    let lost: Bool
    let draft: Bool?
    let words: String?
    let count: Int?
    /// What the page says of the thread in a few words, and if a change waits for a look of the person.
    let state: String?
    let check: Bool?
}

/// An answer on the screen of the page.
struct ThreadSight: Decodable, Equatable {
    let thread: String
    let message: String
}

struct ThreadRow: Identifiable, Equatable {
    let id: String
    let words: String
    let quote: String
    var state: String?
    var count = 0
    var isUnread = false
    var isResolved = false
    var isCheck = false
    /// Only the person who wrote it reads it.
    var isNote = false
    let isLost: Bool
    let isDraft: Bool

    /// Nil when the app knows nothing of the thread any more: a newer order is on its way.
    init?(_ place: ThreadPlace, view: [String: JSONValue]?, in record: ReviewRecord) {
        (id, isLost, isDraft) = (place.thread, place.lost, place.draft == true)
        if isDraft {
            guard let draft = record.drafts.first(where: { $0.key == place.thread }) else { return nil }
            (words, quote, state) = (Self.first(draft.text), Self.flat(draft.place), "Draft")
            return
        }
        guard let passage = view?["place"] ?? record.sent.first(where: { $0.thread == place.thread })?.place else { return nil }
        (words, quote, count) = (place.words ?? "", Self.flat(passage), place.count ?? 0)
        isUnread = view?["unread"]?.numberValue ?? 0 > 0
        isResolved = view?["state"]?.stringValue == "resolved"
        state = place.state.flatMap { $0.isEmpty ? nil : $0 }
        isCheck = place.check == true
        isNote = count == 0
    }

    private static func first(_ text: String) -> String {
        let line = text.split(whereSeparator: \.isNewline).first.map(String.init) ?? ""
        return line.isEmpty ? "Picture" : line
    }

    private static func flat(_ place: JSONValue?) -> String {
        (place?["quote"]?.stringValue ?? "").split(whereSeparator: \.isWhitespace).joined(separator: " ")
    }
}

/// The threads of the document in the window, for its header, its list and its Esc key. The page on the screen fills it.
@MainActor
@Observable
final class DocumentThreads {
    private(set) var rows: [ThreadRow] = []
    private(set) var open: String?
    /// How many changes wait for a look of the person. The computer counts them.
    private(set) var checks = 0
    private(set) var isHere = false
    /// The page has a menu, a field or a card to leave before the window closes.
    private(set) var takesEscape = false
    var isListed = false
    let notes = DocumentNotes()
    @ObservationIgnored private weak var feed: ReviewFeed?

    var count: Int { rows.count { !$0.isDraft } }

    /// A page without a list still says what Esc leaves in it.
    func join(_ feed: ReviewFeed) {
        if self.feed !== feed { (self.feed, takesEscape) = (feed, false) }
    }

    func show(_ rows: [ThreadRow], open: String?, checks: Int, of feed: ReviewFeed) {
        join(feed)
        if self.rows != rows { self.rows = rows }
        if self.open != open { self.open = open }
        if self.checks != checks { self.checks = checks }
        if !isHere { isHere = true }
    }

    func takes(_ escape: Bool, of feed: ReviewFeed) {
        if self.feed === feed { takesEscape = escape }
    }

    /// The panel can go after its window came, and then the threads are those of the window.
    func leave(_ feed: ReviewFeed) {
        guard self.feed === feed else { return }
        self.feed = nil
        (rows, open, checks, isHere, takesEscape, isListed) = ([], nil, 0, false, false, false)
        notes.leave()
    }

    func leaveList() {
        isListed = false
        feed?.page.takeFocus()
    }

    func go(_ id: String) { feed?.page.go(thread: id) }

    func step(_ delta: Int) { feed?.page.step(delta) }

    func markReviewed() { feed?.page.markReviewed() }

    /// Sends a press of the header or of the list, as `press` of the feed.
    func press(_ op: String, _ value: [String: JSONValue], done: ((JSONValue?) -> Void)? = nil) {
        guard let feed else { return done?(nil) ?? () }
        feed.press(op, value, done: done)
    }

    /// False leaves the key to the page, which has the keys: an input method can need it first.
    func leave(from responder: NSResponder?) -> Bool {
        guard let feed, !feed.page.holds(responder) else { return false }
        feed.page.dismiss()
        return true
    }

    /// Later opens the next question, so a key that is held must not go through them all.
    func later(isHeld: Bool) -> Bool {
        guard let feed, feed.isGuest else { return false }
        if !isHeld { feed.page.later() }
        return true
    }
}

struct DocumentThreadsButton: View {
    @Bindable var threads: DocumentThreads

    @State private var hovering = false
    @Environment(\.theme) private var theme

    private var label: String { threads.count == 1 ? "1 thread" : "\(threads.count) threads" }

    private var check: String? {
        threads.checks == 0 ? nil : "\(threads.checks) need\(threads.checks == 1 ? "s" : "") you · Check edit"
    }
    private var spoken: String {
        [label, threads.rows.contains(where: \.isUnread) ? "unread" : nil, check].compactMap(\.self).joined(separator: ", ")
    }

    var body: some View {
        Button { threads.isListed.toggle() } label: {
            HStack(spacing: theme.spacing.m) {
                // The dot takes no width: an arrow beside this button stays under the pointer when the last answer is read.
                Image(systemName: "bubble.left")
                    .overlay(alignment: .topTrailing) {
                        if threads.rows.contains(where: \.isUnread) { UnreadDot().offset(x: 3, y: -2) }
                    }
                Text(label).lineLimit(1)
                if let check { Text(check).fontWeight(.semibold).foregroundStyle(theme.warningInk).lineLimit(1) }
                Image(systemName: "chevron.down").font(theme.glyph)
            }
            .font(theme.ui)
            .foregroundStyle(hovering || threads.isListed ? theme.foreground : theme.text2)
            .padding(.horizontal, theme.spacing.m)
            .frame(height: theme.control)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering || threads.isListed ? theme.hover : .clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .fixedSize()
        .help("All threads of this document")
        .accessibilityLabel(spoken)
        .testNode("threads", role: "button", label: spoken)
        .popover(isPresented: $threads.isListed, arrowEdge: .bottom) {
            DocumentReviewList(threads: threads)
                .environment(\.theme, theme)
                .glassPopover(theme.surface3)
        }
    }
}

private struct UnreadDot: View {
    @Environment(\.theme) private var theme

    var body: some View {
        Circle().fill(theme.accentInk).frame(width: 6, height: 6)
    }
}

/// The list of all threads of a document. It opens a passage, and a menu in its first line keeps threads of one state.
struct DocumentReviewList: View {
    let threads: DocumentThreads

    @State private var filter = Filter.all
    @State private var isChoosing = false
    @State private var cursor: String?
    @State private var height: CGFloat = 0
    @State private var hovered: String?
    @Environment(\.theme) private var theme

    private static let width: CGFloat = 402
    private static let tallest: CGFloat = 420
    private static let head = "threads.filter"

    private enum Filter: String, CaseIterable {
        case all = "All threads"
        case open = "Open"
        case resolved = "Resolved"

        var nothing: String {
            switch self {
            case .all: "No threads yet"
            case .open: "No open threads"
            case .resolved: "No resolved threads"
            }
        }

        func takes(_ row: ThreadRow) -> Bool { self == .all || row.isResolved == (self == .resolved) }
    }

    private var rows: [ThreadRow] { threads.rows.filter(filter.takes) }
    private var ids: [String] { [Self.head] + (isChoosing ? Filter.allCases.map(\.rawValue) : rows.map(\.id) + threads.notes.keys.map(\.rawValue)) }
    private var current: String {
        // A button of the notes can go with its press. The cursor stays there, so a second Return does not open a thread.
        if let cursor, ids.contains(cursor) || DocumentNotes.Key(rawValue: cursor) != nil { return cursor }
        if isChoosing { return filter.rawValue }
        return rows.first { $0.id == threads.open }?.id ?? rows.first?.id ?? Self.head
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            line(Self.head) {
                Text(filter.rawValue)
                Image(systemName: "chevron.down").font(theme.glyph)
                Spacer(minLength: 0)
                Text("\(rows.count { !$0.isDraft })").monospacedDigit()
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .testRow(Self.head, label: filter.rawValue, selected: false, focused: current == Self.head)
            if isChoosing {
                ForEach(Filter.allCases, id: \.rawValue) { item in
                    line(item.rawValue) {
                        Image(systemName: "checkmark").opacity(item == filter ? 1 : 0)
                        Text(item.rawValue)
                        Spacer(minLength: 0)
                    }
                    .font(theme.ui)
                    .foregroundStyle(theme.foreground)
                    .testRow(item.rawValue, label: item.rawValue, selected: item == filter, focused: current == item.rawValue)
                }
            } else if rows.isEmpty {
                nothing
            } else {
                list
            }
            if !isChoosing { DocumentNotesFoot(notes: threads.notes, current: current, press: press) }
        }
        .padding(theme.spacing.m)
        .frame(width: Self.width, alignment: .leading)
        .testNode("threads.list", role: "list", label: filter.rawValue)
        .keyMonitor(active: true, handle: handle)
        .onDisappear { threads.notes.problem = nil }
        .background(PopoverKeyWindow())
    }

    private var nothing: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xs) {
            Text(filter.nothing).font(theme.ui).foregroundStyle(theme.foreground)
            if filter == .all { Text("Select a passage to start a conversation.").font(theme.uiSmall).foregroundStyle(theme.muted) }
        }
        .padding(.horizontal, theme.spacing.l)
        .padding(.vertical, theme.spacing.m)
    }

    private var list: some View {
        ScrollViewReader { scroll in
            ScrollView {
                VStack(spacing: 0) {
                    ForEach(rows) { row in
                        line(row.id) { ThreadRowView(row: row) }
                            .testRow(row.id, label: [row.words, row.quote, row.isLost ? "Place changed" : nil, row.state].compactMap(\.self).joined(separator: " · "), selected: row.id == threads.open, focused: row.id == current)
                            .id(row.id)
                    }
                }
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
            }
            .frame(height: min(height, Self.tallest))
            .onAppear { scroll.scrollTo(current) }
            .onChange(of: cursor) { scroll.scrollTo(current) }
        }
    }

    private func line(_ id: String, @ViewBuilder content: () -> some View) -> some View {
        let isCurrent = id == current
        return Button { press(id) } label: {
            HStack(spacing: theme.spacing.m, content: content)
                .padding(.horizontal, theme.spacing.l)
                .padding(.vertical, theme.spacing.m)
                .frame(maxWidth: .infinity, alignment: .leading)
                .rowHighlight(isCurrent ? theme.selected : hovered == id ? theme.hover : .clear, bar: isCurrent ? theme.accent : nil, text: theme.spacing.l)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovered = $0 ? id : hovered == id ? nil : hovered }
    }

    private func press(_ id: String) {
        if id == Self.head {
            isChoosing.toggle()
            cursor = nil
        } else if isChoosing {
            filter = Filter(rawValue: id) ?? .all
            isChoosing = false
            cursor = nil
        } else if let key = DocumentNotes.Key(rawValue: id) {
            cursor = id
            threads.notes.press(key, in: threads)
        } else {
            threads.isListed = false
            threads.go(id)
        }
    }

    private func move(_ delta: Int) {
        let ids = ids
        cursor = ids[min(max((ids.firstIndex(of: current) ?? ids.count) + delta, 0), ids.count - 1)]
    }

    private func handle(_ event: NSEvent) -> Bool {
        guard event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty else { return false }
        switch event.keyCode {
        case 53:
            if isChoosing { press(Self.head) } else { threads.leaveList() }
        case 123, 124:
            guard DocumentNotes.Key(rawValue: current) != nil else { return false }
            move(event.keyCode == 123 ? -1 : 1)
        case 125: move(1)
        case 126: move(-1)
        case 36, 76: press(current)
        default: return false
        }
        return true
    }
}

private struct ThreadRowView: View {
    let row: ThreadRow

    @Environment(\.theme) private var theme

    private var icon: String { row.isDraft ? "pencil" : row.isCheck ? "square.and.pencil" : row.isResolved ? "checkmark.circle" : row.isNote ? "note.text" : "bubble.left" }

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
            Image(systemName: icon)
                .foregroundStyle(row.isCheck ? theme.warningInk : theme.muted)
                .frame(width: 16)
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: theme.spacing.m) {
                    Text(row.words)
                        .font(theme.ui)
                        .foregroundStyle(theme.foreground)
                        .truncationMode(.tail)
                    Spacer(minLength: 0)
                    Group {
                        if let state = row.state { Text(state).fontWeight(row.isCheck ? .semibold : nil).foregroundStyle(row.isCheck ? theme.warningInk : theme.muted) }
                        if row.isUnread { UnreadDot() }
                        if row.count > 0 { Text("\(row.count)").monospacedDigit() }
                    }
                    .fixedSize()
                }
                HStack(spacing: theme.spacing.m) {
                    Text("“\(row.quote)”").truncationMode(.tail)
                    Spacer(minLength: 0)
                    if row.isLost { Text("Place changed").fixedSize() }
                }
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
            .lineLimit(1)
        }
        .help(row.quote)
    }
}
