import SwiftUI

import CompanionKit

struct SessionSettingsView: View {
    let store: AgentsStore
    let sessionID: String
    @Environment(\.dismiss) private var dismiss
    @State private var overrides: [String: String] = [:]
    @State private var failure: String?

    private static let policies = [(NotificationPolicy.all, "All"), (NotificationPolicy.needsInput, "Needs Input Only"), (NotificationPolicy.muted, "Muted")]

    var body: some View {
        let session = store.session(sessionID)
        let transcript = store.transcripts[sessionID]
        let parts = transcript?.chip ?? []
        NavigationStack {
            Form {
                if let session {
                    if !parts.isEmpty || session.listGroupLabel != nil {
                        Section {
                            ForEach(Array(parts.prefix(1))) { part in row(part, session: session, transcript: transcript) }
                            if let place = session.listGroupLabel {
                                LabeledContent("In") {
                                    Text("\(Image(systemName: "arrow.triangle.branch")) \(place)")
                                        .foregroundStyle(Color.captionInk)
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                }
                                .accessibilityIdentifier("settings.in")
                            }
                            ForEach(Array(parts.dropFirst())) { part in row(part, session: session, transcript: transcript) }
                        } footer: {
                            if let help = parts.first(where: { $0.menu == nil })?.help {
                                Text(help)
                            }
                        }
                    }
                    if let usage = transcript?.usage {
                        Section("Usage") {
                            LabeledContent("Context") {
                                Text("\(usage.percent)% · \(usage.tokensLabel)")
                                    .foregroundStyle(usage.nearlyFull ? Color.warningInk : Color.captionInk)
                            }
                            if let cost = usage.costLabel {
                                LabeledContent("Cost", value: cost)
                            }
                        }
                    }
                    Section {
                        Picker("Notifications", selection: choice("notify", (session.notify ?? .all).rawValue) { try await store.setNotify(sessionID, policy: NotificationPolicy($0)) }) {
                            ForEach(Self.policies, id: \.0) { Text($0.1).tag($0.0.rawValue) }
                        }
                    } footer: {
                        if session.parentSession != nil {
                            Text("AFK and Finish follow the parent session. A quieter parent setting also applies here.")
                        }
                    }
                }
            }
            .navigationTitle("Session Settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done", systemImage: "checkmark") { dismiss() }
                }
            }
            .alert("Couldn't Change the Setting", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
                Button("OK") { failure = nil }
            } message: {
                Text(failure ?? "")
            }
        }
        .presentationDetents([.medium, .large])
    }

    @ViewBuilder private func row(_ part: ComposerChipPart, session: AgentSession, transcript: AgentTranscript?) -> some View {
        let value = Text(part.text).foregroundStyle(part.nonDefault ? Color.warningInk : Color.captionInk)
        if part.menu == nil || transcript == nil {
            LabeledContent(part.title) { value }
        } else if let transcript {
            NavigationLink {
                list(part, session: session, transcript: transcript)
            } label: {
                LabeledContent(part.title) { value }
            }
            .accessibilityIdentifier("settings.part." + part.id)
        }
    }

    private func list(_ part: ComposerChipPart, session: AgentSession, transcript: AgentTranscript) -> some View {
        Form {
            if part.menu == "mode" {
                Picker(part.title, selection: choice("mode", session.mode) { try await store.setMode(sessionID, mode: $0) }) {
                    ForEach(transcript.modes) { Text($0.name).tag($0.id) }
                }
                .pickerStyle(.inline)
            } else {
                ForEach(part.pickers(in: transcript.pickers)) { picker in item(picker) }
            }
        }
        .navigationTitle(part.title)
        .navigationBarTitleDisplayMode(.inline)
    }

    @ViewBuilder private func item(_ picker: SDUIPicker) -> some View {
        let title = picker.title ?? picker.id
        if picker.toggle {
            Section {
                Toggle(title, isOn: Binding(
                    get: { (overrides[picker.id] ?? picker.value) == "true" },
                    set: { apply(picker.id, $0 ? "true" : "false") { try await store.setConfig(sessionID, id: picker.id, value: $0) } }
                ))
                .accessibilityIdentifier("settings." + picker.id)
            } footer: {
                if let help = picker.help, help != title { Text(help) }
            }
        } else {
            Picker(title, selection: choice(picker.id, picker.value) { try await store.setConfig(sessionID, id: picker.id, value: $0) }) {
                ForEach(picker.options) { Text($0.label).tag($0.value) }
            }
            .pickerStyle(.inline)
        }
    }

    private func choice(_ key: String, _ current: String, _ work: @escaping @MainActor (String) async throws -> Void) -> Binding<String> {
        Binding(get: { overrides[key] ?? current }, set: { apply(key, $0, work) })
    }

    private func apply(_ key: String, _ value: String, _ work: @escaping @MainActor (String) async throws -> Void) {
        overrides[key] = value
        Task {
            do {
                try await work(value)
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
            }
            if overrides[key] == value { overrides[key] = nil }
        }
    }
}
