import SwiftUI

import ClubmateClient
import ClubmateKit

struct QueuePanel: View {
    let windowID: String

    @State private var cursor: String?
    @State private var busy: Set<String> = []
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private enum Press {
        case answer(OutboxAnswer)
        case report
    }

    private struct Button: Identifiable {
        let id: String
        let title: String
        let press: Press
        let entry: QueuedAction
    }

    private struct Row: Identifiable {
        let entry: QueuedAction
        let words: OutboxRow

        var id: String { entry.id }

        var buttons: [Button] {
            var buttons = words.buttons.map { Button(id: entry.id + "/\($0.answer)", title: $0.title, press: .answer($0.answer), entry: entry) }
            if words.canReport {
                buttons.insert(Button(id: entry.id + "/report", title: OutboxWords.report, press: .report, entry: entry), at: max(buttons.count - 1, 0))
            }
            return buttons
        }
    }

    private var workspace: String { app.windows.window(windowID)?.active ?? "" }
    private var status: LinkStatus { app.client.connection.status }

    var body: some View {
        TimelineView(.periodic(from: .now, by: 10)) { time in
            let rows = app.client.queue(workspace).map { row($0, now: time.date) }
            let buttons = rows.flatMap(\.buttons)
            LinkPanelFrame(title: OutboxWords.heading(workspace: app.workspace(workspace)?.name ?? "Clubmate"), actions: buttons.map(\.id), cursor: $cursor, run: { id in buttons.first { $0.id == id }.map(press) }) {
                Text(status.computer)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
            } content: {
                if rows.isEmpty {
                    Text(OutboxWords.empty)
                        .font(theme.ui)
                        .foregroundStyle(theme.muted)
                        .testNode("queue.empty", role: "text", label: OutboxWords.empty)
                } else {
                    list(rows)
                }
            }
        }
        .testNode("queue", role: "list")
        .onAppear(perform: start)
        .onChange(of: app.linkPanel.entry) { start() }
    }

    private func start() {
        guard let id = app.linkPanel.entry, let entry = app.client.queue(workspace).first(where: { $0.id == id }) else { return }
        cursor = row(entry, now: .now).buttons.first?.id
    }

    private func row(_ entry: QueuedAction, now: Date) -> Row {
        Row(entry: entry, words: OutboxWords.row(entry, computer: status.computer, online: app.client.online, now: now))
    }

    private func list(_ rows: [Row]) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            ForEach(rows) { row in
                if row.id != rows.first?.id { theme.border.frame(height: 1) }
                view(row)
            }
        }
    }

    private func view(_ row: Row) -> some View {
        let undo = row.buttons.count == 1 ? row.buttons.first : nil
        return HStack(spacing: theme.spacing.m) {
            PanelRow(icon: icon(row), ink: ink(row), title: row.words.title) {
                Text(row.words.line).foregroundStyle(row.entry.state == .refused ? theme.dangerInk : theme.muted)
                ForEach(row.words.details, id: \.self) { Text($0).foregroundStyle(theme.text2) }
                if let text = row.words.text {
                    Text(text)
                        .foregroundStyle(theme.foreground)
                        .textSelection(.enabled)
                }
                if let note = app.linkPanel.notes[row.id] {
                    Text(note)
                        .foregroundStyle(theme.warningInk)
                        .testNode("queue.note", role: "text", label: note)
                }
                if undo == nil, !row.buttons.isEmpty {
                    HStack(spacing: theme.spacing.m) { ForEach(row.buttons) { button($0) } }
                        .padding(.top, theme.spacing.xs)
                }
            }
            if let undo { button(undo) }
        }
        .testNode("queue.row", role: "text", label: ([row.words.title, row.words.line] + row.words.details + [row.words.text].compactMap(\.self)).joined(separator: " · "))
    }

    private func button(_ button: Button) -> some View {
        CardButton(label: button.title, disabled: busy.contains(button.entry.id)) { press(button) }
            .panelCursor(cursor == button.id, theme)
            .id(button.id)
            .testNode("queue/" + button.title, role: "button", label: button.title)
    }

    private func icon(_ row: Row) -> String? {
        switch row.entry.state {
        case .sending where app.client.online, .retrying where app.client.online: nil
        case .refused: "xmark.circle"
        case _ where row.words.needsAnswer: "exclamationmark.circle"
        default: "clock"
        }
    }

    private func ink(_ row: Row) -> Color {
        row.entry.state == .refused ? theme.dangerInk : row.words.needsAnswer ? theme.warningInk : theme.muted
    }

    private func press(_ button: Button) {
        let entry = button.entry
        guard let outbox = app.client.outbox, !busy.contains(entry.id) else { return }
        switch button.press {
        case .report:
            app.linkPanel.notes[entry.id] = app.reportProblem(OutboxWords.text(entry, computer: status.computer, online: app.client.online, now: .now), in: windowID)
        case .answer(.copy):
            entry.typed.map(Clipboard.copy)
        case .answer(let answer):
            busy.insert(entry.id)
            app.linkPanel.notes[entry.id] = nil
            Task {
                defer { busy.remove(entry.id) }
                guard await confirmed(entry, answer) else { return }
                do {
                    try await outbox.answer(answer, to: entry)
                } catch {
                    app.linkPanel.notes[entry.id] = OutboxWords.problem(error)
                }
            }
        }
    }

    private func confirmed(_ entry: QueuedAction, _ answer: OutboxAnswer) async -> Bool {
        guard let question = OutboxWords.question(entry, before: answer, computer: status.computer) else { return true }
        let host = app.windows.host(windowID)
        let yes = await Confirmation.ask(question.title, detail: [status.computer, entry.check ?? entry.title].joined(separator: " · "), action: question.confirm, cancel: question.cancel, destructive: answer != .sendAgain, window: host)
        app.showLinkPanel(.queue, in: windowID)
        return yes
    }
}
