import AppKit
import SwiftUI

import ClubmateKit

enum ConnectionStatus {
    case connected
    case connecting
    case reconnecting(attempt: Int)
    case failed(String)
}

struct StatusName: Equatable {
    let icon: String
    let text: String
}

struct StatusBar<Slot: View>: View {
    var voice: VoiceController?
    let connection: ConnectionStatus
    let usage: SubscriptionUsage?
    let awake: KeepAwakeModel?
    var whichKey: String?
    var note: String?
    var mode: String?
    var showSidebar: (() -> Void)?
    var name: StatusName?
    var bell = false
    var needs: [NeedsRow] = []
    var needsCount = 0
    var newFolders: [String] = []
    var showFolders: () -> Void = {}
    var seenFolders: () -> Void = {}
    var pairPhone: (() -> Void)?
    var slotShown = false
    let retry: () -> Void
    let awakeSettings: () -> Void
    let openSession: (_ session: String, _ workspace: String) -> Void
    let showNeed: (NeedsRow) -> Void
    let keys: () -> Void
    @ViewBuilder let slot: Slot

    @State private var width: CGFloat = 0
    @State private var reconnectShown = false
    @State private var needsOpen = false
    @Environment(\.theme) private var theme

    private static var spacing: CGFloat { 14 }

    var body: some View {
        HStack(spacing: Self.spacing) {
            if let showSidebar {
                ShowSidebarButton(id: "statusbar.sidebar", tight: true, action: showSidebar)
            }
            left
                .layoutPriority(2)
            Spacer(minLength: 0)
            ViewThatFits(in: .horizontal) {
                ForEach(StatusRoom.allCases, id: \.self) { room in
                    right(room)
                }
            }
            .layoutPriority(1)
        }
        .font(theme.uiSmall)
        .lineLimit(1)
        .padding(.horizontal, 12)
        .frame(height: DockModel.height)
        .background(alignment: .topLeading) {
            if let mode {
                Color.clear.frame(width: 1, height: 1)
                    .testNode("statusbar.mode", role: "text", label: mode)
            }
        }
        .background(WindowDragArea())
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .testNode("statusbar", role: "statusbar")
        .task(id: reconnecting) {
            reconnectShown = false
            guard reconnecting else { return }
            try? await Task.sleep(for: Self.reconnectQuiet)
            reconnectShown = !Task.isCancelled
        }
    }

    @ViewBuilder private var left: some View {
        if let text = whichKey ?? note {
            Text(text)
                .foregroundStyle(whichKey == nil ? theme.foreground : theme.text2)
                .truncationMode(.tail)
                .help(text)
                .testNode("statusbar.hints", role: "text", label: text)
        } else {
            HStack(spacing: Self.spacing) {
                problem
                folders
                if !needs.isEmpty || needsCount > 0 {
                    needsButton
                }
                if let name {
                    HStack(spacing: theme.spacing.s) {
                        Image(systemName: name.icon)
                        Text(name.text)
                            .truncationMode(.tail)
                            .frame(maxWidth: 320, alignment: .leading)
                            .fixedSize(horizontal: width >= 720, vertical: false)
                    }
                    .foregroundStyle(theme.text2)
                    .help(name.text)
                    .testNode("statusbar.name", role: "text", label: name.text)
                }
            }
        }
    }

    @ViewBuilder private var problem: some View {
        if let failure {
            HStack(spacing: theme.spacing.m) {
                Text("●").foregroundStyle(theme.dangerInk)
                Text("core stopped").foregroundStyle(theme.foreground)
                StatusAction(title: "Retry", key: ShortcutOverrides.shared.label(AppShortcuts.retry), action: retry)
            }
            .help(failure)
            .testNode("statusbar.problem", role: "text", label: "core stopped")
        } else if reconnectShown, case .reconnecting = connection {
            HStack(spacing: theme.spacing.m) {
                Text("●").foregroundStyle(theme.warningInk)
                Text("core reconnecting").foregroundStyle(theme.foreground)
                StatusAction(title: "Retry now", key: nil, action: retry)
            }
            .testNode("statusbar.problem", role: "text", label: "core reconnecting")
        }
    }

