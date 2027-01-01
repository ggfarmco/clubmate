import SwiftUI

import ClubmateClient
import CompanionKit

struct SessionStartForm: View {
    let node: SDUINode
    let model: ScreenModel
    let online: Bool
    @Environment(\.verticalSizeClass) private var height
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.objectQueue) private var queue
    @Environment(AppNavigation.self) private var navigation
    @Environment(ClientHost.self) private var host
    @Environment(CompanionModel.self) private var companion
    @State private var attachments: [ComposerAttachment] = []
    @State private var focused = false
    @State private var caret = ComposerCaret()
    @State private var choosing = false
    @State private var uploading = false
    @State private var upload: Task<Void, Never>?
    @State private var failures = AttachmentFailures()
    @State private var changed = false
    @State private var visibleHeight: CGFloat = 0
    @State private var titleHeight: CGFloat = 0
    /// The first line of the title, without the place.
    @State private var nameHeight: CGFloat = 0
    /// Where the title stands while its settings are open: they close when it moves.
    @State private var titleHeld: Bool?
    @State private var last: (draft: Draft, session: String)?

    private struct Draft: Equatable {
        var text: String
        var files: [ComposerAttachment]
        var choice: SessionStartChoice
    }

    private var live: SDUINode { model.tree?.node(node.id ?? "start") ?? node }
    private var selection: SessionStartChoice { SessionStartChoice(live) }
    private var draft: Draft { Draft(text: live.string("text") ?? "", files: attachments, choice: selection) }

    private var folders: [String] { node.props["folders"]?.arrayValue?.compactMap(\.stringValue) ?? [] }
    private var places: SessionPlaces? { try? node.props["places"]?.decode(SessionPlaces.self) }
    private func agents(_ place: SessionStartPlace) -> [JSONValue] { node.props["agents"]?[place.repo]?.arrayValue ?? [] }

    private func blocked(_ place: SessionStartPlace) -> String? {
        if let reason = node.string("blocked") { return reason }
        if !online && !attachments.isEmpty { return "Connect to upload attachments." }
        return place.reason ?? selection.restriction(in: agents(place))
    }

    /// The queue sends each start, so the form itself has no action in progress: a start that is on its way holds Send.
    private var sending: Bool {
        if uploading || model.acting != nil { return true }
        return host.outbox?.entries(in: model.ref.workspace).contains {
            $0.act.route == model.ref.route && ($0.act.params ?? [:]) == model.ref.params && OutboxWords.onTheWay([$0], online: online)
        } == true
    }

    /// A title in the bar cannot wrap, so large text puts it above the field. In landscape the keyboard leaves no space for it there.
    private var titleInText: Bool { titleHeld ?? titleFitsText }
    private var titleFitsText: Bool { typeSize.isAccessibilitySize && height != .compact && !navigation.windowIsLandscape }

    /// The height left for the field: up to the title, or up to the bar that holds it. The place of the title may go under the field.
    private var fieldRoom: FieldRoom? {
        guard typeSize.isAccessibilitySize else { return nil }
        guard titleInText else { return FieldRoom(full: visibleHeight - 8, most: visibleHeight - 8) }
        return FieldRoom(full: visibleHeight - titleHeight - 16, most: visibleHeight - nameHeight - 16)
    }

    var body: some View {
        let places = places
        let place = selection.place(in: places, folders: folders)
        let agents = agents(place)
        let blocked = blocked(place)
        let title = SessionStartTitle(
            agent: selection.selected(in: agents)?["label"]?.stringValue, place: place.label,
            computer: companion.connection(model.ref.workspace.computer)?.computer.name ?? "",
            wraps: titleInText, nameHeight: $nameHeight
        ) {
            titleHeld = titleInText
            choosing = true
        }
        .disabled(sending)
        .popover(isPresented: $choosing, arrowEdge: .top) {
            SessionStartOptions(
                choice: Binding(get: { selection }, set: { model.set(ScreenModel.composerStart(node.id ?? "start"), $0.draft) }),
                places: places, folders: folders, place: place, agents: agents
            )
        }
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                if titleInText { title.onGeometryChange(for: CGFloat.self) { $0.size.height } action: { titleHeight = $0 } }
                QueueRows(entries: queue)
                if let report = node.string("report") { Label(report, systemImage: "doc.text") }
                if let note = selection.selected(in: agents)?["note"]?.stringValue {
                    Text(note).font(.footnote).foregroundStyle(Color.captionInk)
                }
                if let failure = failures.text { Text(failure).font(.footnote).foregroundStyle(Color.dangerInk).accessibilityIdentifier("newSession.failure") }
            }
            .padding(.horizontal)
            .padding(.vertical, 8)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .defaultScrollAnchor(titleInText ? .top : .bottom)
        .toolbar {
            if !titleInText { ToolbarItem(placement: .principal) { title } }
        }
        .onChange(of: choosing) { _, open in if !open { (focused, titleHeld) = (true, nil) } }
        .onDisappear { upload?.cancel() }
        .onChange(of: node.props["draftFiles"], initial: true) { _, value in
            attachments = (try? value?.decode([ComposerAttachment].self)) ?? []
        }
        .onChange(of: attachments) { _, files in
            failures.keep(files)
            guard let id = node.id, let value = try? JSONValue.encoding(files), value != node.props["draftFiles"] else { return }
            if files.isEmpty && node.props["draftFiles"] == nil { return }
            model.set(ScreenModel.composerFiles(id), value)
        }
        .onChange(of: draft) { _, now in if let last, last.draft != now { self.last = nil } }
        .safeAreaInset(edge: .bottom, spacing: height == .compact ? 0 : nil) {
            // The field stays enabled during an upload: a value that changes there hangs the app while the keyboard is open.
            ComposerView(draft: Binding(get: { live.string("text") ?? "" }, set: { model.set(node.id ?? "start", .string($0)) }),
                         dictation: AgentsPluginInfo.newSession, attachments: $attachments, focused: $focused, caret: caret,
                         session: nil, enabled: true, blocked: blocked,
                         note: changed ? "Message not sent. Send the updated draft." : node.string("note"), canSend: blocked == nil,
                         sending: sending, room: fieldRoom, send: submit)
                .voiceDock()
        }
        // Without the frame a tall field makes this area taller, and the field would never get its limit.
        .frame(minHeight: height == .compact ? nil : 0, maxHeight: .infinity, alignment: .bottom)
        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { visibleHeight = $0 }
    }

    private func submit() {
        // A field that gives up the keyboard can commit a correction, and the text would differ from the one that was sent.
        focused = true
        guard blocked(selection.place(in: places, folders: folders)) == nil, !sending else { return }
        let start = draft
        (failures, changed) = (AttachmentFailures(), false)
        guard !start.files.isEmpty else { return send(start, parts: []) }
        uploading = true
        upload = Task {
            defer { uploading = false; upload = nil }
            do {
                let upload = try await AttachmentUpload.send(start.files) { host.computers[model.ref.workspace.computer]?.line }
                guard !Task.isCancelled else { return }
                guard upload.failures.isEmpty else {
                    failures = upload.failures
                    // A file that went away meanwhile has no reason to show.
                    return failures.keep(attachments)
                }
                if draft == start { send(start, parts: parts(upload)) } else { changed = true }
            } catch {}
        }
    }

    private func parts(_ upload: AttachmentUpload) -> [JSONValue] {
        upload.sent.flatMap { item, refs in
            refs.map { ref -> JSONValue in
                guard let name = item.fileName else { return .object(["kind": .string("image"), "mimeType": .string("image/jpeg"), "ref": .string(ref)]) }
                return .object(["kind": .string("file"), "name": .string(name), "ref": .string(ref)])
            }
        }
    }

    private func send(_ start: Draft, parts: [JSONValue]) {
        guard let id = node.id else { return }
        var start = start
        let video = ComposerAttachment.promptText("", start.files)
        if !start.text.hasSuffix(video) { start.text = ComposerAttachment.promptText(start.text, start.files) }
        if start.text != live.string("text") ?? "" { model.set(id, .string(start.text)) }
        // The queue empties the field after it wrote the start. A second press before that starts the same session.
        let known = last.flatMap { $0.draft == start ? $0.session : nil }
        let session = known ?? "agt_" + UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased().prefix(16)
        last = (start, session)
        model.send(node: id, action: "submit", value: start.choice.submit(session: session, text: start.text, attachments: parts))
    }
}

