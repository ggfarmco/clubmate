import OSLog
import SwiftUI

import ClubmateClient
import ClubmateDocument
import CompanionKit

private let log = Logger(subsystem: "com.clubmate.companion", category: "screen")

@MainActor
@Observable
final class ScreenSeat {
    enum Move {
        case push(Destination)
        case replace(Destination)
        case follow(Destination, WorkspaceKey, SlotOpen)
        case pop
        case start(String, ClubmateClient.QueuedAction)
    }

    private(set) var model: ScreenModel?
    private var last: ScreenModel?
    let pictures = ScreenPictures()
    let find = DocumentFind()
    let sends = SDUISends()
    let liveFocus = SDUILiveFocus()
    var material: String?
    var search = AgentSearch()
    var question: ScreenQuestion?
    var problem: String?
    private(set) var answeredElsewhere = false
    @ObservationIgnored private var answers = DockAnswers()
    @ObservationIgnored private var notice: Task<Void, Never>?

    private func resetAnswer() {
        liveFocus.target = nil
        answers = DockAnswers()
        notice?.cancel()
        answeredElsewhere = false
    }

    func dockChanged(_ previous: String?) {
        guard let previous, answers.removed(previous) else { return }
        checkAnswers([previous], failure: nil)
    }

    private func checkAnswers(_ targets: [String], failure: String?) {
        guard let page = drawn else { return }
        Task { [weak self, screens] in
            let confirmed = await screens.answered(targets)
            guard let self, self.drawn === page else { return }
            if !confirmed {
                if let failure { self.problem = failure }
                return
            }
            self.notice?.cancel()
            self.answeredElsewhere = true
            self.notice = Task { [weak self] in
                do { try await Task.sleep(for: .seconds(4)) } catch { return }
                self?.answeredElsewhere = false
            }
        }
    }

    var sheet: ScreenRef?
    /// The invitation whose QR code is on the screen. It is kept nowhere else.
    var code: String?
    @ObservationIgnored let screens: WorkspaceScreens
    @ObservationIgnored var isVisible = false
    @ObservationIgnored var move: ((Move) -> Void)?

    init(_ screens: WorkspaceScreens) {
        self.screens = screens
    }

    var drawn: ScreenModel? {
        guard let model, model.tree == nil, let last, last.tree != nil else { return model }
        switch model.status {
        case .loading where model.refusal == nil, .missing: return last
        default: return model
        }
    }

    func shows(_ model: ScreenModel) -> Bool { model === self.model || model === last }

    func open(_ ref: ScreenRef) {
        guard ref != model?.ref else { return }
        resetAnswer()
        let old = [model, last].compactMap(\.self)
        let kept = drawn.flatMap { $0.ref.route == ref.route && $0.tree != nil ? $0 : nil }
        model = screens.client.open(ref)
        last = kept
        for model in old where model !== kept { screens.client.close(model.ref) }
        screens.use(self)
    }

    func close() {
        resetAnswer()
        for model in [model, last].compactMap(\.self) { screens.client.close(model.ref) }
        (model, last) = (nil, nil)
    }

    func refresh() async {
        guard let model else { return }
        screens.client.latest(model.ref)
        for _ in 0..<50 where !Task.isCancelled {
            try? await Task.sleep(for: .milliseconds(100))
            if model.status == .live || screens.computer.line == nil { return }
        }
    }

    func settle() {
        guard model?.tree != nil, let last else { return }
        self.last = nil
        screens.client.close(last.ref)
    }

    func send(_ node: String, _ action: String, _ value: JSONValue?) {
        guard let model = drawn else { return }
        if action == SDUIAskPerson.action, let ask = model.tree?.node(node)?.askPerson {
            sheet = ScreenRef(workspace: screens.ref, route: SDUIAskPerson.route, params: ask.params(value))
            return
        }
        screens.use(self)
        let value = value == .null ? nil : value
        if let link = value?.stringValue, model.behaves.layout == .card,
           let target = Self.factoryMove(link, action: action, node: model.tree?.node(node), ref: model.ref) {
            move?(target)
            return
        }
        if let link = value?.stringValue {
            if let place = local(link, action, node, on: model) { return move?(.push(place)) ?? () }
            // A saved board page may lack a grant for this link. Keep it in its own scope.
            if action == "openDoc", model.behaves.copies, screens.computer.line == nil {
                problem = CopyLine.missing(URL(filePath: DocLink.split(link).path).lastPathComponent, from: screens.computer.status.computer)
                return
            }
        }
        if let line = screens.routes.elsewhere(action, of: model.ref.route, open: model.section, on: screens.computer.status) { return problem = line }
        model.enter(node: node, action: action, value: value)
        if model.acting == node {
            sends.follow(node)
            if let target = ScreenPress.chatAnswer(node, action) { answers.submitted(target) }
        }
    }

    private func local(_ link: String, _ action: String, _ node: String, on model: ScreenModel) -> Destination? {
        if action == "openDoc" {
            if let numbered = Destination.numbered(link) { return numbered }
            guard screens.computer.line == nil else { return nil }
            if model.behaves.copies {
                return DocLink.saved(link)
            }
            return Self.page(of: link, on: model).map(Destination.wiki)
        }
        let row = model.tree?.node(node)?.items().first { $0.id == link }
        guard row?.menu.contains(where: { $0.action == action }) != true else { return nil }
        return Destination.leaves(row?.activity, slot: CompanionKit.ScreenRoute.section(model.ref.route) + ".main").flatMap(Destination.numbered)
    }

