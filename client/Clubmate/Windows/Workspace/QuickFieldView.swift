import AppKit
import SwiftUI

import ClubmateKit
import ClubmateClient

extension View {
    func captureField(_ session: WorkspaceSession) -> some View {
        overlay(alignment: .top) {
            if session.overlay == .capture {
                QuickOverlay(session: session)
                    .padding(.top, Theme.fallback.spacing.overlay)
                    .padding(.horizontal, Theme.fallback.spacing.xl)
            }
        }
    }
}

private struct QuickOverlay: View {
    let session: WorkspaceSession

    @Environment(\.theme) private var theme

    private static let width: CGFloat = 640

    var body: some View {
        QuickFieldView(session: session, escape: { session.close(.capture) })
            .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
            .frame(maxWidth: Self.width)
            .onClickOutside { session.close(.capture) }
            .testNode("capture", role: "panel")
            .environment(\.sduiParent, "capture")
    }
}

struct QuickFieldView: View {
    let session: WorkspaceSession
    var focus = 0
    var focused: (Bool) -> Void = { _ in }
    var escape: (() -> Void)?

    @State private var height: CGFloat = 0
    @State private var keyed = false
    /// The New Session form of another computer: it says where the session starts.
    @State private var form: ScreenModel?
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private static let minLines: CGFloat = 3
    private static let maxLines: CGFloat = 10
    private static let maxHeld = 4
    private static let placeEvery = Duration.seconds(5)

