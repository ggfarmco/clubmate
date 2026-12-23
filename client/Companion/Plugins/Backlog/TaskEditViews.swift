import SwiftUI

import CompanionKit

struct CloseTaskView: View {
    let number: String
    let title: String
    var confirm: BacklogConfirm?
    let close: @MainActor (String) async throws -> Void
    let cancel: () -> Void
    @State private var reason = ""
    @State private var sending = false
    @State private var failure: String?
    @FocusState private var focused: Bool

    private var trimmed: String {
        reason.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var body: some View {
        Form {
            Section {
                TextField("Why won't it be done?", text: $reason, axis: .vertical)
                    .lineLimit(3...8)
                    .focused($focused)
                    .accessibilityIdentifier("wontDoReason")
            } header: {
                Text("\(number) · \(title)")
                    .lineLimit(2)
                    .textCase(nil)
            } footer: {
                Text([confirm?.words ?? "", "The reason goes into the task's note as “Won't do: …”."].filter { !$0.isEmpty }.joined(separator: "\n"))
            }
        }
        .navigationTitle("Won't Do")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) {
                Button("Cancel", action: cancel)
            }
            ToolbarItem(placement: .confirmationAction) {
                if sending {
                    ProgressView()
                } else {
                    Button(confirm?.danger == true ? confirm?.button ?? "Close Task" : "Close Task") { send() }
                        .disabled(trimmed.isEmpty)
                }
            }
        }
        .onAppear { focused = true }
        .actionFailure($failure)
    }

    private func send() {
        sending = true
        Task {
            do {
                try await close(trimmed)
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
            }
            sending = false
        }
    }
}

extension View {
    func closeTask(_ closing: Binding<BacklogTask?>, store: BacklogStore) -> some View {
        sheet(item: closing) { task in
            NavigationStack {
                CloseTaskView(number: task.number, title: task.title) { reason in
                    try await store.close(task.id, reason: reason)
                    closing.wrappedValue = nil
                } cancel: {
                    closing.wrappedValue = nil
                }
            }
            .presentationDetents([.medium, .large])
        }
    }
}

struct NewTaskView: View {
    let context: PluginContext
    let store: BacklogStore

    @State private var captured: String?

    var body: some View {
        TaskEditorView(store: store, connection: context.connection, task: nil) { id in
            if let captured { sender?.clear(captured) }
            guard let id else { return context.navigation.pop() }
            context.navigation.replaceTop(.task(id))
        }
        .onChange(of: sender?.handed, initial: true) {
            guard let text = sender?.takeHanded() else { return }
            captured = text
            guard !store.newDraft.description.contains(text) else { return }
            if store.newDraft.title.isEmpty { store.newDraft.title = CaptureText.title(text) }
            store.newDraft.description = CaptureText.joined(store.newDraft.description, text)
        }
    }

    private var sender: CaptureSender? {
        context.model.capture(computer: context.connection.computer.id, workspace: store.workspace)
    }
}

struct TaskEditorView: View {
    let store: BacklogStore
    let connection: ComputerConnection
    let finished: (Int?) -> Void
    @State private var task: BacklogTask?
    @State private var seen: String?
    @State private var edited: BacklogDraft
    @State private var saving = false
    @State private var failure: String?
    @State private var refused: QueuedAction?
    @State private var conflicts: [BacklogConflict] = []
    @State private var rebased = false
    @FocusState private var titleFocused: Bool

    init(store: BacklogStore, connection: ComputerConnection, task: BacklogTask?, finished: @escaping (Int?) -> Void) {
        self.store = store
        self.connection = connection
        self.finished = finished
        _task = State(initialValue: task)
        _seen = State(initialValue: task.flatMap { store.seen($0.id) })
        _edited = State(initialValue: task.map(BacklogDraft.init) ?? BacklogDraft())
    }

    private var draft: Binding<BacklogDraft> {
        task == nil ? Binding(get: { store.newDraft }, set: { store.newDraft = $0 }) : $edited
    }

    private var action: String {
        task == nil ? "add" : "save"
    }

