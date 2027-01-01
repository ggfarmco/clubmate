import Observation
import SwiftUI

import ClubmateKit

@MainActor
@Observable
final class EventBanner {
    private(set) var message: String?
    private(set) var quiet = false
    /// What stays until the user closes it or sends: one line for each file that did not go up.
    private(set) var lines: [String] = []

    @ObservationIgnored private var dismissal: Task<Void, Never>?

    func add(_ line: String) {
        if !lines.contains(line) { lines.append(line) }
    }

    func clear() {
        lines = []
    }

    func show(_ message: String, quiet: Bool = false) {
        self.message = message
        self.quiet = quiet
        dismissal?.cancel()
        dismissal = Task { [weak self] in
            try? await Task.sleep(for: .seconds(quiet ? 6 : 3))
            guard !Task.isCancelled else { return }
            self?.message = nil
        }
    }
}

private struct EventBannerModifier: ViewModifier {
    let shared: EventBanner?

    @State private var own = EventBanner()
    @Environment(\.theme) private var theme

    private var banner: EventBanner { shared ?? own }

    func body(content: Content) -> some View {
        VStack(spacing: 0) {
            content
                .environment(banner)
                .overlay(alignment: .bottom) {
                    if let message = banner.message {
                        BannerLabel(text: message, edge: .top, quiet: banner.quiet)
                            .transition(.move(edge: .bottom).combined(with: .opacity))
                    }
                }
            // The lines stay, so they take their own place and cover no field.
            if !banner.lines.isEmpty { BannerList(lines: banner.lines, close: banner.clear) }
        }
            .animation(.easeOut(duration: 0.15), value: banner.message)
            .animation(.easeOut(duration: 0.15), value: banner.lines)
    }
}

private struct BannerList: View {
    let lines: [String]
    let close: () -> Void

    @Environment(\.theme) private var theme

    private static let most = 6

    var body: some View {
        HStack(alignment: .top, spacing: theme.spacing.m) {
            if lines.count > Self.most {
                ScrollView { list }.frame(height: theme.rowHeight * CGFloat(Self.most))
            } else {
                list
            }
            Button(action: close) {
                Image(systemName: "xmark")
                    .foregroundStyle(theme.text2)
                    .frame(width: theme.rowHeight, height: theme.rowHeight)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help("Close")
            .accessibilityLabel("Close")
            .testNode("banner.close", role: "button", label: "Close")
        }
        .font(theme.ui)
        .padding(.horizontal, theme.gutter * 1.5)
        .padding(.vertical, theme.gutter * 0.75)
        .background(theme.toneBg(theme.dangerInk))
        .background(theme.background)
        .overlay(alignment: .top) { theme.border.frame(height: 1) }
    }

    private var list: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(lines, id: \.self) { line in
                Text(line)
                    .foregroundStyle(theme.foreground)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, minHeight: theme.rowHeight, alignment: .leading)
                    .testNode("banner.line", role: "banner", label: line)
            }
        }
    }
}

struct BannerLabel: View {
    let text: String
    let edge: Alignment
    var quiet = false

    @Environment(\.theme) private var theme

    var body: some View {
        Text(text)
            .font(theme.ui)
            .foregroundStyle(theme.foreground)
            .lineLimit(2)
            .textSelection(.enabled)
            .padding(.horizontal, theme.gutter * 1.5)
            .padding(.vertical, theme.gutter * 0.75)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(quiet ? theme.surface1 : theme.toneBg(theme.dangerInk))
            .background(theme.background)
            .overlay(alignment: edge) { theme.border.frame(height: 1) }
            .testNode("banner", role: "banner", label: text)
    }
}

extension View {
    func eventBanner(_ banner: EventBanner? = nil) -> some View {
        modifier(EventBannerModifier(shared: banner))
    }
}
