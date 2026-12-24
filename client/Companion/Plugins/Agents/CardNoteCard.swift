import GameController
import SwiftUI

import CompanionKit

struct CardNoteCard: View {
    let talk: CardDiscussion
    let space: AgreedCard.Space
    let folded: Bool
    let blocked: String?
    let agentName: String
    let decide: @MainActor (TalkDecision) async throws -> Void
    let unfold: () -> Void
    let openCard: () -> Void

    private enum Page: String, Identifiable {
        case note, steps
        var id: String { rawValue }
    }

    @State private var page: Page?
    @State private var picked: String?
    @State private var busy = false
    @State private var failure: String?
    @State private var keys = GCKeyboard.coalesced != nil

    private var step: CardDiscussion.Step? {
        talk.step(picked ?? talk.next)
    }

    private var title: String { "Note for \(talk.number)" }

    var body: some View {
        DockCard(neutral: true) {
            VStack(alignment: .leading, spacing: 10) {
                if !talk.over.isEmpty {
                    over
                } else if space != .full {
                    held
                } else if talk.rev == 0 {
                    waits
                } else if folded {
                    fold
                } else {
                    note
                }
                if let message = failure ?? (space == .full && talk.over.isEmpty ? blocked : nil) {
                    Text(message)
                        .font(.footnote)
                        .foregroundStyle(failure == nil ? Color.captionInk : Color.dangerInk)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityIdentifier("talk.failure")
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
        }
        .dynamicTypeSize(...DynamicTypeSize.accessibility1)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("talk.card")
        .onReceive(NotificationCenter.default.publisher(for: .GCKeyboardDidConnect)) { _ in keys = true }
        .onReceive(NotificationCenter.default.publisher(for: .GCKeyboardDidDisconnect)) { _ in keys = GCKeyboard.coalesced != nil }
        .onChange(of: talk.rev) { failure = nil }
        .sheet(item: $page) { page in
            switch page {
            case .note: TalkNotePage(title: title, subtitle: talk.card.stepTitle ?? "", note: talk.note)
            case .steps: TalkStepsPage(talk: talk, agentName: agentName, picked: step?.id, blocked: blocked, choose: { picked = $0 }, decide: decide)
            }
        }
    }

    private var over: some View {
        HStack(spacing: 12) {
            Text(talk.over)
                .font(.subheadline)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button("Open card", action: openCard)
                .font(.subheadline)
                .buttonStyle(.borderless)
        }
    }

    private var held: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(talk.rev == 0 ? "\(talk.number) Discussion" : title)
                .font(.subheadline.weight(.semibold))
            Text("Choose what's next after this request.")
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
        }
    }

