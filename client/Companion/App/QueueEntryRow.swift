import SwiftUI

import ClubmateClient
import CompanionKit

extension EnvironmentValues {
    @Entry var alignQueueUndoAtTop = false
}

struct QueueButton: Identifiable {
    let title: String
    var isQuiet = false
    var isOff = false
    let run: () -> Void

    var id: String { title }
}

/// One entry of the queue or of "Before the update": a lone Undo stands at the end of the row, other buttons under the text.
struct QueueRowLayout: View {
    @Environment(\.alignQueueUndoAtTop) private var topUndo
    let icon: String
    var ink = Color.captionInk
    let title: String
    let line: String
    var details: [String] = []
    var text: String?
    var note: String?
    let buttons: [QueueButton]

    var body: some View {
        HStack(alignment: topUndo ? .top : .center, spacing: 12) {
            HStack(alignment: .firstTextBaseline, spacing: 12) {
                Image(systemName: icon)
                    .foregroundStyle(ink)
                    .frame(minWidth: 22)
                VStack(alignment: .leading, spacing: 2) {
                    Text(title)
                        .font(.subheadline.weight(.semibold))
                    Text(line)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                    ForEach(details, id: \.self) { Text($0).font(.footnote) }
                    if let text {
                        Text(text)
                            .font(.footnote)
                            .lineLimit(6)
                            .textSelection(.enabled)
                            .accessibilityIdentifier("queue.text")
                    }
                    if let note {
                        Text(note)
                            .font(.footnote)
                            .foregroundStyle(Color.warningInk)
                            .accessibilityIdentifier("queue.note")
                    }
                    if !buttons.isEmpty, undo == nil {
                        ViewThatFits(in: .horizontal) {
                            HStack(spacing: 20) { pressable }
                            VStack(alignment: .leading, spacing: 0) { pressable }
                        }
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            if undo != nil { pressable }
        }
        .buttonStyle(.borderless)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("queue.row")
    }

    private var undo: QueueButton? {
        buttons.count == 1 && buttons[0].title == OutboxWords.undo ? buttons[0] : nil
    }

    private var pressable: some View {
        ForEach(buttons) { button in
            Button(action: button.run) {
                Text(button.title)
                    .font(.subheadline.weight(button.isQuiet ? .regular : .semibold))
                    .foregroundStyle(button.isOff ? Color.faint : button.isQuiet ? .captionInk : .accent)
                    .lineLimit(1)
                    .fixedSize()
                    .frame(minHeight: 44)
                    .contentShape(.rect)
            }
            .disabled(button.isOff)
        }
    }
}

struct QueueEntryRow: View {
    let entry: ClubmateClient.QueuedAction
    var reports = false
    @Environment(CompanionModel.self) private var model
    @Environment(ClientHost.self) private var host
    @Environment(AppNavigation.self) private var navigation
    @State private var asked: OutboxAnswer?
    @State private var note: String?
    @State private var isBusy = false

    private var computer: String { model.connection(entry.computer)?.computer.name ?? "the computer" }
    private var online: Bool { host.computers[entry.computer]?.status.state == .online }

    var body: some View {
        let question = asked.flatMap { OutboxWords.question(entry, before: $0) }
        TimelineView(.periodic(from: .now, by: 10)) { time in
            let row = OutboxWords.row(entry, computer: computer, online: online, now: time.date)
            QueueRowLayout(icon: icon(row), ink: ink(row), title: row.title, line: row.line, text: row.text, note: note, buttons: buttons(row))
        }
        .alert(question?.title ?? "", isPresented: Binding(get: { question != nil }, set: { if !$0 { asked = nil } }), presenting: question) { question in
            let answer = asked
            Button(question.confirm, role: .destructive) { answer.map(run) }
            Button(question.cancel, role: .cancel) {}
        }
    }

    private func buttons(_ row: OutboxRow) -> [QueueButton] {
        var buttons = row.buttons.map { button in
            QueueButton(title: button.title, isQuiet: button.answer == .dismiss, isOff: isBusy) { press(button.answer) }
        }
        if reports, row.canReport {
            let report = QueueButton(title: OutboxWords.report) {
                navigation.reportSheet = ReportSheet(computer: entry.computer, about: OutboxWords.text(entry, computer: computer, online: online, now: .now))
            }
            buttons.insert(report, at: max(buttons.count - 1, 0))
        }
        return buttons
    }

    private func press(_ answer: OutboxAnswer) {
        if answer == .copy { return UIPasteboard.general.string = entry.typed }
        if OutboxWords.question(entry, before: answer) != nil { asked = answer } else { run(answer) }
    }

    private func run(_ answer: OutboxAnswer) {
        guard !isBusy, let outbox = host.outbox else { return }
        isBusy = true
        note = nil
        Task {
            do {
                try await outbox.answer(answer, to: entry)
            } catch {
                note = OutboxWords.problem(error)
            }
            isBusy = false
        }
    }

    private func icon(_ row: OutboxRow) -> String {
        row.needsAnswer ? "exclamationmark.circle" : "clock"
    }

    private func ink(_ row: OutboxRow) -> Color {
        entry.state == .refused ? .dangerInk : row.needsAnswer ? .warningInk : .captionInk
    }
}
