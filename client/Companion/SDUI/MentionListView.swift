import SwiftUI

import CompanionKit

/// The names after `@`, over the text field in the flow of the form. `MentionPick` decides what it shows.
struct MentionListView: View {
    let list: MentionList
    let cursor: Int
    let take: (SDUIMention) -> Void

    @State private var height: CGFloat = 0
    @Environment(\.horizontalSizeClass) private var sizeClass

    /// Half of the fourth row shows that there are more. A 320 pt phone has no more room over the keyboard.
    private static let maxHeight: CGFloat = 200
    private static let width: CGFloat = 340

    var body: some View {
        let picked = list.rows[cursor].id
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(list.groups) { group in
                        Text(group.title)
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                            .padding(.top, 8)
                            .padding(.bottom, 2)
                            .accessibilityAddTraits(.isHeader)
                        ForEach(group.rows) { mention in
                            if mention.id != group.rows.first?.id { Divider() }
                            row(mention, picked: mention.id == picked)
                        }
                    }
                }
                .padding(.horizontal, 14)
                .padding(.bottom, 4)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
            }
            .scrollBounceBehavior(.basedOnSize)
            .onChange(of: picked) { _, id in proxy.scrollTo(id) }
        }
        .frame(maxWidth: sizeClass == .regular ? Self.width : .infinity)
        .frame(height: min(height, Self.maxHeight))
        .background(Color.surface1, in: .rect(cornerRadius: 16))
        .clipShape(.rect(cornerRadius: 16))
        .overlay { RoundedRectangle(cornerRadius: 16).strokeBorder(Color.chipFill, lineWidth: 1) }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("mentions")
        .onAppear { AccessibilityNotification.Announcement(list.rows.count == 1 ? "1 name" : "\(list.rows.count) names").post() }
    }

    private func row(_ mention: SDUIMention, picked: Bool) -> some View {
        Button { take(mention) } label: {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Image(systemName: mention.isPerson ? "person" : "sparkles")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .frame(width: 18)
                VStack(alignment: .leading, spacing: 1) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(mention.title)
                            .fontWeight(picked ? .semibold : .regular)
                            .foregroundStyle(Color.primary)
                            .layoutPriority(mention.isPerson ? 0 : 1)
                        if let note = mention.note {
                            Text(note)
                                .font(.subheadline)
                                .foregroundStyle(picked && mention.isPerson ? Color.accent : .captionInk)
                        }
                    }
                    if let about = mention.about {
                        Text(about)
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                    }
                }
                Spacer(minLength: 0)
            }
            .lineLimit(1)
            .padding(.vertical, 6)
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(mention.spoken)
        .accessibilityAddTraits(picked ? .isSelected : [])
        .accessibilityIdentifier("mention." + mention.handle)
        .id(mention.id)
    }
}
