import SwiftUI

import ClubmateProtocol
import CompanionKit

/// The line under the title of a session: how full its context is, and the way to a new session. A bar has no room for both.
struct ChatContextLine: View {
    let header: SDUINode
    let context: SDUIContext
    @State private var details = false
    @Environment(\.chatSeat) private var seat
    @Environment(\.sduiInset) private var inset

    static func handoff(_ header: SDUINode) -> SDUIChild? {
        header.headerButtons.first { $0.node.id?.hasSuffix("/handoff") == true }
    }

    static func fits(_ header: SDUINode) -> Bool {
        header.headerContext != nil || handoff(header) != nil
    }

    private var used: SDUIHeaderContext? { header.headerContext }

    private var offline: Bool { seat?.screens.computer.line == nil }

    var body: some View {
        VStack(spacing: 0) {
            Divider()
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 12) {
                    usage
                    Spacer(minLength: 12)
                    handoff
                }
                VStack(alignment: .leading, spacing: 0) {
                    usage
                    handoff
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .font(.subheadline)
            .padding(.horizontal, inset)
            Divider()
        }
        .sheet(isPresented: $details) {
            SessionDetailsSheet(header: header)
        }
    }

    private var usage: some View {
        Button { details = true } label: {
            Text(used.map { "Context \($0.fill)%" } ?? "Session details")
                .monospacedDigit()
                .foregroundStyle(Color.tone(used?.tone) ?? Color.captionInk)
                .fixedSize()
                .frame(minHeight: 44)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityHint("Shows the session details")
        .accessibilityIdentifier("chat.context")
    }

    @ViewBuilder private var handoff: some View {
        if let button = Self.handoff(header)?.node {
            Button { SDUIPress.run(button, context: context, form: nil) } label: {
                Label(button.string("label") ?? "", systemImage: button.string("icon") ?? "arrow.turn.down.right")
                    .fixedSize()
                    .frame(minHeight: 44)
                    .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .foregroundStyle(off(button) ? AnyShapeStyle(.tertiary) : AnyShapeStyle(.primary))
            .disabled(off(button))
            .accessibilityHint(button.string("help") ?? "")
            .accessibilityIdentifier("chat.handoff")
        }
    }

    private func off(_ button: SDUINode) -> Bool { button.bool("disabled") == true || offline }
}

struct SessionDetailsSheet: View {
    let header: SDUINode
    @Environment(\.dismiss) private var dismiss

    private var why: String? { ChatContextLine.handoff(header)?.node.string("help") }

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
