import SwiftUI
import ClubmateProtocol
import ClubmateClient
import CompanionKit

extension EnvironmentValues {
    @Entry var chatPanes: PaneKeys?
    @Entry var chatEditorFocus: Binding<Bool>?
    @Entry var chatFieldGrowth: Binding<CGFloat>?
    @Entry var chatFieldRoom: FieldRoom?
    @Entry var chatSeat: ScreenSeat?
    @Entry var chatAsideAction: String?
    /// The transcript that offers Ask a person, without its rows.
    @Entry var chatAskPerson: SDUINode?
    @Entry var materialTarget: Binding<String?>?
    /// Only for the header of a chat with no session menu: Stop stands there.
    @Entry var chatStop: ChatStop?
}

/// Asks before it stops the turn, and then stops it.
struct ChatStop {
    static let action = "stop"

    let agent: String?
    let offline: Bool
    let asking: Binding<Bool>
    let ask: () -> Void
    let confirm: () -> Void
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
    @State private var cardHeight: CGFloat = 0
    /// The rows beside the card of a request, by their ids. Measured apart from the card, whose height follows from them.
    @State private var rowHeights: [String: CGFloat] = [:]
    /// The rows under the card of a request, and if one of them is open.
    @State private var besideHeight: CGFloat = 0
    @State private var besideOpen = false
    /// The end of the rows over the field stays in view until the user scrolls them.
    @State private var showsQueued = false
    @State private var fieldHeight: CGFloat = 0
    /// What the draft adds to the height of a field with one line.
    @State private var fieldGrowth: CGFloat = 0
    @ScaledMetric(relativeTo: .body) private var line: CGFloat = 22
    /// The rows between the bar and the chat. Zero when the chat goes under the bar.
    @State private var headHeight: CGFloat = 0
    @State private var materials = false
    @State private var target: String?
    @State private var stopping = false
    @Environment(\.objectQueue) private var queue
    @Environment(\.showIn) private var showIn
    @Environment(\.horizontalSizeClass) private var size

    private var needsBarSpace: Bool {
        let largeStatus = typeSize.isAccessibilitySize && seat.screens.computer.status.state != .online
        return height == .compact && navigation.typing && (!queue.isEmpty || lettersWait || largeStatus)
    }