/// Says where the session starts and with which agent. A press changes both.
private struct SessionStartTitle: View {
    let agent: String?
    let place: String
    let computer: String
    let wraps: Bool
    @Binding var nameHeight: CGFloat
    let press: () -> Void

    private var line: String { agent.map { "New session with \($0)" } ?? "New Session" }
    private var spot: String { computer.isEmpty ? place : "\(place) · \(computer)" }

    var body: some View {
        Button(action: press) {
            VStack(alignment: wraps ? .leading : .center, spacing: 1) {
                HStack(spacing: 4) {
                    Text(line).font(.headline)
                    Image(systemName: "chevron.down").font(.caption.weight(.semibold)).foregroundStyle(Color.captionInk)
                }
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { nameHeight = $0 }
                Text("in \(Image(systemName: "arrow.triangle.branch")) \(spot)")
                    .font(.caption)
                    .foregroundStyle(Color.captionInk)
                    .truncationMode(.middle)
            }
            .lineLimit(wraps ? nil : 1)
            .multilineTextAlignment(wraps ? .leading : .center)
            .frame(minHeight: 44)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(line), in \(spot)")
        .accessibilityHint("Changes the worktree, the agent and its settings")
        .accessibilityAddTraits(.isButton)
        .accessibilityIdentifier("newSession.title")
    }
}

private struct SessionStartOptions: View {
    enum Page: Hashable { case place, agent }