    func find(_ query: String) {
        guard query != search.query else { return }
        search = AgentSearch()
        search.query = query
        guard !query.isEmpty, screens.computer.line != nil else { return }
        drawn?.send(node: "search", action: "submit", value: AgentSearch.request(query))
    }

    func appeared() {
        if let model { screens.client.appear(model.ref) }
    }

    private static func page(of link: String, on model: ScreenModel) -> String? {
        guard let here = model.behaves.chat.flatMap({ model.ref.params[$0] }), let path = model.tree?.firstNode(type: "document")?.string("path") else { return nil }
        let project = String(here.prefix { $0 != "/" }) + "/"
        let file = String(here.dropFirst(project.count))
        let target = DocLink.split(link).path
        guard path.hasSuffix("/" + file) else { return nil }
        let root = path.dropLast(file.count)
        return target.hasPrefix(root) ? project + target.dropFirst(root.count) : nil
    }

    func follow(_ effect: ScreenEffect) {
        switch effect {
        case .push(let ref, let title):
            screens.name(ref, title)
            if !screens.routes.behaviour(of: ref.route).pushed, screens.routes.isSheet(ref.route) { sheet = ref } else { move?(.push(Destination(ref))) }
        case .replace(let ref, let title):
            screens.name(ref, title)
            if screens.routes.behaviour(of: ref.route).beside, ref.params["owner"] != nil, model?.ref.route == ref.route {
                if ref.params["owner"] == "wiki", let page = ref.params["ref"] {
                    screens.place?.setBeside(ref, of: page)
                }
                return open(ref)
            }
            if CompanionKit.ScreenRoute.isList(ref.route), ref.route == model?.ref.route { open(ref) } else { move?(.replace(Destination(ref))) }
        case .present(let ref, let title):
            screens.name(ref, title)
            sheet = ref
        case .pop: move?(.pop)
        case .dismiss:
            if let ref = model?.ref { screens.client.discard(ref) }
            move?(.pop)
        case .copy(let text), .share(let text): UIPasteboard.general.string = text
        case .openURL(let text): URL(string: text).map { UIApplication.shared.open($0) }
        case .confirm(let question): self.question = question
        case .refused(let press, _) where press.action == ScreenPress.appear: break
        case .inlineRefused(let press):
            // The form already shows the error. A later remote answer still needs its notice.
            if let target = ScreenPress.chatAnswer(press.node, press.action), answers.refused(target) {
                checkAnswers([target], failure: nil)
            }
        case .refused(let press, let refusal):
            if press.node == "search", press.value?["query"]?.stringValue == search.query { search.results = [] }
            if let target = ScreenPress.chatAnswer(press.node, press.action) { answers.refused(target) }
            let label = drawn?.tree?.node(press.node)?.string("label")
            let text = refusal.text(label, on: screens.computer.status)
            sends.end(press.node, failed: text)
            if case .said = refusal, let behaves = drawn?.behaves,
               let targets = press.answerTargets(behaves) {
                return checkAnswers(targets, failure: text)
            }
            // The foot of a decision says it beside the button.
            if drawn?.tree?.firstNode(type: "decision")?.bool("page") != true { problem = text }
        case .acted(let press, let answer):
            if press.node == "search", model?.behaves.layout == .sessions {
                if press.value?["query"]?.stringValue == search.query { search.results = answer.current?.arrayValue ?? [] }
                return
            }
            if let target = ScreenPress.chatAnswer(press.node, press.action) { answers.accepted(target) }
            sends.end(press.node)
            if model?.behaves.beside == true, press.value?["page"] != nil {
                screens.place?.chatSent()
            }
            if let text = answer.current?.stringValue { material = text }
            acted(answer)
        case .focus(let id): liveFocus.target = id
        case .starting(let action):
            // A report can already have a session, and then the form must stay to say so.
            guard let form = model?.ref, form.params["from"] == nil, let session = action.act.value?["session"]?.stringValue else { return }
            move?(.start(session, action))
        case .native, .scrollTo: break
        }
    }

    private func acted(_ answer: ScreenActed) {
        guard let value = answer.current else { return }
        if let text = value["copy"]?.stringValue { UIPasteboard.general.string = text }
        if let link = value["qr"]?.stringValue { code = link }
        guard let open = SlotOpen(value), let destination = open.destination else { return }
        let key = WorkspaceKey(computer: screens.ref.computer, workspace: value["open"]?["workspace"]?.stringValue ?? screens.ref.workspace)
        move?(.follow(destination, key, open))
    }
}

