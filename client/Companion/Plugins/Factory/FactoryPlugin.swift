import SwiftUI

import CompanionKit

struct FactoryPlugin: CompanionPluginUI {
    static let newCard = "idea"

    let id = FactoryPluginInfo.id
    let title = "Factory"
    let systemImage = "square.grid.3x2"
    let requiredCommands: [String] = []
    let tab: CompanionTab? = .factory
    let needsUI = true

    @MainActor
    func makeEmptyDetail(context: PluginContext) -> AnyView {
        if context.connection.state == .unauthorized {
            return AnyView(ConnectionUnavailableView(connection: context.connection))
        }
        return AnyView(ContentUnavailableView("No Card Selected", systemImage: systemImage, description: Text("Pick a card or a board to open it.")))
    }

    @MainActor
    func makeDestination(_ destination: Destination, context: PluginContext) -> AnyView? {
        let place = destination.place
        if place.route == ScreenRoute.factoryPage, place.params["id"] == Self.newCard {
            return AnyView(ScreenDestination(context: context, route: "factory.idea", params: [:]))
        }
        return nil
    }

    @MainActor
    func badge(context: PluginContext) -> Int { 0 }
}

/// Each list has a different destination. Keep the source node when filtering across boards.
struct FactoryHome: View {
    let node: SDUINode
    let context: SDUIContext
    @State private var query = ""
    @Environment(AppNavigation.self) private var navigation
    @Environment(\.ownerTab) private var ownerTab
    @Environment(CompanionModel.self) private var model
    @Environment(\.embeds) private var embeds

    private var connection: ComputerConnection? { embeds.flatMap { model.connection($0.screens.ref.computer) } }

    private var selected: String? {
        guard navigation.layout != .compact else { return nil }
        let places = navigation.detail(ownerTab ?? .factory).map(\.destination.place)
        if let epics = FactoryEpics.row(over: places.map(\.route)) { return epics }
        let place = places.first
        switch place?.route {
        case ScreenRoute.needs: return "needs"
        case "factory.day": return "day"
        default: return place?.params["board"]
        }
    }

    private func rows(_ list: SDUINode) -> [SDUIItem] {
        list.items().filter { !$0.section && (query.isEmpty || SDUIListFilter.matches($0, query)) }
    }

    private var noMatch: Bool {
        !query.isEmpty && node.identifiedChildren.allSatisfy { $0.node.type != "list" || rows($0.node).isEmpty }
    }

    var body: some View {
        List {
            if let connection { OfflineRow(connection: connection) }
            Group {
                ForEach(node.identifiedChildren) { child in
                    let list = child.node
                    if list.type == "list" {
                        let rows = rows(list)
                        if !rows.isEmpty {
                            Section {
                                ForEach(rows, id: \.id) { item in
                                    Button { context.run { await $0.select(list, item.id) } } label: {
                                        HStack(spacing: 12) {
                                            RowIcon(systemImage: item.icon ?? "circle")
                                            VStack(alignment: .leading) {
                                                Text(item.label)
                                                if let caption = item.caption {
                                                    Text(caption).font(.footnote).foregroundStyle(Color.captionInk)
                                                }
                                            }
                                            Spacer(minLength: 0)
                                            if let detail = item.detail {
                                                Text(detail).font(.subheadline).foregroundStyle(Color.tone(item.tone) ?? Color.captionInk)
                                            }
                                            RowChevron()
                                        }
                                        .frame(minHeight: 44)
                                        .contentShape(.rect)
                                    }
                                    .buttonStyle(.plain)
                                    .disabled(item.disabled)
                                    .columnRow(selected: selected == item.id)
                                    .accessibilityIdentifier("factory.row." + item.id)
                                }
                            } header: {
                                if let header = list.items().first(where: \.section) { Text(header.label) }
                            }
                        }
                    } else if list.id != "new" {
                        SDUINodeView(node: list, context: context)
                    }
                }
            }
            .dimmed(connection)
        }
        .columnList()
        .overlay { if noMatch { ContentUnavailableView.search(text: query) } }
        .tabSearch(.factory, text: $query, prompt: node.children.compactMap { $0.listFilter()?.placeholder }.first ?? "Filter boards")
        .toolbar {
            if let add = node.children.first(where: { $0.id == "new" }) {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(add.string("label") ?? "New Card", systemImage: "plus") {
                        context.run { await $0.fire(add, .click) }
                    }
                    .disabled(add.bool("disabled") == true)
                    .accessibilityIdentifier("factory.new")
                }
            }
        }
    }
}
