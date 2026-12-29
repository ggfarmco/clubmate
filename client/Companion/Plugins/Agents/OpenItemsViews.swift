import SwiftUI

import CompanionKit

struct OpenClosedRow: View {
    let items: OpenItems

    var body: some View {
        Label(items.summary, systemImage: "checkmark")
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct OpenClosingLine: View {
    let count: Int
    let agentName: String
    let undo: () -> Void

    var body: some View {
        DockCard(neutral: true) {
            HStack(spacing: 12) {
                SessionGlyphView(glyph: .open)
                VStack(alignment: .leading, spacing: 2) {
                    Text(count == 1 ? "Closed 1 item" : "Closed \(count) items")
                        .font(.subheadline.weight(.semibold))
                        .lineLimit(1)
                    Text("\(agentName) hears “none of these” next turn")
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(2)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                Button("Undo", action: undo)
                    .font(.subheadline.weight(.semibold))
                    .frame(minHeight: 44)
                    .contentShape(.rect)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 6)
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("open-closing")
    }
}

struct OpenItemsCard: View {
    let card: OpenCard
    let count: Int
    let folded: Bool
    let blocked: String?
    @Binding var draft: OpenDraft
    var focused: FocusState<String?>.Binding
    let fold: () -> Void
    let later: @MainActor () async throws -> Void
    let send: @MainActor () async throws -> Void
    let no: () -> Void
    @State private var sending = false
    @State private var failure: String?
    @State private var contentHeight: CGFloat = 0
    @State private var dragging = false
    @State private var pulled = false
    @GestureState(resetTransaction: Transaction(animation: Motion.disclosure)) private var drag: CGFloat = 0
    @State private var restHeight: CGFloat = 0

    var body: some View {
        DockCard(neutral: true) {
            if folded && !draft.unfolded {
                foldedLine
            } else {
                full
            }
        }
        .frame(height: drag > 0 ? restHeight : nil)
        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height in
            if drag == 0 { restHeight = height }
        }
        .frame(height: drag > 0 ? max(Self.dragFloor, restHeight - drag) : nil, alignment: .top)
        .clipShape(.rect(cornerRadius: 20))
        .contentShape(.rect(cornerRadius: 20))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("open-card")
    }

    private static let dragFloor: CGFloat = 56

    private var countLabel: String {
        "\(count) open"
    }

    private var foldedLine: some View {
        Button {
            Motion.disclose { draft.unfolded = true }
        } label: {
            HStack(spacing: 10) {
                SessionGlyphView(glyph: .open)
                Text("Open after this turn")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(.primary)
                    .lineLimit(1)
                Spacer(minLength: 0)
                OpenCountChip(text: countLabel)
                RowChevron(always: true).environment(\.rowFaintInk, .faint)
            }
            .padding(.horizontal, 16)
            .frame(minHeight: 50)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .gesture(DragGesture(minimumDistance: 12).onEnded { value in
            if value.translation.height < -24 { Motion.disclose { draft.unfolded = true } }
        })
    }

    private var full: some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(spacing: 0) {
                Capsule()
                    .fill(Color.faint)
                    .frame(width: 36, height: 5)
                    .frame(maxWidth: .infinity)
                    .frame(height: 14)
                    .accessibilityHidden(true)
                HStack(spacing: 10) {
                    SessionGlyphView(glyph: .open)
                    Text("Open after this turn")
                        .font(.subheadline.weight(.semibold))
                        .lineLimit(1)
                    Spacer(minLength: 0)
                    OpenCountChip(text: countLabel)
                }
                .padding(.horizontal, 16)
                .padding(.top, 4)
                .padding(.bottom, 10)
            }
            .contentShape(.rect)
            .gesture(DragGesture(minimumDistance: 8, coordinateSpace: .global).updating($drag) { value, drag, _ in
                guard canFold else { return }
                drag = max(0, value.translation.height)
            }.onEnded { value in
                if canFold, value.translation.height > 64 || value.predictedEndTranslation.height > 180 {
                    foldNow()
                }
            })
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("open-grab")
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(card.sections.enumerated()), id: \.element.id) { index, section in
                        if index > 0 { Divider() }
                        if section.id == current.id {
                            expanded(section)
                        } else {
                            foldedRow(section)
                        }
                    }
                    if let overflow = card.overflowLine {
                        Divider()
                        Text(overflow)
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                            .padding(.horizontal, 16)
                    }
                }
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { contentHeight = $0 }
                }
                .frame(maxHeight: contentHeight)
                .scrollBounceBehavior(.always, axes: .vertical)
                .onScrollGeometryChange(for: Bool.self) { geometry in
                    geometry.contentOffset.y + geometry.contentInsets.top < -56
                } action: { _, far in
                    if dragging { pulled = far }
                }
                .onScrollPhaseChange { old, phase in
                    dragging = phase == .interacting
                    guard old == .interacting, phase != .interacting else { return }
                    if pulled, canFold { foldNow() }
                    pulled = false
                }
                .task(id: focused.wrappedValue) {
                    guard let item = focused.wrappedValue else { return }
                    try? await Task.sleep(for: .milliseconds(350))
                    withAnimation { proxy.scrollTo(Self.otherAnchor(item), anchor: .bottom) }
                }
                .onChange(of: draft.others) {
                    guard let item = focused.wrappedValue else { return }
                    proxy.scrollTo(Self.otherAnchor(item), anchor: .bottom)
                }
            }
            Divider()
            actions
                .padding(.horizontal, 16)
                .padding(.top, 12)
                .padding(.bottom, 16)
        }
    }

    private static func otherAnchor(_ item: String) -> String {
        "other/" + item
    }

    private var current: OpenSection {
        card.sections.first { $0.id == draft.section } ?? card.sections[0]
    }

    private func expanded(_ section: OpenSection) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                OpenNumber(number: section.number, done: draft.summary(section) != nil)
                OpenHeaderChip(text: section.chip)
            }
            Text(Markdown.inline(section.title))
                .font(.title3.weight(.semibold))
                .fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled)
            switch section {
            case .decision(let item):
                OpenChoices(item: item, draft: $draft, focused: focused)
                Color.clear
                    .frame(height: 0)
                    .id(Self.otherAnchor(item.id))
            case .offers(let items):
                ForEach(items) { item in
                    OpenOfferChoice(item: item, draft: $draft)
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 4)
        .padding(.bottom, 14)
    }

    private func foldedRow(_ section: OpenSection) -> some View {
        Button {
            Motion.disclose { draft.section = section.id }
        } label: {
            HStack(spacing: 10) {
                OpenNumber(number: section.number, done: draft.summary(section) != nil)
                OpenHeaderChip(text: section.chip)
                Text(draft.summary(section) ?? section.folded)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
                    .frame(maxWidth: .infinity, alignment: .leading)
                RowChevron(always: true).environment(\.rowFaintInk, .faint)
            }
            .padding(.horizontal, 16)
            .frame(minHeight: 50)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
    }

    private var answerable: Bool {
        blocked == nil && !sending && !draft.answered(card.items).isEmpty
    }

    private var actions: some View {
        VStack(alignment: .leading, spacing: 10) {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 10) {
                    noButton
                        .frame(maxWidth: 96)
                    laterButton
                        .frame(maxWidth: 96)
                    sendButton
                }
                VStack(spacing: 10) {
                    HStack(spacing: 10) {
                        noButton
                        laterButton
                    }
                    sendButton
                }
            }
            if let blocked {
                Text(blocked)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(2)
            }
            if let failure {
                Label(failure, systemImage: "exclamationmark.triangle.fill")
                    .font(.footnote)
                    .foregroundStyle(Color.danger)
            }
        }
    }

    private var noButton: some View {
        PlainCapsule(title: "No to All", tint: Color.danger, action: no)
            .answering(blocked == nil && !sending, enabled: blocked == nil)
    }

    private var laterButton: some View {
        PlainCapsule(title: "Later", tint: .primary) { foldNow() }
            .answering(blocked == nil && !sending, enabled: blocked == nil)
    }

    private var canFold: Bool {
        blocked == nil && !sending
    }

    private func foldNow() {
        fold()
        run(later)
    }

    private var sendButton: some View {
        PrimaryCapsule(title: "Send answers") { run(send) }
            .answering(answerable, enabled: answerable)
    }

    private func run(_ work: @escaping @MainActor () async throws -> Void) {
        sending = true
        failure = nil
        Task {
            do {
                try await work()
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
            }
            sending = false
        }
    }
}