    /// The messages of other agents take the place of the chat as the own queue does.
    private var lettersWait: Bool {
        dockedQuestion == nil && tree.children.contains { $0.type == "waiting" && !$0.children.isEmpty }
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

    private var header: SDUINode? { tree.firstNode(type: "header") }

    private var composer: SDUINode? { tree.firstNode(type: "composer") }

    /// While the session waits for the user the plugin has Stop in the menu, else in the composer.
    private var canStop: Bool {
        header?.titleMenu.contains { $0.action == ChatStop.action } == true
            || composer?.bool("running") == true && composer?.bool("stops") == true
    }

    private var stop: ChatStop? {
        canStop ? ChatStop(agent: composer?.string("agent"), offline: seat.screens.computer.line == nil, asking: $stopping,
                           ask: { keyboard.stop += 1 }, confirm: stopTurn) : nil
    }

    /// Whether the bar has •••. Stop stands in the bar or in that menu then, else in the header of the chat.
    private var hasMenu: Bool {
        guard let header else { return false }
        return !header.titleMenu.isEmpty || header.headerMaterials != nil && (showIn != nil || !header.headerOverflow().more.isEmpty)
    }

    private func stopTurn() {
        if let header, let entry = header.titleMenu.first(where: { $0.action == ChatStop.action }) {
            context.run { await $0.fire(header, .named(entry.action, .string(entry.item ?? header.id ?? ""))) }
        } else if let id = composer?.id {
            seat.send(id, "tap", nil)
        }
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
            .environment(\.chatStop, hasMenu ? nil : stop)
            .onChange(of: keyboard.stop) { if let stop, !stop.offline { stopping = true } }
            .onChange(of: canStop) { _, can in if !can { stopping = false } }
            .environment(\.sduiInset, PadLayout.on(size) ? PadLayout.margin : 16)
            .toolbar {
                if let header, header.headerMaterials != nil {
                    ToolbarItem(placement: .principal) {
                        SessionBarTitle(header: header, title: seat.drawn?.title ?? header.string("title") ?? "")
                            .modifier(BarTitleRoom(beside: [hasMenu, voiceHere, header.headerMaterials?.none]))
                    }
                    .sharedBackgroundVisibility(.hidden)
                }
                if voiceHere, !PadLayout.on(size) {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button("Voice on", systemImage: "waveform") { navigation.voiceCall = true }
                    }
                }
                if hasMenu, PadLayout.on(size), let stop {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button("Stop", systemImage: "stop.fill", action: stop.ask)
                            .disabled(stop.offline)
                            .accessibilityIdentifier("chat.stop")
                            .stopConfirmation(stop)
                    }
                }
                if let header, hasMenu {
                    ToolbarItem(placement: .topBarTrailing) {
                        ChatMenu(header: header, composer: composer, context: context, stop: PadLayout.on(size) ? nil : stop)
                    }
                }
                if let info = header?.headerMaterials, !info.none {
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
                SDUINodeView(node: children[index].node, context: context)
                    .id(children[index].id)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .scrollEdgeEffectStyle(.soft, for: .vertical)
                    .environment(\.transcriptActive, transcriptActive && !keyboard.showHelp && !materials)
                    .environment(\.chatPanes, panes)
                    .overlay(alignment: .leading) {
                        if transcriptActive {
                            PaneBar(label: "Transcript has keyboard focus", id: "transcript.focus")
                        }
                    }
                    .overlay(alignment: .top) {
                        if PadLayout.on(size) { Self.padShade }
                    }
                    // The chat goes on under the rows of the header to the top of the screen, and the system blurs it there.
                    .safeAreaBar(edge: .top, spacing: 0) { head(children.prefix(index)) }
                    // The chat goes on under the field to the end of the screen.
                    .safeAreaBar(edge: .bottom, spacing: 0) { footEdge }
                    .safeAreaInset(edge: .bottom, spacing: 0) { foot(children, after: index, end: end, panes: panes) }
            }
            // Without the frame a tall field makes the chat taller, and the field would never get its limit.
            .frame(minHeight: 0, maxHeight: .infinity, alignment: .bottom)
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { noteChatHeight($0) }
            .environment(\.chatKeyboard, keyboard)
            .modifier(SessionKeysRegistration(keys: keyboard.actions(session: seat.drawn?.chatSession ?? "", panes: panes,
                canStop: stop?.offline == false)))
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

    private var hidesHeader: Bool {
        height == .compact && dockedQuestion != nil || navigation.typing && (height == .compact || !queue.isEmpty)
    }

    private func head(_ rows: ArraySlice<SDUIChild>) -> some View {
        VStack(spacing: 0) {
            ForEach(rows.flatMap(Self.headRows)) { row in
                if row.node.isPageHeader, hidesHeader {
                    EmptyView()
                } else if row.node.headerMaterials != nil {
                    SDUINodeView(node: row.node, context: context)
                } else {
                    SDUINodeView(node: row.node, context: context).modifier(HeadCard())
                }
            }
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { headHeight = $0 }
        // The title and the rows stand on the text of the chat.
        .background {
            if !PadLayout.on(size) { Self.shade(.top) }
        }
    }

    /// The chat grows dim under a bar, to the end of the screen.
    private static func shade(_ edge: VerticalEdge) -> some View {
        LinearGradient(stops: [.init(color: .ground.opacity(0), location: 0), .init(color: .ground.opacity(0.8), location: 0.5)],
                       startPoint: edge == .top ? .bottom : .top, endPoint: edge == .top ? .top : .bottom)
            .ignoresSafeArea(edges: edge == .top ? .top : .bottom)
            .allowsHitTesting(false)
    }

    /// On the iPad the title stands over the start of the lines: no text shows behind it, and the chat fades under it.
    /// It belongs to the chat and not to the rows of the header, which are often none there: a bar with no rows draws nothing.
    private static var padShade: some View {
        LinearGradient(colors: [.ground, .ground.opacity(0)], startPoint: .top, endPoint: .bottom)
            .frame(height: headFade)
            .background(alignment: .top) {
                Color.clear.frame(height: 0).background(Color.ground, ignoresSafeAreaEdges: .top)
            }
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }

    private static func headRows(_ row: SDUIChild) -> [SDUIChild] {
        guard row.node.type == "stack", row.node.string("direction") != "horizontal" else { return [row] }
        return row.node.identifiedChildren.flatMap(headRows)
    }

    /// The system blurs the chat from the first text in a bar down, also from a row of the queue that is scrolled out of view over the foot.
    /// So the foot is no bar, and this bar with no height holds an empty text at the place of the first row.
    private var footEdge: some View {
        Text(verbatim: " ").font(.caption)
            .padding(.top, 20)
            .frame(maxWidth: .infinity)
            .frame(height: 0, alignment: .top)
            .allowsHitTesting(false)
            .accessibilityHidden(true)
    }

    /// The limit of the rows over the field is a share of this height, and the height is a sum of rows. A sum that differs only
    /// in its last bit must not count as a change: the page then lays itself out again without end, and the app hangs.
    private func noteChatHeight(_ height: CGFloat) {
        if let chatHeight, abs(chatHeight - height) < 0.1 { return }
        chatHeight = height
    }

    /// All that stands over the end of the chat: the cards and rows that wait, the notes and the field.
    private func foot(_ children: [SDUIChild], after index: Int, end: Int, panes: PaneKeys?) -> some View {
        VStack(spacing: 0) {
            if end > index + 1 || !queue.isEmpty {
                // Keep the same field mounted when validation or the keyboard changes the available height.
                ScrollViewReader { proxy in
                    ScrollView {
                        dock(children[(index + 1)..<end])
                            .environment(\.chatDockLimit, dockLimit)
                            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { dockHeight = $0 }
                            .id(Self.queueRow)
                    }
                    // A message that the user just queued stands last, with its Undo.
                    .onChange(of: QueuePlace(count: queue.count, rows: dockHeight, room: dockMost), initial: true) { old, new in
                        if new.count > old.count || old == new { showsQueued = new.count > 0 }
                        if showsQueued, dockedQuestion == nil { proxy.scrollTo(Self.queueRow, anchor: .bottom) }
                    }
                    .onScrollPhaseChange { _, phase in if phase == .interacting { showsQueued = false } }
                }
                .scrollBounceBehavior(.basedOnSize)
                .scrollDismissesKeyboard(queue.isEmpty ? .automatic : .immediately)
                .frame(maxHeight: min(dockHeight ?? .infinity, dockMost ?? .infinity))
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
                    .environment(\.chatFieldGrowth, $fieldGrowth)
                    .environment(\.chatFieldRoom, fieldRoom)
                    .environment(\.chatPanes, panes)
                    .voiceDock()
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { fieldHeight = $0 }
                    .layoutPriority(2)
            } else if seat.drawn?.ref.route == CompanionKit.ScreenRoute.session {
                ComposerMic().frame(maxWidth: .infinity, alignment: .trailing)
                    .padding(.horizontal, PadLayout.on(size) ? PadLayout.margin : 16).chatColumn().voiceDock()
            }
        }
        // The words under the field stand on the text of the chat.
        .background { Self.shade(.bottom) }
    }

    /// Two lines of the chat stay in view over the rows, but the rows never get less than one of them. A long draft takes the place of the chat, not of the rows.
    private var dockLimit: CGFloat? {
        guard let chatHeight, let dockFree else { return nil }
        let reading = line * 2 + TranscriptNode.margin + Self.headFade / 2
        return min(chatHeight * SDUIWaiting.share, max(Self.dockRow, dockFree + fieldGrowth - reading))
    }

    /// At the largest text six lines are taller than the chat over the keyboard. With a queue the field has one line there.
    private var fieldRoom: FieldRoom? {
        guard typeSize.isAccessibilitySize, height != .compact, PadLayout.phoneRow(navigation.layout), let chatHeight else { return nil }
        let room = chatHeight - headHeight - 8
        return FieldRoom(full: room, most: room)
    }

    /// All that is free for the rows over the field.
    private var dockFree: CGFloat? { chatHeight.map { max(0, $0 - headHeight - fieldHeight) } }

    /// The other rows over the field keep a queued message in view beside the card of a request. Over the keyboard only its start.
    private var beside: CGFloat {
        let shown = Set(tree.children.compactMap(\.id) + (queue.isEmpty ? [] : [Self.queueRow]))
        let rows = rowHeights.filter { shown.contains($0.key) && $0.value > 0 }.values
        return min(rows.reduce(0) { $0 + $1 + Self.dockGap }, besideMost + Self.dockGap)
    }

    private var besideMost: CGFloat { navigation.typing ? 44 : 88 }

    private var room: DockRoom {
        guard let chatHeight, let dockFree else { return DockRoom(wish: .infinity, most: .infinity, whole: .infinity) }
        let taken = beside + Self.dockEdge
        return DockRoom(wish: chatHeight * Self.requestShare - taken, most: dockFree - taken, whole: dockFree - Self.dockEdge)
    }

    private var dockMost: CGFloat? {
        guard dockedQuestion != nil, let chatHeight, let dockFree else { return dockLimit }
        return min(dockFree, max(chatHeight * Self.requestShare, cardHeight + beside + Self.dockEdge))
    }

    private static let queueRow = "queue"
    private static let requestShare: CGFloat = 0.6
    private static let dockGap: CGFloat = 8
    /// The space over and under all the rows.
    private static let dockEdge: CGFloat = 12
    private static let dockRow: CGFloat = 44 + dockEdge
    /// The blur under the header goes on this far into the text of the chat.
    private static let headFade: CGFloat = 14

    private func dock(_ children: ArraySlice<SDUIChild>) -> some View {
        let request = children.firstIndex { $0.id == dockedQuestion }
        let rows = request.map { children[($0 + 1)...] } ?? children
        return VStack(spacing: Self.dockGap) {
            if let request {
                dockRows(children[..<request])
                // The next request is a new card: it opens from its start, with no scroll place or alert of the one before.
                VStack(spacing: 8) { SDUINodeView(node: children[request].node, context: context) }
                    .id(children[request].id)
                    .environment(\.dockRoom, room)
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { cardHeight = $0 }
            }
            if request != nil, !rows.isEmpty || !queue.isEmpty {
                // The card keeps its place, and the last row shows from its start: it is the message that the user queued last.
                ScrollViewReader { proxy in
                    ScrollView {
                        VStack(spacing: Self.dockGap) { dockRows(rows); queued }
                            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { besideHeight = $0 }
                            .onPreferenceChange(WaitingRowOpen.self) { [$besideOpen] in $besideOpen.wrappedValue = $0 }
                    }
                    .onChange(of: RowPlace(row: lastRow(rows), rows: besideHeight, room: besideMost), initial: true) { _, place in
                        if let row = place.row { proxy.scrollTo(row, anchor: .top) }
                    }
                }
                .scrollDisabled(besideOpen || besideHeight <= besideMost)
                .frame(height: besideOpen ? besideHeight : min(besideHeight, besideMost))
            } else {
                dockRows(rows)
                queued
            }
        }
        .chatColumn()
        .environment(\.sduiInScroll, true)
        .padding(.vertical, Self.dockEdge / 2)
    }

    private func lastRow(_ rows: ArraySlice<SDUIChild>) -> String? {
        queue.last?.id ?? rows.last { $0.node.type == "waiting" }?.node.identifiedChildren.last?.id
    }

    private func dockRows(_ rows: ArraySlice<SDUIChild>) -> some View {
        ForEach(rows) { child in
            SDUINodeView(node: child.node, context: context)
                // The queue has 16 pt of its own at each side.
                .padding(.horizontal, PadLayout.on(size) && child.node.type == "waiting" ? PadLayout.margin - 16 : 0)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { rowHeights[child.id] = $0 }
        }
    }

    @ViewBuilder private var queued: some View {
        if !queue.isEmpty {
            VStack(spacing: Self.dockGap) { QueueRows(entries: queue) }
                .environment(\.alignQueueUndoAtTop, true)
                .padding(.horizontal, PadLayout.on(size) ? PadLayout.margin : 0)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { rowHeights[Self.queueRow] = $0 }
        }
    }
}

private struct QueuePlace: Equatable {
    let count: Int
    let rows: CGFloat?
    let room: CGFloat?
}

private struct RowPlace: Equatable {
    let row: String?
    let rows: CGFloat
    let room: CGFloat
}

/// A row with words of its own over the chat, such as why the session stopped. With no ground it would stand on the text of the chat.
private struct HeadCard: ViewModifier {
    func body(content: Content) -> some View {
        content
            .environment(\.sduiInset, 14)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.vertical, 10)
            .glassEffect(SessionRows.glass, in: .rect(cornerRadius: 20))
            .padding(.horizontal, 8)
            .padding(.bottom, 8)
    }
}

private struct ChatMenu: View {
    let header: SDUINode
    let composer: SDUINode?
    let context: SDUIContext
    let stop: ChatStop?
    @State private var confirm: MenuChoice?
    @State private var confirming: SDUINode?
    @Environment(\.chatSeat) private var seat