struct ScreenPage: View {
    let ref: ScreenRef
    let screens: WorkspaceScreens
    let connection: ComputerConnection
    var isRoot = false
    @State private var seat: ScreenSeat
    @State private var isVisible = false
    @State private var isPushed = false
    @State private var restarting = false
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.tabShown) private var tabShown
    @Environment(\.ownerTab) private var ownerTab
    @Environment(\.listColumn) private var listColumn
    @Environment(\.stackEntry) private var entry
    @Environment(\.sectionLine) private var sectionLine
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.dismiss) private var dismiss

    private struct Drawn: Equatable {
        let ref: ScreenRef
        let revision: Int64
        let isLive: Bool
    }

    init(_ ref: ScreenRef, in screens: WorkspaceScreens, connection: ComputerConnection, isRoot: Bool = false) {
        self.ref = ref
        self.screens = screens
        self.connection = connection
        self.isRoot = isRoot
        _seat = State(initialValue: ScreenSeat(screens))
    }

    private var factoryPosition: FactoryPosition? {
        guard !isSheet, !isRoot, behaves.layout == .card, let entry, let ownerTab,
              let workspace = navigation.workspaceKey else { return nil }
        return navigation.factoryPages.position(entry, in: StackKey(workspace, tab: ownerTab))
    }

    /// A sheet has one button that closes it. A page that draws no such button gets Cancel in the bar.
    private var barCancels: Bool {
        guard isSheet, form == nil else { return false }
        guard !captures, let tree = seat.drawn?.tree else { return true }
        return tree.closing != nil || !tree.closesItself
    }

    private var behaves: ScreenBehaviour { screens.routes.behaviour(of: ref.route) }
    private var isList: Bool { CompanionKit.ScreenRoute.isList(ref.route) }
    private var reads: Bool { Destination(ref).reads }
    private var isShown: Bool { isVisible && tabShown }
    private var status: LinkStatus { screens.computer.status }

    var body: some View {
        let media = model.media(computer: screens.ref.computer, workspace: screens.ref.workspace)
        page
            .environment(\.imageStore, media)
            .transcriptViewers(key: screens.ref.workspace, store: media)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background { (reads ? Color.plainGround : Color.ground).ignoresSafeArea() }
            .background(PushSettled { isPushed = true })
            .navigationTitle(unless: isRoot, barTitle)
            .modifier(PageTitleBar(title: title, caption: caption, place: titlePlace))
            .toolbar {
                if barCancels {
                    ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                }
            }
            .presentationDetents(behaves.short ? form?.detents ?? [.medium, .large] : [.large])
            .environment(\.factoryPosition, factoryPosition)
            .environment(\.computerWord, connection.computer.word)
            .environment(\.accentValues, behaves.accents)
            .environment(seat.liveFocus)
            .environment(seat.sends)
            .environment(\.chatSeat, seat)
            .environment(\.embeds, ScreenEmbeds(screens: screens, move: moved, present: { seat.sheet = $0 }))
            .onChange(of: seat.drawn?.acting) { _, acting in if acting == nil { seat.sends.follow(nil) } }
            .environment(\.objectQueue, waiting)
            .environment(\.formSends, form != nil && screens.computer.status.state == .online && sent.contains { !$0.needsAnswer })
            .onAppear {
                isVisible = true
                seat.move = moved
                if tabShown { show() }
            }
            .onDisappear {
                isVisible = false
                hide()
            }
            .onChange(of: isShown) { _, shown in
                if shown { show() } else { hide() }
            }
            .onChange(of: isStarting) { _, waits in if !waits, isShown { show() } }
            .onChange(of: seat.model?.ref) { _, now in
                guard isList, let now, now != turned ?? ref, let entry, let ownerTab else { return }
                navigation.turn(entry, to: ScreenPlace(route: now.route, params: now.params), tab: ownerTab)
            }
            .onChange(of: seat.model?.tree != nil) { _, loaded in if loaded { seat.settle() } }
            .task(id: drawn) { if let client = screens.client, let model = seat.model { await seat.pictures.load(for: model, from: client) { log.warning("\($0, privacy: .public)") } } }
            .onChange(of: isShown ? seat.model?.sight : nil, initial: true) { _, sight in if sight != nil { seat.appeared() } }
            .modifier(ScreenAsks(seat: seat))
            .modifier(ScreenChat(on: behaves.chat != nil, connection: connection, workspace: ref.workspace.workspace, visible: isShown))
            .onChange(of: seat.drawn?.title, initial: true) { _, title in if let seen = seat.drawn { screens.name(seen.ref, title) } }
            .onChange(of: sendAll != nil, initial: true) { _, asks in
                if behaves.answers != nil, let entry { navigation.answering(asks, entry) }
            }
            .onChange(of: seat.sheet) { _, sheet in navigation.recordIdea(sheet, over: ref) }
            .sheet(isPresented: Binding(get: { seat.code != nil }, set: { if !$0 { seat.code = nil } }), onDismiss: { seat.follow(.dismiss) }) {
                if let code = seat.code { InvitationCode(link: code) }
            }
            .sheet(isPresented: Binding(get: { seat.sheet != nil }, set: { if !$0 { seat.sheet = nil } })) {
                if let ref = seat.sheet, let owner = screens.computer.screens(for: ref.route, in: ref.workspace.workspace) {
                    NavigationStack {
                        ScreenPage(ScreenRef(workspace: owner.ref, route: ref.route, params: ref.params), in: owner, connection: connection)
                            .id(ObjectIdentifier(owner))
                    }
                    .environment(\.screenSheet, true)
                    .environment(\.captures, false)
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("screen." + ref.route)
    }

    /// The Mac does not have this session yet: its page opens when the queue has delivered the start.
    private var isStarting: Bool { ref.params["session"].map(host.starting.contains) == true }

    private func show() {
        seat.isVisible = true
        guard !isStarting else { return }
        if reads { navigation.finds.set(seat.find, visible: true) }
        seat.open(seat.model?.ref ?? turned ?? ref)
        if !isSheet, seat.sheet == nil { seat.sheet = navigation.idea(over: ref) }
    }

    /// A page that leaves the stack gets no change of `isShown`, only `onDisappear`.
    private func hide() {
        seat.isVisible = false
        navigation.finds.set(seat.find, visible: false)
        if !isRoot || !screens.isShown { seat.close() }
    }

    @Environment(\.screenSheet) private var isSheet
    @Environment(\.captures) private var captures
    @Environment(ClientHost.self) private var host

    private var form: FormParts? { seat.drawn?.tree.flatMap(FormParts.init) }

    /// What this form sent and what has no result yet.
    private var sent: [ClubmateClient.QueuedAction] { host.outbox?.entries(in: screens.ref).filter(isOwn) ?? [] }

    private func isOwn(_ entry: ClubmateClient.QueuedAction) -> Bool {
        entry.act.route == ref.route && (entry.act.params ?? [:]) == ref.params
    }

    /// The task page shows every entry of its task; a form shows the ones that it sent.
    private var waiting: [ClubmateClient.QueuedAction] {
        switch behaves.queue {
        case .section:
            let section = CompanionKit.ScreenRoute.section(ref.route)
            return host.waiting(in: screens) { CompanionKit.ScreenRoute.section($0.act.route) == section }
        case .object:
            let object = ref.params["id"].flatMap(Int.init).map(Destination.activity)
            return host.waiting(in: screens) { $0.object == object }
        case nil:
            return isList ? [] : host.waiting(in: screens, where: isOwn)
        }
    }

    private var turned: ScreenRef? {
        guard let entry, let ownerTab else { return nil }
        return navigation.turned(entry, tab: ownerTab).map { ScreenRef(workspace: ref.workspace, route: $0.route, params: $0.params) }
    }

    private var drawn: Drawn? {
        seat.model.map { Drawn(ref: $0.ref, revision: $0.revision, isLive: $0.status == .live) }
    }

    private func sentence(_ reason: String?) -> String? {
        reason.flatMap { $0.isEmpty ? nil : $0.prefix(1).uppercased() + $0.dropFirst() + "." }
    }

    @ViewBuilder
    private var page: some View {
        if case .gone? = seat.model?.status {
            let gone = behaves.gone ?? .init("Not Found")
            let text = (gone.why == true ? sentence(seat.model?.goneReason) : nil) ?? gone.text
            ContentUnavailableView(gone.title, systemImage: gone.icon ?? "questionmark", description: text.map(Text.init(verbatim:)))
        } else if let model = seat.drawn, let tree = model.tree {
            let marked = screens.routes.marked(tree, on: status)
            let content = content(seat.pictures.fill(marked.tree), model)
            if marked.tree.pageDocument != nil {
                content.environment(\.pageNote, AnyView(VStack(spacing: 0) { notes(model, marked) }))
            } else {
                ScrollViewReader { proxy in
                    VStack(spacing: 0) {
                        VStack(spacing: 0) { notes(model, marked) }
                            .environment(\.noteInset, noteInset)
                            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { _ in
                                revealEditor(proxy)
                            }
                        content
                            .onChange(of: behaves.layout == .task ? waiting : []) {
                                revealEditor(proxy)
                            }
                            .onChange(of: seat.liveFocus.grew) { revealEditor(proxy) }
                    }
                }
            }
        } else {
            empty
        }
    }

    @ViewBuilder
    private func content(_ tree: SDUINode, _ model: ScreenModel) -> some View {
        if model.behaves.layout == .sessions, let list = tree.node("sessions"), list.props["phoneGroups"] != nil {
            PhoneAgentList(node: list, seat: seat, context: context, connection: connection, workspace: screens.ref.workspace, usage: usage, refresh: refresh)
        } else if model.behaves.layout == .start, let start = tree.firstNode(type: "composer") {
            SessionStartForm(node: start, model: model, online: status.state == .online)
        } else if model.behaves.layout == .rows {
            SidebarList(node: picked(tree), context: context, connection: connection)
        } else if model.behaves.layout == .tasks {
            SidebarList(node: picked(tree), context: context, connection: connection, page: tabList(model))
        } else if model.behaves.layout == .decision {
            DecisionScreen(tree: tree, context: context, seat: seat, connection: connection)
        } else if model.behaves.layout == .chat {
            ChatBody(tree: tree, context: context, seat: seat)
        } else if let form = FormParts(tree) {
            ScreenForm(parts: form, context: context, cancel: cancel(form))
        } else if let send = sendAll {
            nodes(tree.leaving(out: send))
                .environment(\.livePage, true)
                .environment(\.textTitle, textTitle)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                .glassFoot {
                    PageActionBar { ActionRow(buttons: [send], context: context, spread: false) }
                        .environment(\.sduiQuiet, true)
                }
        } else {
            let page = (isSheet ? tree.closing : nil) ?? tree
            nodes(listColumn || navigation.layout == .compact && Destination(ref).isColumnList ? marked(page) : page)
                .modifier(PageSearch(node: isSheet ? nil : tree.pageSearch, context: context))
                .environment(\.livePage, !Destination(ref).isList)
                .environment(\.textTitle, textTitle)
                .environment(\.sduiPage, reads ? SDUIPage(title: title, find: seat.find) : nil)
                .environment(\.documentHeld, reads && !isPushed)
                .environment(\.sduiColumn, behaves.layout == .task ? 760 : .infinity)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                .modifier(PullToRefresh(refresh: pull))
        }
    }

    /// The button that sends the answers of every form of the page. It is off until something is picked.
    private var sendAll: SDUINode? {
        guard let answers = behaves.answers, let tree = seat.drawn?.tree, var send = tree.node(answers + "/send") else { return nil }
        if OpenAnswers(tree).batch["sessions"]?.arrayValue?.isEmpty != false { send.props["disabled"] = .bool(true) }
        return send
    }

    // Notices and queued notes can shift a focused field after the keyboard has settled.
    private func revealEditor(_ proxy: ScrollViewProxy) {
        if let editor = seat.liveFocus.editor { proxy.scrollTo(editor) }
    }

    /// A page that is one row (a process) scrolls as a whole: else each stack in the row takes the height of the page.
    @ViewBuilder
    private func nodes(_ tree: SDUINode) -> some View {
        if tree.type == "stack", tree.string("direction") == "horizontal" {
            SDUINodeView(node: tree, context: context).scrollsUnlessNested(tree)
        } else {
            SDUINodeView(node: tree, context: context)
        }
    }

    private func cancel(_ form: FormParts) -> (() -> Void)? {
        guard isSheet else { return nil }
        return { press(form.cancel) }
    }

    private var pull: (@Sendable () async -> Void)? {
        guard behaves.layout == .task else { return nil }
        return refresh
    }

    private func press(_ button: SDUINode) { context.run { await $0.fire(button, .click) } }

    private var refresh: @Sendable () async -> Void { { [seat] in await seat.refresh() } }

    private func tabList(_ model: ScreenModel) -> TabListPage {
        TabListPage(tab: .backlog, model: model, isWhole: true, queued: waiting, note: unsearched, usage: usage, refresh: refresh)
    }

    private var usage: PluginContext { PluginContext(model: model, connection: connection, navigation: navigation) }

    /// Without a link the search has no answer: the last list stays.
    private var unsearched: String? {
        guard case .missing? = seat.model?.status, let words = seat.model?.ref.params["search"], !words.isEmpty else { return nil }
        return "Search needs \(status.computer). This is the last list."
    }

    private func picked(_ tree: SDUINode) -> SDUINode {
        guard isRoot, navigation.layout != .compact, let page = ownerTab.flatMap({ navigation.path($0).first?.destination.row }) else { return tree }
        return selecting(page, in: tree)
    }

    /// The row of the page at the right; no page there leaves no row selected.
    private func marked(_ tree: SDUINode) -> SDUINode {
        selecting(ownerTab.flatMap { navigation.columns($0).row }, in: tree)
    }

    private func selecting(_ row: String?, in tree: SDUINode) -> SDUINode {
        tree.replacingFirst(tree.firstNode(type: "tree") == nil ? "list" : "tree") { list in
            var list = list
            list.props["selected"] = row.map(JSONValue.string)
            return list
        }
    }

    @ViewBuilder
    private func notes(_ model: ScreenModel, _ marked: ClientRoutes.Marked) -> some View {
        switch model.status {
        case .stopped(let stop):
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(stop.title(name(stop)))
                    Text(stop.detail(kept: PluginStop.shows("page")) ?? "")
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(3)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if stop.canRestart { restart(stop) }
            }
            .font(.footnote)
            .modifier(ScreenNote(id: "screen.stopped"))
        case .copy(let since) where !isRoot && connection.isCut && marked.line == nil:
            // The queue already identifies the offline computer. Leave room for Undo and the active line.
            if !(navigation.typing && behaves.layout == .chat && !waiting.isEmpty) {
                Label("\(status.shortPresence.capitalizedFirst) · \(CopyLine.asOf(since))", systemImage: "wifi.slash")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .modifier(ScreenNote(id: "screen.copy"))
            }
        default:
            if let refusal = model.refusal {
                Text("\(refusedTitle) · \(refusal)")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .modifier(ScreenNote(id: "screen.refused"))
            }
        }
        if let line = marked.line, !isRoot {
            Text(line)
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .modifier(ScreenNote(id: "screen.elsewhere"))
        }
    }

    @ViewBuilder
    private var empty: some View {
        switch seat.model?.status {
        case .stopped(let stop):
            ContentUnavailableView {
                Label(stop.heading(name(stop)), systemImage: "exclamationmark.triangle")
            } description: {
                if let detail = stop.detail() { Text(detail) }
            } actions: {
                if stop.canRestart { restart(stop, prominent: true).buttonStyle(.glassProminent) }
            }
            .accessibilityIdentifier("screen.stopped")
        case .missing where status.state == .connecting || !connection.isCut:
            ProgressView("Connecting to \(status.computer)")
        case .missing:
            ScreenMissing(title: title, screens: screens, connection: connection)
        default:
            if let model = seat.model, let refusal = model.refusal {
                ContentUnavailableView {
                    Label(refusedTitle, systemImage: reads ? "doc.questionmark" : "exclamationmark.triangle")
                } description: {
                    Text(refusal)
                } actions: {
                    Button("Try Again") { screens.client.retry(model.ref) }
                        .buttonStyle(.glass)
                }
                .accessibilityIdentifier("screen.refused")
            } else {
                ProgressView()
            }
        }
    }

    private var refusedTitle: String { reads ? "Can't Open Document" : "Can't Load \(title)" }

    private func restart(_ stop: PluginStop, prominent: Bool = false) -> some View {
        Button {
            restarting = true
            Task {
                do {
                    try await screens.computer.restart(stop.plugin)
                } catch {
                    seat.problem = ScreenRefusal(error, action: "Restart").text(nil, on: status)
                }
                restarting = false
            }
        } label: {
            if prominent { Text("Restart").prominentInk() } else { Text("Restart") }
        }
        .disabled(restarting)
    }

    private func name(_ stop: PluginStop) -> String {
        screens.computer.line?.plugins[stop.plugin]?.name ?? stop.plugin.capitalized
    }

    private var title: String {
        seat.drawn?.title ?? screens.title(ref) ?? navigation.title(StackEntry(Destination(ref)))
    }

    private var barTitle: String {
        if let form, form.title != nil { return form.barTitle ?? "" }
        if behaves.layout == .task { return "#" + (ref.params["id"] ?? "") }
        if behaves.layout == .chat { return title }
        return title
    }

    /// The name of the page in its text. A page in a frame shows its name by itself.
    private var textTitle: String? {
        guard !reads, form == nil, ![.task, .chat, .decision].contains(behaves.layout), let tree = seat.drawn?.tree else { return nil }
        if let keys = tree.firstNode(type: "keys"), keys.bool("quiet") == true, keys.children.contains(where: { PageParts($0) != nil }) { return nil }
        return tree.titleInText(title)
    }

    /// A note over a chat starts where the text of the chat starts.
    private var noteInset: CGFloat {
        guard behaves.layout == .chat else { return 20 }
        return PadLayout.on(sizeClass) ? PadLayout.margin : 16
    }

    /// The section of the page, or what the page says about itself.
    private var caption: String? {
        sectionLine ?? seat.drawn?.tree?.firstNode(type: "header")?.string("meta").flatMap { $0.isEmpty ? nil : $0 }
    }

    /// An HTML page has no place for our title in its text on the iPhone, so there the bar keeps the large one.
    private var titlePlace: PageTitleBar.Place {
        if textTitle != nil { return .text }
        guard reads else { return .bar(Destination(ref).isList && ref.route != CompanionKit.ScreenRoute.audit && !isSheet ? .automatic : .inline) }
        let tree = seat.drawn?.tree
        let artifact = tree.map { $0.pageDocument?.document.string("kind") == "artifact" } ?? DocLink.isHTML(ref.params["path"] ?? ref.params["page"] ?? "")
        if artifact, !PadLayout.on(sizeClass) { return .bar(.large, subtitle: caption) }
        if case .gone? = seat.model?.status { return .missing }
        return tree?.pageDocument == nil ? .missing : .text
    }

    private var context: SDUIContext {
        SDUIContext(slot: CompanionKit.ScreenRoute.section(ref.route) + (isList ? ".sidebar" : ".main"), send: { [seat] in seat.send($0, $1, $2) }, open: { _ in }, draft: { [seat] in seat.drawn?.set($0, $1) }, layout: behaves.layout)
    }

    private func moved(_ move: ScreenSeat.Move) {
        let workspace = entry?.workspace
        switch move {
        case .push(let destination):
            if behaves.copies, case .screen(ref.route, let params) = destination, params["path"] == ref.params["path"] { return seat.open(ScreenRef(workspace: ref.workspace, route: ref.route, params: params)) }
            guard !navigation.isPage(navigation.path.last, destination, in: workspace) else { return }
            if listColumn, let ownerTab { return navigation.setDetail([StackEntry(destination, workspace: workspace)], tab: ownerTab) }
            if isRoot, let ownerTab, navigation.layout != .compact { return navigation.setPath([StackEntry(destination)], tab: ownerTab) }
            navigation.push(destination, from: destination.tab == ownerTab ? nil : navigation.origin(), in: workspace)
        case .replace(let destination) where isSheet && behaves.after == .tab:
            dismiss()
            navigation.follow(destination, in: screens.key)
        case .replace(let destination):
            if isSheet, behaves.after != nil {
                dismiss()
                navigation.push(destination, in: workspace)
                return
            }
            guard navigation.isPage(navigation.path.dropLast().last, destination, in: workspace) else { return navigation.replaceTop(destination, in: workspace) }
            navigation.pop()
        case .start(let session, let action):
            let destination = Destination.session(session), key = screens.key
            // The answer can come before this form is gone. The page is open then.
            seat.move = nil
            if isSheet { dismiss() }
            host.start(session, by: action) { [navigation] in
                if navigation.isPage(navigation.path.last, destination, in: key) { navigation.pop() }
            }
            // In a stack the session takes the place of the form in one change: a dismiss beside it empties the whole path.
            if !isSheet, navigation.isPage(navigation.path.last, Destination(ref), in: workspace) { navigation.replaceTop(destination, in: key) } else { navigation.follow(destination, in: key) }
        case .follow(let destination, let key, _):
            if isSheet { dismiss() }
            navigation.follow(destination, in: key)
        case .pop where isSheet: dismiss()
        case .pop:
            if navigation.isPage(navigation.path.last, Destination(ref), in: workspace) { navigation.pop() }
        }
    }
}

