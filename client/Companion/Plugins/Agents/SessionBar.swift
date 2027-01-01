import SwiftUI

import ClubmateProtocol
import ClubmateShared
import CompanionKit

/// The name and the state of a session in the bar. The bar has one line for the name; a press shows the whole of it.
struct SessionBarTitle: View {
    let header: SDUINode
    let title: String
    @State private var details = false
    @Environment(\.horizontalSizeClass) private var sizeClass

    private var pad: Bool { PadLayout.on(sizeClass) }

    private var units: [String] {
        header.headerSegments() + [header.string("time")].compactMap(\.self)
    }

    private var state: String {
        units.joined(separator: " · ")
    }

    /// The state with all its units, then with fewer: a narrow bar drops whole units from the end. The details have them all.
    private var fits: [String] {
        units.indices.reversed().map { units.prefix($0 + 1).joined(separator: " · ") }
    }

    var body: some View {
        Button { details = true } label: {
            VStack(alignment: pad ? .leading : .center, spacing: 1) {
                HStack(spacing: 5) {
                    Text(title)
                        .font(pad ? .title3.weight(.semibold) : .headline)
                    Image(systemName: "chevron.down")
                        .font(.caption2.weight(.semibold))
                        .foregroundStyle(Color.captionInk)
                }
                if !state.isEmpty {
                    HStack(spacing: 4) {
                        if let icon = header.string("icon") {
                            Image(systemName: icon)
                                .imageScale(.small)
                                .foregroundStyle(Color.tone(header.headerStatusTone) ?? Color.captionInk)
                        }
                        ViewThatFits(in: .horizontal) {
                            ForEach(fits, id: \.self) { Text($0) }
                        }
                        .monospacedDigit()
                        .foregroundStyle(Color.captionInk)
                    }
                    .font(pad ? .subheadline : .caption)
                }
            }
            .lineLimit(1)
            .frame(minWidth: 0, idealWidth: pad ? PadLayout.headerIdeal : nil, maxWidth: pad ? .infinity : nil, minHeight: 44, alignment: .leading)
            .padding(.leading, pad ? 8 : 0) // the bar starts 8 pt before the text of the chat
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(state.isEmpty ? title : title + ", " + state)
        .accessibilityHint("Shows the session details")
        .accessibilityAddTraits([.isHeader, .isButton])
        .accessibilityIdentifier("chat.title")
        .sheet(isPresented: $details) { SessionDetailsSheet(header: header) }
    }
}

extension SDUINode {
    /// The button Hand off of a session header. A chat has it in the session menu.
    var headerHandoff: SDUIChild? { headerButtons.first { $0.node.id?.hasSuffix("/handoff") == true } }
}

/// What the bar has no room for: what waits, the card or the access of the session, and its buttons. A session without them has no row.
/// The chat goes on under the rows, so each part stands on glass of its own.
struct SessionRows: View {
    let header: SDUINode
    let context: SDUIContext
    @Environment(\.sduiInset) private var inset
    @Environment(\.sectionLine) private var sectionLine
    @Environment(\.chatStop) private var stop

    static let glass: Glass = .regular.tint(Color.surface1.opacity(0.85))

    private var facts: String {
        [sectionLine, header.string("facts") ?? header.string("meta")].compactMap(\.self).filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private var buttons: [SDUIChild] {
        header.headerOverflow().shown.filter { $0.id != header.headerHandoff?.id } + [header.headerStop, header.headerCorner].compactMap(\.self)
    }

    var body: some View {
        let badges = header.headerBadges()
        if !badges.isEmpty || !facts.isEmpty || !buttons.isEmpty || stop != nil {
            VStack(alignment: .leading, spacing: 8) {
                if !badges.isEmpty {
                    FlowLayout(spacing: 6) {
                        ForEach(Array(badges.enumerated()), id: \.offset) { _, badge in
                            BadgeView(text: badge.text, tone: badge.tone)
                                .glassEffect(Self.glass, in: .capsule)
                        }
                    }
                }
                if !facts.isEmpty {
                    Text(facts)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(2)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 5)
                        .glassEffect(Self.glass, in: .rect(cornerRadius: 14))
                        .accessibilityIdentifier("chat.facts")
                }
                if !buttons.isEmpty || stop != nil {
                    FlowLayout(spacing: 8) {
                        ForEach(buttons) { SDUINodeView(node: $0.node, context: context) }
                        if let stop { ChatStopButton(stop: stop) }
                    }
                }
            }
            .environment(\.sduiInset, 0)
            .environment(\.glassButtons, true)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, inset)
            .padding(.vertical, 8)
        }
    }
}

struct SessionDetailsSheet: View {
    let header: SDUINode
    @Environment(\.dismiss) private var dismiss

    private var why: String? { header.headerHandoff?.node.string("help") }

    var body: some View {
        NavigationStack {
            List {
                Section {
                    Text(header.string("title") ?? "")
                        .font(.headline)
                        .textSelection(.enabled)
                        .accessibilityIdentifier("session.title")
                    ForEach(Array(header.headerDetails().enumerated()), id: \.offset) { _, row in
                        VStack(alignment: .leading, spacing: 6) {
                            Text(row.label)
                                .font(.footnote)
                                .foregroundStyle(Color.captionInk)
                            value(row)
                        }
                        .accessibilityElement(children: .combine)
                    }
                } footer: {
                    if let why { Text(why) }
                }
            }
            .navigationTitle("Session details")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
            }
        }
        .presentationDetents([.medium, .large])
    }

    @ViewBuilder private func value(_ row: SDUIHeaderDetail) -> some View {
        Text(row.value).monospacedDigit()
        if row.label == "Context", let used = header.headerContext {
            ProgressView(value: Double(min(used.fill, 100)), total: 100)
                .tint(Color.tone(used.tone) ?? Color.accent)
                .accessibilityHidden(true)
        }
    }
}