    var body: some View {
        Menu {
            if let stop {
                Section {
                    Button(action: stop.ask) {
                        Image(systemName: "stop.fill")
                        Text("Stop")
                        if stop.offline, let reason = seat?.screens.computer.status.blockedSince("stop") { Text(reason) }
                    }
                    .disabled(stop.offline)
                    .accessibilityIdentifier("chat.stop")
                }
            }
            if header.headerMaterials != nil {
                ShowInButton()
                HeaderMenuItems(buttons: header.headerOverflow().more) { button in
                    if button.confirmation() != nil { confirming = button } else { SDUIPress.run(button, context: context, form: nil) }
                }
            }
            entries(nil)
            if let composer {
                if places { Divider() }
                Menu {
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
                } label: {
                    Label("Session Settings", systemImage: "slider.horizontal.3")
                }
                .disabled(seat?.screens.computer.line == nil)
            }
            if places {
                Divider()
                entries(.end)
                Divider()
                entries(.last)
            }
        } label: {
            Label("Session", systemImage: "ellipsis")
        }
        .background { Color.clear.stopConfirmation(stop) }
        .menuConfirm($confirm, node: header, context: context)
        .modifier(HeaderConfirm(button: $confirming, context: context, form: nil))
    }

    /// An older Mac does not say where its entries stand.
    private var places: Bool { header.titleMenu.contains { $0.place != nil } }

