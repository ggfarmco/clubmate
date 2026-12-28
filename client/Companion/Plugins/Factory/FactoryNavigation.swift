import SwiftUI

import ClubmateClient
import CompanionKit

extension ScreenSeat {
    /// Resolve only targets identified by this copy. A gate needs the request
    /// chosen by Factory and must never fall back to the ordinary card.
    static func factoryMove(_ link: String, action: String, node: SDUINode?, ref: ScreenRef) -> Move? {
        guard !link.isEmpty, let node, node.string("action") == action else { return nil }
        switch (node.type, action) {
        case ("tabs", "view"):
            guard let board = ref.params["board"], !board.isEmpty,
                  node.items().contains(where: { $0.id == link && !$0.disabled }) else { return nil }
            let route: String
            switch link {
            case "board:" + board: route = "factory.board"
            case "team:" + board: route = "factory.team"
            case "howto:" + board: route = "factory.workflow"
            case "journal:" + board: route = "factory.journal"
            default: return nil
            }
            return .replace(Destination(route: route, params: ["board": board]))
        case ("board", "openCard"):
            guard let card = node.board()?.columns.lazy.flatMap(\.cards).first(where: { $0.id == link }),
                  let activity = card.activity, activity == "factory:page/" + CardEntry.page(of: link),
                  let destination = Destination.numbered(activity) else { return nil }
            return .push(destination)
        default: return nil
        }
    }
}

/// Keep reading positions while the entry is covered or the split view is rebuilt.
@MainActor
final class FactoryPages {
    private struct Key: Hashable {
        let stack: StackKey
        let entry: StackEntry
    }

    private var pages: [Key: FactoryPosition] = [:]

    func position(_ entry: StackEntry, in stack: StackKey) -> FactoryPosition {
        let key = Key(stack: stack, entry: entry)
        if let page = pages[key] { return page }
        let page = FactoryPosition()
        pages[key] = page
        return page
    }

    func trim(_ stacks: TabStacks) {
        pages = pages.filter { stacks.path(for: $0.key.stack).contains($0.key.entry) }
    }
}

@MainActor
@Observable
final class FactoryPosition {
    var opened: Set<String> = []
    @ObservationIgnored private var anchors: [String: String] = [:]

    func anchor(_ key: String) -> Binding<String?> {
        Binding(get: { self.anchors[key] }, set: { id in
            // SwiftUI reports nil while tearing down the previous layout.
            if let id { self.anchors[key] = id }
        })
    }
}

extension EnvironmentValues {
    @Entry var factoryPosition: FactoryPosition?
}

/// Layout can publish a different first row when the old view disappears.
/// Only a scroll by the reader changes the saved target.
struct FactoryScroll: ViewModifier {
    @Binding var saved: String?
    var edge: UnitPoint = .top
    var ready = true
    var focus: String?
    @State private var visible: String?
    @State private var moving = false

    func body(content: Content) -> some View {
        ScrollViewReader { reader in
            content
                .scrollPosition(id: $visible, anchor: edge)
                .onScrollPhaseChange { _, phase in
                    moving = [.tracking, .interacting, .decelerating].contains(phase)
                }
                .onChange(of: visible) { _, row in
                    if moving, let row { saved = row }
                }
                .onChange(of: focus) { _, target in
                    if let target { reader.scrollTo(target, anchor: edge) }
                }
                .task(id: ready) {
                    guard ready, let row = saved ?? focus else { return }
                    await Task.yield()
                    guard !Task.isCancelled, !moving else { return }
                    reader.scrollTo(row, anchor: edge)
                }
        }
    }
}

struct FactoryJournalScroll: ViewModifier {
    @Environment(\.factoryPosition) private var page
    @Environment(\.stackEntry) private var entry

    func body(content: Content) -> some View {
        if let page, entry?.destination.place.route == "factory.journal" {
            content
                .modifier(FactoryScroll(saved: page.anchor("journal")))
                .environment(\.journalTargets, true)
        } else {
            content
        }
    }
}

extension EnvironmentValues {
    @Entry var journalTargets = false
}
