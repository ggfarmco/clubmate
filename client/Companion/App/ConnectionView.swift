import SwiftUI

import CompanionKit

struct ConnectionSheet: Identifiable, Hashable {
    let computer: String

    var id: String { computer }
}

struct ConnectionView: View {
    let computerID: String
    @Environment(CompanionModel.self) private var model
    @Environment(ClientHost.self) private var host
    @Environment(\.dismiss) private var dismiss
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.demoMode) private var demoMode
    @State private var check: ConnectionCheck?
    @State private var copied = false

    var body: some View {
        NavigationStack {
            if let connection = model.connection(computerID) {
                if let link = host.computers[computerID]?.link, let check {
                    content(connection, link, check)
                } else if let unread = host.unread {
                    ContentUnavailableView {
                        Label("Can't Open This \(connection.computer.titleWord)'s Data", systemImage: "externaldrive.badge.xmark")
                    } description: {
                        Text(unread)
                    } actions: {
                        Button("Try Again") { host.retry(computerID) }
                    }
                    .accessibilityIdentifier("connection.unread")
                    .toolbar {
                        ToolbarItem(placement: .confirmationAction) {
                            Button("Done") { dismiss() }
                        }
                    }
                } else {
                    ProgressView()
                }
            } else {
                ContentUnavailableView("Computer Removed", systemImage: "desktopcomputer")
            }
        }
        .onChange(of: host.computers[computerID].map(ObjectIdentifier.init), initial: true) {
            check = host.computers[computerID]?.link.makeCheck(probe: probe)
            check?.hasRestart = { CompanionKit.ScreenRoute.list(of: $0.id) != nil }
        }
    }

    private func content(_ connection: ComputerConnection, _ link: any PhoneLink, _ check: ConnectionCheck) -> some View {
        List {
            Section {
                LabeledContent("Path", value: pathValue(connection, link))
                    .accessibilityIdentifier("connection.path")
                if link.path == nil, let words = link.words {
                    VStack(alignment: .leading, spacing: 3) {
                        Text(words.title).foregroundStyle(Color.dangerInk)
                        if let hint = words.hint { Text(hint).font(.footnote) }
                        if model.proof(of: computerID) != nil { Text(ConnectionWords.updated(connection.computer.name)).font(.footnote) }
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityIdentifier("connection.words")
                }
                if canRetry(link.status.state) {
                    Button("Retry") {
                        connection.reconnectNow()
                        host.retry(computerID)
                    }
                    .disabled(link.status.state == .connecting)
                    .accessibilityIdentifier("connection.retry")
                }
            } footer: {
                if !link.pathChoices.isEmpty {
                    Text("Change it in \(connection.computer.name)'s details › Connect through.")
                }
            }
            Section {
                Button {
                    Task { await check.run() }
                } label: {
                    HStack(spacing: 10) {
                        if check.running {
                            ProgressView()
                            Text("Checking")
                        } else {
                            Image(systemName: "stethoscope")
                            Text(check.finishedAt == nil ? "Run check" : "Run again")
                        }
                    }
                    .frame(maxWidth: .infinity)
                    .contentShape(.rect)
                }
                .disabled(check.running)
                .accessibilityIdentifier("connection.run")
                ForEach(check.steps) { step in
                    CheckStepRow(step: step)
                        .listRowDensity()
                }
            } footer: {
                Text(check.footer)
            }
            Section {
                let attempts = link.log.attempts.reversed()
                if attempts.isEmpty {
                    Text("No attempts yet")
                        .foregroundStyle(Color.captionInk)
                } else {
                    ForEach(attempts) { attempt in
                        AttemptRow(attempt: attempt)
                            .listRowDensity()
                    }
                }
            } header: {
                Text("Recent attempts")
            } footer: {
                Text("The last \(ConnectionLog.capacity) tries to reach \(connection.computer.name), newest first. Kept on this \(ClientHost.device.name).")
            }
        }
        .formList()
        .environment(\.defaultMinListRowHeight, 44)
        .navigationTitle("Connection")
        .navigationBarTitleDisplayMode(.inline)
        .navigationSubtitle(connection.computer.name + " · " + link.status.presence)
        .sheet(item: Binding(get: { navigation.reportSheet }, set: { navigation.reportSheet = $0 })) { sheet in
            ReportView(sheet: sheet)
        }
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button("Done") { dismiss() }
            }
            ToolbarItem(placement: .topBarTrailing) {
                Menu {
                    Button(copied ? "Copied" : "Copy as Text", systemImage: copied ? "checkmark" : "doc.on.doc") {
                        UIPasteboard.general.string = check.report(link.status, path: link.path, choice: connection.computer.path, log: link.log)
                        copied = true
                        Task {
                            try? await Task.sleep(for: .seconds(1.5))
                            copied = false
                        }
                    }
                    Button("Report a Problem", systemImage: "exclamationmark.bubble") {
                        navigation.reportSheet = ReportSheet(computer: computerID, about: nil)
                    }
                    .accessibilityIdentifier("connection.report")
                } label: {
                    Image(systemName: "ellipsis")
                }
                .accessibilityLabel("More")
            }
        }
    }

    /// The button stays during each try of the app, so that "Run check" under it does not move.
    private func canRetry(_ state: LinkStatus.State) -> Bool {
        switch state {
        case .offline, .connecting: true
        default: false
        }
    }

    private func pathValue(_ connection: ComputerConnection, _ link: any PhoneLink) -> String {
        let active = link.path?.label ?? "Not connected"
        return link.pathChoices.isEmpty ? active : active + " · " + connection.computer.path.label
    }

    private var probe: (any NetworkProbe)? {
        if demoMode { return FixtureProbe(failing: false) }
        #if DEBUG
        return DebugLaunch.probe()
        #else
        return nil
        #endif
    }
}

