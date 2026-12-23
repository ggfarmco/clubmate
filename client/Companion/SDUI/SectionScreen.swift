import SwiftUI

import CompanionKit

struct SectionScreen: View {
    let section: String
    let item: String?
    let tabRoot: Bool
    let connection: ComputerConnection
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.ownerTab) private var ownerTab
    @Environment(\.tabShown) private var tabShown
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.stackEntry) private var entry
    @State private var ui: WorkspaceUI

    init(connection: ComputerConnection, workspace: String, section: String, item: String? = nil, tabRoot: Bool = false) {
        self.section = section
        self.item = item
        self.tabRoot = tabRoot
        self.connection = connection
        _ui = State(initialValue: connection.workspaceUI(workspace))
    }

    private var page: SDUIPageSource { SDUIPageSource(ui: ui, section: section, item: item) }
    private var sidebar: String { "\(section).sidebar" }
    private var main: String { "\(section).main" }

    var body: some View {
        content
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Color.ground)
            .navigationTitle(unless: tabRoot, pageTitle ?? title)
            .modifier(PadPageTitle(title: title, on: pageTitle != nil || PhoneSections.away == .section(id: section, item: item)))
            .onChange(of: ui.sections) { _, sections in
                let tab = ownerTab ?? navigation.tab
                let path = navigation.path(tab)
                if path.last?.destination == .section(id: section, item: nil), !sections.contains(where: { $0.id == section }) { navigation.setPath(Array(path.dropLast()), tab: tab) }
            }
            .task(id: ui.view(main) != nil && ui.view(sidebar) != nil && tabShown) { await openItem() }
            .environment(\.sduiPageSource, page)
            .modifier(PageFollow(page: page))
    }

    @ViewBuilder
    private var content: some View {
        if let item {
            if ![FactoryPluginInfo.id, TimesEntry.section].contains(section) || PhoneSections.pageReady(item, sidebar: ui.view(sidebar)) {
                subtitled(SectionSlot(ui: ui, slot: main, connection: connection, open: opened, replace: replaced), page: item)
            } else {
                ProgressView()
                    .accessibilityIdentifier("section.page.loading")
            }
        } else if tabRoot {
            SectionSlot(ui: ui, slot: sidebar, connection: connection, open: opened, list: true)
                .overlay {
                    if ui.view(sidebar) == nil, let failure = ui.failure {
                        ContentUnavailableView("Can't Load \(title)", systemImage: "exclamationmark.triangle", description: Text(failure))
                    }
                }
        } else if let root = PhoneSections.root(section, sidebar: ui.view(sidebar), main: ui.view(main)) {
            SectionSlot(ui: ui, slot: root, connection: connection, open: opened, replace: replaced)
                .environment(\.sduiPage, PadLayout.on(sizeClass) ? nil : pageTitle.map { SDUIPage(title: $0) })
        } else if let failure = ui.failure {
            ContentUnavailableView("Can't Load \(title)", systemImage: "exclamationmark.triangle", description: Text(failure))
        } else {
            ProgressView()
        }
    }

    @ViewBuilder
    private func subtitled(_ content: some View, page: String) -> some View {
        if section == TimesEntry.section {
            content.navigationSubtitle(page == TimesEntry.page ? navigation.workspaceName(nil) : ui.view(sidebar).flatMap { Self.label(of: page, in: $0.tree) } ?? "")
                .navigationBarTitleDisplayMode(.inline)
        } else {
            content
        }
    }

    private func replaced(_ id: String) {
        guard section != WikiPluginInfo.id else { return opened(id) }
        let destination = Destination.section(id: section, item: id)
        guard navigation.path.dropLast().last?.destination == destination else { return navigation.replaceTop(destination, in: entry?.workspace) }
        navigation.pop()
    }

    private func opened(_ id: String) {
        guard section == WikiPluginInfo.id else {
            let destination = PhoneSections.page(section, id, in: ui.sections)
            guard !navigation.isTop(destination) else { return }
            if tabRoot, let ownerTab, navigation.layout != .compact { return navigation.setPath([StackEntry(destination)], tab: ownerTab) }
            return navigation.push(destination, in: entry?.workspace)
        }
        let page = Destination.wikiPage(id: id, path: "", title: ui.view(sidebar).flatMap { Self.label(of: id, in: $0.tree) } ?? id)
        if navigation.layout == .compact {
            navigation.push(page)
        } else {
            navigation.setPath([StackEntry(page)], tab: .wiki)
        }
    }

    private func openItem() async {
        let tab = ownerTab ?? navigation.tab
        let path = navigation.path(tab)
        guard tabShown, item == nil, let item = navigation.sectionItem, path.last?.destination == .section(id: section, item: nil), PhoneSections.root(section, sidebar: ui.view(sidebar), main: ui.view(main)) == sidebar,
              ui.view(sidebar).flatMap({ PhoneSections.list(in: $0.tree) }) != nil, ui.view(main) != nil else { return }
        navigation.sectionItem = nil
        navigation.setPath(path + [StackEntry(.section(id: section, item: item), workspace: path.last?.workspace)], tab: tab)
    }

    private static func label(of id: String, in node: SDUINode) -> String? {
        func find(_ items: [SDUITreeItem]) -> String? {
            items.lazy.compactMap { $0.target == id ? $0.item.label : find($0.children) }.first
        }
        return PhoneSections.list(in: node).flatMap { find($0.treeItems()) }
    }

    private var pageTitle: String? {
        guard item == nil, !tabRoot, PhoneSections.root(section, sidebar: ui.view(sidebar), main: ui.view(main)) == main else { return nil }
        return PhoneSections.title(of: ui.view(main)?.tree)
    }

    private var title: String {
        ui.sections.first { $0.id == section }?.title ?? section
    }
}