    @Binding var choice: SessionStartChoice
    let places: SessionPlaces?
    let folders: [String]
    let place: SessionStartPlace
    let agents: [JSONValue]
    @State private var pages: [Page] = []
    @State private var detent = PresentationDetent.medium
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack(path: $pages) {
            Form {
                Section {
                    link(.place, "Worktree", place.label).accessibilityIdentifier("newSession.place")
                }
                Section {
                    link(.agent, "Agent", choice.selected(in: agents)?["label"]?.stringValue ?? "").accessibilityIdentifier("newSession.agent")
                    setting("Model", "model")
                    setting("Mode", "mode")
                    setting("Effort", "effort")
                }
            }
            .listSectionSpacing(.compact)
            .navigationTitle("New session")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
            }
            .navigationDestination(for: Page.self) { page in
                switch page {
                case .place: SessionStartPlaces(choice: $choice, places: places, folders: folders) { dismiss() }
                case .agent: SessionStartAgents(choice: $choice, place: caption, agents: agents)
                }
            }
        }
        .frame(minWidth: 340, idealWidth: 400, idealHeight: 440)
        .presentationDetents([.medium, .large], selection: $detent)
        .presentationCompactAdaptation(.sheet)
        .onChange(of: pages.isEmpty) { _, root in detent = root ? .medium : .large }
    }

    private var caption: String {
        let repo = places?.repo(place.repo)?.name ?? (place.repo as NSString).lastPathComponent
        return repo == place.label ? "For \(repo)" : "For \(place.label) · \(repo)"
    }

    private func link(_ page: Page, _ label: String, _ value: String) -> some View {
        NavigationLink(value: page) {
            LabeledContent(label) { Text(value).lineLimit(1).truncationMode(.middle) }
        }
    }

    @ViewBuilder private func setting(_ label: String, _ key: String) -> some View {
        if let options = choice.selected(in: agents)?[key + "s"]?.arrayValue, !options.isEmpty {
            Picker(label, selection: Binding(get: { choice[key] }, set: { choice[key] = $0 })) {
                Text("Default").tag("")
                ForEach(options.indices, id: \.self) { index in
                    if let id = options[index]["value"]?.stringValue, !id.isEmpty {
                        Text(options[index]["label"]?.stringValue ?? id).tag(id)
                    }
                }
            }
        }
    }
}

private struct SessionStartRow: View {
    let title: String
    var word: String?
    let checked: Bool
    let pick: () -> Void