    @ViewBuilder private var folders: some View {
        if let text = StatusLine.newFolders(newFolders) {
            HStack(spacing: theme.spacing.m) {
                Button(action: showFolders) {
                    Text(text)
                        .foregroundStyle(theme.foreground)
                        .truncationMode(.tail)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .testNode("statusbar.folders.show", role: "button", label: "Show folders")
                StatusAction(title: "Seen", key: nil, action: seenFolders)
                    .testNode("statusbar.folders.seen", role: "button", label: "Seen")
            }
            .help(newFolders.joined(separator: "\n"))
            .testNode("statusbar.folders", role: "text", label: text)
        }
    }

    private var needsButton: some View {
        Button { needsOpen.toggle() } label: {
            HStack(spacing: theme.spacing.s) {
                Image(systemName: "exclamationmark.circle")
                Text(width < 520 ? "\(needsCount)" : "\(needsCount) need you")
                    .monospacedDigit()
            }
            .foregroundStyle(theme.warningInk)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .fixedSize()
        .help("Sessions that need you")
        .testNode("statusbar.needs", role: "button", label: "\(needsCount) need you")
        .popover(isPresented: $needsOpen, arrowEdge: .top) {
            NeedsList(rows: needs) { row in
                needsOpen = false
                showNeed(row)
            } close: {
                needsOpen = false
            }
            .environment(\.theme, theme)
        }
    }

    private func right(_ room: StatusRoom) -> some View {
        HStack(spacing: Self.spacing) {
            if slotShown {
                HStack(spacing: Self.spacing) {
                    slot
                        .lineLimit(1)
                        .fixedSize()
                        .frame(height: 22)
                        .clipped()
                    theme.border.frame(width: 1, height: 14)
                }
                .fixedSize()
            }
            if bell {
                BellButton(id: "statusbar.bell")
            }
            if let voice {
                VoiceButton(voice: voice)
            }
            if connected, let pairPhone, room < .noPair {
                Button(action: pairPhone) {
                    if room < .pairIcon {
                        Label("Pair iPhone", systemImage: "iphone").labelStyle(StatusItemLabel())
                    } else {
                        Image(systemName: "iphone")
                    }
                }
                .buttonStyle(.plain)
                .foregroundStyle(theme.muted)
                .fixedSize()
                .help("Pair an iPhone or iPad")
                .accessibilityIdentifier("statusbar.pair-phone")
            }
            if room < .noUsage, usage?.shown(now: .now).isEmpty == false {
                UsageStatus(usage: usage, short: room >= .usageShort)
            }
            if connected, let awake {
                KeepAwakeItem(model: awake, barWidth: room < .awakeIcon ? width : 0, settings: awakeSettings, openSession: openSession)
            }
            Button(action: keys) {
                Text(room < .keysShort ? "\(keysLabel) keys" : keysLabel)
                    .foregroundStyle(theme.muted)
            }
            .buttonStyle(.plain)
            .fixedSize()
            .help("Keys of the pane (\(keysLabel))")
            .testNode("statusbar.keys", role: "button", label: "keys")
            if let palette = ShortcutOverrides.shared.label(AppShortcuts.palette) {
                Text(palette)
                    .foregroundStyle(theme.muted)
                    .fixedSize()
                    .help("Command palette (\(palette))")
            }
        }
        .fixedSize()
    }

    private var keysLabel: String {
        ShortcutOverrides.shared.label(AppShortcuts.keys) ?? "⌘/"
    }

    private static var reconnectQuiet: Duration { .milliseconds(500) }

    private var connected: Bool {
        if case .connected = connection { return true }
        return false
    }

    private var reconnecting: Bool {
        if case .reconnecting = connection { return true }
        return false
    }

    private var failure: String? {
        if case .failed(let message) = connection { return message }
        return nil
    }
}

enum StatusRoom: Int, CaseIterable, Comparable {
    case full, usageShort, pairIcon, keysShort, awakeIcon, noUsage, noPair

    static func < (a: StatusRoom, b: StatusRoom) -> Bool { a.rawValue < b.rawValue }
}

private struct StatusAction: View {
    let title: String
    let key: String?
    let action: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            HStack(spacing: theme.spacing.s) {
                Text(title)
                if let key { Text(key).foregroundStyle(theme.muted) }
            }
            .padding(.horizontal, theme.spacing.m)
            .frame(height: 18)
            .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(theme.surface2))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.s).strokeBorder(theme.border))
        }
        .buttonStyle(.plain)
        .foregroundStyle(theme.foreground)
        .fixedSize()
    }
}

private struct NeedsList: View {
    let rows: [NeedsRow]
    let show: (NeedsRow) -> Void
    let close: () -> Void

    @State private var cursor = 0
    @Environment(\.theme) private var theme