/// What a page gives to the screens that it holds.
struct ScreenEmbeds {
    let screens: WorkspaceScreens
    let move: (ScreenSeat.Move) -> Void
    let present: (ScreenRef) -> Void
}

/// Another live screen in the place of its node, on a subscription of its own. It shows the fallback until it is drawn, and holds no screen itself.
struct EmbeddedScreen: View {
    let node: SDUINode
    let context: SDUIContext
    @Environment(\.embeds) private var embeds

    var body: some View {
        if let embeds, let route = node.string("route"), let owner = embeds.screens.computer.screens(for: route, in: embeds.screens.ref.workspace) {
            let params = (node.props["params"]?.objectValue ?? [:]).compactMapValues(\.stringValue)
            ScreenPart(ref: ScreenRef(workspace: owner.ref, route: route, params: params), embeds: ScreenEmbeds(screens: owner, move: embeds.move, present: embeds.present), fallback: fallback)
                .id(ObjectIdentifier(owner))
        } else {
            fallback
        }
    }

    @ViewBuilder
    private var fallback: some View {
        if let node = node.props["fallback"].flatMap(SDUINode.init) { SDUINodeView(node: node, context: context) }
    }
}

private struct ScreenPart<Fallback: View>: View {
    let ref: ScreenRef
    let embeds: ScreenEmbeds
    let fallback: Fallback
    @State private var seat: ScreenSeat
    @State private var isVisible = false
    @Environment(\.tabShown) private var tabShown