    private var waits: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 12) {
                if let end = talk.ending { row(end, key: 3) }
                Text(talk.hold)
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
            }
            if !talk.after.isEmpty {
                Text(talk.after)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private var fold: some View {
        Button(action: unfold) {
            HStack(spacing: 8) {
                Text(title)
                    .fontWeight(.semibold)
                Text("choose what's next")
                    .foregroundStyle(Color.captionInk)
                Spacer(minLength: 0)
                Image(systemName: "chevron.up")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.captionInk)
                    .accessibilityHidden(true)
            }
            .font(.subheadline)
            .lineLimit(1)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("talk.unfold")
    }

    @ViewBuilder private var note: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text(title)
                .font(.body.weight(.semibold))
                .fixedSize()
            Spacer(minLength: 0)
            Text("Included with your decision")
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .lineLimit(1)
                .minimumScaleFactor(0.8)
        }
        Text(talk.note)
            .font(.subheadline)
            .lineLimit(talk.longNote ? CardDiscussion.noteLines : nil)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityIdentifier("talk.note")
        if talk.longNote {
            Button("Show all") { page = .note }
                .font(.subheadline)
                .buttonStyle(.borderless)
                .accessibilityIdentifier("talk.whole")
        }
        if let step, talk.choices.contains(where: { $0.id == CardDiscussion.Way.sendBack }) { place(step) }
        ForEach(talk.lines, id: \.self) { line in
            if line.tone?.isEmpty == false {
                Label(line.text, systemImage: "exclamationmark.triangle")
                    .foregroundStyle(Color.warningInk)
            } else {
                Text(line.text)
                    .foregroundStyle(Color.captionInk)
            }
        }
        .font(.footnote)
        .fixedSize(horizontal: false, vertical: true)
        if let lead = talk.choices.first { button(lead) }
        VStack(spacing: 0) {
            ForEach(Array(talk.choices.dropFirst().enumerated()), id: \.element.id) { index, way in
                row(way, key: index + 2)
                Divider()
            }
            if let end = talk.ending { row(end, key: 3) }
        }
    }

    private func place(_ step: CardDiscussion.Step) -> some View {
        HStack(spacing: 12) {
            StepWords(step: step)
                .font(.subheadline)
                .frame(maxWidth: .infinity, alignment: .leading)
            if talk.steps.count > 1 {
                Button { page = .steps } label: {
                    HStack(spacing: 6) {
                        Text("Change step")
                        hint(4)
                    }
                }
                .font(.subheadline)
                .buttonStyle(.borderless)
                .keyboardShortcut("4", modifiers: .option)
                .accessibilityIdentifier("talk.change")
            }
        }
    }

    private func button(_ way: CardDiscussion.Way) -> some View {
        Button { run(way) } label: {
            HStack(spacing: 8) {
                Label(way.label, systemImage: symbol(way))
                    .fontWeight(.semibold)
                hint(1)
            }
            .foregroundStyle(off ? AnyShapeStyle(.secondary) : AnyShapeStyle(Color.onAccent))
            .lineLimit(1)
            .frame(maxWidth: .infinity, minHeight: 36)
        }
        .buttonStyle(.glassProminent)
        .buttonBorderShape(.capsule)
        .keyboardShortcut("1", modifiers: .option)
        .disabled(off)
        .accessibilityIdentifier("talk." + way.id)
    }

    private func row(_ way: CardDiscussion.Way, key: Int) -> some View {
        Button { run(way) } label: {
            HStack(spacing: 12) {
                Image(systemName: symbol(way))
                    .font(.subheadline)
                    .frame(width: 22)
                Text(way.label)
                    .lineLimit(1)
                hint(key)
                Spacer(minLength: 8)
                if way.id == CardDiscussion.Way.sendBack, step == nil {
                    RowChevron(always: true).environment(\.rowFaintInk, .faint)
                }
            }
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .keyboardShortcut(KeyEquivalent(Character(String(key))), modifiers: .option)
        .disabled(off)
        .opacity(off ? 0.5 : 1)
        .accessibilityIdentifier("talk." + way.id)
    }

    @ViewBuilder private func hint(_ key: Int) -> some View {
        if keys {
            Text("⌥\(key)")
                .font(.footnote)
                .opacity(0.6)
                .accessibilityHidden(true)
        }
    }

    private func symbol(_ way: CardDiscussion.Way) -> String {
        switch way.id {
        case CardDiscussion.Way.approve: "checkmark"
        case CardDiscussion.Way.sendBack: "arrow.uturn.backward"
        default: "xmark"
        }
    }

    private var off: Bool { busy || blocked != nil }

    private func run(_ way: CardDiscussion.Way) {
        guard !off else { return }
        if way.id == CardDiscussion.Way.sendBack, step == nil {
            page = .steps
            return
        }
        busy = true
        failure = nil
        let decision = TalkDecision(way: way.id, rev: talk.rev, step: way.id == CardDiscussion.Way.sendBack ? step?.id : nil)
        Task {
            defer { busy = false }
            do {
                try await decide(decision)
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
            }
        }
    }
}

