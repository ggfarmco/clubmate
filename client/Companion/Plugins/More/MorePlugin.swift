import SwiftUI

import CompanionKit

struct MorePlugin: CompanionPluginUI {
    let id = MorePluginInfo.id
    let title = "More"
    let systemImage = "ellipsis.circle"
    let requiredCommands: [String] = []
    let tab: CompanionTab? = .more
    let needsUI = true

    @MainActor
    func makeRoot(context: PluginContext) -> AnyView {
        AnyView(MoreListView(context: context))
    }

    @MainActor
    func makeEmptyDetail(context: PluginContext) -> AnyView {
        if context.connection.state == .unauthorized {
            return AnyView(ConnectionUnavailableView(connection: context.connection))
        }
        return AnyView(ContentUnavailableView("No Section Selected", systemImage: "ellipsis.circle", description: Text("Pick a section to open it.")))
    }

    /// The right part while a list of More is at the left and nothing is picked.
    @MainActor
    static func emptyDetail(of list: Destination, context: PluginContext) -> AnyView {
        let route = list.place.route
        if route == ScreenRoute.factoryHome { return FactoryPlugin().makeEmptyDetail(context: context) }
        let word = ["cron.list": "Job", "triggers.list": "Trigger", "processes.list": "Group", ScreenRoute.graphs: "Graph", ScreenRoute.gates: "Gate"][route] ?? "Record"
        let section = route == ScreenRoute.audit ? ScreenRoute.auditSection : route == ScreenRoute.gates ? GateEntry.section : ScreenRoute.row(route)
        let icon = context.shownWorkspace.flatMap { context.connection.workspaceUI($0.id).sections.first { $0.id == section }?.icon } ?? PhoneSections.settings(section)?.icon
        return AnyView(ContentUnavailableView("No \(word) Selected", systemImage: icon ?? "ellipsis.circle", description: Text("Pick a \(word.lowercased()) to open it.")))
    }

    @MainActor
    func makeDestination(_ destination: Destination, context: PluginContext) -> AnyView? {
        switch destination {
        case .macDetails(let computer):
            return AnyView(MacDetailsView(computerID: computer))
        default:
            return nil
        }
    }

    @MainActor
    func badge(context: PluginContext) -> Int {
        0
    }
}

struct MoreListView: View {
    let context: PluginContext

    var body: some View {
        let workspace = context.navigation.workspace(for: context.connection)
        Group {
            if let workspace {
                MoreSectionsList(context: context, ui: context.connection.workspaceUI(workspace.id))
                    .id(workspace.id)
            } else if context.connection.state == .online {
                ContentUnavailableView("No Workspaces", systemImage: "folder", description: Text("Open a workspace in Clubmate on \(context.connection.computer.name)."))
            } else {
                ConnectionUnavailableView(connection: context.connection)
            }
        }
        .tabRootChrome(context, title: "More")
    }
}

private struct MoreSectionsList: View {
    let context: PluginContext
    @State private var ui: WorkspaceUI
    @State private var now = Date.now
    @Environment(ClientHost.self) private var host

    init(context: PluginContext, ui: WorkspaceUI) {
        self.context = context
        _ui = State(initialValue: ui)
    }

    var body: some View {
        let sections = PhoneSections.more(ui.sections, tabs: context.navigation.tabs(context.model), has: has)
        List(selection: context.navigation.listSelection(.more)) {
            QueueSection(now: now)
            OfflineRow(connection: context.connection)
            BeforeUpdateRow()
            Group {
                if has(ScreenRoute.people) {
                    let destination = Destination(route: ScreenRoute.people, params: [:])
                    let selected = context.navigation.layout != .compact && context.navigation.isTop(destination)
                    Section {
                        Button {
                            context.navigation.setPath([StackEntry(destination)], tab: .more)
                        } label: {
                            HStack(spacing: 12) {
                                RowIcon(systemImage: "person.2", tint: selected ? .accentColor : nil)
                                Text("People")
                                Spacer(minLength: 8)
                                RowChevron()
                            }
                            .frame(minHeight: 44)
                            .contentShape(.rect)
                        }
                        .foregroundStyle(Color.primary)
                        .columnRow(selected: selected)
                        .accessibilityIdentifier("more.people")
                    }
                }
                Section {
                    ForEach(sections) { section in
                        let selected = context.navigation.layout != .compact && context.navigation.selected(.more) == section.id
                        HStack(spacing: 12) {
                            RowIcon(systemImage: section.icon, tint: selected ? .accentColor : nil)
                            Text(section.title)
                                .wholeText()
                            Spacer(minLength: 8)
                            RowChevron()
                        }
                        .frame(minHeight: 44)
                        .tag(section.id)
                        .columnRow(selected: selected)
                    }
                }
            }
            .dimmed(context.connection)
            ThisMacSection(context: context)
        }
        .columnList()
        .task(id: host.outbox?.actions.map(\.id)) {
            now = .now
            try? await Task.sleep(for: .seconds(1.1))
            if !Task.isCancelled { now = .now }
        }
        .overlay {
            if ui.sections.isEmpty, let failure = ui.failure {
                ContentUnavailableView("Can't Load Sections", systemImage: "exclamationmark.triangle", description: Text(failure))
            } else if ui.sections.isEmpty, context.connection.isCut {
                // The Offline row over People and This Mac says it.
                EmptyView()
            } else if ui.sections.isEmpty {
                ProgressView()
            } else if sections.isEmpty, !has(ScreenRoute.people) {
                ContentUnavailableView("Nothing Else Here", systemImage: "ellipsis.circle", description: Text("Plugins with their own screens on the \(context.connection.computer.word) show here."))
            }
        }
    }

    /// The computer gives this person the route.
    private func has(_ route: String) -> Bool {
        guard let workspace = context.navigation.workspace(for: context.connection)?.id else { return false }
        return host.computers[context.connection.computer.id]?.has(route, in: workspace) == true
    }
}

private struct ThisMacSection: View {
    let context: PluginContext
    @Environment(ClientHost.self) private var host

    private var subtitle: Text {
        let computer = context.connection.computer.id
        let word = context.connection.link.presence
        let presence = Text(word.prefix(1).uppercased() + word.dropFirst())
        guard let line = context.model.limits(first: computer).line(now: .now) else { return presence }
        return presence + Text(" · usage ") + Text(line.text).foregroundStyle(line.level?.ink ?? .captionInk)
    }

    var body: some View {
        let computer = context.connection.computer.id
        let destination = Destination.macDetails(computer: computer)
        let selected = context.navigation.layout != .compact && context.navigation.isTop(destination)
        Section {
            Button {
                context.navigation.setPath([StackEntry(destination)], tab: .more)
            } label: {
                HStack(spacing: 12) {
                    RowIcon(systemImage: "desktopcomputer", tint: selected ? .accent : nil)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("This \(context.connection.computer.word)")
                        subtitle
                            .font(.subheadline)
                            .foregroundStyle(Color.captionInk)
                            .lineLimit(1)
                            .accessibilityIdentifier("more.thisMac.subtitle")
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    RowChevron()
                }
                .frame(minHeight: 44)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityIdentifier("more.thisMac")
            .columnRow(selected: selected)
        }
    }
}