    private var field: CaptureField { session.capture }
    private var prompt: QuickPrompt { session.capture.prompt }
    private var lineHeight: CGFloat { ((theme.uiSize + 1) * 20 / 13).rounded() }
    private var inset: CGFloat { theme.gutter * 1.5 }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            input
            controls
            if let trouble = prompt.trouble { line(trouble, exit: exit).testNode("capture.trouble", role: "text", label: trouble) }
            if let failure { line(failure, exit: nil).testNode("capture.voice-error", role: "text", label: failure) }
            if !prompt.draft.held.isEmpty { notSent }
        }
        .padding(.bottom, theme.spacing.m)
        .background(theme.surface3)
        .clipShape(RoundedRectangle(cornerRadius: theme.radius.xl))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.xl).strokeBorder(keyed ? theme.accent : theme.borderStrong, lineWidth: 1))
        .task(id: session.store?.connected) {
            prompt.opened()
            while !Task.isCancelled {
                await prompt.refresh()
                try? await Task.sleep(for: Self.placeEvery)
            }
        }
        .task(id: formRef) {
            guard let ref = formRef, let client = session.screens?.client else { return }
            form = client.open(ref)
            defer {
                client.close(ref)
                form = nil
            }
            while !Task.isCancelled { try? await Task.sleep(for: .seconds(3600)) }
        }
    }

    /// Nil on this Mac, which has a command for it, and for a person who may not start a session.
    private var formRef: ScreenRef? {
        guard !session.isLocal, let screens = session.screens, session.offersNew(.session, commands: app.commands(in: session.workspaceID)) else { return nil }
        let root = session.store.flatMap { store in store.activity.flatMap(store.root(of:)) }
        return screens.screen(ScreenRoute.newSession, root.map { ["root": $0] } ?? [:])
    }

    /// The same words as `place`, from the props of the form.
    private var formPlace: String? {
        guard let start = form?.tree?.node("start"), let root = start.string("root"), !root.isEmpty else { return nil }
        let tree = start.props["places"]?["worktrees"]?.arrayValue?.first { $0["path"]?.stringValue == root }
        let repo = tree?["repo"]?.stringValue ?? root
        let agent = start.props["agents"]?[repo]?.arrayValue?.first { $0["agent"]?.stringValue == start.string("agent") }
        let folder = URL(fileURLWithPath: repo).lastPathComponent, label = tree?["label"]?.stringValue ?? ""
        return [folder, label == folder ? "" : label, agent?["label"]?.stringValue ?? start.string("agent") ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private var voice: VoiceController? {
        app.voiceSettings.isOn && session.voice.field == .quickField ? session.voice : nil
    }

    private var said: String? {
        guard let voice else { return nil }
        if voice.active { return voice.heard }
        switch voice.phase {
        case .loading, .listening, .sending, .thinking: return voice.heard
        default: return nil
        }
    }

    private var failure: String? {
        guard let voice, voice.visible, voice.phase == .error else { return nil }
        return voice.error
    }

    private var input: some View {
        ZStack(alignment: .topLeading) {
            CaptureTextArea(field: field, lineHeight: lineHeight, overlay: escape != nil, focus: focus, focused: took, key: key) { height = $0 }
                .frame(height: min(max(height, lineHeight * Self.minLines), lineHeight * Self.maxLines))
                .opacity(said == nil ? 1 : 0)
            if let said {
                spoken(said)
            } else if field.text.isEmpty {
                Text("What should the agent do?")
                    .foregroundStyle(theme.muted)
                    .frame(height: lineHeight)
                    .allowsHitTesting(false)
            }
        }
        .font(theme.entry)
        .frame(maxWidth: .infinity, alignment: .topLeading)
        .testNode("capture.text", role: "editor", label: field.text)
        .padding(.horizontal, inset)
        .padding(.top, theme.spacing.l)
    }

    private func spoken(_ said: String) -> some View {
        let text = field.text
        let end = text.index(text.startIndex, offsetBy: min(field.caret, text.count))
        let at = said.isEmpty ? end : text.index(end, offsetBy: -field.selected, limitedBy: text.startIndex) ?? text.startIndex
        let gap = at > text.startIndex && !text[text.index(before: at)].isWhitespace ? " " : ""
        let empty = said.isEmpty && text.isEmpty
        return Text("\(Text(text[..<at]))\(Text(gap + (empty ? "Speak" : said)).foregroundStyle(empty ? theme.muted : theme.text2))\(Text("▏").foregroundStyle(theme.accentInk))\(Text(text[end...]))")
            .foregroundStyle(theme.foreground)
            .lineSpacing(theme.spacing.xs)
            .lineLimit(Int(Self.maxLines))
            .truncationMode(.head)
            .frame(maxWidth: .infinity, minHeight: lineHeight, alignment: .leading)
            .testNode("capture.said", role: "text", label: said)
    }

    private var controls: some View {
        HStack(spacing: theme.spacing.m) {
            if let words = said == nil ? place : dictating {
                if said == nil { Image(systemName: "folder") }
                Text(words)
                    .lineLimit(1)
                    .truncationMode(.label)
                    .help(words)
                    .testNode("capture.place", role: "text", label: words)
            }
            Spacer(minLength: theme.spacing.m)
            button
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.muted)
        .frame(minHeight: theme.control)
        .padding(.horizontal, inset)
        .padding(.vertical, theme.spacing.s)
    }

    private var dictating: String {
        guard session.voice.active else { return VoiceController.cleaningUp }
        return [session.voice.sendHint, session.voice.fieldHeld ? VoiceController.escHint : nil].compactMap { $0 }.joined(separator: " · ")
    }

    private var place: String? {
        if !session.isLocal { return formPlace }
        guard let place = prompt.place, !place.worktree.isEmpty else { return nil }
        let folder = session.worktrees.groups.first { $0.trees.contains { $0.path == place.worktree } }?.name ?? URL(fileURLWithPath: place.worktree).lastPathComponent
        return [folder, place.label == folder ? "" : place.label, place.agentLabel].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    @ViewBuilder private var button: some View {
        switch prompt.phase {
        case .silent: button("Send again", id: "capture.again", kind: .secondary, on: said == nil && !field.text.isEmpty) { prompt.sendAgain(commands: commands) }
        case .opening: button("Starting", id: "capture.send", kind: .secondary, on: false) {}
        case .writing, .refused:
            let ready = prompt.ready && said == nil
            button("Start session", id: "capture.send", kind: ready ? .primary : .secondary, on: ready, action: submit)
        }
    }

    private func button(_ label: String, id: String, kind: SettingsButtonStyle.Kind, on: Bool, action: @escaping () -> Void) -> some View {
        Button(label, action: action)
            .buttonStyle(SettingsButtonStyle(kind: kind))
            .disabled(!on)
            .testNode(id, role: "button", label: on ? label : label + ", off")
    }

    private var exit: (label: String, action: () -> Void)? {
        switch prompt.phase {
        case .silent:
            ("Open Agents", {
                session.close(.capture)
                session.selectSection(AgentsSection.id)
            })
        case .refused(let reason) where reason.localizedCaseInsensitiveContains("folder"):
            ("Manage folders", {
                session.close(.capture)
                app.showSettings(foldersOf: session.workspaceID)
            })
        default: nil
        }
    }

    private func line(_ text: String, exit: (label: String, action: () -> Void)?) -> some View {
        HStack(spacing: theme.spacing.m) {
            Image(systemName: "exclamationmark.circle")
            Text(text)
                .lineLimit(2)
                .truncationMode(.tail)
                .help(text)
            if let exit { link(exit.label, action: exit.action) }
            Spacer(minLength: 0)
        }
        .font(theme.uiSmall)
        .foregroundStyle(theme.dangerInk)
        .padding(.horizontal, inset)
        .padding(.vertical, theme.spacing.s)
    }

    private func link(_ label: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(label)
                .underline()
                .lineLimit(1)
                .foregroundStyle(theme.foreground)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .font(theme.uiSmall)
        .fixedSize()
        .testNode("capture.exit", role: "button", label: label)
    }

    private var notSent: some View {
        let held = Array(prompt.draft.held.reversed())
        let row = theme.rowHeight + theme.spacing.s
        return VStack(alignment: .leading, spacing: 0) {
            theme.border.frame(height: 1).padding(.vertical, theme.spacing.s)
            Text("Not sent")
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
                .padding(.horizontal, inset)
                .frame(height: theme.rowHeight)
            ScrollView {
                LazyVStack(spacing: 0) {
                    ForEach(held) { heldRow($0).frame(height: row) }
                }
            }
            .frame(height: row * CGFloat(min(held.count, Self.maxHeld)))
            .clipped()
        }
    }

    private func heldRow(_ held: CaptureHeld) -> some View {
        let title = CaptureText.title(held.text)
        return HStack(spacing: theme.spacing.l) {
            Text(title)
                .font(theme.ui)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(held.text)
            Spacer(minLength: theme.spacing.m)
            Button { field.putBack(held) } label: {
                Text("Put back").foregroundStyle(theme.text2).contentShape(Rectangle())
            }
            .fixedSize()
            .disabled(prompt.starting)
            .opacity(prompt.starting ? 0.4 : 1)
            .testNode("capture.put-back.\(held.id)", role: "button", label: "Put back")
            Button { prompt.discard(held.id) } label: {
                Image(systemName: "xmark").foregroundStyle(theme.text2).frame(width: theme.rowHeight, height: theme.rowHeight).contentShape(Rectangle())
            }
            .help("Delete this text")
            .accessibilityLabel("Delete")
            .testNode("capture.discard.\(held.id)", role: "button", label: "Delete")
        }
        .buttonStyle(.plain)
        .font(theme.uiSmall)
        .padding(.horizontal, inset)
    }

    private var commands: [String] { app.commands(in: session.workspaceID).map(\.id) }

    private func submit() {
        guard said == nil else { return }
        guard let screens = session.screens, let outbox = app.hosts.shelf.outbox else {
            session.banner.show("Clubmate is still starting")
            return
        }
        let workspace = screens.ref
        prompt.enqueue { thought in
            var params: [String: String] = [:]
            if let root = thought.worktree, !root.isEmpty { params["root"] = root }
            let ref = ScreenRef(workspace: workspace, route: ScreenRoute.newSession, params: params)
            let value: JSONValue = .object(["session": .string(thought.session), "text": .string(thought.text)])
            let act = ScreenAct(workspace: workspace.workspace, route: ref.route, params: params,
                                node: "start", action: "start", value: value, requestId: QuickRefusal.request(thought))
            let draft = ActionDraft(ref: ref, value: .object(["fields": .object(["start": .string(thought.text)])]))
            let action = QueuedAction(act: act, computer: workspace.computer, object: thought.session,
                                      title: "New Session", at: Date(), text: thought.text, draft: draft)
            try await outbox.enqueueFromQuickEntry(action)
            return { await outbox.delivered(action) }
        }
    }

    private func took(_ focused: Bool) {
        keyed = focused
        self.focused(focused)
    }

    private func key(_ event: NSEvent, _ view: CaptureTextView) -> Bool {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        switch (event.keyCode, flags) {
        case (36, []), (76, []):
            if said == nil { submit() } else if voice?.active == true { voice?.finish() }
        case (36, .shift), (76, .shift): view.insertNewlineIgnoringFieldEditor(nil)
        case (53, []):
            if said == nil { escape?() } else { voice?.cancel() }
        case (48, []): view.window?.selectNextKeyView(nil)
        case (48, .shift): view.window?.selectPreviousKeyView(nil)
        default: return false
        }
        return true
    }
}
