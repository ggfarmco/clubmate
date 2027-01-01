import AppKit
import SwiftUI

/// The bar takes its own place, so it does not cover the message field of a session.
struct ScreenshotBarHost: ViewModifier {
    @Environment(AppModel.self) private var app

    func body(content: Content) -> some View {
        VStack(spacing: 0) {
            content
            if let shot = app.screenshots.shot {
                ScreenshotBar(shot: shot) { [app] in app.sendScreenshot(shot) } dismiss: { [app] in app.screenshots.dismiss() }
            }
        }
    }
}

private struct ScreenshotBar: View {
    let shot: ScreenshotOffer.Shot
    let start: () -> Void
    let dismiss: () -> Void

    @Environment(\.theme) private var theme
    @State private var picture: NSImage?

    var body: some View {
        let text = "Send this screenshot to a new session in \(shot.place)?"
        HStack(spacing: theme.spacing.m) {
            if let picture {
                Image(nsImage: picture)
                    .resizable()
                    .scaledToFit()
                    .frame(height: theme.rowHeight2)
                    .fixedSize(horizontal: true, vertical: false)
                    .clipShape(.rect(cornerRadius: theme.radius.s))
                    .overlay { RoundedRectangle(cornerRadius: theme.radius.s).stroke(theme.border, lineWidth: 1) }
                    .accessibilityHidden(true)
            }
            Text(text)
                .font(theme.ui)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.label)
                .help(text)
                .frame(maxWidth: .infinity, alignment: .leading)
            CardButton(label: "New session", action: start)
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
        .task(id: shot) { picture = NSImage(contentsOf: shot.file) }
        .testNode("screenshot-offer", role: "banner", label: text)
    }
}
