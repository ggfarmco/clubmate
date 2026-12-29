import SwiftUI

import ClubmateDocument
import ClubmateShared
import CompanionKit

enum SessionRole: Equatable {
    case plain
    case asideSheet
    case asideFull
}

struct AsideEntry: Equatable {
    let key: String
    let ask: @MainActor (AsideAnchor) -> Void
    let mark: @MainActor (AsideAnchor) -> AsideState?

    static func == (a: Self, b: Self) -> Bool {
        a.key == b.key
    }
}

extension EnvironmentValues {
    @Entry var asideEntry: AsideEntry?
}

extension View {
    func optionMenu(_ anchor: AsideAnchor, title: String, detail: String?) -> some View {
        modifier(OptionMenu(anchor: anchor, text: [title, detail ?? ""].filter { !$0.isEmpty }.joined(separator: "\n")))
    }

    func messageAsideMenu(_ row: String, text: String) -> some View {
        modifier(MessageAsideMenu(row: row, text: text))
    }
}

private struct OptionMenu: ViewModifier {
    let anchor: AsideAnchor
    let text: String
    @Environment(\.asideEntry) private var entry

    func body(content: Content) -> some View {
        content.contextMenu {
            if let entry {
                Button(entry.mark(anchor) == nil ? "Ask aside" : "Open aside", systemImage: AsideGlyph.symbol) { entry.ask(anchor) }
            }
            Button("Copy", systemImage: "doc.on.doc") { UIPasteboard.general.string = text }
        }
    }
}

private struct MessageAsideMenu: ViewModifier {
    let row: String
    let text: String
    @Environment(\.asideEntry) private var entry

    func body(content: Content) -> some View {
        if let entry {
            content.contextMenu {
                Button("Ask aside", systemImage: AsideGlyph.symbol) {
                    entry.ask(AsideAnchor(message: String(row.split(separator: "/", maxSplits: 1).last ?? Substring(row)), quote: text))
                }
                Button("Copy", systemImage: "doc.on.doc") { UIPasteboard.general.string = text }
                ShareLink(item: text) { Label("Share…", systemImage: "square.and.arrow.up") }
            }
        } else {
            content
        }
    }
}

/// Opens the form that asks a person. The page draws it only for a node with `askPerson`.
struct AskPersonButton: View {
    let node: SDUINode
    let context: SDUIContext
    var quote: String?

    var body: some View {
        Button(SDUIAskPerson.label, systemImage: SDUIAskPerson.icon) { context.askPerson(node, quote: quote) }
    }
}

extension SDUIContext {
    func askPerson(_ node: SDUINode, quote: String?) {
        run { await $0.fire(node, .named(SDUIAskPerson.action, SDUIAskPerson.value(quote))) }
    }

    func askPersonItem(_ node: SDUINode) -> DocumentMenuItem? {
        guard node.askPerson != nil else { return nil }
        return DocumentMenuItem(title: SDUIAskPerson.label, icon: SDUIAskPerson.icon) { askPerson(node, quote: $0) }
    }
}

struct AsideGlyph: View {
    static let symbol = "bubble.left.and.bubble.right"
    let state: AsideState

    var body: some View {
        Image(systemName: Self.symbol)
            .font(.caption)
            .foregroundStyle(ink)
            .accessibilityLabel(state == .asks ? "aside asks you" : "aside")
    }

    private var ink: Color {
        switch state {
        case .thinking: .accentColor
        case .asks: Color.warningInk
        default: Color.captionInk
        }
    }
}

struct ReadOnlyPill: View {
    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: "eye")
            Text("read-only")
        }
            .font(.caption)
            .foregroundStyle(Color.captionInk)
            .lineLimit(1)
            .padding(.horizontal, 8)
            .frame(height: 20)
            .background(Color.surface2, in: .capsule)
    }
}

struct AsideHeader: View {
    let session: AgentSession
    let place: String

