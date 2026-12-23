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
    var name: StatusName?
    var bell = false
    var needsCount = 0
    var newFolders: [String] = []
    var showFolders: () -> Void = {}
    var seenFolders: () -> Void = {}
    var pairPhone: (() -> Void)?
    var slotShown = false
    let retry: () -> Void
    let awakeSettings: () -> Void
    let openSession: (_ session: String, _ workspace: String) -> Void
    let decide: () -> Void
    let keys: () -> Void
    @ViewBuilder let slot: Slot

    @State private var width: CGFloat = 0
    @State private var reconnectShown = false
    @Environment(\.theme) private var theme

    private static var spacing: CGFloat { 14 }

    var body: some View {
        ViewThatFits(in: .horizontal) {
            ForEach(StatusRoom.allCases, id: \.self) { room in
                HStack(spacing: Self.spacing) {
                    left(room)
                    Spacer(minLength: 0)
                    right(room)
                        .layoutPriority(3)
                }
            }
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

    @ViewBuilder private func left(_ room: StatusRoom) -> some View {
        if let text = whichKey ?? note {
            line(text, room)
                .foregroundStyle(whichKey == nil ? theme.foreground : theme.text2)
                .help(text)
                .testNode("statusbar.hints", role: "text", label: text)
        } else {
            if let name, let range = StatusLine.name(Double(textWidth(name.text)), room: room) {
                HStack(spacing: theme.spacing.s) {
                    Image(systemName: name.icon)
                    Text(name.text)
                        .truncationMode(.tail)
                        .frame(minWidth: range.lowerBound, idealWidth: range.lowerBound, maxWidth: range.upperBound, alignment: .leading)
                }
                .foregroundStyle(theme.text2)
                .help(name.text)
                .testNode("statusbar.name", role: "text", label: name.text)
                .layoutPriority(2)
            }
            problem
            folders(room)
                .layoutPriority(1)
        }
    }

    private func line(_ text: String, _ room: StatusRoom) -> some View {
        Text(text)
            .truncationMode(.tail)
            .frame(idealWidth: room < .nameCut ? nil : min(textWidth(text), StatusLine.shortestName))
            .layoutPriority(1)
    }

    private func textWidth(_ text: String) -> CGFloat {
        DockSwitcher.text(text, theme: theme)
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

    @ViewBuilder private func folders(_ room: StatusRoom) -> some View {
        if let text = StatusLine.newFolders(newFolders) {
            HStack(spacing: theme.spacing.m) {
                Button(action: showFolders) {
                    line(text, room)
                        .foregroundStyle(theme.foreground)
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

    private func needsButton(_ room: StatusRoom) -> some View {
        Button(action: decide) {
            HStack(spacing: theme.spacing.s) {
                Image(systemName: "exclamationmark.circle")
                Text(StatusLine.needs(needsCount, room: room))
                    .monospacedDigit()
            }
            .foregroundStyle(theme.warningInk)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .fixedSize()
        .help("Answer them one by one ⌥⌘J")
        .accessibilityLabel(StatusLine.needsLabel(needsCount))
        .testNode("statusbar.needs", role: "button", label: StatusLine.needsLabel(needsCount))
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
            if needsCount > 0 {
                needsButton(room)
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
