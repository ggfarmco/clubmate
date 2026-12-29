import AppKit
import SwiftUI

import ClubmateClient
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
    let store: WindowShell
    var voice: VoiceController?
    let connection: ConnectionStatus
    let usage: SubscriptionUsage?
    let awake: KeepAwakeModel?
    var whichKey: String?
    var note: String?
    var mode: String?
    let label: String
    var plus = false
    var name: StatusName?
    var bell = false
    var needsCount = 0
    var newFolders: [String] = []
    var slotShown = false
    var queued: [QueuedAction] = []
    var online = true
    /// The words for a trouble with the line. Nil: the trouble is the core of this Mac.
    var problem: String?
    let panel: (LinkPanelModel.Kind) -> Void
    let retry: () -> Void
    let showFolders: () -> Void
    let seenFolders: () -> Void
    let awakeSettings: () -> Void
    let openSession: (_ session: String, _ workspace: String) -> Void
    let decide: () -> Void
    @ViewBuilder let slot: Slot

    @State private var askWidth: CGFloat = 0
    @State private var toolWidth: CGFloat = 0
    @State private var reconnectShown = false
    @State private var queueSettled = false
    @Environment(\.theme) private var theme

    private static var spacing: CGFloat { CGFloat(FooterFit.gap) }
    private static var margin: CGFloat { 12 }

    var body: some View {
        TimelineView(.everyMinute) { time in
            GeometryReader { geo in
                bar(geo.size.width, usage?.shown(now: time.date) ?? [], now: time.date)
            }
        }
        .font(theme.uiSmall)
        .lineLimit(1)
        .frame(height: DockModel.height)
        .background(alignment: .topLeading) {
            if let mode {
                Color.clear.frame(width: 1, height: 1)
                    .testNode("statusbar.mode", role: "text", label: mode)
            }
        }
        .background(WindowDragArea())
        .testNode("statusbar", role: "statusbar")
        .task(id: reconnecting) {
            reconnectShown = false
            guard reconnecting else { return }
            try? await Task.sleep(for: Self.reconnectQuiet)
            reconnectShown = !Task.isCancelled
        }
        .task(id: queueOnTheWay) {
            queueSettled = false
            guard queueOnTheWay else { return }
            try? await Task.sleep(for: Self.queueQuiet)
            if !Task.isCancelled { queueSettled = true }
        }
    }

    private func bar(_ width: CGFloat, _ windows: [UsageWindow], now: Date) -> some View {
        let message = message
        let fit = FooterFit(FooterFit.Widths(
            space: Double(width - 2 * Self.margin),
            fixed: Double(taken(plus ? SidebarButton.size : 0) + taken(askWidth) + taken(toolWidth)),
            label: Double(textWidth(label)),
            message: Double(message.map(messageWidth) ?? 0),
            name: name.map { Double(textWidth($0.text) + theme.spacing.s + theme.uiSize) } ?? 0,
            usage: windows.isEmpty ? 0 : Double(textWidth(UsageStatus.text(windows))),
            tail: Double(tailWidth(short: false)), shortTail: Double(tailWidth(short: true))
        ))
        return HStack(spacing: Self.spacing) {
            if fit.label {
                Text(label)
                    .foregroundStyle(theme.accentInk)
                    .fixedSize()
                    .testNode("statusbar.section", role: "text", label: label)
            }
            if plus { PlusButton(store: store) }
            if let name, let width = fit.name { nameView(name, CGFloat(width)) }
            if let message { messageView(message, CGFloat(fit.message)) }
            if checkShown {
                StatusAction(title: LinkPanelModel.check, icon: LinkPanelModel.icon, short: fit.short) { panel(.check) }
                    .testNode("statusbar.check", role: "button", label: LinkPanelModel.check)
            }
            if let queueLabel { queueButton(queueLabel, short: fit.short) }
            Spacer(minLength: 0)
            asks
            if fit.usage { UsageStatus(windows: windows, updatedAt: usage?.updatedAt, now: now) }
            tools
        }
        .padding(.horizontal, Self.margin)
        .frame(width: width, height: DockModel.height)
        .clipped()
    }

    private func taken(_ width: CGFloat) -> CGFloat {
        width > 0 ? width + Self.spacing : 0
    }

    private enum Message {
        case text(String, waits: Bool)
        case stopped(String)
        case reconnecting
        case folders(String)
    }

    private var message: Message? {
        if let whichKey { return .text(whichKey, waits: true) }
        if let failure { return .stopped(failure) }
        if reconnectShown, reconnecting { return .reconnecting }
        if let note { return .text(note, waits: false) }
        return StatusLine.newFolders(newFolders).map(Message.folders)
    }

    private var retryKey: String? { ShortcutOverrides.shared.label(AppShortcuts.retry) }

    private func messageWidth(_ message: Message) -> CGFloat {
        switch message {
        case .text(let text, _): textWidth(text) + 1
        case .stopped: problemWidth(problem ?? "core stopped", action: "Retry", key: retryKey)
        case .reconnecting: problemWidth(problem ?? "core reconnecting", action: "Retry now", key: nil)
        case .folders(let text): textWidth(text) + theme.spacing.m + actionWidth("Seen", key: nil)
        }
    }

    private func problemWidth(_ text: String, action: String, key: String?) -> CGFloat {
        textWidth("●") + textWidth(text) + 2 * theme.spacing.m + actionWidth(action, key: key)
    }

    private func actionWidth(_ title: String, key: String?) -> CGFloat {
        StatusAction.width(title, key: key, theme: theme)
    }

    private func textWidth(_ text: String) -> CGFloat {
        DockText.width(text, theme: theme)
    }

    private func nameView(_ name: StatusName, _ width: CGFloat) -> some View {
        HStack(spacing: theme.spacing.s) {
            Image(systemName: name.icon)
                .frame(width: theme.uiSize)
            Text(name.text)
                .truncationMode(.middle)
        }
        .foregroundStyle(theme.text2)
        .frame(width: width, alignment: .leading)
        .help(name.text)
        .testNode("statusbar.name", role: "text", label: name.text)
    }

    @ViewBuilder private func messageView(_ message: Message, _ width: CGFloat) -> some View {
        Group {
            switch message {
            case .text(let text, let waits):
                Text(text)
                    .foregroundStyle(waits ? theme.text2 : theme.foreground)
                    .help(text)
                    .testNode("statusbar.hints", role: "text", label: text)
            case .stopped(let failure):
                trouble(problem ?? "core stopped", ink: theme.dangerInk, action: "Retry", key: retryKey)
                    .help(failure)
            case .reconnecting:
                trouble(problem ?? "core reconnecting", ink: theme.warningInk, action: "Retry now", key: nil)
            case .folders(let text):
                folders(text)
            }
        }
        .truncationMode(.tail)
        .frame(width: width, alignment: .leading)
    }

    private func trouble(_ text: String, ink: Color, action: String, key: String?) -> some View {
        HStack(spacing: theme.spacing.m) {
            Text("●").foregroundStyle(ink)
            Text(text).foregroundStyle(theme.foreground)
            StatusAction(title: action, key: key, action: retry)
                .testNode("statusbar.retry", role: "button", label: action)
        }
        .testNode("statusbar.problem", role: "text", label: text)
    }

    private func folders(_ text: String) -> some View {
        HStack(spacing: theme.spacing.m) {
            Button(action: showFolders) {
                Text(text)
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

    private var checkShown: Bool {
        switch message {
        case .stopped, .reconnecting: true
        default: false
        }
    }

    private var queueOnTheWay: Bool { OutboxWords.onTheWay(queued, online: online) }

    private var queueLabel: String? {
        queueOnTheWay && !queueSettled ? nil : OutboxWords.count(queued)
    }

    private func queueText(_ label: String, short: Bool) -> String { short ? "\(queued.count)" : label }

    private func tailWidth(short: Bool) -> CGFloat {
        let check = checkShown ? StatusAction.width(LinkPanelModel.check, icon: true, short: short, theme: theme) : 0
        let queue = queueLabel.map { textWidth(queueText($0, short: short)) + theme.spacing.s + theme.uiSize } ?? 0
        return check + queue + (check > 0 && queue > 0 ? Self.spacing : 0)
    }

    private func queueButton(_ label: String, short: Bool) -> some View {
        Button { panel(.queue) } label: {
            HStack(spacing: theme.spacing.s) {
                Image(systemName: "clock")
                    .frame(width: theme.uiSize)
                Text(queueText(label, short: short))
                    .monospacedDigit()
            }
            .foregroundStyle(queued.contains(where: \.needsAnswer) ? theme.warningInk : theme.text2)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .fixedSize()
        .help(label)
        .accessibilityLabel(label)
        .testNode("statusbar.queued", role: "button", label: label)
    }

    private var needsButton: some View {
        Button(action: decide) {
            HStack(spacing: theme.spacing.s) {
                Image(systemName: "exclamationmark.circle")
                Text(StatusLine.needsLabel(needsCount))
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

    private var asksShown: Bool { slotShown || needsCount > 0 || bell }

    @ViewBuilder private var asks: some View {
        if asksShown {
            HStack(spacing: Self.spacing) {
                if slotShown {
                    slot
                        .lineLimit(1)
                        .fixedSize()
                        .frame(height: 22)
                        .clipped()
                }
                if needsCount > 0 { needsButton }
                if bell { BellButton(id: "statusbar.bell") }
            }
            .fixedSize()
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { askWidth = $0 }
            .onDisappear { askWidth = 0 }
        }
    }

    private var awakeShown: Bool { connected && awake?.state.map { $0.look != .off } == true }

    @ViewBuilder private var tools: some View {
        if voice != nil || awakeShown {
            HStack(spacing: Self.spacing) {
                if awakeShown, let awake {
                    KeepAwakeItem(model: awake, settings: awakeSettings, openSession: openSession)
                }
                if let voice { VoiceButton(voice: voice) }
            }
            .fixedSize()
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { toolWidth = $0 }
            .onDisappear { toolWidth = 0 }
        }
    }

    private static var reconnectQuiet: Duration { .milliseconds(500) }
    private static var queueQuiet: Duration { .seconds(1) }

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

struct StatusAction: View {
    let title: String
    var key: String?
    var icon: String?
    var short = false
    let action: () -> Void

    @Environment(\.theme) private var theme

    private static func iconWidth(_ theme: Theme) -> CGFloat { theme.uiSize + theme.spacing.s }

    @MainActor
    static func width(_ title: String, key: String? = nil, icon: Bool = false, short: Bool = false, theme: Theme) -> CGFloat {
        let parts = [icon ? iconWidth(theme) : nil, short ? nil : DockText.width(title, theme: theme), key.map { DockText.width($0, theme: theme) }].compactMap { $0 }
        return parts.reduce(0, +) + CGFloat(parts.count - 1) * theme.spacing.s + 2 * theme.spacing.m + 2
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: theme.spacing.s) {
                if let icon { Image(systemName: icon).frame(width: Self.iconWidth(theme)) }
                if !short { Text(title) }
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
        .help(short ? title : "")
        .accessibilityLabel(title)
    }
}

private struct UsageStatus: View {
    let windows: [UsageWindow]
    let updatedAt: Date?
    let now: Date

    @Environment(\.theme) private var theme

    static func text(_ windows: [UsageWindow]) -> String {
        "Claude · " + windows.map(\.label).joined(separator: " · ")
    }

    var body: some View {
        Text(Self.text(windows))
            .foregroundStyle(windows.contains { $0.status == .rejected } ? theme.dangerInk : theme.warningInk)
            .fixedSize()
            .help(help)
            .accessibilityLabel(windows.map { $0.detail(now: now) }.joined(separator: ". "))
            .testNode("statusbar.usage", role: "text", label: Self.text(windows))
    }

    private var help: String {
        var lines = windows.map { $0.detail(now: now) }
        if let updatedAt { lines.append("Updated \(updatedAt.formatted(date: .omitted, time: .shortened)) from the latest agent reply") }
        return lines.joined(separator: "\n")
    }
}
