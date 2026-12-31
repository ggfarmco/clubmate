import SwiftUI

import ClubmateKit
import ClubmateShared

extension AppModel {
    /// The computer of the workspace first, then this Mac, then the others that told something.
    private func limitHosts(first workspace: String) -> [ClientHost] {
        let first = hosts.host(workspace) ?? client
        return [first] + hosts.all.filter { $0 !== first && $0.usage.report?.quotas.isEmpty == false }
    }

    func limits(first workspace: String) -> UsageBoard {
        UsageBoard(limitHosts(first: workspace).map {
            UsageSource(id: $0.remote ?? "", name: $0.remote == nil ? UsageWords.here : $0.name, report: $0.usage.report, online: $0.online, guest: $0.isGuest == true)
        })
    }

    func canRefreshLimits(first workspace: String) -> Bool { !askedForLimits(workspace).isEmpty }

    func refreshesLimits(first workspace: String) -> Bool { limitHosts(first: workspace).contains { $0.usage.refreshing } }

    /// The computers whose last read gave nothing.
    func failedLimits(first workspace: String) -> [String] { askedForLimits(workspace).filter { $0.usage.failed }.map { $0.remote == nil ? "this Mac" : $0.name } }

    func refreshLimits(first workspace: String) {
        for host in askedForLimits(workspace) { Task { await host.usage.refresh() } }
    }

    private func askedForLimits(_ workspace: String) -> [ClientHost] {
        limitHosts(first: workspace).filter { $0.online && $0.isGuest == false }
    }
}

/// The nearest limit of the computer of the workspace. With nothing current to say it is a quiet door to the panel.
struct UsageButton: View {
    let board: UsageBoard
    /// The words go in a narrow window: the icon and the percentage stay.
    let short: Bool
    let now: Date
    let open: () -> Void

    @Environment(\.theme) private var theme

    static func text(_ line: UsageLine?, short: Bool) -> String {
        short ? line?.brief ?? "" : line?.text ?? UsageWords.title
    }

    var body: some View {
        let line = board.line(now: now)
        let text = Self.text(line, short: short)
        Button(action: open) {
            HStack(spacing: theme.spacing.s) {
                Image(systemName: UsageWords.icon)
                    .frame(width: theme.uiSize)
                if !text.isEmpty { Text(text).monospacedDigit() }
            }
            .foregroundStyle(line?.level.map { theme.ink($0) } ?? theme.text2)
            .frame(maxHeight: .infinity)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .fixedSize(horizontal: true, vertical: false)
        .help(line?.detail(now: now) ?? UsageWords.title)
        .accessibilityLabel([UsageWords.title, line?.detail(now: now)].compactMap(\.self).joined(separator: ". "))
        .testNode("statusbar.usage", role: "button", label: text.isEmpty ? UsageWords.title : text)
    }
}

extension Theme {
    fileprivate func ink(_ level: UsageLevel) -> Color {
        switch level {
        case .warning: warningInk
        case .exhausted: dangerInk
        }
    }
}

struct UsagePanel: View {
    let workspace: String

    @State private var cursor: String? = Self.refresh
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private static let refresh = "usage.refresh"
    private static var labelWidth: CGFloat { 44 }

    var body: some View {
        TimelineView(.periodic(from: .now, by: 30)) { time in
            let board = app.limits(first: workspace), groups = board.groups.filter { !$0.entries.isEmpty || $0.id == board.groups.first?.id }
            LinkPanelFrame(title: UsageWords.title, actions: canRefresh ? [Self.refresh] : [], width: 400, stops: groups.flatMap { group in group.entries.map(\.id) }, cursor: $cursor, run: { _ in app.refreshLimits(first: workspace) }) {
                if let first = groups.first { place(first.source) }
            } content: {
                VStack(alignment: .leading, spacing: theme.spacing.l) {
                    ForEach(groups) { group in
                        if group.id != groups.first?.id {
                            line
                            place(group.source)
                        }
                        entries(group, now: time.date)
                    }
                }
            } footer: {
                footer(board)
            }
        }
        .testNode("usage", role: "list")
        .onAppear { app.refreshLimits(first: workspace) }
    }

