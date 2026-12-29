import SwiftUI

import ClubmateClient
import CompanionKit

struct SessionStartForm: View {
    let node: SDUINode
    let model: ScreenModel
    let online: Bool
    @Environment(\.verticalSizeClass) private var height
    @Environment(ClientHost.self) private var host
    @State private var attachments: [ComposerAttachment] = []
    @State private var focused = false
    @State private var uploading = false
    @State private var upload: Task<Void, Never>?
    @State private var failure: String?

    private var live: SDUINode { model.tree?.node(node.id ?? "start") ?? node }
    private var selection: SessionStartChoice { SessionStartChoice(live) }
    private var root: String { selection["root"] }

    private func field(_ key: String) -> Binding<String> {
        Binding(get: { selection[key] }, set: { value in
            var next = selection
            next[key] = value
            model.set(ScreenModel.composerStart(node.id ?? "start"), next.draft)
        })
    }
    private var places: SessionPlaces? { try? node.props["places"]?.decode(SessionPlaces.self) }
    private var repo: String { places?.worktrees.first { $0.path == root }?.repo ?? root }
    private var agents: [JSONValue] { node.props["agents"]?[repo]?.arrayValue ?? [] }
    private var choice: JSONValue? { selection.selected(in: agents) }
    private var blocked: String? {
        if let reason = node.string("blocked") { return reason }
        if !online && !attachments.isEmpty { return "Connect to upload attachments." }
        if let reason = places?.worktrees.first(where: { $0.path == root })?.reason { return reason }
        return selection.restriction(in: agents)
    }

    var body: some View {
        Form {
            if let title = node.string("report") { Label(title, systemImage: "doc.text") }
            Picker("Folder", selection: field("root")) {
                if let places, !places.worktrees.isEmpty {
                    ForEach(places.repos) { repo in
                        Section(repo.name) {
                            ForEach(places.worktrees(in: repo.id)) { tree in
                                Text(tree.label).tag(tree.path).disabled(tree.missing)
                            }
                        }
                    }
                } else {
                    ForEach(node.props["folders"]?.arrayValue?.compactMap(\.stringValue) ?? [], id: \.self) { Text($0).tag($0) }
                }
            }
            if let places, !places.worktrees(in: repo).isEmpty {
                TextField("New branch", text: field("branch"))
                    .autocorrectionDisabled().textInputAutocapitalization(.never)
                if !places.branches(in: repo).isEmpty {
                    Menu("Branches") {
                        ForEach(places.branches(in: repo)) { item in
                            Button(item.name) { field("branch").wrappedValue = item.name }
                        }
                    }
                }
            }
            Picker("Agent", selection: field("agent")) {
                ForEach(agents.indices, id: \.self) { index in
                    let row = agents[index]
                    if let id = row["agent"]?.stringValue { Text(row["label"]?.stringValue ?? id).tag(id) }
                }
            }
            option("Model", "models", field("model"))
            option("Effort", "efforts", field("effort"))
            option("Mode", "modes", field("mode"))
            if let note = choice?["note"]?.stringValue { Text(note).font(.footnote) }
            if let failure { Text(failure).foregroundStyle(Color.dangerInk) }
        }
        .disabled(uploading || model.acting != nil)
        .onDisappear { upload?.cancel() }
        .onChange(of: node.props["draftFiles"], initial: true) { _, value in
            attachments = (try? value?.decode([ComposerAttachment].self)) ?? []
        }
        .onChange(of: attachments) { _, files in
            guard let id = node.id, let value = try? JSONValue.encoding(files), value != node.props["draftFiles"] else { return }
            if files.isEmpty && node.props["draftFiles"] == nil { return }
            model.set(ScreenModel.composerFiles(id), value)
        }
        .safeAreaInset(edge: .bottom, spacing: height == .compact ? 0 : nil) {
            ComposerView(draft: Binding(get: { live.string("text") ?? "" }, set: { model.set(node.id ?? "start", .string($0)) }),
                         dictation: AgentsPluginInfo.newSession, attachments: $attachments, focused: $focused,
                         session: nil, enabled: true, blocked: blocked, note: node.string("note"), canSend: blocked == nil,
                         sending: uploading || model.acting != nil, send: submit)
                .voiceDock()
        }
    }

    @ViewBuilder private func option(_ label: String, _ key: String, _ selection: Binding<String>) -> some View {
        if let options = choice?[key]?.arrayValue, !options.isEmpty {
            Picker(label, selection: selection) {
                Text("Default").tag("")
                ForEach(options.indices, id: \.self) { index in
                    if let id = options[index]["value"]?.stringValue, !id.isEmpty {
                        Text(options[index]["label"]?.stringValue ?? id).tag(id)
                    }
                }
            }
        }
    }

    private func submit() {
        guard let id = node.id, blocked == nil, !uploading, model.acting == nil else { return }
        let text = live.string("text") ?? ""
        let start = selection
        let files = attachments
        failure = nil
        uploading = true
        upload = Task {
            defer { uploading = false; upload = nil }
            do {
                var parts: [JSONValue] = []
                for file in files {
                    guard let line = host.computers[model.ref.workspace.computer]?.line else { throw ChannelError.lost }
                    if case .file(let name, let data) = file {
                        let ref = try await Upload.send(data, on: line)
                        parts.append(.object(["kind": .string("file"), "name": .string(name), "ref": .string(ref)]))
                    } else {
                        for image in file.images {
                            let ref = try await Upload.send(image, on: line)
                            parts.append(.object(["kind": .string("image"), "mimeType": .string("image/jpeg"), "ref": .string(ref)]))
                        }
                    }
                }
                guard !Task.isCancelled, files == attachments, selection == start, text == (model.tree?.node(id)?.string("text") ?? "") else { return }
                let session = "agt_" + UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased().prefix(16)
                let video = ComposerAttachment.promptText("", files)
                let prompt = text.hasSuffix(video) ? text : ComposerAttachment.promptText(text, files)
                if prompt != text { model.set(id, .string(prompt)) }
                model.send(node: id, action: "submit", value: start.submit(session: String(session), text: prompt, attachments: parts))
            } catch { if !Task.isCancelled { failure = error.localizedDescription } }
        }
    }
}
