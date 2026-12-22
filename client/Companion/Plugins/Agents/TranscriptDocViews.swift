import SwiftUI

import CompanionKit

struct WaitingDocs: View {
    let cards: [DocCard]
    let open: (DocCard) -> Void

    var body: some View {
        ForEach(cards) { card in
            DocCardButton(card: card) { open(card) }
        }
    }
}

struct MentionedDocs: View {
    let label: String
    let cards: [DocCard]
    let open: (String) -> Void
    @State private var expanded = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Button {
                Motion.disclose { expanded.toggle() }
            } label: {
                HStack(spacing: 8) {
                    Image(systemName: "doc.on.doc")
                    Text(label)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Image(systemName: "chevron.right")
                        .font(.caption2.weight(.semibold))
                        .rotationEffect(.degrees(expanded ? 90 : 0))
                }
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .padding(.horizontal, 14)
                .frame(minHeight: 44)
                .background(Color.surface2, in: .capsule)
                .contentShape(.capsule)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(label)
            .accessibilityValue(expanded ? "Expanded" : "Collapsed")
            .accessibilityHint(expanded ? "Hides the docs this message mentions" : "Shows the docs this message mentions")
            if expanded {
                ForEach(cards) { card in
                    DocCardButton(card: card) { open(card.path) }
                }
            }
        }
    }
}

struct DocCardButton: View {
    let card: DocCard
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 12) {
                Image(systemName: card.kind.symbol)
                    .font(.body)
                    .foregroundStyle(.tint)
                    .frame(width: 40, height: 40)
                    .background(Color.accentWashSteady, in: .rect(cornerRadius: 10))
                VStack(alignment: .leading, spacing: 2) {
                    Text(card.title)
                        .font(.body.weight(.semibold))
                        .foregroundStyle(.primary)
                        .lineLimit(1)
                        .truncationMode(.tail)
                    HStack(spacing: 0) {
                        Text("\(card.kind.label) · ")
                            .fixedSize()
                        Text(card.rel)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .layoutPriority(1)
                Image(systemName: "arrow.up.forward.square")
                    .font(.body)
                    .foregroundStyle(Color.captionInk)
            }
            .padding(12)
            .frame(maxWidth: .infinity, minHeight: 64, alignment: .leading)
            .background(Color.surface1, in: .rect(cornerRadius: 20))
            .overlay { RoundedRectangle(cornerRadius: 20).strokeBorder(Color.border, lineWidth: 0.5) }
            .contentShape(.rect(cornerRadius: 20))
        }
        .buttonStyle(DocCardPressStyle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Open \(card.title)")
        .accessibilityValue(card.subtitle)
        .accessibilityAddTraits(.isButton)
    }
}

private struct DocCardPressStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .opacity(configuration.isPressed ? 0.6 : 1)
    }
}

struct AskedDocRecord: View {
    let asked: Elicitation.AskedDoc
    let act: ((String) -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label {
                Text(asked.line)
                    .lineLimit(2)
                    .truncationMode(.tail)
            } icon: {
                Image(systemName: "doc.text")
            }
            .foregroundStyle(Color.captionInk)
            if let pending = asked.pending {
                switch asked.state {
                case .writing:
                    TimelineView(.periodic(from: .now, by: 1)) { context in
                        Label {
                            Text(asked.since.map { pending + " · " + Elicitation.AskedDoc.clock(context.date.timeIntervalSince($0)) } ?? pending)
                                .monospacedDigit()
                                .lineLimit(1)
                        } icon: {
                            Image(systemName: "circle.dotted")
                        }
                    }
                    .foregroundStyle(Color.accentColor)
                    .accessibilityIdentifier("askeddoc.writing")
                case .nodoc:
                    Label(pending, systemImage: "exclamationmark.circle")
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(2)
                    fallback
                default:
                    Label(pending, systemImage: "text.bubble")
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                }
            }
        }
        .font(.footnote)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("askeddoc.record")
    }

    @ViewBuilder
    private var fallback: some View {
        if let act, asked.askAgain != nil || asked.answerHere != nil {
            HStack(spacing: 8) {
                if let askAgain = asked.askAgain {
                    Button(askAgain, systemImage: "arrow.clockwise") { act(Elicitation.AskedDoc.askAgainAction) }
                        .buttonStyle(.bordered)
                        .accessibilityIdentifier("askeddoc.askagain")
                }
                if let answerHere = asked.answerHere {
                    Button(answerHere) { act(Elicitation.AskedDoc.answerHereAction) }
                        .buttonStyle(.borderless)
                        .accessibilityIdentifier("askeddoc.answerhere")
                }
            }
            .font(.footnote.weight(.semibold))
            .controlSize(.small)
            .tint(.primary)
            .padding(.leading, 24)
        }
    }
}