    var body: some View {
        Button(action: pick) {
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).lineLimit(2).truncationMode(.middle)
                    if let word, !word.isEmpty { Text(word).font(.footnote).foregroundStyle(Color.captionInk) }
                }
                Spacer(minLength: 0)
                if checked {
                    Image(systemName: "checkmark").fontWeight(.semibold).foregroundStyle(Color.accent).accessibilityLabel("Selected")
                }
            }
            .contentShape(.rect)
        }
        .foregroundStyle(.primary)
    }
}

private struct SessionStartAgents: View {
    @Binding var choice: SessionStartChoice
    let place: String
    let agents: [JSONValue]
    @State private var query = ""
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let list = List {
            Section(place) {
                ForEach(agents.indices, id: \.self) { index in
                    let row = agents[index]
                    if let id = row["agent"]?.stringValue {
                        let label = row["label"]?.stringValue ?? id
                        if query.isEmpty || label.localizedCaseInsensitiveContains(query) {
                            SessionStartRow(title: label, word: row["word"]?.stringValue, checked: choice["agent"] == id) {
                                choice["agent"] = id
                                dismiss()
                            }
                            .disabled(row["blocked"]?.stringValue?.isEmpty == false)
                            .accessibilityIdentifier("agent." + id)
                        }
                    }
                }
            }
            .textCase(nil)
        }
        .navigationTitle("Agent")
        .navigationBarTitleDisplayMode(.inline)
        if agents.count > 8 {
            list.searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Agent")
        } else {
            list
        }
    }
}

/// Worktrees and branches in one list with a search. The text of the search can name a new branch.
private struct SessionStartPlaces: View {
    @Binding var choice: SessionStartChoice
    let places: SessionPlaces?
    let folders: [String]
    let done: () -> Void
    @State private var query = ""

    var body: some View {
        let name = query.trimmingCharacters(in: .whitespacesAndNewlines)
        let repos = places?.repos ?? []
        let plain = folders.filter { path in !repos.contains { $0.repo == path } && matches((path as NSString).lastPathComponent, name) }
        List {
            ForEach(repos) { repo in
                let trees = places?.worktrees(in: repo.repo).filter { matches($0.label, name) } ?? []
                if !trees.isEmpty {
                    Section(repo.label) {
                        ForEach(trees) { tree in
                            SessionStartRow(title: tree.label, word: tree.phoneWord, checked: choice["branch"].isEmpty && choice["root"] == tree.path) {
                                pick(NewSessionPlace(tree))
                            }
                            .disabled(tree.missing)
                            .accessibilityIdentifier("place." + tree.label)
                        }
                    }
                }
            }
            if !plain.isEmpty {
                Section("Folders") {
                    ForEach(plain, id: \.self) { path in
                        let label = (path as NSString).lastPathComponent
                        SessionStartRow(title: label, checked: choice["root"] == path) { pick(NewSessionPlace(worktree: path, label: label, repo: path)) }
                    }
                }
            }
            ForEach(repos) { repo in
                let branches = places?.branches(in: repo.repo).filter { matches($0.name, name) } ?? []
                let new = places?.newBranch(name, in: repo.repo)
                if !branches.isEmpty || new != nil {
                    Section(repos.count > 1 ? "Branches · \(repo.name)" : "Branches") {
                        if let new {
                            SessionStartRow(title: "New branch “\(name)”", checked: false) { pick(new) }
                                .accessibilityIdentifier("place.new." + repo.name)
                        }
                        ForEach(branches) { branch in
                            let place = places?.place(branch)
                            SessionStartRow(title: branch.name, word: branch.word, checked: choice["branch"] == branch.name && choice["root"] == place?.worktree) { pick(place) }
                                .disabled(place == nil)
                                .accessibilityIdentifier("place." + branch.name)
                        }
                    }
                }
            }
        }
        .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Worktree, branch or new branch")
        .autocorrectionDisabled()
        .textInputAutocapitalization(.never)
        .navigationTitle("Worktree")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func matches(_ text: String, _ query: String) -> Bool {
        query.isEmpty || text.localizedCaseInsensitiveContains(query)
    }

    private func pick(_ place: NewSessionPlace?) {
        guard let place else { return }
        var next = choice
        next["root"] = place.worktree
        next["branch"] = place.branch ?? ""
        choice = next
        done()
    }
}