    var body: some View {
        let blocked = connection.queues ? connection.queueNote : connection.blocked(action)
        Form {
            if refused != nil {
                Section {
                    ForEach(conflicts) { conflict in
                        VStack(alignment: .leading, spacing: 2) {
                            Text("\(conflict.field) on the Mac")
                                .font(.footnote)
                                .foregroundStyle(Color.captionInk)
                            Text(conflict.mac)
                                .lineLimit(4)
                                .textSelection(.enabled)
                        }
                    }
                } header: {
                    Label("Changed on the Mac", systemImage: "exclamationmark.circle")
                        .textCase(nil)
                        .accessibilityIdentifier("taskChanged")
                } footer: {
                    Text(rebased ? "Fields you didn't edit now show the Mac's version. Save sends your edits." : "Save sends only the fields you edited, over the Mac's version.")
                }
            }
            Section {
                TextField("Title", text: draft.title)
                    .focused($titleFocused)
                    .submitLabel(.next)
                    .accessibilityIdentifier("taskTitle")
                TextField("Description (Markdown)", text: draft.description, axis: .vertical)
                    .lineLimit(4...14)
            } footer: {
                if let blocked {
                    Text(blocked)
                        .foregroundStyle(Color.captionInk)
                        .accessibilityIdentifier("taskBlocked")
                }
            }
            Section {
                Picker("Priority", selection: draft.priority) {
                    ForEach(BacklogPriority.allCases) { priority in
                        Text(priority.label).tag(priority)
                    }
                }
                .pickerStyle(.segmented)
                if task?.status == .inProgress {
                    LabeledContent("Status", value: BacklogStatus.inProgress.label)
                } else {
                    Picker("Status", selection: draft.status) {
                        ForEach(task == nil ? BacklogStatus.addable : BacklogStatus.moveTargets + [.done] + (task?.status == .wontDo || draft.wrappedValue.status == .wontDo ? [.wontDo] : [])) { status in
                            Label(status.label, systemImage: status.symbol).tag(status)
                        }
                    }
                }
            } footer: {
                if task == nil {
                    Text("Agents pick up Todo tasks; Idea and Not now wait for you.")
                }
            }
        }
        .navigationTitle(task.map { "Edit \($0.number)" } ?? "New Task")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if task != nil {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { finished(nil) }
                }
            }
            ToolbarItem(placement: .confirmationAction) {
                if saving {
                    ProgressView()
                } else {
                    Button(task == nil ? "Add" : "Save") { save() }
                        .disabled(!draft.wrappedValue.isValid || !connection.canWrite)
                }
            }
        }
        .onAppear { if task == nil, store.newDraft.title.isEmpty { titleFocused = true } }
        .actionFailure($failure)
    }

    private func save() {
        saving = true
        Task {
            do {
                if let task {
                    if let refusal = try await store.update(task.id, edited.changes(from: task), seen: seen, replacing: refused) {
                        await rebase(task, refusal)
                    } else {
                        finished(task.id)
                    }
                } else {
                    finished(try await store.addNew()?.id)
                }
            } catch {
                failure = connection.failure(error, action: action)
            }
            saving = false
        }
    }

    private func rebase(_ base: BacklogTask, _ refusal: QueuedAction) async {
        refused = refusal
        seen = store.seen(base.id)
        guard let mac = try? await store.get(base.id) else { return }
        let merged = edited.rebased(from: base, onto: mac)
        Motion.disclose {
            edited = merged.draft
            conflicts = merged.conflicts
            task = mac
            rebased = true
        }
    }
}

@MainActor
func attempt(_ failure: Binding<String?>, _ action: @escaping @MainActor () async throws -> Void) {
    Task {
        do {
            try await action()
        } catch {
            failure.wrappedValue = (error as? RemoteError)?.message ?? error.localizedDescription
        }
    }
}

extension View {
    func actionFailure(_ failure: Binding<String?>) -> some View {
        alert("Something Went Wrong", isPresented: Binding(get: { failure.wrappedValue != nil }, set: { if !$0 { failure.wrappedValue = nil } })) {
            Button("OK") { failure.wrappedValue = nil }
        } message: {
            Text(failure.wrappedValue ?? "")
        }
    }
}
