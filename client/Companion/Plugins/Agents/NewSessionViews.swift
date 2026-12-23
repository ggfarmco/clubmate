import SwiftUI

import CompanionKit

struct NewSessionView: View {
    let context: PluginContext
    let store: AgentsStore
    let worktree: String?
    @State private var draft = ""
    @State private var attachments: [ComposerAttachment] = []
    @State private var sending = false
    @State private var failure: String?
    @State private var composerFocused = false
    @State private var agent: String?
    @State private var picked: NewSessionPlace?
    @State private var choosing = false
    @State private var captured: String?

    private var sender: CaptureSender? {
        context.model.capture(computer: context.connection.computer.id, workspace: store.workspace)
    }

    private var place: NewSessionPlace? {
        picked ?? store.places?.start(group: worktree.flatMap { path in store.sessions.first { $0.worktree == path }?.listGroupKey }, path: worktree)
    }

    private var chosen: AgentChoice? {
        let choices = store.agentChoices
        return choices.first { $0.agent == agent } ?? choices.first(where: \.isDefault) ?? choices.first
    }

    private var refusal: NewSessionRefusal? {
        if let place, let repo = store.places?.repo(place.repo), let reason = repo.reason {
            return NewSessionRefusal(reason: reason, use: repo.use, useLabel: repo.useLabel)
        }
        return chosen?.blocked.map { NewSessionRefusal(reason: $0, use: nil, useLabel: nil) }
    }

    private var instead: ComposerInstead? {
        guard let refusal, let use = refusal.use, let label = refusal.useLabel else { return nil }
        return ComposerInstead(label: "Use \(label)") { agent = use }
    }

    var body: some View {
        ViewThatFits(in: .vertical) {
            ContentUnavailableView("New Session", systemImage: "sparkles", description: Text("Describe the task and attach photos, videos or files. The session starts when you send."))
                .fixedSize(horizontal: false, vertical: true)
            Color.clear
        }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .contentShape(.rect)
            .onTapGesture { if composerFocused { composerFocused = false } }
            .safeAreaInset(edge: .bottom) {
                ComposerView(
                    draft: $draft,
                    dictation: AgentsPluginInfo.newSession,
                    attachments: $attachments,
                    focused: $composerFocused,
                    session: nil,
                    enabled: context.connection.canWrite,
                    blocked: refusal?.reason,
                    note: chosen?.note,
                    instead: instead,
                    canSend: refusal == nil,
                    sending: sending,
                    send: send
                )
                .voiceDock()
            }
            .holdsScreen(when: !draft.isEmpty || !attachments.isEmpty)
            .navigationTitle("New Session")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if chosen != nil || place != nil {
                    ToolbarItem(placement: .principal) { title }
                }
            }
            .onChange(of: sender?.handed, initial: true) {
                guard worktree == nil, let text = sender?.takeHanded() else { return }
                captured = text
                if !draft.contains(text) { draft = CaptureText.joined(draft, text) }
            }
            .task(id: agent) {
                guard context.connection.supports(AgentsStore.placesCommand) else { return }
                await store.loadPlaces(agent: agent)
            }
            .task(id: place?.worktree) { await store.loadAgentChoices(root: place?.worktree) }
            .alert("Couldn't Start the Session", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
                Button("OK") { failure = nil }
            } message: {
                Text(failure ?? "")
            }
    }

    private var title: some View {
        let line = chosen.map { "New session with \($0.label)" } ?? "New Session"
        let mac = context.connection.computer.name
        return Button {
            choosing = true
        } label: {
            VStack(spacing: 1) {
                HStack(spacing: 4) {
                    Text(line)
                        .font(.headline)
                        .lineLimit(1)
                    Image(systemName: "chevron.down")
                        .font(.caption.weight(.semibold))
                }
                if let place {
                    Text("in \(Image(systemName: "arrow.triangle.branch")) \(place.label) · \(mac)")
                        .font(.caption)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
            }
            .foregroundStyle(.primary)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(place.map { "\(line), in \($0.label) on \(mac)" } ?? line)
        .accessibilityHint("Picks the worktree and the agent of the new session")
        .accessibilityAddTraits(.isButton)
        .accessibilityIdentifier("newSession.title")
        .popover(isPresented: $choosing) {
            NewSessionSheet(store: store, agent: $agent, picked: $picked, place: place, chosen: chosen, refusal: refusal)
        }
    }

    private func send() {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        let attached = attachments
        let agent = chosen?.agent
        let place = place
        guard !text.isEmpty || !attached.isEmpty, refusal == nil else { return }
        sending = true
        Task {
            do {
                let created = try await store.create(text, attachments: attached, agent: agent, place: place)
                if let captured { sender?.clear(captured) }
                if let id = created {
                    context.navigation.replaceTop(.session(id))
                } else {
                    draft = ""
                    attachments = []
                    context.navigation.pop()
                }
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
            }
            sending = false
        }
    }
}

struct NewSessionRefusal: Equatable {
    let reason: String
    let use: String?
    let useLabel: String?
}

private struct NewSessionSheet: View {
    let store: AgentsStore
    @Binding var agent: String?
    @Binding var picked: NewSessionPlace?
    let place: NewSessionPlace?
    let chosen: AgentChoice?
    let refusal: NewSessionRefusal?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Form {
                if let places = store.places {
                    ForEach(places.repos) { repo in
                        Section(repo.phoneLabel) {
                            ForEach(places.worktrees(in: repo.repo)) { tree in
                                Button { picked = NewSessionPlace(tree) } label: {
                                    NewSessionRow(title: tree.label, word: tree.missing ? tree.reason ?? tree.phoneWord : tree.phoneWord, checked: place?.picks(tree) == true, dim: tree.missing)
                                }
                                .disabled(tree.missing)
                                .accessibilityIdentifier("place." + tree.path)
                            }
                            ForEach(places.branches(in: repo.repo)) { branch in
                                Button { picked = places.place(branch) } label: {
                                    NewSessionRow(title: branch.name, word: branch.word, checked: place?.picks(branch) == true)
                                }
                                .accessibilityIdentifier("place." + branch.name)
                            }
                            if repo == places.repos.last {
                                NavigationLink {
                                    NewSessionBranchSearch(store: store, agent: agent, picked: $picked)
                                } label: {
                                    Text("Other branch or new branch…")
                                }
                                .accessibilityIdentifier("place.other")
                            }
                        }
                    }
                }
                if let chosen {
                    Section {
                        NavigationLink {
                            NewSessionAgentList(choices: store.agentChoices, title: place.map { "For \($0.label)" }, picked: chosen.agent, agent: $agent)
                        } label: {
                            NewSessionRow(title: chosen.label, word: chosen.word, checked: false, dim: refusal != nil)
                        }
                        .accessibilityIdentifier("newSession.agent")
                    } header: {
                        Text("Agent")
                    } footer: {
                        if let refusal {
                            Label(refusal.reason, systemImage: "info.circle")
                                .accessibilityIdentifier("newSession.refusal")
                        }
                    }
                    if let refusal, let use = refusal.use, let label = refusal.useLabel {
                        Section {
                            Button("Use \(label)") { agent = use }
                                .fontWeight(.semibold)
                                .foregroundStyle(Color.primary)
                                .frame(maxWidth: .infinity)
                        }
                    }
                }
            }
            .navigationTitle("New session")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                        .fontWeight(.semibold)
                }
            }
        }
        .frame(minWidth: 340, idealWidth: 400, minHeight: 460, idealHeight: 640)
    }
}

