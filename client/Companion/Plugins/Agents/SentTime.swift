import SwiftUI

import CompanionKit

@MainActor
@Observable
final class SentTimes {
    static let shared = SentTimes()

    private(set) var shown: Set<String> = []

    func toggle(_ id: String) {
        Motion.disclose {
            if shown.remove(id) == nil { shown.insert(id) }
        }
    }
}

struct SentTimeStamp<Content: View>: View {
    let at: Date?
    let key: String?
    let edge: HorizontalAlignment
    @ViewBuilder let content: Content

    var body: some View {
        if let at, let key {
            VStack(alignment: edge, spacing: 4) {
                if SentTimes.shared.shown.contains(key) {
                    Text(MessageTime.label(at, now: .now))
                        .font(.caption)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                        .transition(.opacity)
                        .accessibilityIdentifier("sentTime")
                }
                content
            }
            .frame(maxWidth: .infinity, alignment: Alignment(horizontal: edge, vertical: .center))
            .onTapGesture { SentTimes.shared.toggle(key) }
            .accessibilityAction(named: "Show time") { SentTimes.shared.toggle(key) }
        } else {
            content
        }
    }
}
