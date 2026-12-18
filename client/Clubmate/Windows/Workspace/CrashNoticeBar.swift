import SwiftUI

import ClubmateKit

struct CrashNoticeBar: View {
    let previous: AppRunLog.Marker
    let send: () -> Void
    let dismiss: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        let message = CrashNoticeText.message(previous)
        HStack(spacing: theme.spacing.m) {
            Image(systemName: "exclamationmark.triangle")
                .font(theme.ui)
                .foregroundStyle(theme.warningInk)
            Text(message)
                .font(theme.ui)
                .foregroundStyle(theme.foreground)
                .lineLimit(2)
                .help(message)
                .frame(maxWidth: .infinity, alignment: .leading)
                .layoutPriority(1)
            CardButton(label: "Send report…", action: send)
                .fixedSize()
            CardButton(label: "Dismiss", tone: .ghost, action: dismiss)
                .fixedSize()
        }
        .padding(.horizontal, theme.gutter * 1.5)
        .padding(.vertical, theme.gutter * 0.75)
        .frame(minWidth: 0, maxWidth: .infinity)
        .background(theme.surface1)
        .background(theme.background)
        .overlay(alignment: .top) { theme.border.frame(height: 1) }
        .testNode("crash-notice", role: "banner", label: message)
    }
}
