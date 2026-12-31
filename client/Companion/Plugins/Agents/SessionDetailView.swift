import SwiftUI
import ClubmateProtocol
import ClubmateClient
import CompanionKit

extension EnvironmentValues {
    @Entry var chatPanes: PaneKeys?
    @Entry var chatEditorFocus: Binding<Bool>?
    @Entry var hideChatHeader = false
    @Entry var chatSeat: ScreenSeat?
    @Entry var chatAsideAction: String?
    /// The transcript that offers Ask a person, without its rows.
    @Entry var chatAskPerson: SDUINode?
    @Entry var materialTarget: Binding<String?>?
}

struct ChatBody: View {
    let tree: SDUINode
    let context: SDUIContext
    let seat: ScreenSeat
    @Environment(VoiceMode.self) private var mode
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.verticalSizeClass) private var height
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.ownerTab) private var ownerTab
    @State private var editorFocused = false
    // UIKit can clear SwiftUI focus as the editor resigns. Keep the keyboard destination
    // until the user moves to another pane.
    @State private var transcriptActive = false
    @State private var keyboard = ChatKeyboard()
    @State private var chatHeight: CGFloat?
    @State private var dockHeight: CGFloat?
    /// The rows between the bar and the chat. Zero when the chat goes under the bar.
    @State private var headHeight: CGFloat = 0
    @State private var materials = false
    @State private var target: String?
    @Environment(\.objectQueue) private var queue
    @Environment(\.showIn) private var showIn
    @Environment(\.horizontalSizeClass) private var size

    private var needsBarSpace: Bool {
        let largeStatus = typeSize.isAccessibilitySize && seat.screens.computer.status.state != .online
        return height == .compact && navigation.typing && (!queue.isEmpty || largeStatus)
    }

    private var voiceHere: Bool {
        guard let session = seat.drawn?.chatSession else { return false }
        return (mode.running || mode.status == .linkLost) && (mode.conversation?.session ?? session) == session
    }

    private func call(_ column: Bool) -> some View {
        VoiceModeView(title: seat.drawn?.title ?? "Session", computer: seat.screens.computer.status.computer,
                      request: tree.children.last(where: { $0.type == "permissionCard" }), column: column, context: context, minimise: { navigation.voiceCall = false })
    }

    private var dockedQuestion: String? {
        tree.children.first { node in
            (node.type == "form" && node.id?.contains("/elicitation/") == true) || node.type == "permissionCard"
        }?.id
    }

    private var reportForm: ScreenRef? {
        guard let page = seat.drawn, page.ref.route == CompanionKit.ScreenRoute.session,
              let run = page.ref.params["session"],
              let form = seat.screens.client.presentedSheet(on: page, button: run + "/reportLink"),
              form.route == CompanionKit.ScreenRoute.newSession, form.params["from"] == run else { return nil }
        return form
    }

    var body: some View {
        let form = reportForm
        content
            .task(id: form) {
                if let form { _ = try? await seat.screens.client.fetch([form]) }
            }
            .onChange(of: dockedQuestion) { old, _ in seat.dockChanged(old) }
            .safeAreaInset(edge: .trailing, spacing: 0) {
                if voiceHere, PadLayout.on(size) { call(true) }
            }
            .fullScreenCover(isPresented: Binding(get: { voiceHere && navigation.voiceCall && !PadLayout.on(size) },
                                                  set: { navigation.voiceCall = $0 })) { call(false) }
            .environment(\.materialTarget, $target)
            .environment(\.chatSeat, seat)
            .environment(\.sduiInset, PadLayout.on(size) ? 28 : 16)
            .toolbar {
                if let header = tree.firstNode(type: "header"), header.headerMaterials != nil {
                    ToolbarItem(placement: .principal) {
                        SessionBarTitle(header: header, title: seat.drawn?.title ?? header.string("title") ?? "")
                    }
                    .sharedBackgroundVisibility(.hidden)
                }
                if voiceHere, !PadLayout.on(size) {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button("Voice on", systemImage: "waveform") { navigation.voiceCall = true }
                    }
                }
                if let header = tree.firstNode(type: "header"), !header.titleMenu.isEmpty || header.headerMaterials != nil && (showIn != nil || !header.headerOverflow().more.isEmpty) {
                    ToolbarItem(placement: .topBarTrailing) {
                        ChatMenu(header: header, composer: tree.firstNode(type: "composer"), context: context)
                    }
                }
                if let info = tree.firstNode(type: "header")?.headerMaterials {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button { materials = true } label: {
                            Image(systemName: "doc.on.doc")
                                .overlay(alignment: .topTrailing) {
                                    if info.waiting > 0 {
                                        Circle().fill(Color.warningInk).frame(width: 7, height: 7).offset(x: 3, y: -3)
                                    }
                                }
                        }
                        .accessibilityLabel("Materials")
                        .accessibilityValue(info.waiting > 0 ? "Needs you, \(info.waiting)" : "")
                        .popover(isPresented: $materials) {
                            MaterialsView(parent: seat, session: info.session) { id in
                                target = id
                                materials = false
                            }
                            .presentationCompactAdaptation(.sheet)
                            .presentationDetents([.medium, .large])
                        }
                    }
                }
            }
    }

    private func paneKeys(history: SDUINode, composer: SDUINode?) -> PaneKeys? {
        guard seat.drawn?.chatSession != nil, !materials else { return nil }
        let facts = PaneFacts(hasMessages: !history.children.isEmpty, canType: composer != nil,
                              listReachable: navigation.layout != .compact && (ownerTab ?? navigation.tab) == .agents
                                && seat.drawn?.ref.route == CompanionKit.ScreenRoute.session,
                              turnRunning: composer?.bool("running") == true)
        let editor = $editorFocused
        let transcript = $transcriptActive
        let navigation = navigation
        func focus(_ pane: AgentsPane) {
            guard !UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene })
                .contains(where: { $0.keyWindow?.rootViewController?.presentedViewController != nil }) else { return }
            navigation.menu.panes.listFocused = pane == .list
            if pane == .list {
                navigation.readingView = false
                if !navigation.listShown { navigation.toggleList() }
            } else {
                navigation.listOver = false
            }
            editor.wrappedValue = pane == .composer
            transcript.wrappedValue = pane == .transcript
        }
        return PaneKeys(facts: facts) {
            let from: AgentsPane? = navigation.menu.panes.listFocused ? .list : editor.wrappedValue ? .composer : transcript.wrappedValue ? .transcript : nil
            focus(PaneLadder.escape(from: from, facts).pane)
        } go: { arrow in
            if let pane = PaneLadder.arrow(arrow, facts) { focus(pane) }
        }
    }

    @ViewBuilder private var content: some View {
        if let document = tree.firstNode(type: "document"), document.string("ask") != nil {
            LiveAskDocument(node: document, context: context)
        } else if tree.type == "stack", let index = tree.children.firstIndex(where: { $0.type == "transcript" || $0.type == "scroll" }) {
            let children = tree.identifiedChildren
            let end = children.last?.node.type == "composer" ? children.count - 1 : children.count
            let panes = paneKeys(history: children[index].node, composer: end < children.count ? children[end].node : nil)
            VStack(spacing: 0) {
                VStack(spacing: 0) {
                    ForEach(children.prefix(index)) { child in
                        SDUINodeView(node: child.node, context: context)
                    }
                }
                .environment(\.hideChatHeader, navigation.typing && (height == .compact || !queue.isEmpty))
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { headHeight = $0 }
                SDUINodeView(node: children[index].node, context: context)
                    .id(children[index].id)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .scrollEdgeEffectStyle(.soft, for: .top)
                    .overlay(alignment: .top) {
                        if headHeight > 0 {
                            LinearGradient(colors: [.ground, .ground.opacity(0)], startPoint: .top, endPoint: .bottom)
                                .frame(height: 14)
                                .allowsHitTesting(false)
                        }
                    }
                    .environment(\.transcriptActive, transcriptActive && !keyboard.showHelp && !materials)
                    .environment(\.chatPanes, panes)
                    .overlay(alignment: .leading) {
                        if transcriptActive {
                            PaneBar(label: "Transcript has keyboard focus", id: "transcript.focus")
                        }
                    }
                if end > index + 1 || !queue.isEmpty {
                    // Keep the same field mounted when validation or the keyboard changes the available height.
                    ScrollView {
                        dock(children[(index + 1)..<end])
                            .environment(\.chatDockLimit, dockLimit)
                            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { dockHeight = $0 }
                    }
                    .scrollBounceBehavior(.basedOnSize)
                    .scrollDismissesKeyboard(queue.isEmpty ? .automatic : .immediately)
                    .frame(maxHeight: min(dockHeight ?? .infinity, dockLimit ?? .infinity))
                    .layoutPriority(1)
                }
                if keyboard.leader {
                    CursorNote(text: TranscriptLeader.whichKey, id: "transcript.leader")
                } else if keyboard.newer > 0 {
                    CursorNote(text: TranscriptNote.newer(keyboard.newer), id: "transcript.new")
                }
                if seat.answeredElsewhere { AnsweredElsewhereBanner() }
                if end < children.count {
                    SDUINodeView(node: children[end].node, context: context)
                        .environment(\.chatEditorFocus, $editorFocused)
                        .environment(\.chatPanes, panes)
                        .voiceDock()
                        .layoutPriority(2)
                } else if seat.drawn?.ref.route == CompanionKit.ScreenRoute.session {
                    ComposerMic().frame(maxWidth: .infinity, alignment: .trailing).padding(.horizontal, 16).voiceDock()
                }
            }
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { chatHeight = $0 }
            .environment(\.chatKeyboard, keyboard)
            .modifier(SessionKeysRegistration(keys: keyboard.actions(session: seat.drawn?.chatSession ?? "", panes: panes,
                canStop: end < children.count && children[end].node.bool("stops") == true && panes?.facts.turnRunning == true && seat.screens.computer.line != nil)))
            .sheet(isPresented: $keyboard.showHelp) {
                PaneKeysSheet { keyboard.showHelp = false }
            }
            .onChange(of: transcriptActive) {
                keyboard.leader = false
                keyboard.newer = 0
            }
            .task(id: keyboard.newer) {
                guard keyboard.newer > 0 else { return }
                try? await Task.sleep(for: .seconds(4))
                if !Task.isCancelled { keyboard.newer = 0 }
            }
            .onChange(of: editorFocused) {
                if editorFocused {
                    transcriptActive = false
                    navigation.menu.panes.listFocused = false
                }
            }
            .preference(key: HidePageBar.self, value: needsBarSpace)
            .environment(\.sduiFramed, true)
        } else {
            SDUINodeView(node: tree, context: context)
        }
    }

    private var dockLimit: CGFloat? { chatHeight.map { $0 * SDUIWaiting.share } }

    private func dock(_ children: ArraySlice<SDUIChild>) -> some View {
        VStack(spacing: 8) {
            ForEach(children) { child in
                SDUINodeView(node: child.node, context: context)
                    // The queue has its own 16 pt at each side, so its text is as wide as the composer.
                    .frame(maxWidth: PadLayout.on(size) ? (child.node.type == "waiting" ? 812 : 780) : .infinity)
            }
            QueueRows(entries: queue)
                .environment(\.alignQueueUndoAtTop, true)
        }
        .environment(\.sduiInScroll, true)
        .padding(.vertical, 6)
    }
}

