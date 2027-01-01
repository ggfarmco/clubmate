import SwiftUI

import CompanionKit

/// A person of a list with a line for each of their devices. The whole block is one target.
struct PersonLabel: View {
    let item: SDUIItem

    private static let icon: CGFloat = 28
    private static let gap: CGFloat = 12
    private static let deviceGap: CGFloat = 8
    /// The symbol of a device grows with the text size.
    @ScaledMetric(relativeTo: .subheadline) private var deviceIcon: CGFloat = 20

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: Self.gap) {
                Image(systemName: item.icon ?? "person")
                    .foregroundStyle(Color.captionInk)
                    .frame(width: Self.icon)
                StateAfter {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(item.label)
                            .foregroundStyle(Color.text)
                        if let caption = item.caption {
                            Text(caption)
                                .font(.footnote)
                                .foregroundStyle(Color.captionInk)
                        }
                    }
                    .multilineTextAlignment(.leading)
                } state: {
                    if item.devices.isEmpty, let detail = item.detail { PersonState(text: detail, dot: item.dot == nil ? nil : true) }
                }
                if !item.disabled { RowChevron(always: true) }
            }
            if !item.devices.isEmpty {
                TimelineView(.everyMinute) { context in
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(item.devices) { device in
                            StateAfter(indent: deviceIcon + Self.deviceGap) {
                                HStack(spacing: Self.deviceGap) {
                                    Image(systemName: device.icon)
                                        .foregroundStyle(Color.captionInk)
                                        .frame(width: deviceIcon)
                                    Text(device.label)
                                        .foregroundStyle(Color.text)
                                        .multilineTextAlignment(.leading)
                                }
                                .font(.subheadline)
                            } state: {
                                PersonState(text: device.presence(now: context.date), dot: device.host == nil ? device.connected : nil)
                            }
                            .accessibilityElement(children: .combine)
                        }
                    }
                }
                .padding(.leading, Self.icon + Self.gap)
            }
        }
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 56, alignment: .leading)
        .contentShape(.rect)
    }
}

/// A state at the end of the line, or under it when both do not fit.
private struct StateAfter<Content: View, State: View>: View {
    var indent: CGFloat = 0
    @ViewBuilder let content: Content
    @ViewBuilder let state: State

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 8) {
                content
                Spacer(minLength: 8)
                state.fixedSize()
            }
            VStack(alignment: .leading, spacing: 2) {
                content
                state.padding(.leading, indent)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

private struct PersonState: View {
    let text: String
    /// Whether the line is up; nil has no dot.
    let dot: Bool?

    var body: some View {
        HStack(spacing: 6) {
            if let dot {
                Circle()
                    .fill(dot ? Color.successInk : Color.captionInk)
                    .frame(width: 7, height: 7)
                    .accessibilityHidden(true)
            }
            Text(text)
                .font(.footnote)
                .foregroundStyle(dot == true ? Color.successInk : Color.captionInk)
        }
    }
}
