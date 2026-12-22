import SwiftUI

import CompanionKit

struct StartPick: Equatable {
    var agent = ""
    var model = ""
    var effort = ""
    var mode = ""
    var place = ""

    init(_ options: BacklogStart) {
        agent = (options.agents.first { $0.blocked == nil } ?? options.agents.first)?.value ?? ""
        place = options.where.first?.value ?? ""
    }
}

struct StartAgentRows: View {
    let options: BacklogStart
    var efforts = true
    @Binding var pick: StartPick

    var body: some View {
        let agent = options.agents.first { $0.value == pick.agent }
        Group {
            StartChoiceRow(title: "Agent", choices: options.agents.map { StartChoice(value: $0.value, label: $0.label, detail: $0.blocked == nil ? $0.word : "can't run here", disabled: $0.blocked != nil) }, footer: options.agents.compactMap(\.blocked), selection: $pick.agent)
            StartChoiceRow(title: "Model", choices: StartChoice.list(agent?.models), selection: $pick.model)
            if efforts {
                StartChoiceRow(title: "Effort", choices: StartChoice.list(agent?.efforts), selection: $pick.effort)
            }
        }
        .onChange(of: pick.agent) {
            pick.model = ""
            pick.effort = ""
            pick.mode = ""
        }
    }
}

struct StartAgentView: View {
    let number: String
    let summary: String?
    let options: BacklogStart
    let start: @MainActor (StartPick, String?) async throws -> Void
    let cancel: () -> Void
    @State private var pick: StartPick
    @State private var prompt: String
    @State private var editingPrompt = false
    @State private var sending = false
    @State private var failure: String?

    init(number: String, summary: String?, options: BacklogStart, start: @escaping @MainActor (StartPick, String?) async throws -> Void, cancel: @escaping () -> Void) {
        self.number = number
        self.summary = summary
        self.options = options
        self.start = start
        self.cancel = cancel
        _pick = State(initialValue: StartPick(options))
        _prompt = State(initialValue: options.prompt)
    }

    private var agent: BacklogAgent? {
        options.agents.first { $0.value == pick.agent }
    }

    private var modes: [BacklogOption] {
        agent.map { $0.modes.isEmpty ? options.modes : $0.modes } ?? options.modes
    }

    var body: some View {
        Form {
            Section {
                StartAgentRows(options: options, pick: $pick)
            } header: {
                Text("Agent")
            } footer: {
                if let agent, agent.models.count <= 1, agent.efforts.count <= 1 {
                    Text("\(agent.label) hasn't run here yet, so it uses its own model and effort. Its list fills in after its first session.")
                }
            }
            Section {
                StartChoiceRow(title: "Mode", choices: StartChoice.list(modes), selection: $pick.mode)
                StartChoiceRow(title: "Where", choices: StartChoice.list(options.where), selection: $pick.place)
                if editingPrompt {
                    TextField("Prompt", text: $prompt, axis: .vertical)
                        .lineLimit(6...16)
                        .accessibilityIdentifier("startPrompt")
                } else {
                    HStack(spacing: 12) {
                        LabeledContent("Prompt", value: summary.flatMap { $0.isEmpty ? nil : $0 } ?? "the title")
                        Button("Edit") { editingPrompt = true }
                            .buttonStyle(.borderless)
                    }
                }
            } footer: {
                if let owns = options.owns {
                    Text(owns)
                }
            }
        }
        .navigationTitle("Start agent on \(number)")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) {
                Button("Cancel", action: cancel)
            }
            ToolbarItem(placement: .confirmationAction) {
                if sending {
                    ProgressView()
                } else {
                    Button("Start") { send() }
                        .disabled(agent?.blocked != nil)
                }
            }
        }
        .actionFailure($failure)
    }

    private func send() {
        sending = true
        Task {
            do {
                try await start(pick, prompt == options.prompt ? nil : prompt)
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
            }
            sending = false
        }
    }
}

struct StartChoice: Identifiable, Equatable {
    let value: String
    let label: String
    var detail: String?
    var disabled = false

    var id: String { value }

    static func list(_ options: [BacklogOption]?) -> [StartChoice] {
        let list = options ?? []
        guard !list.isEmpty else { return [StartChoice(value: "", label: "Default")] }
        return list.map { StartChoice(value: $0.value, label: $0.label) }
    }
}

struct StartChoiceRow: View {
    let title: String
    let choices: [StartChoice]
    var footer: [String] = []
    @Binding var selection: String

    var body: some View {
        NavigationLink {
            StartChoiceList(title: title, choices: choices, footer: footer, selection: $selection)
        } label: {
            LabeledContent(title, value: choices.first { $0.value == selection }?.label ?? choices.first?.label ?? "")
        }
    }
}

private struct StartChoiceList: View {
    let title: String
    let choices: [StartChoice]
    let footer: [String]
    @Binding var selection: String
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        List {
            Section {
                ForEach(choices) { choice in
                    Button {
                        selection = choice.value
                        dismiss()
                    } label: {
                        HStack {
                            Text(choice.label)
                                .foregroundStyle(choice.disabled ? Color.captionInk : Color.primary)
                            Spacer()
                            if let detail = choice.detail {
                                Text(detail)
                                    .foregroundStyle(Color.captionInk)
                            }
                            if choice.value == selection {
                                Image(systemName: "checkmark")
                                    .foregroundStyle(.tint)
                            }
                        }
                    }
                    .disabled(choice.disabled)
                }
            } footer: {
                if !footer.isEmpty {
                    Text(footer.joined(separator: "\n"))
                }
            }
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
    }
}
