import SwiftUI

import CompanionKit

struct PluginContext {
    let model: CompanionModel
    let connection: ComputerConnection
    let navigation: AppNavigation
    var workspace: String? = nil

    @MainActor var shownWorkspace: Workspace? {
        guard let workspace else { return navigation.workspace(for: connection) }
        return connection.workspaces.first { $0.id == workspace }
    }

    /// False when the computer said that this person may not run the command here. Before it answers, a button stays.
    @MainActor func offers(_ command: String) -> Bool {
        guard let workspace = shownWorkspace, connection.hello != nil else { return true }
        return connection.supports(command, in: workspace.id)
    }
}

protocol CompanionPluginUI: CompanionPlugin {
    var tab: CompanionTab? { get }
    @MainActor func makeRoot(context: PluginContext) -> AnyView
    @MainActor func makeDestination(_ destination: Destination, context: PluginContext) -> AnyView?
    @MainActor func makeEmptyDetail(context: PluginContext) -> AnyView
    @MainActor func badge(context: PluginContext) -> Int
    var needsUI: Bool { get }
}

extension CompanionPluginUI {
    var tab: CompanionTab? { nil }
    var needsUI: Bool { false }

    /// The first page of a tab is the list that the plugin draws.
    @MainActor func makeRoot(context: PluginContext) -> AnyView {
        guard let tab, let route = tab.route else { return AnyView(EmptyView()) }
        return AnyView(ScreenRoot(context: context, route: route).tabRootChrome(context, title: title))
    }
}

@MainActor
enum CompanionPlugins {
    static let all: [any CompanionPluginUI] = [AgentsPlugin(), FactoryPlugin(), BacklogPlugin(), WikiPlugin(), InboxPlugin(), MorePlugin()]
    static let registry = PluginRegistry(all)

    static func supported(by connection: ComputerConnection, in workspace: String) -> [any CompanionPluginUI] {
        guard connection.state != .unauthorized else { return [] }
        let ids = Set(registry.supported(by: connection, in: workspace).map(\.id))
        return all.filter { ids.contains($0.id) && (!$0.needsUI || connection.supportsUI) }
    }

    static func liveTabs(_ connection: ComputerConnection?, ui: WorkspaceUI?, known: [CompanionTab]? = nil) -> [CompanionTab]? {
        guard let connection, connection.state != .unauthorized, connection.hello != nil, !connection.supportsUI || ui?.sectionsLoaded == true else { return nil }
        let boards = ui.flatMap { connection.boardCount?($0.workspace) }
        return tabs(connection, in: ui?.workspace ?? "", sections: ui?.sections ?? [], boards: boards, known: known)
    }

    static func tabs(_ connection: ComputerConnection?, in workspace: String = "", sections: [SectionInfo], boards: Int? = nil, known: [CompanionTab]? = nil) -> [CompanionTab] {
        let supported = Set(connection.map { supported(by: $0, in: workspace) }?.compactMap(\.tab) ?? [])
        let tabs = CompanionTab.shown(sections: sections, boards: boards, known: known).filter(supported.contains)
        return tabs.isEmpty ? [.agents] : tabs
    }

    static func plugin(_ id: String) -> (any CompanionPluginUI)? {
        all.first { $0.id == id }
    }

    static func plugin(for tab: CompanionTab) -> (any CompanionPluginUI)? {
        all.first { $0.tab == tab }
    }

    static func destination(_ destination: Destination, tab: CompanionTab, context: PluginContext) -> AnyView? {
        let order = all.filter { $0.tab == tab } + all.filter { $0.tab != tab }
        let place = destination.place
        if context.connection.sample, [ScreenRoute.session, "factory.board"].contains(place.route) {
            return AnyView(ScreenDestination(context: context, route: place.route, params: place.params))
        }
        let own = order.lazy.compactMap { $0.makeDestination(destination, context: context) }.first
        guard let page = own ?? (ScreenRoute.isOwn(place.route) ? nil : AnyView(ScreenDestination(context: context, route: place.route, params: place.params))) else { return nil }
        if tab == .more, destination.isColumnList { return AnyView(page.modifier(SectionBar(context: context))) }
        return destination.hasOwnMic ? page : AnyView(page.modifier(PageVoiceSlot(context: context)))
    }
}

struct ListHeader: View {
    let context: PluginContext

