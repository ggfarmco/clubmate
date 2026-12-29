import SwiftUI

import ClubmateClient
import ClubmateDocument
import CompanionKit

struct WikiPlugin: CompanionPluginUI {
    let id = WikiPluginInfo.id
    let title = "Wiki"
    let systemImage = "book"
    let requiredCommands: [String] = []
    let tab: CompanionTab? = .wiki
    let needsUI = true

    @MainActor
    func makeRoot(context: PluginContext) -> AnyView {
        AnyView(ScreenRoot(context: context, route: CompanionKit.ScreenRoute.wikiList)
            .tabRootChrome(context, title: "Wiki")
            .onAppear { DocumentWebView.prepare() })
    }

    @MainActor
    func makeEmptyDetail(context: PluginContext) -> AnyView {
        if context.connection.state == .unauthorized {
            return AnyView(ConnectionUnavailableView(connection: context.connection))
        }
        return AnyView(WikiHomeDetail(context: context))
    }

    @MainActor
    func makeDestination(_ destination: Destination, context: PluginContext) -> AnyView? { nil }

    @MainActor
    func badge(context: PluginContext) -> Int {
        0
    }
}

struct WikiHomeDetail: View {
    let context: PluginContext
    @Environment(ClientHost.self) private var host
    @State private var list: ScreenModel?

    private var screens: WorkspaceScreens? { context.navigation.workspaceKey.flatMap(host.screens) }

    var body: some View {
        Group {
            if let list, list.tree != nil, list.defaultParam?.isEmpty != false {
                ContentUnavailableView("No Wiki Pages Yet", systemImage: "book", description: Text("Agents write here as they work. Pages show in the tree."))
            } else if let screens, list?.status == .missing {
                ScreenMissing(title: "Wiki", screens: screens, connection: context.connection)
            } else {
                ProgressView()
            }
        }
        .onChange(of: context.navigation.workspaceKey, initial: true) { open() }
        .onChange(of: host.outbox != nil) { open() }
        .onChange(of: list?.defaultParam) { show() }
        .onChange(of: list?.status == .live) { show() }
        .onDisappear { close() }
    }

    private func open() {
        close()
        let navigation = context.navigation
        if let key = navigation.workspaceKey, let last = navigation.lastWiki.removeValue(forKey: key), !wasDeleted(last.destination.wikiPage) { return navigation.setPath([last], tab: .wiki) }
        guard let screens else { return }
        list = screens.client.open(ScreenRef(workspace: screens.ref, route: CompanionKit.ScreenRoute.wikiList))
        show()
    }

    private func show() {
        let navigation = context.navigation
        guard let list, let page = list.defaultParam, !page.isEmpty, navigation.path(.wiki).isEmpty, navigation.workspaceKey == screens?.key else { return }
        // The copy of the list on this device can still name the page that was deleted here.
        guard list.status == .live || !wasDeleted(page) else { return }
        navigation.setPath([StackEntry(.wiki(page))], tab: .wiki)
    }

    private func wasDeleted(_ page: String?) -> Bool {
        guard let page, let screens else { return false }
        return screens.deletedPages.contains(page)
    }

    private func close() {
        guard let list else { return }
        host.screens(WorkspaceKey(computer: list.ref.workspace.computer, workspace: list.ref.workspace.workspace))?.client.close(list.ref)
        self.list = nil
    }
}

struct WikiPageGone: View {
    var body: some View {
        ContentUnavailableView("Page Not Found", systemImage: "book", description: Text("It was deleted or moved."))
    }
}
