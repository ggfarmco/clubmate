import SwiftUI

import CompanionKit

struct SessionHeader: View {
    let session: AgentSession
    var mac: MacTag?

    var body: some View {
        VStack(spacing: 1) {
            Text(session.displayTitle)
                .font(.headline)
                .lineLimit(1)
            TimelineView(.periodic(from: .now, by: Self.tick(session))) { timeline in
                Self.subtitle(session, mac: mac, now: timeline.date)
                    .font(.footnote)
                    .lineLimit(1)
            }
        }
        .frame(maxWidth: 260)
        .accessibilityElement(children: .combine)
    }

    static func tick(_ session: AgentSession) -> TimeInterval {
        session.askHoldUntil == nil ? 30 : 1
    }

    static func subtitle(_ session: AgentSession, mac: MacTag?, mode: Bool = false, now: Date) -> Text {
        let detail = [session.headerDetail, (mode ? session.shareDetail : session.shareLabel) ?? "", mode ? session.modeLabel ?? "" : ""].filter { !$0.isEmpty }.joined(separator: " · ")
        if let word = session.askHeader(now: now) {
            return Text(word).foregroundStyle(session.askHoldUntil == nil ? Color.warningInk : Color.accent)
                + (mac != nil || !detail.isEmpty ? Text(" · ") + mac.lead(detail) : Text("")).foregroundStyle(Color.captionInk)
        }
        if let wait = session.slotHeaderLine(whole: mode, now: now) {
            return Text(wait).foregroundStyle(Color.captionInk)
                + (mac != nil || !detail.isEmpty ? Text(" · ") + mac.lead(detail) : Text("")).foregroundStyle(Color.captionInk)
        }
        if !session.state.needsYou, let held = session.landing?.headerParts {
            return Text(held.lead).foregroundStyle(Color.captionInk) + Text(held.accent).foregroundStyle(Color.accentColor) + Text(held.rest).foregroundStyle(Color.captionInk)
                + (mac != nil ? Text(" · ") + mac.lead("") : Text("")).foregroundStyle(Color.captionInk)
        }
        let activity = session.headerActivity(now: now).map { Text(" · " + $0).foregroundStyle(Color.captionInk) } ?? Text("")
        let open = session.openLabel.map { Text(" · ").foregroundStyle(Color.captionInk) + Text($0).foregroundStyle(Color.warningInk) } ?? Text("")
        let done = session.openLabel != nil || session.archivable
        let tint = session.state.needsYou ? Color.warningInk : done ? Color.successInk : Color.captionInk
        let ungated = session.ungated.map { Text(" · " + $0.badge).foregroundStyle(Color.captionInk) } ?? Text("")
        return Text(session.headerState).foregroundStyle(tint)
            + ungated
            + activity
            + open
            + (mac != nil || !detail.isEmpty ? Text(" · ") + mac.lead(detail) : Text("")).foregroundStyle(Color.captionInk)
    }
}

struct FailureActionsView: View {
    let buttons: [FailureAction]
    let onMac: [String]
    let blocked: String?
    let run: (FailureAction) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !buttons.isEmpty {
                HStack(spacing: 8) {
                    ForEach(buttons) { action in
                        Button { run(action) } label: {
                            Label(action.label, systemImage: action.icon)
                                .font(.footnote.weight(.semibold))
                        }
                        .buttonStyle(.glass)
                    }
                }
                .disabled(blocked != nil)
            }
            ForEach(onMac, id: \.self) { line in
                Label(line, systemImage: "desktopcomputer")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            if let blocked, !buttons.isEmpty {
                Text(blocked)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(2)
            }
        }
        .padding(.leading, 2)
    }
}

struct ReviewedActionView: View {
    let blocked: String?
    let run: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: run) {
                Label("Reviewed", systemImage: "checkmark")
                    .font(.footnote.weight(.semibold))
            }
            .buttonStyle(.glass)
            .disabled(blocked != nil)
            if let blocked {
                Text(blocked)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(2)
            }
        }
        .padding(.leading, 2)
    }
}

