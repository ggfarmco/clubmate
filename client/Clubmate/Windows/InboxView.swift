import AppKit
import SwiftUI

import ClubmateKit

struct InboxView: View {
    @Environment(AppModel.self) private var app
    @Environment(WindowRouter.self) private var windows
    @Environment(\.theme) private var theme
    @State private var kind: NotificationKind?
    @State private var unfolded: Set<String> = []
    @State private var contentHeight: CGFloat?

    private static let width: CGFloat = 380
    private static let height: CGFloat = 480
    private static let cap = 4
    private static let more = "more"

    var body: some View {
        let notifications = app.notifications
        let split = notifications.hub.split
        let days = InboxDay.list(split.past, kind: kind, eachError: true, now: Date())
        let needs = needs(notifications, split)
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider()
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    if !needs.isEmpty {
                        needsList(needs, count: split.count - split.stuck.count)
                    }
                    if !split.stuck.isEmpty {
                        caption("Stuck", count: split.stuck.count, ink: theme.dangerInk) {
                            Button("Mark read") { notifications.handleStuck() }
                                .buttonStyle(.plain)
                                .font(theme.uiSmall)
                                .foregroundStyle(theme.text2)
                                .testNode("inbox.stuck.read", role: "button", label: "Mark read")
                        }
                        ForEach(split.stuck) { note in
                            noteRow(note, ink: theme.dangerInk)
                        }
                        .environment(\.sduiParent, "inbox.stuck")
                    }
                    if !days.isEmpty, !needs.isEmpty || !split.stuck.isEmpty {
                        Divider().padding(.top, theme.spacing.m)
                    }
                    ForEach(days) { day in
                        dayList(day)
                    }
                    .environment(\.sduiParent, "inbox")
                    if days.isEmpty, needs.isEmpty, split.stuck.isEmpty {
                        Text("No notifications")
                            .font(theme.ui)
                            .foregroundStyle(theme.muted)
                            .padding(theme.gutter)
                    }
                }
                .padding(.bottom, theme.spacing.m)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { contentHeight = $0 }
            }
            .frame(idealHeight: contentHeight)
            .clipped()
            .testNode("inbox.list", role: "list")
            ForEach(app.hosts.remotes.filter { !$0.online }, id: \.remote) { host in
                Divider()
                offline(host)
            }
            if notifications.systemOff {
                Divider()
                footer(notifications)
            }
        }
        .frame(width: Self.width)
        .frame(maxHeight: Self.height)
        .fixedSize(horizontal: false, vertical: true)
        .background(PopoverAppearance(dark: theme.isDark))
        .onAppear { notifications.settle() }
        .onDisappear { notifications.settle() }
    }

    private var header: some View {
        HStack(spacing: theme.gutter) {
            Text("Notifications")
                .font(theme.title)
                .lineLimit(1)
                .layoutPriority(1)
            Spacer(minLength: 0)
            Menu {
                Picker("Kind", selection: $kind) {
                    Text("All").tag(NotificationKind?.none)
                    ForEach(NotificationKind.allCases, id: \.self) { kind in
                        Text(kind.label).tag(Optional(kind))
                    }
                }
                .labelsHidden()
                .pickerStyle(.inline)
            } label: {
                Text(kind?.label ?? "All").font(theme.ui)
            }
            .menuStyle(.borderlessButton)
            .fixedSize()
            .help("Show kind")
            .testMenu("inbox.kind", ["All"].map { LayoutMenuItem(title: $0) } + NotificationKind.allCases.map { LayoutMenuItem(title: $0.label) })
        }
        .padding(theme.gutter)
    }

    private enum Need: Identifiable {
        case row(WaitingTrail<HubRow>.Row)
        case note(InboxNote)

        var id: String {
            switch self {
            case .row(let row): row.id
            case .note(let note): note.id
            }
        }

        var date: Date {
            switch self {
            case .row(let row): row.item.at
            case .note(let note): note.date
            }
        }
    }

    private func needs(_ notifications: Notifications, _ split: InboxSplit) -> [Need] {
        (notifications.hub.trail.rows(notifications.hub.rows).map(Need.row) + split.asks.map(Need.note)).sorted { ($0.date, $0.id) < ($1.date, $1.id) }
    }

    @ViewBuilder
    private func needsList(_ needs: [Need], count: Int) -> some View {
        let all = unfolded.contains(Self.more)
        caption("Needs you", count: count, ink: theme.warningInk) {}
        ForEach(all ? needs[...] : needs.prefix(Self.cap)) { need in
            switch need {
            case .row(let row): waitingRow(row)
            case .note(let note): noteRow(note, ink: theme.warningInk)
            }
        }
        .environment(\.sduiParent, "inbox.pinned")
        if needs.count > Self.cap {
            toggle(Self.more, icon: all ? "chevron.up" : "chevron.down", text: all ? "Show \(Self.cap)" : "\(needs.count - Self.cap) more", ink: theme.muted) {
                if !all, let newest = needs.map(\.date).max() {
                    age(newest, lead: "newest ")
                }
            }
        }
    }

    private func waitingRow(_ need: WaitingTrail<HubRow>.Row) -> some View {
        let item = need.item
        return row(
            id: item.id,
            icon: need.word != nil ? "checkmark" : item.row.session.talk != nil ? "text.bubble" : item.row.titleFirst ? "checkmark.seal" : item.row.closes ? WaitingRow.closeSymbol : item.row.kind.askSymbol,
            ink: need.word != nil ? theme.muted : theme.warningInk,
            title: item.name,
            point: item.row.point,
            lines: 2,
            label: item.row.kind.label,
            help: help(item.workspace, item.row.branch, item.at)
        ) {
            if let word = need.word {
                Text(word).font(theme.uiSmall).foregroundStyle(theme.muted).fixedSize()
            } else {
                place(item.workspace, item.row.branch)
                age(item.row.session.talk?.since ?? item.at)
            }
        } action: {
            open { app.notifications.open(item) }
        }
        .opacity(need.word == nil ? 1 : 0.5)
    }

    @ViewBuilder
    private func dayList(_ day: InboxDay) -> some View {
        caption(day.title) {}
        fold(day.finished, icon: NotificationKind.done.symbol)
        fold(day.closed, icon: NotificationKind.needsInput.symbol)
        ForEach(day.rest) { line in
            noteRow(line.note, point: line.point, times: line.times, ink: theme.muted, lines: 1)
        }
    }

    @ViewBuilder
    private func fold(_ fold: InboxDay.Fold, icon: String) -> some View {
        if fold.count > 0 {
            let shown = unfolded.contains(fold.id)
            toggle(fold.id, icon: icon, text: fold.title, ink: theme.foreground) {
                Image(systemName: shown ? "chevron.down" : "chevron.right")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
            }
            if shown {
                ForEach(fold.lines) { line in
                    noteRow(line.note, point: line.point, times: line.times, ink: nil, lines: 1)
                }
            }
        }
    }

    private func toggle(_ id: String, icon: String, text: String, ink: Color, @ViewBuilder trailing: () -> some View) -> some View {
        Button {
            unfolded.formSymmetricDifference([id])
        } label: {
            HStack(spacing: theme.gutter) {
                glyph(icon, theme.muted)
                Text(text)
                    .font(theme.ui)
                    .foregroundStyle(ink)
                    .lineLimit(1)
                Spacer(minLength: theme.spacing.s)
                trailing()
            }
            .padding(.horizontal, theme.gutter)
            .padding(.vertical, theme.spacing.m)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .testRow("inbox." + id, label: text, selected: false)
    }

    private func caption(_ text: String, count: Int? = nil, ink: Color? = nil, @ViewBuilder trailing: () -> some View) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
            Text(text).foregroundStyle(theme.muted)
            if let count { Text("\(count)").foregroundStyle(count > 0 ? ink ?? theme.muted : theme.muted) }
            Spacer(minLength: 0)
            trailing()
        }
        .font(theme.uiSmall)
        .padding(.horizontal, theme.gutter)
        .padding(.top, theme.spacing.l)
        .padding(.bottom, theme.spacing.s)
    }

    private func noteRow(_ note: InboxNote, point: String? = nil, times: Int = 1, ink: Color?, lines: Int = 2) -> some View {
        let entry = app.notifications.hub.inbox.entries.first { $0.id == note.id }
        return row(
            id: note.id,
            icon: ink == nil ? nil : note.kind.askSymbol,
            ink: ink ?? theme.muted,
            title: note.name,
            point: point ?? note.point,
            lines: lines,
            label: note.kind.label,
            help: help(entry?.note.workspace, nil, note.date)
        ) {
            if times > 1 {
                Text("×\(times)").font(theme.uiSmall.monospacedDigit()).foregroundStyle(theme.muted).fixedSize()
            }
            place(entry?.note.workspace, nil)
            age(note.date)
        } action: {
            if let entry { open { app.notifications.open(entry) } }
        }
    }

    private func row(id: String, icon: String?, ink: Color, title: String, point: String, lines: Int, label: String, help: String, @ViewBuilder trailing: () -> some View, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(alignment: .top, spacing: theme.gutter) {
                glyph(icon, ink)
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    HStack(spacing: theme.spacing.m) {
                        Text(title)
                            .font(theme.ui)
                            .foregroundStyle(.primary)
                            .lineLimit(1)
                            .truncationMode(.label)
                            .layoutPriority(1)
                        Spacer(minLength: theme.spacing.s)
                        trailing()
                    }
                    if !point.isEmpty {
                        Text(point)
                            .font(theme.uiSmall)
                            .foregroundStyle(lines == 1 ? theme.muted : theme.text2)
                            .lineLimit(lines)
                    }
                }
            }
            .padding(.horizontal, theme.gutter)
            .padding(.vertical, icon == nil ? theme.spacing.xs : theme.spacing.m)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help([title, point, help].filter { !$0.isEmpty }.joined(separator: "\n"))
        .accessibilityElement(children: .combine)
        .accessibilityLabel([label + ": " + title, point, help].filter { !$0.isEmpty }.joined(separator: ". "))
        .testRow(id, label: title, selected: false)
    }

    private func glyph(_ icon: String?, _ ink: Color) -> some View {
        Group {
            if let icon { Image(systemName: icon) } else { Color.clear.frame(height: 1) }
        }
        .foregroundStyle(ink)
        .frame(width: theme.indent + theme.spacing.s)
    }

    @ViewBuilder
    private func place(_ workspace: String?, _ branch: String?) -> some View {
        let away = workspace.flatMap { $0 == windows.inboxWindow.flatMap { windows.window($0)?.active } ? nil : app.placeName($0) }
        let text = [away, branch].compactMap { $0 }.joined(separator: " · ")
        if !text.isEmpty {
            Text(text)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .lineLimit(1)
                .truncationMode(.middle)
        }
    }

    private func age(_ date: Date, lead: String = "") -> some View {
        TimelineView(.periodic(from: .now, by: Calendar.current.isDateInToday(date) ? 1 : 3600)) { context in
            Text(lead + InboxDay.age(date, now: context.date))
                .id(context.date)
                .font(theme.uiSmall.monospacedDigit())
                .foregroundStyle(theme.muted)
                .fixedSize()
        }
    }

    private func help(_ workspace: String?, _ branch: String?, _ date: Date) -> String {
        [workspace.flatMap { app.placeName($0) }, branch, MessageTime.label(date, now: Date())].compactMap { $0 }.joined(separator: " · ")
    }

    /// The rows of a computer with no line stay, and new ones cannot come.
    private func offline(_ host: ClientHost) -> some View {
        HStack(spacing: theme.gutter) {
            Image(systemName: "wifi.slash")
            Text(host.connection.status.line)
                .font(theme.uiSmall)
                .lineLimit(1)
            Spacer()
            Button("Retry now") { host.retry() }
                .testNode("inbox.offline.retry", role: "button", label: "Retry now")
        }
        .foregroundStyle(theme.muted)
        .padding(theme.gutter)
        .testNode("inbox.offline#\(host.remote ?? "")", role: "row", label: host.connection.status.line)
    }

    private func footer(_ notifications: Notifications) -> some View {
        HStack(spacing: theme.gutter) {
            Image(systemName: "bell.slash")
            Text("macOS notifications are off")
                .font(theme.uiSmall)
            Spacer()
            Button("Open System Settings") { notifications.openSystemSettings() }
        }
        .foregroundStyle(theme.muted)
        .padding(theme.gutter)
    }

    private func open(_ action: () -> Void) {
        windows.hideInbox()
        action()
    }
}

private struct PopoverAppearance: NSViewRepresentable {
    let dark: Bool

    func makeNSView(context: Context) -> PopoverAppearanceView {
        PopoverAppearanceView()
    }

    func updateNSView(_ view: PopoverAppearanceView, context: Context) {
        view.dark = dark
    }
}

private final class PopoverAppearanceView: NSView {
    var dark = false {
        didSet { apply() }
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        apply()
    }

    private func apply() {
        window?.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
    }
}