    init(ref: ScreenRef, embeds: ScreenEmbeds, fallback: Fallback) {
        self.ref = ref
        self.embeds = embeds
        self.fallback = fallback
        _seat = State(initialValue: ScreenSeat(embeds.screens))
    }

    private var isShown: Bool { isVisible && tabShown }

    var body: some View {
        Group {
            if let tree = seat.drawn?.tree {
                SDUINodeView(node: seat.pictures.fill(tree), context: SDUIContext(slot: CompanionKit.ScreenRoute.section(ref.route) + ".main", send: { [seat] in seat.send($0, $1, $2) }, open: { _ in }, draft: { [seat] in seat.drawn?.set($0, $1) }, layout: seat.drawn?.behaves.layout))
            } else {
                fallback
            }
        }
        .environment(\.embeds, nil)
        .environment(\.chatSeat, seat)
        .environment(seat.sends)
        .onAppear {
            isVisible = true
            seat.move = embeds.move
        }
        .onDisappear {
            isVisible = false
            seat.close()
        }
        .onChange(of: seat.sheet) { _, sheet in
            if let sheet {
                embeds.present(sheet)
                seat.sheet = nil
            }
        }
        .onChange(of: isShown ? ref : nil, initial: true) { _, ref in
            if let ref { seat.open(ref) } else { seat.close() }
        }
        .onChange(of: seat.model?.tree != nil) { _, loaded in if loaded { seat.settle() } }
        .onChange(of: seat.drawn?.acting) { _, acting in if acting == nil { seat.sends.follow(nil) } }
        .task(id: seat.model?.sight) {
            guard let client = embeds.screens.client, let model = seat.model, model.sight != nil else { return }
            seat.appeared()
            await seat.pictures.load(for: model, from: client) { log.warning("\($0, privacy: .public)") }
        }
        .modifier(ScreenAsks(seat: seat))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("screen." + ref.route)
    }
}