private struct ChatMenu: View {
    let header: SDUINode
    let composer: SDUINode?
    let context: SDUIContext
    @State private var confirm: MenuChoice?
    @State private var confirming: SDUINode?
    @Environment(\.chatSeat) private var seat

    var body: some View {
        Menu {
            if header.headerMaterials != nil {
                ShowInButton()
                HeaderMenuItems(buttons: header.headerOverflow().more) { button in
                    if button.confirmation() != nil { confirming = button } else { SDUIPress.run(button, context: context, form: nil) }
                }
            }
            MenuEntries(entries: header.titleMenu) { entry in
                context.choose(entry, item: entry.item ?? header.id ?? "", in: header, confirm: &confirm)
            }
            if let composer {
                Menu("Session Settings") {
                    let modes = composer.props["modes"]?.arrayValue?.compactMap(SDUIOption.init) ?? []
                    if !modes.isEmpty {
                        Picker("Mode", selection: Binding(get: { composer.string("mode") ?? "" }, set: { value in
                            context.run { await $0.fire(composer, .named("mode", .object(["mode": .string(value)]))) }
                        })) {
                            ForEach(modes) { Text($0.label).tag($0.value) }
                        }
                    }
                    ForEach(composer.props["pickers"]?.arrayValue?.compactMap(SDUIPicker.init) ?? []) { picker in
                        if picker.toggle {
                            Toggle(picker.title ?? picker.id, isOn: Binding(get: { picker.isOn }, set: {
                                change(composer, picker, String($0))
                            }))
                        } else {
                            Picker(picker.title ?? picker.id, selection: Binding(get: { picker.value }, set: {
                                change(composer, picker, $0)
                            })) {
                                ForEach(picker.options) { Text($0.label).tag($0.value) }
                            }
                        }
                    }
                    if let seat, showsRoles(seat) {
                        Button("Agent roles") { seat.sheet = ScreenRef(workspace: seat.screens.ref, route: CompanionKit.ScreenRoute.agentRoles) }
                            .accessibilityIdentifier("chat.agentRoles")
                    }
                }
                .disabled(seat?.screens.computer.line == nil)
            }
        } label: {
            Label("Session", systemImage: "ellipsis")
        }
        .menuConfirm($confirm, node: header, context: context)
        .modifier(HeaderConfirm(button: $confirming, context: context, form: nil))
    }

    /// Only the owner of the computer gets the roles, and an older computer has no such screen.
    private func showsRoles(_ seat: ScreenSeat) -> Bool {
        seat.screens.computer.line?.signedIn.subject.isOwner == true && seat.screens.routes.isSheet(CompanionKit.ScreenRoute.agentRoles)
    }

    private func change(_ composer: SDUINode, _ picker: SDUIPicker, _ value: String) {
        context.run { await $0.fire(composer, .named("config", .object(["id": .string(picker.id), "value": .string(value)]))) }
    }
}
extension View {
    func stopConfirmation(agentName: String?, isPresented: Binding<Bool>, stop: @escaping () -> Void) -> some View {
        confirmationDialog("Stop \(agentName ?? "the agent")?", isPresented: isPresented, titleVisibility: .visible) {
            Button("Stop", role: .destructive, action: stop)
        } message: {
            Text("The current turn ends now. The session stays open for your next message.")
        }
    }
}