private struct StepWords: View {
    let step: CardDiscussion.Step

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(step.label)
            if let route = step.route, !route.isEmpty {
                Text(route)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            if let rounds = step.rounds, !rounds.isEmpty {
                Text(rounds)
                    .font(.footnote)
                    .foregroundStyle(Color.warningInk)
            }
        }
    }
}

private struct TalkNotePage: View {
    let title: String
    let subtitle: String
    let note: String
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            ScrollView {
                Text(note)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(20)
            }
            .background(Color.ground)
            .navigationTitle(title)
            .navigationSubtitle(subtitle)
            .toolbarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Back") { dismiss() } }
            }
        }
    }
}

private struct TalkStepsPage: View {
    let talk: CardDiscussion
    let agentName: String
    let blocked: String?
    let choose: (String) -> Void
    let decide: @MainActor (TalkDecision) async throws -> Void
    @State private var picked: String?
    @State private var draft: String
    @State private var rev: Int
    @State private var again = false
    @State private var busy = false
    @State private var failure: String?
    @Environment(\.dismiss) private var dismiss

    init(talk: CardDiscussion, agentName: String, picked: String?, blocked: String?, choose: @escaping (String) -> Void, decide: @escaping @MainActor (TalkDecision) async throws -> Void) {
        self.talk = talk
        self.agentName = agentName
        self.blocked = blocked
        self.choose = choose
        self.decide = decide
        _picked = State(initialValue: picked)
        _draft = State(initialValue: talk.note)
        _rev = State(initialValue: talk.rev)
    }

    private var moved: Bool { talk.rev != rev }
    private var notes: String { draft.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        NavigationStack {
            Form {
                Section { ForEach(talk.places, content: row) }
                if !talk.earlier.isEmpty {
                    Section("Earlier steps") { ForEach(talk.earlier, content: row) }
                }
                if again {
                    Section("Note for \(talk.number)") { Text(talk.note) }
                }
                Section {
                    TextField("Note", text: $draft, axis: .vertical)
                        .lineLimit(CardDiscussion.noteLines...12)
                        .accessibilityIdentifier("talk.draft")
                } header: {
                    Text("Included with your decision")
                } footer: {
                    if let message {
                        Text(message)
                            .foregroundStyle(failure == nil ? (moved ? Color.warningInk : Color.captionInk) : Color.dangerInk)
                    }
                }
            }
            .navigationTitle("Send back to")
            .toolbarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if moved {
                        Button("Review new note") {
                            again = true
                            failure = nil
                            rev = talk.rev
                        }
                        .accessibilityIdentifier("talk.review")
                    } else {
                        Button("Send back", action: send)
                            .disabled(busy || blocked != nil || picked == nil || notes.isEmpty)
                            .keyboardShortcut(.return, modifiers: .command)
                            .accessibilityIdentifier("talk.send")
                    }
                }
            }
        }
        .holdsScreen(when: true)
        .onChange(of: talk.over) { _, over in if !over.isEmpty { dismiss() } }
    }

    private var message: String? {
        if let failure { return failure }
        return moved ? "\(agentName) updated the note. Your draft is unchanged." : blocked
    }

    private func row(_ step: CardDiscussion.Step) -> some View {
        Button {
            picked = step.id
            choose(step.id)
        } label: {
            HStack(spacing: 12) {
                StepWords(step: step)
                Spacer(minLength: 8)
                if step.id == picked {
                    Image(systemName: "checkmark")
                        .foregroundStyle(Color.accent)
                }
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(step.id == picked ? .isSelected : [])
        .accessibilityIdentifier("talk.step." + step.id)
    }

    private func send() {
        busy = true
        failure = nil
        let decision = TalkDecision(way: CardDiscussion.Way.sendBack, rev: rev, step: picked, notes: notes)
        Task {
            defer { busy = false }
            do {
                try await decide(decision)
                dismiss()
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
            }
        }
    }
}