struct ScreenMissing: View {
    let title: String
    let screens: WorkspaceScreens
    let connection: ComputerConnection
    @Environment(CompanionModel.self) private var model

    /// A new try does not help when one of the two apps is too old.
    private var update: String? {
        guard case .offline(let reason?) = screens.computer.status.state else { return nil }
        let computer = screens.computer.status.computer
        return [LinkFailure.computerTooOld, .appTooOld].map { $0.words(computer: computer, device: ClientHost.device) }.first { $0.reason == reason }.map { [$0.detail, $0.hint].compactMap(\.self).joined(separator: " ") }
    }

    var body: some View {
        ContentUnavailableView {
            Label(CopyLine.missingHeading(on: ClientHost.device.product), systemImage: "icloud.slash")
        } description: {
            Text(update ?? CopyLine.missing(title, from: screens.computer.status.computer))
            if screens.computer.status.state != .online, model.proof(of: connection.computer.id) != nil {
                Text(ConnectionWords.updated(connection.computer.name))
            }
        } actions: {
            Button("Try Again") {
                screens.computer.link.retry()
                connection.reconnectNow()
            }
            .buttonStyle(.glass)
        }
        .accessibilityIdentifier("screen.missing")
    }
}

/// The first page of a tab: the list screen of its plugin in the open workspace.
struct ScreenRoot: View {
    let context: PluginContext
    let route: String
    @Environment(ClientHost.self) private var host

