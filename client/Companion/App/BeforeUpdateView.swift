import SwiftUI

import ClubmateClient
import CompanionKit

struct BeforeUpdateView: View {
    let before: BeforeUpdate
    @Environment(CompanionModel.self) private var model
    @Environment(ClientHost.self) private var host
    @Environment(\.dismiss) private var dismiss
    @State private var asked: Asked?
    @State private var failure: String?

    private struct Asked {
        let id: String
        let question: OutboxQuestion
        let run: @MainActor @Sendable () async throws -> Void
    }

    private struct Place: Hashable {
        let computer: String
        let workspace: String
    }

    var body: some View {
        NavigationStack {
            List {
                Section {
                    Text(LegacyWords.note)
                        .font(.subheadline)
                        .foregroundStyle(Color.captionInk)
                        .bareRow()
                        .listRowInsets(EdgeInsets(top: 0, leading: 20, bottom: 0, trailing: 20))
                }
                ForEach(places, id: \.self) { place in
                    let blocked = blocked(place.computer)
                    let entries = before.entries.filter { $0.computer == place.computer && $0.workspace == place.workspace }
                    Section {
                        ForEach(entries) { row($0, blocked: blocked != nil) }
                    } header: {
                        Text(heading(place)).textCase(nil)
                    } footer: {
                        if let blocked, entries.contains(where: before.canSend) { Text(blocked) }
                    }
                }
            }
            .formList()
            .contentMargins(.top, 8, for: .scrollContent)
            .navigationTitle(LegacyWords.title(before.entries))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
        .task {
            do { try await before.shown() } catch { failure = OutboxWords.problem(error) }
        }
        .onChange(of: before.entries.isEmpty) { _, empty in if empty { dismiss() } }
        .actionFailure($failure)
        .accessibilityIdentifier("before.update")
    }

    private func row(_ entry: LegacyEntry, blocked: Bool) -> some View {
        let sending = before.sending.contains(entry.id)
        let mayHaveRun = entry.sent && !sending
        return QueueRowLayout(
            icon: mayHaveRun ? "exclamationmark.circle" : entry.kind == .action ? "clock" : "pencil",
            ink: mayHaveRun ? .warningInk : .captionInk,
            title: LegacyWords.heading(entry, sending: sending),
            line: LegacyWords.line(entry, computer: name(entry.computer), sending: sending),
            details: LegacyWords.change(entry).map { [$0] } ?? [],
            text: entry.text,
            buttons: buttons(entry, blocked: blocked)
        )
        .alert(asked?.question.title ?? "", isPresented: Binding(get: { asked?.id == entry.id }, set: { if !$0 { asked = nil } })) {
            if let asked {
                Button(asked.question.confirm, role: .destructive) { attempt($failure, asked.run) }
                Button(asked.question.cancel, role: .cancel) {}
            }
        }
    }

    private func buttons(_ entry: LegacyEntry, blocked: Bool) -> [QueueButton] {
        let busy = before.sending.contains(entry.id)
        var buttons: [QueueButton] = []
        if let text = entry.text, !text.isEmpty {
            buttons.append(QueueButton(title: OutboxWords.copy) { UIPasteboard.general.string = text })
        }
        if before.canSend(entry) || busy {
            buttons.append(QueueButton(title: LegacyWords.send(entry), isOff: blocked || busy) {
                let send: @MainActor @Sendable () async throws -> Void = { try await host.send(entry) }
                if let question = LegacyWords.question(beforeSending: entry, computer: name(entry.computer)) {
                    asked = Asked(id: entry.id, question: question, run: send)
                } else {
                    attempt($failure, send)
                }
            })
        }
        return buttons + [QueueButton(title: OutboxWords.dismiss, isQuiet: true, isOff: busy) {
            asked = Asked(id: entry.id, question: LegacyWords.question(entry)) { try await before.dismiss(entry.id) }
        }]
    }

    private var places: [Place] {
        before.entries.map { Place(computer: $0.computer, workspace: $0.workspace) }.reduce(into: []) { if !$0.contains($1) { $0.append($1) } }
    }

    private func name(_ computer: String) -> String {
        model.connection(computer)?.computer.name ?? "the Mac"
    }

    private func heading(_ place: Place) -> String {
        guard let connection = model.connection(place.computer) else { return "A Mac that is not paired" }
        let workspace = connection.workspaces.first { $0.id == place.workspace }?.name
        return [connection.computer.name, workspace].compactMap(\.self).joined(separator: " · ")
    }

    private func blocked(_ computer: String) -> String? {
        guard let screens = host.computers[computer] else { return "Pair this device with the Mac again to send." }
        return screens.status.blockedSince("send")
    }
}

/// Opens "Before the update" once, when nothing else is on screen.
struct BeforeUpdateHost: ViewModifier {
    let isClear: Bool
    @Environment(ClientHost.self) private var host
    @Environment(AppNavigation.self) private var navigation

    func body(content: Content) -> some View {
        @Bindable var navigation = navigation
        @Bindable var host = host
        content
            .onChange(of: isClear && host.trouble == nil && host.before?.opensByItself == true, initial: true) { _, opens in
                if opens { navigation.showsBeforeUpdate = true }
            }
            .sheet(isPresented: $navigation.showsBeforeUpdate) {
                if let before = host.before { BeforeUpdateView(before: before) }
            }
            .alert(host.trouble?.title ?? "", isPresented: Binding(get: { host.trouble != nil }, set: { if !$0 { host.trouble = nil } })) {
                Button("OK") { host.trouble = nil }
            } message: {
                Text(host.trouble?.text ?? "")
            }
    }
}