    private func entries(_ place: SDUIMenuEntry.Place?) -> some View {
        MenuEntries(entries: header.titleMenu.filter { $0.action != ChatStop.action && $0.place == place }) { entry in
            context.choose(entry, item: entry.item ?? header.id ?? "", in: header, confirm: &confirm)
        }
    }

    /// Only the owner of the computer gets the roles, and an older computer has no such screen.
    private func showsRoles(_ seat: ScreenSeat) -> Bool {
        seat.screens.computer.line?.signedIn.subject.isOwner == true && seat.screens.routes.isSheet(CompanionKit.ScreenRoute.agentRoles)
    }

    private func change(_ composer: SDUINode, _ picker: SDUIPicker, _ value: String) {
        context.run { await $0.fire(composer, .named("config", .object(["id": .string(picker.id), "value": .string(value)]))) }
    }
}

/// Stop in the header of a chat with no session menu.
struct ChatStopButton: View {
    let stop: ChatStop

    var body: some View {
        Button(action: stop.ask) {
            SDUIButtonLabel(label: "Stop", icon: "stop.fill", variant: "ghost", iconOnly: false, loading: nil)
        }
        .buttonStyle(.plain)
        .disabled(stop.offline)
        .opacity(stop.offline ? 0.5 : 1)
        .accessibilityIdentifier("chat.stop")
        .stopConfirmation(stop)
    }
}

extension View {
    /// Stands on the control that asks, since the iPad points the question at it.
    func stopConfirmation(_ stop: ChatStop?) -> some View {
        confirmationDialog("Stop \(stop?.agent ?? "the agent")?", isPresented: stop?.asking ?? .constant(false), titleVisibility: .visible) {
            Button("Stop", role: .destructive) { stop?.confirm() }
        } message: {
            Text("The current turn ends now. The session stays open for your next message.")
        }
    }
}