    var body: some View {
        if let workspace = context.navigation.workspace(for: context.connection) {
            if let screens = host.screens(WorkspaceKey(computer: context.connection.computer.id, workspace: workspace.id)) {
                ScreenPage(ScreenRef(workspace: screens.ref, route: route), in: screens, connection: context.connection, isRoot: true)
                    .id(ObjectIdentifier(screens))
            } else {
                ProgressView()
            }
        } else {
            ConnectionUnavailableView(connection: context.connection)
        }
    }
}

struct ScreenDestination: View {
    let context: PluginContext
    let route: String
    let params: [String: String]
    @Environment(ClientHost.self) private var host

    private struct Shown: Hashable {
        let ref: ScreenRef
        let screens: ObjectIdentifier
    }

    var body: some View {
        let workspace = context.shownWorkspace?.id ?? context.workspace
        if context.connection.state == .unauthorized {
            ConnectionUnavailableView(connection: context.connection)
        } else if let screens = host.computers[context.connection.computer.id]?.screens(for: route, in: workspace) {
            let ref = ScreenRef(workspace: screens.ref, route: route, params: params)
            let shown = Shown(ref: ref, screens: ObjectIdentifier(screens))
            ScreenPage(ref, in: screens, connection: context.connection).id(shown)
        } else {
            ProgressView()
        }
    }
}