private struct CheckStepRow: View {
    let step: CheckStep

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            glyph
                .frame(width: 22)
            VStack(alignment: .leading, spacing: 3) {
                Text(step.title)
                    .lineLimit(2)
                if let detail = step.detail {
                    Text(detail)
                        .font(.footnote)
                        .foregroundStyle(step.verdict == .fail ? Color.dangerInk : Color.captionInk)
                }
                if let hint = step.hint {
                    Text(hint)
                        .font(.footnote)
                }
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("connection.step." + step.id)
    }

    @ViewBuilder
    private var glyph: some View {
        switch step.verdict {
        case .running:
            ProgressView()
        case .pass:
            Image(systemName: "checkmark.circle.fill").foregroundStyle(Color.successInk)
        case .fail:
            Image(systemName: "xmark.circle.fill").foregroundStyle(Color.dangerInk)
        case .skipped:
            Image(systemName: "minus.circle").foregroundStyle(Color.rowFaint)
        }
    }
}

private struct AttemptRow: View {
    let attempt: ConnectionAttempt

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            Image(systemName: attempt.ok ? "checkmark.circle.fill" : "xmark.circle.fill")
                .foregroundStyle(attempt.ok ? Color.successInk : Color.dangerInk)
                .frame(width: 22)
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline) {
                    Text(attempt.title)
                        .lineLimit(1)
                        .layoutPriority(1)
                    Spacer(minLength: 8)
                    Text(attempt.when)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                }
                Text(summary)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(3)
                ForEach(Array(attempt.tries.enumerated().filter { !$0.element.ok }), id: \.offset) { _, entry in
                    Text(verbatim: entry.host + " · " + Self.seconds(entry.milliseconds) + " · " + entry.outcome)
                        .font(.mono(.caption))
                        .lineLimit(3)
                        .textSelection(.enabled)
                }
            }
        }
        .accessibilityElement(children: .combine)
    }

    private var summary: String {
        var parts = [attempt.summary]
        if !attempt.ok, let error = attempt.error, attempt.reason == nil || attempt.reason == LinkFailure.other("").words(computer: "", device: .phone).title { parts.append(error) }
        if !attempt.ok, attempt.repeats > 1 { parts.append("since " + LinkStatus.clock(attempt.at)) }
        if attempt.streak > 1 { parts.append("\(attempt.streak) failures in a row") }
        return parts.joined(separator: " · ")
    }

    private static func seconds(_ milliseconds: Int) -> String {
        milliseconds < 1000 ? "\(milliseconds) ms" : String(format: "%.1f s", Double(milliseconds) / 1000)
    }
}
