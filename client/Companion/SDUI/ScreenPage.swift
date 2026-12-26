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
    }

    private(set) var model: ScreenModel?
    private var last: ScreenModel?
    let pictures = ScreenPictures()
    let find = DocumentFind()
    var question: ScreenQuestion?
    var problem: String?
    var sheet: ScreenRef?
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
        let old = [model, last].compactMap(\.self)
        let kept = drawn.flatMap { $0.ref.route == ref.route && $0.tree != nil ? $0 : nil }
        model = screens.client.open(ref)
        last = kept
        for model in old where model !== kept { screens.client.close(model.ref) }
        screens.use(self)
    }

    func close() {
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
        screens.use(self)
        let value = value == .null ? nil : value
        if let link = value?.stringValue, let place = local(link, action, node, on: model) { return move?(.push(place)) ?? () }
        if let line = screens.computer.routes.elsewhere(action, of: model.ref.route, open: model.section, on: screens.computer.status) { return problem = line }
        model.enter(node: node, action: action, value: value)
    }

    private func local(_ link: String, _ action: String, _ node: String, on model: ScreenModel) -> Destination? {
        if action == "openDoc" {
            return .numbered(link) ?? (screens.computer.line == nil ? Self.page(of: link, on: model).map(Destination.wiki) : nil)
        }
        let row = model.tree?.node(node)?.items().first { $0.id == link }
        guard row?.menu.contains(where: { $0.action == action }) != true else { return nil }
        return Destination.leaves(row?.activity, slot: CompanionKit.ScreenRoute.section(model.ref.route) + ".main").flatMap(Destination.numbered)
    }

    func appeared() {
        if let model { screens.client.appear(model.ref) }
    }

    private static func page(of link: String, on model: ScreenModel) -> String? {
        guard model.ref.route == CompanionKit.ScreenRoute.wikiPage, let here = model.ref.params["page"], let path = model.tree?.firstNode(type: "document")?.string("path") else { return nil }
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
            if ref.route != CompanionKit.ScreenRoute.backlogNew, screens.computer.routes.isSheet(ref.route) { sheet = ref } else { move?(.push(Destination(ref))) }
        case .replace(let ref, let title):
            screens.name(ref, title)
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
        case .refused(let press, let refusal):
            let label = drawn?.tree?.node(press.node)?.string("label")
            problem = refusal.text(label, on: screens.computer.status)
        case .acted(_, let answer): acted(answer)
        case .native, .focus, .scrollTo: break
        }
    }

    private func acted(_ answer: ScreenActed) {
        guard let value = answer.current else { return }
        if let text = value["copy"]?.stringValue { UIPasteboard.general.string = text }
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
    @State private var liveFocus = SDUILiveFocus()
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.tabShown) private var tabShown
    @Environment(\.ownerTab) private var ownerTab
    @Environment(\.stackEntry) private var entry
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

    private var isList: Bool { CompanionKit.ScreenRoute.isList(ref.route) }
    private var reads: Bool { Destination(ref).reads }
    private var isShown: Bool { isVisible && tabShown }
    private var status: LinkStatus { screens.computer.status }

    var body: some View {
        page
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background { (reads ? Color.plainGround : Color.ground).ignoresSafeArea() }
            .background(PushSettled { isPushed = true })
            .navigationTitle(unless: isRoot, barTitle)
            .modifier(PadPageTitle(title: title, on: reads, otherwise: isList && !isSheet ? .automatic : .inline))
            .toolbar {
                if isSheet, form == nil, seat.drawn?.tree == nil {
                    ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                }
            }
            .presentationDetents(ref.route == CompanionKit.ScreenRoute.backlogAsk ? form?.detents ?? [.medium, .large] : [.large])
            .environment(liveFocus)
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
            .onChange(of: seat.model?.ref) { _, now in
                guard isList, let now, now != turned ?? ref, let entry, let ownerTab else { return }
                navigation.turn(entry, to: ScreenPlace(route: now.route, params: now.params), tab: ownerTab)
            }
            .onChange(of: seat.model?.tree != nil) { _, loaded in if loaded { seat.settle() } }
            .task(id: drawn) { if let client = screens.client, let model = seat.model { await seat.pictures.load(for: model, from: client) { log.warning("\($0, privacy: .public)") } } }
            .onChange(of: isShown ? seat.model?.sight : nil, initial: true) { _, sight in if sight != nil { seat.appeared() } }
            .modifier(ScreenAsks(seat: seat))
            .modifier(ScreenChat(on: ref.route == CompanionKit.ScreenRoute.wikiPage, connection: connection, workspace: ref.workspace.workspace, visible: isShown))
            .onChange(of: seat.drawn?.title, initial: true) { _, title in if let seen = seat.drawn { screens.name(seen.ref, title) } }
            .sheet(isPresented: Binding(get: { seat.sheet != nil }, set: { if !$0 { seat.sheet = nil } })) {
                if let ref = seat.sheet {
                    NavigationStack {
                        ScreenPage(ref, in: screens, connection: connection)
                    }
                    .environment(\.screenSheet, true)
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("screen." + ref.route)
    }

    private func show() {
        seat.isVisible = true
        seat.open(seat.model?.ref ?? turned ?? ref)
    }

    /// A page that leaves the stack gets no change of `isShown`, only `onDisappear`.
    private func hide() {
        seat.isVisible = false
        if !isRoot || !screens.isShown { seat.close() }
    }

    @Environment(\.screenSheet) private var isSheet
    @Environment(ClientHost.self) private var host

    private var form: FormParts? { seat.drawn?.tree.flatMap(FormParts.init) }

    /// What this form sent and what has no result yet.
    private var sent: [ClubmateClient.QueuedAction] { host.outbox?.entries(in: screens.ref).filter(isOwn) ?? [] }

    private func isOwn(_ entry: ClubmateClient.QueuedAction) -> Bool {
        entry.act.route == ref.route && (entry.act.params ?? [:]) == ref.params
    }

    /// The task page shows every entry of its task; a form shows the ones that it sent.
    private var waiting: [ClubmateClient.QueuedAction] {
        switch ref.route {
        case CompanionKit.ScreenRoute.backlogTask:
            let object = ref.params["id"].flatMap(Int.init).map(Destination.activity)
            return host.waiting(in: screens) { $0.object == object }
        case CompanionKit.ScreenRoute.backlogList:
            return host.waiting(in: screens) { CompanionKit.ScreenRoute.section($0.act.route) == BacklogPluginInfo.id }
        default:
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
            switch ref.route {
            case CompanionKit.ScreenRoute.wikiPage: WikiPageGone()
            case CompanionKit.ScreenRoute.backlogTask: ContentUnavailableView("Task Not Found", systemImage: "checklist", description: Text("It was deleted or moved out of this workspace."))
            case CompanionKit.ScreenRoute.backlogAsk: ContentUnavailableView("Not Possible Now", systemImage: "checklist", description: Text(sentence(seat.model?.goneReason) ?? "The task moved on or was deleted."))
            case CompanionKit.ScreenRoute.process: ContentUnavailableView("Process Ended", systemImage: "cpu")
            default: ContentUnavailableView("Not Found", systemImage: "questionmark")
            }
        } else if let model = seat.drawn, let tree = model.tree {
            let marked = screens.computer.routes.marked(tree, of: model.ref.route, open: model.section, on: status)
            let content = content(seat.pictures.fill(marked.tree), model)
            if marked.tree.pageDocument != nil {
                content.environment(\.pageNote, AnyView(VStack(spacing: 0) { notes(model, marked) }))
            } else {
                VStack(spacing: 0) {
                    notes(model, marked)
                    content
                }
            }
        } else {
            empty
        }
    }

    @ViewBuilder
    private func content(_ tree: SDUINode, _ model: ScreenModel) -> some View {
        if model.ref.route == CompanionKit.ScreenRoute.wikiList {
            SidebarList(node: picked(tree), context: context, connection: connection)
        } else if model.ref.route == CompanionKit.ScreenRoute.backlogList {
            SidebarList(node: picked(tree), context: context, connection: connection, page: tabList(model))
        } else if let form = FormParts(tree) {
            ScreenForm(parts: form, context: context, cancel: cancel(form))
        } else {
            nodes(tree)
                .environment(\.sduiPage, reads ? SDUIPage(title: title, find: seat.find) : nil)
                .environment(\.documentHeld, reads && !isPushed)
                .environment(\.sduiColumn, ref.route == CompanionKit.ScreenRoute.backlogTask ? 760 : .infinity)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                .modifier(PullToRefresh(refresh: pull))
        }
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
        guard ref.route == CompanionKit.ScreenRoute.backlogTask else { return nil }
        return refresh
    }

    private func press(_ button: SDUINode) { context.run { await $0.fire(button, .click) } }

    private var refresh: @Sendable () async -> Void { { [seat] in await seat.refresh() } }

    private func tabList(_ model: ScreenModel) -> TabListPage {
        TabListPage(tab: .backlog, model: model, isWhole: true, queued: waiting, note: unsearched, usage: PluginContext(model: self.model, connection: connection, navigation: navigation), refresh: refresh)
    }

    /// Without a link the search has no answer: the last list stays.
    private var unsearched: String? {
        guard case .missing? = seat.model?.status, let words = seat.model?.ref.params["search"], !words.isEmpty else { return nil }
        return "Search needs \(status.computer). This is the last list."
    }

    private func picked(_ tree: SDUINode) -> SDUINode {
        guard isRoot, navigation.layout != .compact, let page = ownerTab.flatMap({ navigation.path($0).first?.destination.row }) else { return tree }
        return tree.replacingFirst("tree") { list in
            var list = list
            list.props["selected"] = .string(page)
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
        case .copy(let since) where !isRoot && status.state != .online && !marked.isOffline:
            Label("\(status.shortPresence.capitalizedFirst) · \(CopyLine.asOf(since))", systemImage: "wifi.slash")
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .modifier(ScreenNote(id: "screen.copy"))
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
                if stop.canRestart { restart(stop).buttonStyle(.glassProminent) }
            }
            .accessibilityIdentifier("screen.stopped")
        case .missing where status.state == .connecting:
            ProgressView("Connecting to \(status.computer)…")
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

    private func restart(_ stop: PluginStop) -> some View {
        Button("Restart") {
            restarting = true
            Task {
                do {
                    try await screens.computer.restart(stop.plugin)
                } catch {
                    seat.problem = ScreenRefusal(error, action: "Restart").text(nil, on: status)
                }
                restarting = false
            }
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
        if ref.route == CompanionKit.ScreenRoute.backlogTask { return "#" + (ref.params["id"] ?? "") }
        guard !reads, seat.drawn?.tree?.firstNode(type: "header")?.string("title") == title else { return title }
        return navigation.sectionTitle(CompanionKit.ScreenRoute.section(ref.route), in: screens.key)
    }

    private var context: SDUIContext {
        SDUIContext(slot: CompanionKit.ScreenRoute.section(ref.route) + (isList ? ".sidebar" : ".main"), send: { [seat] in seat.send($0, $1, $2) }, open: { _ in }, draft: { [seat] in seat.drawn?.set($0, $1) })
    }

    private func moved(_ move: ScreenSeat.Move) {
        let workspace = entry?.workspace
        switch move {
        case .push(let destination):
            if case .screen(CompanionKit.ScreenRoute.doc, let params) = destination, params["path"] == ref.params["path"], ref.route == CompanionKit.ScreenRoute.doc { return seat.open(ScreenRef(workspace: ref.workspace, route: ref.route, params: params)) }
            guard !navigation.isTop(destination) else { return }
            if isRoot, let ownerTab, navigation.layout != .compact { return navigation.setPath([StackEntry(destination)], tab: ownerTab) }
            navigation.push(destination, from: destination.tab == ownerTab ? nil : navigation.origin(), in: workspace)
        case .replace(let destination):
            guard navigation.path.dropLast().last?.destination == destination else { return navigation.replaceTop(destination, in: workspace) }
            navigation.pop()
        case .follow(let destination, let key, let open):
            let agents = model.agents(computer: key.computer, workspace: key.workspace, settled: false)
            if case .session(let session, let entry?) = open { agents?.shownEntry[session] = entry }
            if case .compose(let session) = open { agents?.askFocus = session }
            if isSheet { dismiss() }
            navigation.follow(destination, in: key)
        case .pop where isSheet: dismiss()
        case .pop:
            if navigation.path.last?.destination == Destination(ref) { navigation.pop() }
        }
    }
}

struct ScreenMissing: View {
    let title: String
    let screens: WorkspaceScreens
    let connection: ComputerConnection

    var body: some View {
        ContentUnavailableView {
            Label(CopyLine.missingHeading(on: ClientHost.device.product), systemImage: "icloud.slash")
        } description: {
            Text(CopyLine.missing(title, from: screens.computer.status.computer))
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
        } else if let workspace, let screens = host.screens(WorkspaceKey(computer: context.connection.computer.id, workspace: workspace)) {
            let ref = ScreenRef(workspace: screens.ref, route: route, params: params)
            let shown = Shown(ref: ref, screens: ObjectIdentifier(screens))
            if Destination(ref).reads {
                ScreenPage(ref, in: screens, connection: context.connection).readingMode().id(shown)
            } else {
                ScreenPage(ref, in: screens, connection: context.connection).id(shown)
            }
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
            .alert(seat.question?.text ?? "", isPresented: Binding(get: { seat.question != nil }, set: { if !$0 { seat.question = nil } }), presenting: seat.question) { question in
                Button(question.action, role: .destructive) { question.yes() }
                Button("Cancel", role: .cancel) {}
            }
            .alert("Couldn't Do That", isPresented: Binding(get: { seat.problem != nil }, set: { if !$0 { seat.problem = nil } })) {
                Button("OK") { seat.problem = nil }
            } message: {
                Text(seat.problem ?? "")
            }
    }
}

extension ScreenModel {
    var section: String { CompanionKit.ScreenRoute.section(ref.route).capitalized }
}

extension EnvironmentValues {
    @Entry var screenSheet = false
    @Entry var noteInset: CGFloat = 20
}

extension String {
    fileprivate var capitalizedFirst: String { prefix(1).uppercased() + dropFirst() }
}