    private static let rowHeight: CGFloat = 40
    private static let width: CGFloat = 320

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Needs you")
                    .foregroundStyle(theme.muted)
                Spacer(minLength: 0)
                Text("\(rows.count)")
                    .foregroundStyle(theme.warningInk)
                    .monospacedDigit()
            }
            .font(theme.uiSmall)
            .padding(.horizontal, theme.gutter)
            .frame(height: 24)
            ScrollView {
                LazyVStack(spacing: 0) {
                    ForEach(Array(rows.enumerated()), id: \.element.id) { index, row in
                        Button { show(row) } label: {
                            NeedsRowView(row: row, cursor: index == cursor)
                        }
                        .buttonStyle(.plain)
                        .id(row.id)
                        .testRow(row.id, label: row.title, selected: false, focused: index == cursor)
                    }
                }
            }
            .frame(height: Self.rowHeight * CGFloat(min(max(rows.count, 1), 6)))
            .clipped()
            .overlay {
                if rows.isEmpty {
                    Text("Nobody waits")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                }
            }
            theme.border.frame(height: 1)
            Text("j k move · ↩ show · ⎋ close")
                .font(theme.uiSmall)
                .foregroundStyle(theme.faint)
                .padding(.horizontal, theme.gutter)
                .frame(maxWidth: .infinity, minHeight: 24, alignment: .leading)
        }
        .frame(width: Self.width)
        .background(theme.surface3, ignoresSafeAreaEdges: [])
        .environment(\.sduiParent, "needs.list")
        .testNode("needs.list", role: "list")
        .keyMonitor(active: true, handle: handle)
        .background(PopoverKeyWindow())
    }

    private func handle(_ event: NSEvent) -> Bool {
        switch event.keyCode {
        case 53: close()
        case 36, 76: if rows.indices.contains(cursor) { show(rows[cursor]) }
        case 125: cursor = min(cursor + 1, max(rows.count - 1, 0))
        case 126: cursor = max(cursor - 1, 0)
        default:
            switch event.charactersIgnoringModifiers {
            case "j": cursor = min(cursor + 1, max(rows.count - 1, 0))
            case "k": cursor = max(cursor - 1, 0)
            default: return false
            }
        }
        return true
    }
}

private struct NeedsRowView: View {
    let row: NeedsRow
    let cursor: Bool

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .top, spacing: theme.spacing.m) {
            Image(systemName: "exclamationmark.circle")
                .foregroundStyle(theme.warningInk)
            VStack(alignment: .leading, spacing: 2) {
                Text(row.title)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.tail)
                if let detail = row.detail {
                    Text(detail)
                        .foregroundStyle(theme.muted)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
            }
            Spacer(minLength: 0)
        }
        .font(theme.uiSmall)
        .padding(.horizontal, theme.gutter)
        .padding(.vertical, theme.spacing.s)
        .frame(height: 40)
        .overlay {
            if cursor {
                RoundedRectangle(cornerRadius: theme.radius.s)
                    .strokeBorder(theme.accent, lineWidth: theme.focusRing)
                    .padding(2)
            }
        }
        .contentShape(Rectangle())
        .help(row.title)
    }
}

private struct StatusItemLabel: LabelStyle {
    @Environment(\.theme) private var theme

    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: theme.spacing.s) {
            configuration.icon
            configuration.title
        }
    }
}

private struct UsageStatus: View {
    let usage: SubscriptionUsage?
    var short = false

    @Environment(\.theme) private var theme

    var body: some View {
        TimelineView(.everyMinute) { context in
            let windows = Array((usage?.shown(now: context.date) ?? []).prefix(short ? 1 : .max))
            if !windows.isEmpty {
                HStack(spacing: 0) {
                    ForEach(Array(windows.enumerated()), id: \.element.kind) { index, window in
                        if index > 0 { Text(" · ").foregroundStyle(theme.muted) }
                        Text(window.barLabel).foregroundStyle(tone(window.status))
                        if !short {
                            Text(" · \(window.resetLabel(now: context.date))").foregroundStyle(theme.muted)
                        }
                    }
                }
                .fixedSize()
                .help(help(windows, now: context.date))
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(windows.map { $0.detail(now: context.date) }.joined(separator: ". "))
            }
        }
    }

    private func tone(_ status: UsageWindow.Status) -> Color {
        switch status {
        case .allowed: theme.muted
        case .warning: theme.warningInk
        case .rejected: theme.dangerInk
        }
    }

    private func help(_ windows: [UsageWindow], now: Date) -> String {
        var lines = windows.map { $0.detail(now: now) }
        if let updated = usage?.updatedAt {
            lines.append("Updated \(updated.formatted(date: .omitted, time: .shortened)) from the latest agent reply")
        }
        return lines.joined(separator: "\n")
    }
}
