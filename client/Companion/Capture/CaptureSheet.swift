import GameController
import SwiftUI

import CompanionKit

struct CaptureSheetItem: Identifiable, Hashable {
    let key: WorkspaceKey
    let kind: CaptureKind?

    var id: WorkspaceKey { key }
}

struct CaptureHost: ViewModifier {
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    func body(content: Content) -> some View {
        @Bindable var navigation = navigation
        content.sheet(item: $navigation.captureSheet) { item in
            if let connection = model.connection(item.key.computer) {
                CaptureSheet(context: PluginContext(model: model, connection: connection, navigation: navigation, workspace: item.key.workspace),
                             kind: item.kind ?? .session)
            }
        }
    }
}

private struct CaptureSheet: View {
    let context: PluginContext
    @State var kind: CaptureKind
    @Environment(\.verticalSizeClass) private var height
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                Picker("New", selection: $kind) {
                    ForEach(CaptureKind.allCases, id: \.self) { kind in
                        Text(kind.thing).tag(kind)
                    }
                }
                .pickerStyle(.segmented)
                .padding(.horizontal)
                .padding(.vertical, height == .compact ? 2 : nil)
                if kind == .card && context.connection.state != .online {
                    ContentUnavailableView("Connect to create a card", systemImage: "wifi.slash")
                        .navigationTitle(kind.title)
                        .navigationBarTitleDisplayMode(.inline)
                        .toolbar {
                            ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                        }
                } else {
                    ScreenDestination(context: context, route: kind.route, params: [:])
                        .id(kind.route)
                }
            }
        }
        .environment(\.screenSheet, true)
        .environment(\.captures, true)
    }
}

extension CaptureKind {
    var route: String {
        switch self {
        case .session: ScreenRoute.newSession
        case .task: ScreenRoute.backlogNew
        case .card: "factory.idea"
        }
    }

    /// The name of the form before its page is there.
    var title: String {
        switch self {
        case .session: "New Session"
        case .task: "New Task"
        case .card: "New card"
        }
    }
}

extension AppNavigation {
    func canCapture(_ model: CompanionModel) -> Bool {
        guard captureSheet == nil, connectionSheet == nil, reportSheet == nil, usageSheet == nil, !showingAddComputer else { return false }
        return captureKey(model) != nil
    }

    private func captureKey(_ model: CompanionModel) -> WorkspaceKey? {
        guard let computer, let connection = model.connection(computer), connection.canWrite, let workspace = workspace(for: connection),
              PluginContext(model: model, connection: connection, navigation: self).offers(AgentCommand.new) else { return nil }
        return WorkspaceKey(computer: computer, workspace: workspace.id)
    }

    @discardableResult
    func capture(_ model: CompanionModel, picking kind: CaptureKind? = nil) -> Bool {
        guard canCapture(model), let key = captureKey(model) else { return false }
        captureSheet = CaptureSheetItem(key: key, kind: kind)
        return true
    }

    func open(_ place: CaptureOpen) {
        switch place.kind {
        case .card:
            openFactoryPage(place.place ? "board:" + place.id : CardEntry.page(of: place.id))
        case .task:
            switchTab(.backlog)
            select(place.place ? nil : place.id, tab: .backlog)
        case .session:
            switchTab(.agents)
            select(place.place ? nil : place.id, tab: .agents)
        }
    }

    func openOptions(_ kind: CaptureKind) {
        if kind == .task {
            switchTab(.backlog)
            select(BacklogPluginInfo.newTask, tab: .backlog)
        } else {
            switchTab(.agents)
            select(AgentsPluginInfo.newSession, tab: .agents)
        }
    }
}