struct StartedByCard: View {
    let parent: AgentSession
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: 12) {
                Image(systemName: "chevron.left")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.captionInk)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Started by")
                        .font(.subheadline)
                        .foregroundStyle(Color.captionInk)
                    Text(parent.displayTitle)
                        .lineLimit(1)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .frame(minHeight: 44)
            .background(Color.surface1, in: .rect(cornerRadius: 20))
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityHint("Opens the parent session")
    }
}

struct AnsweredElsewhereBanner: View {
    var body: some View {
        Label("Already answered", systemImage: "checkmark.circle")
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .glassEffect(in: .capsule)
    }
}

struct DocOpenedBanner: View {
    let name: String
    let open: () -> Void
    let dismiss: () -> Void

    var body: some View {
        HStack(spacing: 10) {
            Button(action: dismiss) {
                Label {
                    Text("Opened \(name)").lineLimit(1).truncationMode(.middle)
                } icon: {
                    Image(systemName: "doc.richtext")
                }
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .frame(maxWidth: .infinity, minHeight: 32, alignment: .leading)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityHint("Dismisses")
            Button("Open", action: open)
                .font(.footnote.weight(.semibold))
                .buttonStyle(.glass)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .glassEffect(in: .rect(cornerRadius: 18))
        .padding(.horizontal, 12)
        .frame(maxWidth: 820)
    }
}

struct RefreshFailedBanner: View {
    let message: String
    let retry: () -> Void

    var body: some View {
        HStack(spacing: 10) {
            Label {
                Text("Couldn't refresh: \(message)").lineLimit(2)
            } icon: {
                Image(systemName: "exclamationmark.triangle")
            }
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            Spacer(minLength: 0)
            Button("Retry", action: retry)
                .font(.footnote.weight(.semibold))
                .buttonStyle(.glass)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .glassEffect(in: .rect(cornerRadius: 18))
        .padding(.horizontal, 12)
        .frame(maxWidth: 820)
    }
}

struct HeldRoundLine: View {
    let round: HeldRound
    let open: (String) -> Void

    var body: some View {
        if let run = round.run {
            Button { open(run) } label: { line }
                .buttonStyle(.plain)
                .accessibilityIdentifier("held-round")
        } else {
            line
        }
    }

    private var line: some View {
        Text(round.text)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(.rect)
            .id("held-round")
    }
}

struct PaneBar: View {
    let label: String
    let id: String

    var body: some View {
        Capsule()
            .fill(Color.accentColor)
            .frame(width: 2)
            .padding(.vertical, 8)
            .accessibilityElement()
            .accessibilityLabel(label)
            .accessibilityIdentifier(id)
    }
}

struct StopHintBanner: View {
    var body: some View {
        Text(StopHint.text)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .glassEffect(in: .capsule)
            .accessibilityIdentifier("stopHint")
    }
}

struct AskComposerChip: View {
    let text: String
    let close: () -> Void

    var body: some View {
        HStack(spacing: 6) {
            Text(text)
                .font(.caption2.weight(.semibold))
                .foregroundStyle(Color.warningInk)
                .lineLimit(2)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.vertical, 2)
            Button("Reopen doc", systemImage: "xmark", action: close)
                .labelStyle(.iconOnly)
                .font(.caption2.weight(.bold))
                .foregroundStyle(Color.warningInk)
                .buttonStyle(.plain)
                .frame(minWidth: 24, minHeight: 24)
                .contentShape(.rect)
                .accessibilityIdentifier("askdoc.chip.close")
        }
        .padding(.leading, 10)
        .padding(.trailing, 4)
        .background(Color.warning.opacity(0.14), in: .rect(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Color.warning.opacity(0.55), lineWidth: 1))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("askdoc.chip")
    }
}