struct SDUIPageSource {
    let ui: WorkspaceUI
    let section: String
    let item: String?

    var sidebar: String { "\(section).sidebar" }
    var main: String { "\(section).main" }
}

struct PageFollow: ViewModifier {
    let page: SDUIPageSource
    @State private var owner = UUID()
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.ownerTab) private var ownerTab
    @Environment(\.tabShown) private var tabShown

    private var top: Bool {
        guard let item = page.item else { return false }
        return navigation.path(ownerTab ?? navigation.tab).last?.destination == .section(id: page.section, item: item)
    }

    func body(content: Content) -> some View {
        content
            .modifier(TabShownWatch(ui: page.ui, slots: [page.sidebar, page.main], owner: owner))
            .task(id: "\(top && tabShown)|\(PhoneSections.selected(in: page.ui.view(page.sidebar)) ?? "")") {
                guard top, tabShown, let item = page.item else { return }
                await page.ui.select(item, in: page.sidebar)
            }
    }
}

struct SectionSlot: View {
    let ui: WorkspaceUI
    let slot: String
    var tree: SDUINode?
    let connection: ComputerConnection
    var open: (String) -> Void = { _ in }
    var replace: ((String) -> Void)?
    var list = false
    var viewers = true
    var allows: ((String) -> Bool)?
    var step: (() -> String)?
    var opens: ((JSONValue) -> Bool)?
    @Environment(AppNavigation.self) private var navigation
    @Environment(CompanionModel.self) private var model
    @State private var error: String?
    @State private var liveFocus = SDUILiveFocus()
    @State private var sends = SDUISends()

    var body: some View {
        let shown = tree ?? ui.view(slot)?.tree
        Group {
            if list, let shown, let items = shown.phoneItems() {
                PhoneHomeList(node: shown, items: items, context: context, connection: connection)
            } else if list, let shown, shown.type == "list" {
                SDUINodeView(node: shown, context: context)
            } else if list {
                SidebarList(node: shown ?? SDUINode(type: "stack"), context: context, connection: connection)
                    .overlay {
                        if shown == nil, ui.failure == nil { ProgressView() }
                    }
            } else if let shown {
                SDUINodeView(node: shown, context: context)
            } else {
                ProgressView()
            }
        }
        .environment(\.imageStore, connection.supports(AgentsStore.imageCommand) ? model.agents(computer: connection.computer.id, workspace: ui.workspace, settled: false) : nil)
        .transcriptViewers(key: "\(connection.computer.id)/\(ui.workspace)", enabled: viewers, store: connection.supports(AgentsStore.imageCommand) ? model.agents(computer: connection.computer.id, workspace: ui.workspace, settled: false) : nil)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .environment(liveFocus)
        .environment(sends)
        .alert("Couldn't Do That", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
            Button("OK") { error = nil }
        } message: {
            Text(error ?? "")
        }
    }

    private var context: SDUIContext {
        SDUIContext(slot: slot, send: { nodeId, action, value in
            guard allows?(nodeId) != false else { return }
            let asked = step?()
            sends.start(nodeId)
            do {
                let result = try await ui.send(slot: slot, nodeId: nodeId, action: action, value: value)
                sends.end(nodeId)
                if let place = result["open"], place.objectValue != nil, opens?(place) == true { return }
                if let request = result["open"]?["decide"]?["request"]?.stringValue, ui.offersDecide {
                    ui.decide(true, request: request)
                    navigation.openDecide()
                    return
                }
                if let doc = result["open"]?["doc"]?.stringValue { return navigation.openLink(doc, anchor: nil, from: navigation.origin()) }
                if let asked { connection.acted(on: asked) }
                switch SlotOpen(result) {
                case .page(let page, true) where replace != nil:
                    replace?(page)
                case .page(let page, _):
                    open(page)
                case let next?:
                    guard let destination = next.destination else { return }
                    let key = WorkspaceKey(computer: connection.computer.id, workspace: result["open"]?["workspace"]?.stringValue ?? ui.workspace)
                    if case .session(let session, let entry?) = next {
                        model.agents(computer: key.computer, workspace: key.workspace, settled: false)?.shownEntry[session] = entry
                    }
                    if case .compose(let session) = next {
                        model.agents(computer: key.computer, workspace: key.workspace, settled: false)?.askFocus = session
                    }
                    navigation.follow(destination, in: key)
                case nil:
                    break
                }
            } catch {
                if let step {
                    try? await Task.sleep(for: DecisionGuard.hold)
                    guard step() == asked else { return }
                }
                sends.end(nodeId, failed: RemoteError.sendFailure(error))
                if (tree ?? ui.view(slot)?.tree)?.newest.bool("page") != true { self.error = (error as? RemoteError)?.message ?? error.localizedDescription }
            }
        }, open: open, openLink: linkOpener)
    }

    private var linkOpener: ((String) -> Void)? {
        guard connection.supports(DocsCommand.read) || connection.supports(WikiCommand.locate) else { return nil }
        return { [navigation] link in
            let (path, anchor) = DocsStore.split(link)
            navigation.openLink(path, anchor: anchor, from: navigation.origin())
        }
    }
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