private struct ScreenNote: ViewModifier {
    let id: String
    @Environment(\.noteInset) private var inset

    func body(content: Content) -> some View {
        content
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, inset)
            .padding(.vertical, 8)
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier(id)
    }
}

private struct ScreenChat: ViewModifier {
    let on: Bool
    let connection: ComputerConnection
    let workspace: String
    let visible: Bool

    func body(content: Content) -> some View {
        if on { content.modifier(ChatButton(connection: connection, workspace: workspace, visible: visible)) } else { content }
    }
}

struct ScreenAsks: ViewModifier {
    @Bindable var seat: ScreenSeat

    func body(content: Content) -> some View {
        content
            .safeAreaInset(edge: .bottom) {
                if seat.answeredElsewhere, seat.drawn?.behaves.answers != nil { AnsweredElsewhereBanner() }
            }
            .alert(seat.question?.text ?? "", isPresented: Binding(get: { seat.question != nil }, set: { if !$0 { seat.question = nil } }), presenting: seat.question) { question in
                Button(question.action, role: question.destructive ? .destructive : nil) { question.yes() }
                Button("Cancel", role: .cancel) {}
            }
            .alert("Couldn't Do That", isPresented: Binding(get: { seat.problem != nil }, set: { if !$0 { seat.problem = nil } })) {
                Button("OK") { seat.problem = nil }
            } message: {
                Text(seat.problem ?? "")
            }
    }
}

private extension SDUINode {
    func leaving(out node: SDUINode) -> SDUINode {
        var copy = self
        copy.children = children.filter { $0.id != node.id }.map { $0.leaving(out: node) }
        return copy
    }
}

extension ScreenModel {
    var section: String { CompanionKit.ScreenRoute.section(ref.route).capitalized }
}

extension EnvironmentValues {
    @Entry var screenSheet = false
    @Entry var captures = false
    @Entry var embeds: ScreenEmbeds?
    /// The tree is a page of its own, not a list or a part of another page.
    @Entry var livePage = false
    @Entry var noteInset: CGFloat = 20
}

extension String {
    fileprivate var capitalizedFirst: String { prefix(1).uppercased() + dropFirst() }
}

extension View {
    @ViewBuilder
    func navigationTitle(unless root: Bool, _ title: String) -> some View {
        if root {
            self
        } else {
            navigationTitle(title)
        }
    }
}

extension ScreenPress {
    static func chatAnswer(_ node: String, _ action: String) -> String? {
        switch action {
        case "elicitation", "permission": return node
        case "elicitationPick":
            guard let field = node.range(of: "/f/", options: .backwards) else { return nil }
            return String(node[..<field.lowerBound])
        case "elicitationOpen": return String(node.dropLast("/open".count))
        case "elicitationDecline": return String(node.dropLast("/decline".count))
        default: return nil
        }
    }

    func answerTargets(_ behaves: ScreenBehaviour) -> [String]? {
        if behaves.answered, let target = Self.chatAnswer(node, action) {
            return [target]
        }
        guard let queue = behaves.answers, action == "openSendAll", node == queue + "/send",
              let groups = value?["sessions"]?.arrayValue else { return nil }
        var targets: [String] = []
        for group in groups {
            guard let session = group["session"]?.stringValue else { return nil }
            let answers = group["answers"]?.arrayValue ?? []
            let offers = group["offers"]?.arrayValue ?? []
            for item in answers.map({ $0["item"] }) + offers.map({ Optional($0) }) {
                guard let id = item?.stringValue else { return nil }
                targets.append(session + "/open/" + id)
            }
        }
        return targets.isEmpty ? nil : targets
    }
}