    private var canRefresh: Bool { app.canRefreshLimits(first: workspace) && !app.refreshesLimits(first: workspace) }

    private var line: some View { theme.border.frame(height: 1) }

    private func place(_ source: UsageSource) -> some View {
        let offline = source.online ? "" : " · Offline"
        return HStack(spacing: 0) {
            Text(source.name)
                .lineLimit(1)
                .truncationMode(.middle)
            if !offline.isEmpty { Text(offline).fixedSize() }
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
        .testNode("usage.computer", role: "text", label: source.name + offline)
    }

    @ViewBuilder private func entries(_ group: UsageGroup, now: Date) -> some View {
        if group.entries.isEmpty {
            let text = group.source.guest ? "Only the owner of \(group.source.name) sees its limits." : "No data yet."
            Text(text)
                .font(theme.ui)
                .foregroundStyle(theme.foreground)
                .fixedSize(horizontal: false, vertical: true)
                .testNode("usage.empty", role: "text", label: text)
        }
        ForEach(group.entries) { entry in
            if entry.id != group.entries.first?.id { line }
            UsageEntryView(entry: entry, now: now, labelWidth: Self.labelWidth)
                .id(entry.id)
        }
    }

    private func footer(_ board: UsageBoard) -> some View {
        let refreshing = app.refreshesLimits(first: workspace), failed = app.failedLimits(first: workspace)
        let note = failed.isEmpty ? UsageWords.byTurn(board.byTurn) : "Couldn't refresh \(failed.joined(separator: ", ")). Try again."
        return VStack(spacing: 0) {
            line
            HStack(spacing: theme.spacing.m) {
                if let note {
                    Text(note)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                        .testNode("usage.note", role: "text", label: note)
                }
                Spacer(minLength: theme.spacing.m)
                CardButton(label: refreshing ? "Refreshing" : "Refresh", icon: "arrow.clockwise", disabled: !canRefresh) { app.refreshLimits(first: workspace) }
                    .panelCursor(cursor == Self.refresh && canRefresh, theme)
                    .testNode(Self.refresh, role: "button", label: refreshing ? "Refreshing" : "Refresh")
            }
            .padding(.horizontal, theme.gutter)
            .padding(.vertical, theme.spacing.m)
        }
    }
}

private struct UsageEntryView: View {
    let entry: UsageEntry
    let now: Date
    let labelWidth: CGFloat

    @Environment(\.theme) private var theme

    var body: some View {
        let status = entry.status(now: now)
        VStack(alignment: .leading, spacing: theme.spacing.s) {
            TrailingOrBelow(head: {
                Text(entry.title)
                    .font(theme.strong)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
            }, tail: {
                Text(status)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
            })
            if !entry.account.isEmpty {
                Text(entry.account)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .help(entry.account)
            }
            ForEach(entry.rows(now: now)) { row in
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                    Text(row.label)
                        .foregroundStyle(theme.foreground)
                        .frame(minWidth: labelWidth, alignment: .leading)
                    (Text(row.share).fontWeight(.semibold) + Text(row.unit))
                        .monospacedDigit()
                        .foregroundStyle(row.level.map { theme.ink($0) } ?? theme.foreground)
                    Spacer(minLength: theme.spacing.m)
                    Text(row.note)
                        .foregroundStyle(theme.muted)
                        .multilineTextAlignment(.trailing)
                }
                .font(theme.ui)
                .testNode("usage.window", role: "text", label: row.label + " " + row.sentence)
            }
            if let message = entry.message {
                Text(message)
                    .font(theme.ui)
                    .foregroundStyle(theme.foreground)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .testNode("usage.entry", role: "text", label: [entry.title, entry.account, status, entry.message ?? ""].filter { !$0.isEmpty }.joined(separator: " · "))
    }
}