private struct NewSessionRow: View {
    let title: String
    let word: String?
    let checked: Bool
    var dim = false

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .foregroundStyle(dim ? Color.faint : Color.primary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                if let word {
                    Text(word)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
            Spacer(minLength: 0)
            if checked {
                Image(systemName: "checkmark")
                    .fontWeight(.semibold)
                    .foregroundStyle(.tint)
                    .accessibilityLabel("Selected")
            }
        }
        .contentShape(.rect)
    }
}

private struct NewSessionAgentList: View {
    let choices: [AgentChoice]
    let title: String?
    let picked: String
    @Binding var agent: String?
    @State private var filter = ""
    @Environment(\.dismiss) private var dismiss

    static let filterPast = 8

    var body: some View {
        let shown = filter.isEmpty ? choices : choices.filter { $0.label.localizedCaseInsensitiveContains(filter) }
        let list = List {
            Section {
                ForEach(shown) { choice in
                    Button {
                        agent = choice.agent
                        dismiss()
                    } label: {
                        NewSessionRow(title: choice.label, word: choice.word, checked: choice.agent == picked, dim: choice.blocked != nil)
                    }
                    .disabled(choice.blocked != nil)
                    .accessibilityHint(choice.blocked ?? "")
                    .accessibilityIdentifier("agent." + choice.agent)
                }
            } header: {
                if let title { Text(title) }
            }
        }
        .navigationTitle("Agent")
        .navigationBarTitleDisplayMode(.inline)
        if choices.count > Self.filterPast {
            list.searchable(text: $filter, placement: .navigationBarDrawer(displayMode: .always), prompt: "Filter agents")
        } else {
            list
        }
    }
}

private struct NewSessionBranchSearch: View {
    let store: AgentsStore
    let agent: String?
    @Binding var picked: NewSessionPlace?
    @State private var query = ""
    @State private var found: SessionPlaces?
    @State private var foundFor: String?
    @State private var failedFor: String?
    @State private var attempt = 0
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let places = found ?? store.places
        let typed = query.trimmingCharacters(in: .whitespacesAndNewlines)
        let answered = foundFor == typed
        List {
            if let places {
                ForEach(places.repos) { repo in
                    let branches = places.branches(in: repo.repo)
                    let new = typed.isEmpty || !answered ? nil : places.newBranch(typed, in: repo.repo)
                    if !branches.isEmpty || new != nil {
                        Section(repo.phoneLabel) {
                            ForEach(branches) { branch in
                                Button { pick(places.place(branch)) } label: {
                                    NewSessionRow(title: branch.name, word: branch.word, checked: picked?.picks(branch) == true)
                                }
                            }
                            if let new {
                                Button { pick(new) } label: {
                                    NewSessionRow(title: "New branch \"\(typed)\"", word: nil, checked: false)
                                }
                                .accessibilityIdentifier("place.new." + repo.name)
                            }
                        }
                    }
                }
            }
            if failedFor == typed {
                Section {
                    Button("Try Again") { attempt += 1 }
                } footer: {
                    Text("Couldn't search the branches on the Mac.")
                }
            }
        }
        .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Branch")
        .task(id: "\(attempt)\n\(typed)") {
            let result = await store.findPlaces(typed, agent: agent)
            guard !Task.isCancelled, typed == query.trimmingCharacters(in: .whitespacesAndNewlines) else { return }
            failedFor = result == nil ? typed : nil
            guard let result else { return }
            found = result
            foundFor = typed
        }
        .navigationTitle("Other Branch")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func pick(_ place: NewSessionPlace?) {
        guard let place else { return }
        picked = place
        dismiss()
    }
}
