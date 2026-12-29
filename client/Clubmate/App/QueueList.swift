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
    private var host: ClientHost { app.hosts.host(workspace) ?? app.client }
    private var status: LinkStatus { host.connection.status }
    /// It is not in the queue: nothing sends it.
    private var recovered: [RecoveryEntry] { app.hosts.shelf.recovered }

    var body: some View {
        TimelineView(.periodic(from: .now, by: 10)) { time in
            let rows = app.hosts.queue(workspace).map { row($0, now: time.date) }
            let buttons = rows.flatMap(\.buttons)
            let copies = recovered.indices.map(Self.copy)
            LinkPanelFrame(title: OutboxWords.heading(workspace: app.workspace(workspace)?.name ?? "Clubmate"), actions: buttons.map(\.id) + copies, cursor: $cursor, run: { id in run(id, buttons, copies) }) {
                Text(status.computer)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
            } content: {
                VStack(alignment: .leading, spacing: theme.spacing.l) {
                    if !rows.isEmpty {
                        list(rows)
                    } else if recovered.isEmpty {
                        Text(OutboxWords.empty)
                            .font(theme.ui)
                            .foregroundStyle(theme.muted)
                            .testNode("queue.empty", role: "text", label: OutboxWords.empty)
                    }
                    if !recovered.isEmpty {
                        if !rows.isEmpty { theme.border.frame(height: 1) }
                        old
                    }
                }
            }
        }
        .testNode("queue", role: "list")
        .onAppear(perform: start)
        .onChange(of: app.linkPanel.entry) { start() }
    }

    private static func copy(_ index: Int) -> String { "recovered/\(index)" }

    private func run(_ id: String, _ buttons: [Button], _ copies: [String]) {
        if let index = copies.firstIndex(of: id) { return Clipboard.copy(recovered[index].text) }
        buttons.first { $0.id == id }.map(press)
    }

    private var old: some View {
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                Text(ConnectionWords.recovery)
                    .font(theme.strong)
                    .foregroundStyle(theme.foreground)
                Text(ConnectionWords.readOnly)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
            }
            .testNode("queue.recovered", role: "text", label: ConnectionWords.recovery + " · " + ConnectionWords.readOnly)
            ForEach(Array(recovered.enumerated()), id: \.offset) { index, entry in
                HStack(alignment: .top, spacing: theme.spacing.m) {
                    PanelRow(icon: "doc.text", ink: theme.muted, title: app.workspace(entry.workspace.workspace)?.name ?? "This Mac") {
                        Text(entry.text)
                            .foregroundStyle(theme.foreground)
                            .textSelection(.enabled)
                    }
                    CardButton(label: "Copy") { Clipboard.copy(entry.text) }
                        .panelCursor(cursor == Self.copy(index), theme)
                        .testNode("queue/Copy recovered", role: "button", label: "Copy")
                }
                .id(Self.copy(index))
                .testNode("queue.recovered.row", role: "text", label: entry.text)
            }
        }
    }

    private func start() {
        guard let id = app.linkPanel.entry, let entry = app.hosts.queue(workspace).first(where: { $0.id == id }) else { return }
        cursor = row(entry, now: .now).buttons.first?.id
    }

    private func row(_ entry: QueuedAction, now: Date) -> Row {
        Row(entry: entry, words: OutboxWords.row(entry, computer: status.computer, online: host.online, now: now))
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
        .testNode("queue.row", role: "text", label: ([row.words.title, row.words.line] + [row.words.text].compactMap(\.self)).joined(separator: " · "))
    }

    private func button(_ button: Button) -> some View {
        CardButton(label: button.title, disabled: busy.contains(button.entry.id)) { press(button) }
            .panelCursor(cursor == button.id, theme)
            .id(button.id)
            .testNode("queue/" + button.title, role: "button", label: button.title)
    }

    private func icon(_ row: Row) -> String? {
        switch row.entry.state {
        case .sending where host.online, .retrying where host.online: nil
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
        guard let outbox = app.hosts.shelf.outbox, !busy.contains(entry.id) else { return }
        switch button.press {
        case .report:
            app.linkPanel.notes[entry.id] = app.reportProblem(OutboxWords.text(entry, computer: status.computer, online: host.online, now: .now), in: windowID)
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
        guard let question = OutboxWords.question(entry, before: answer) else { return true }
        let host = app.windows.host(windowID)
        let yes = await Confirmation.ask(question.title, detail: [status.computer, entry.check ?? entry.title].joined(separator: " · "), action: question.confirm, cancel: question.cancel, destructive: true, window: host)
        app.showLinkPanel(.queue, in: windowID)
        return yes
    }
}
