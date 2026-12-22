import SwiftUI

struct VoiceBar: View {
    let fraction: Double

    @Environment(\.theme) private var theme

    var body: some View {
        GeometryReader { geometry in
            Capsule()
                .fill(theme.accent)
                .frame(width: geometry.size.width * fraction)
        }
        .frame(height: 3)
        .background(Capsule().fill(theme.border))
        .accessibilityHidden(true)
    }
}

struct VoiceCountdownBar: View {
    let remaining: (Date) -> Double

    var body: some View {
        TimelineView(.animation) { context in
            VoiceBar(fraction: remaining(context.date))
        }
    }
}