    var body: some View {
        if context.showsUsage {
            Section {
            } header: {
                UsageHeaderLine(computer: context.connection.computer.id)
                    .frame(maxWidth: .infinity, alignment: .trailing)
                    .textCase(nil)
                    .padding(.bottom, 8)
            }
            .listSectionSpacing(0)
        }
    }
}

struct CapsuleSlot: ToolbarContent {
    let context: PluginContext
    var compactLabel = false

    var body: some ToolbarContent {
        ToolbarItem(placement: .topBarLeading) {
            WorkspaceCapsule(context: context, compactLabel: compactLabel)
        }
        .sharedBackgroundVisibility(.hidden)
    }
}

struct DetailCapsule: ViewModifier {
    let tab: CompanionTab
    let context: PluginContext

    func body(content: Content) -> some View {
        let navigation = context.navigation
        content.toolbar {
            if !navigation.listShown(tab, shown: tab == navigation.listTab) {
                CapsuleSlot(context: context)
            }
        }
    }
}

struct InboxSlot: ToolbarContent {
    let context: PluginContext

    var body: some ToolbarContent {
        ToolbarItem(placement: .topBarTrailing) {
            InboxTray(context: context)
        }
        .visibilityPriority(.high)
    }
}

struct VoiceSlot: ToolbarContent {
    let context: PluginContext

    var body: some ToolbarContent {
        if context.navigation.assistantTarget(context.model) != nil {
            ToolbarItem(placement: .topBarTrailing) {
                VoiceBarButton()
            }
        }
    }
}

/// The bar of a list of More. With two columns the voice button is in the bar of the page at the right.
private struct SectionBar: ViewModifier {
    let context: PluginContext

    func body(content: Content) -> some View {
        content.toolbar {
            InboxSlot(context: context)
            if context.navigation.layout == .compact { VoiceSlot(context: context) }
        }
    }
}

struct PageVoiceKey: PreferenceKey {
    static let defaultValue = false

    static func reduce(value: inout Bool, nextValue: () -> Bool) {
        value = value || nextValue()
    }
}

struct PageVoiceItem: ToolbarContent {
    @Environment(AppNavigation.self) private var navigation: AppNavigation?
    @Environment(CompanionModel.self) private var model: CompanionModel?

    var body: some ToolbarContent {
        if let navigation, let model, navigation.assistantTarget(model) != nil {
            ToolbarItem(placement: .topBarTrailing) {
                VoiceBarButton()
            }
        }
    }
}

private struct PageVoiceSlot: ViewModifier {
    let context: PluginContext
    @State private var owned = false

    func body(content: Content) -> some View {
        content
            .onPreferenceChange(PageVoiceKey.self) { owned = $0 }
            .toolbar {
                if !owned {
                    VoiceSlot(context: context)
                }
            }
    }
}

struct TabRootChrome<Create: ToolbarContent>: ViewModifier {
    let context: PluginContext
    let title: String
    let create: Create
    @Environment(\.dynamicTypeSize) private var textSize

    func body(content: Content) -> some View {
        let bar = content
            .scrollEdgeEffectStyle(.soft, for: [.top, .bottom])
            .navigationTitle(title)
            .toolbar {
                CapsuleSlot(context: context, compactLabel: context.navigation.layout == .compact && textSize.isAccessibilitySize)
                InboxSlot(context: context)
                if context.navigation.layout == .compact { VoiceSlot(context: context) }
                create.visibilityPriority(.high)
            }
        if context.navigation.layout == .compact {
            bar.toolbarTitleDisplayMode(.large)
        } else {
            bar.toolbarTitleDisplayMode(.inline).toolbar(removing: .title)
        }
    }
}

extension View {
    func tabRootChrome(_ context: PluginContext, title: String) -> some View {
        modifier(TabRootChrome(context: context, title: title, create: ToolbarItemGroup(placement: .topBarTrailing) {}))
    }

    func tabRootChrome<Create: ToolbarContent>(_ context: PluginContext, title: String, @ToolbarContentBuilder create: () -> Create) -> some View {
        modifier(TabRootChrome(context: context, title: title, create: create()))
    }
}

extension PluginContext {
    /// A Mac tells its limits to its owner only.
    @MainActor var showsUsage: Bool {
        connection.usage?.quotas.isEmpty == false
    }
}
