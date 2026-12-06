import SwiftUI

import ClubmateKit

struct PaneHeader: View {
    let title: String
    var icon: String?
    var worktree: String?
    let lights: Bool
    var screen: ScreenSwitch?

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.m) {
            if let icon {
                Image(systemName: icon)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
            }
            Text(title)
                .font(theme.strong)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(title)
            if let worktree {
                WorktreeChip(name: worktree)
            }
            Spacer(minLength: 0)
            if let screen {
                screen
            }
        }
        .padding(.leading, lights ? WindowLights.inset : theme.gutter)
        .padding(.trailing, theme.gutter)
        .frame(height: theme.header)
        .frame(maxWidth: .infinity)
        .background(WindowDragArea())
        .background(theme.surface1, ignoresSafeAreaEdges: [])
        .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
        .testNode("pane.header", role: "header", label: title)
    }
}

struct TerminalTitle: View {
    let terminal: TerminalInstance
    let worktree: String

    @Environment(\.theme) private var theme

    var body: some View {
        Image(systemName: "apple.terminal")
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
        Text(terminal.title)
            .font(theme.strong)
            .foregroundStyle(theme.foreground)
            .lineLimit(1)
            .truncationMode(.tail)
            .help(terminal.title)
        WorktreeChip(name: worktree)
    }
}

private struct WorktreeChip: View {
    let name: String

    @Environment(\.theme) private var theme

    var body: some View {
        Label(name, systemImage: "arrow.triangle.branch")
            .labelStyle(.titleAndIcon)
            .font(theme.uiSmall)
            .foregroundStyle(theme.text2)
            .lineLimit(1)
            .truncationMode(.middle)
            .padding(theme.spacing.badge)
            .background(theme.surface2, in: RoundedRectangle(cornerRadius: theme.radius.s))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.s).strokeBorder(theme.border))
            .help(name)
            .layoutPriority(-1)
    }
}

struct ScreenSwitch: View, Equatable {
    let screen: ShellScreen
    let enabled: Bool
    let toggle: () -> Void

    @Environment(\.theme) private var theme

    static let disabledOpacity = 0.42

    nonisolated static func == (lhs: ScreenSwitch, rhs: ScreenSwitch) -> Bool {
        lhs.screen == rhs.screen && lhs.enabled == rhs.enabled
    }

    var body: some View {
        HStack(spacing: theme.spacing.s) {
            HStack(spacing: 0) {
                segment("Main", .main)
                segment("Scratch", .scratch)
            }
            .padding(2)
            .background(theme.surface2, in: RoundedRectangle(cornerRadius: theme.radius.s))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.s).strokeBorder(theme.border))
            Text(AppShortcuts.scratch.labels[0])
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .padding(theme.spacing.badge)
                .overlay(RoundedRectangle(cornerRadius: theme.radius.s).strokeBorder(theme.borderStrong))
        }
        .fixedSize()
        .opacity(enabled ? 1 : Self.disabledOpacity)
        .disabled(!enabled)
        .help(enabled ? "Main · Scratch" : ShellNote.noWorktreeText)
        .testNode("pane.screen", role: "switch", label: enabled ? screen.rawValue : "\(screen.rawValue) disabled")
    }

    private func segment(_ label: String, _ value: ShellScreen) -> some View {
        let active = value == screen
        return Button {
            if !active { toggle() }
        } label: {
            Text(label)
                .font(theme.uiSmall)
                .foregroundStyle(active ? theme.foreground : theme.muted)
                .padding(.horizontal, theme.spacing.m)
                .frame(height: theme.control - 6)
                .background(active ? theme.selected : .clear, in: RoundedRectangle(cornerRadius: theme.radius.s - 1))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}