    var body: some View {
        VStack(spacing: 1) {
            HStack(spacing: 6) {
                Image(systemName: AsideGlyph.symbol)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                Text(session.displayTitle)
                    .font(.headline)
                    .lineLimit(1)
                    .truncationMode(.tail)
                ReadOnlyPill()
                    .fixedSize()
            }
            if !place.isEmpty {
                Text(place)
                    .font(.caption)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("aside.header")
    }
}

struct ForkedFromCard: View {
    let anchor: AsideAnchor
    let panel: AsidePanel?

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label(title, systemImage: AsideGlyph.symbol)
                .font(.caption)
                .foregroundStyle(Color.captionInk)
            if let quote = anchor.quote, anchor.message != nil {
                MarkdownView(text: quote, style: .footnote)
                    .font(.footnote)
                    .padding(.leading, 10)
                    .overlay(alignment: .leading) { Capsule().fill(Color.chipFill).frame(width: 3) }
            } else {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    if let header = panel?.header, !header.isEmpty {
                        Text(header)
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(Color.captionInk)
                            .padding(.horizontal, 8)
                            .frame(height: 20)
                            .background(Color.surface2, in: .capsule)
                    }
                    Text(panel?.text.nilIfEmpty ?? anchor.question ?? "")
                        .font(.subheadline)
                }
                if let option = anchor.option {
                    Text(optionLine(option))
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(12)
        .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(Color.border, style: StrokeStyle(lineWidth: 1.5, dash: [5, 4])))
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("aside.forked")
    }

    private var title: String {
        if anchor.askDoc != nil { return "Forked from the ask doc" }
        return anchor.message == nil ? "Forked from the question · read everything the session knew" : "Forked from a message · read everything the session knew"
    }

    private func optionLine(_ option: String) -> AttributedString {
        var line = AttributedString((panel?.option ?? 0) > 0 ? "Option \(panel?.option ?? 0) · " : "Option · ")
        var label = AttributedString(panel?.label.nilIfEmpty ?? option)
        label.font = .footnote.weight(.semibold)
        label.foregroundColor = .primary
        line += label
        if let description = panel?.description, !description.isEmpty { line += AttributedString(" — " + description) }
        return line
    }
}

struct AsideActions: View {
    let blocked: String?
    let sendBack: () -> Void
    let keep: () -> Void

    var body: some View {
        HStack(spacing: 10) {
            PrimaryCapsule(title: "Send back…", action: sendBack)
                .accessibilityIdentifier("aside.sendBack")
            PlainCapsule(title: "Keep", tint: .primary, action: keep)
                .frame(width: 110)
                .accessibilityIdentifier("aside.keep")
        }
        .disabled(blocked != nil)
        .padding(.horizontal, 12)
        .frame(maxWidth: 820)
    }
}

struct AsideStrip: View {
    let pinned: PinnedQuestion
    let panel: AsidePanel?
    let anchorOption: String?
    let blocked: String?
    let pick: (String) -> Void
    let other: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            (Text("The parent asks").foregroundStyle(Color.warningInk) + Text(" · " + (pinned.text.nilIfEmpty ?? pinned.title)))
                .font(.footnote)
                .lineLimit(2)
            FlowLayout(spacing: 8) {
                    ForEach(pinned.options) { option in
                        chip(option.label, on: option.on, marked: option.value == anchorOption) { pick(option.value) }
                            .accessibilityIdentifier("aside.strip." + option.value)
                    }
                    if pinned.other {
                        chip(pinned.otherLabel, on: pinned.otherOn, marked: false, action: other)
                            .accessibilityIdentifier("aside.strip.other")
                    }
            }
            .disabled(blocked != nil)
            Text("Pick here to answer question \(max(panel?.question ?? 1, 1)); Next / Send stay in the parent's card.")
                .font(.caption)
                .foregroundStyle(Color.captionInk)
        }
        .padding(12)
        .background(Color.warning.opacity(0.10), in: .rect(cornerRadius: 16))
        .padding(.horizontal)
        .padding(.vertical, 6)
        .frame(maxWidth: 820)
        .frame(maxWidth: .infinity)
        .background(Color.ground)
    }

    private func chip(_ title: String, on: Bool, marked: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Text(title).lineLimit(1)
                if marked { Image(systemName: AsideGlyph.symbol).font(.caption2) }
            }
            .font(.subheadline.weight(.semibold))
            .padding(.horizontal, 14)
            .frame(minHeight: 44)
            .background(Color.surface2, in: .capsule)
            .overlay(Capsule().strokeBorder(on ? Color.accentColor : .clear, lineWidth: 1.5))
            .contentShape(.capsule)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

struct AsidesPill: View {
    let count: Int
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            Text("\(count) asides")
                .font(.footnote.weight(.semibold))
                .padding(.horizontal, 4)
        }
        .accessibilityIdentifier("asides.pill")
    }
}

struct AsideListSheet: View {
    let asides: [AgentSession]
    let open: (String) -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List(asides) { aside in
                Button {
                    open(aside.id)
                    dismiss()
                } label: {
                    HStack(spacing: 12) {
                        AsideGlyph(state: aside.aside?.state ?? .open)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(aside.displayTitle)
                                .lineLimit(2)
                                .foregroundStyle(.primary)
                            Text(aside.aside?.detail ?? "")
                                .font(.footnote)
                                .foregroundStyle(aside.aside?.state == .asks ? Color.warningInk : Color.captionInk)
                        }
                        Spacer(minLength: 0)
                        RowChevron()
                    }
                    .listRowDensity()
                    .contentShape(.rect)
                }
                .buttonStyle(.plain)
            }
            .navigationTitle("Asides")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Done") { dismiss() } }
            }
        }
        .presentationDetents([.medium, .large])
    }
}

extension String {
    var nilIfEmpty: String? { isEmpty ? nil : self }
}

struct AsideItem: Identifiable, Hashable {
    let id: String
}

struct SendBackStart: Identifiable {
    let id = UUID()
    let to: AsideTarget
}
