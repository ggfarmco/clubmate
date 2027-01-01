import SwiftUI

import CompanionKit

struct AppCommands: Commands {
    let model: CompanionModel
    let navigation: AppNavigation

    var body: some Commands {
        CommandGroup(replacing: .newItem) {
            Button(state.createTitle) { navigation.create(model) }
                .keyboardShortcut("n", modifiers: .command)
                .disabled(!state.canCreate)
            Button("Capture") { navigation.capture(model) }
                .keyboardShortcut("n", modifiers: [.option, .command])
                .disabled(!state.canCapture)
        }
        CommandGroup(replacing: .sidebar) {
            Button(state.listShown ? "Hide List" : "Show List") { withAnimation(.easeInOut(duration: 0.3)) { navigation.toggleList() } }
                .keyboardShortcut("s", modifiers: [.control, .command])
                .disabled(!state.wide)
            Button(state.chatShown ? "Hide Chat" : "Show Chat") { withAnimation(.easeInOut(duration: 0.3)) { navigation.toggleChat() } }
                .keyboardShortcut("b", modifiers: .command)
                .disabled(!state.chatShown && !state.canChat)
            Button(state.readingView ? "Leave Reading View" : "Reading View") { withAnimation(.easeInOut(duration: 0.3)) { navigation.toggleReading() } }
                .keyboardShortcut("f", modifiers: [.control, .command])
                .disabled(!state.readingView && !state.canRead)
            Button(state.canEscape ? "Close" : "Step Out") { navigation.stepOut() }
                .keyboardShortcut(.cancelAction)
                .disabled(!state.canEscape && !state.listStop)
            Button(state.canEscape ? "Close (Alternate)" : "Step Out (Alternate)") { navigation.stepOut() }
                .keyboardShortcut("[", modifiers: .control)
                .disabled(!state.canEscape && !state.listStop)
        }
        CommandMenu("Go") {
            Button("Back") { navigation.back() }
                .keyboardShortcut("[", modifiers: .command)
                .disabled(!state.canGoBack)
            Divider()
            ForEach(Array(CompanionTab.keyed.enumerated()), id: \.element) { index, tab in
                Button(tab.title) {
                    guard navigation.shows(tab, model) else { return }
                    navigation.root = .section(tab)
                }
                    .keyboardShortcut(KeyEquivalent(Character(String(index + 1))), modifiers: .command)
                    .disabled(!state.shownTabs.contains(tab))
            }
            Divider()
            Button("Inbox") {
                guard navigation.computer != nil else { return }
                navigation.openInbox()
            }
                .keyboardShortcut("i", modifiers: [.command, .shift])
                .disabled(!state.hasComputer)
            Divider()
            if state.canDecide {
                Button("Answer What Needs You") { navigation.openDecide() }
                    .keyboardShortcut("j", modifiers: [.option, .command])
            }
            Button("Next Session") { jump { SessionJumps.step($0, from: navigation.selected(.agents), by: 1) } }
                .keyboardShortcut(.downArrow, modifiers: [.control, .command])
                .disabled(!state.hasComputer)
            Button("Previous Session") { jump { SessionJumps.step($0, from: navigation.selected(.agents), by: -1) } }
                .keyboardShortcut(.upArrow, modifiers: [.control, .command])
                .disabled(!state.hasComputer)
            Button("Next Session That Needs You") { navigation.jumpSession(.needs(1)) }
                .keyboardShortcut("j", modifiers: [.control, .command])
                .disabled(!state.hasComputer)
            Button("Previous Session That Needs You") { navigation.jumpSession(.needs(-1)) }
                .keyboardShortcut("j", modifiers: [.control, .shift, .command])
                .disabled(!state.hasComputer)
            Button("Last Session") { navigation.jumpSession(.last) }
                .keyboardShortcut(.tab, modifiers: .control)
                .disabled(!state.hasComputer)
            ForEach(1...SessionJumps.limit, id: \.self) { index in
                Button("Session \(index)") { navigation.jumpSession(.jump(index)) }
                    .keyboardShortcut(KeyEquivalent(Character(String(index))), modifiers: [.control, .command])
                    .disabled(!state.hasComputer)
            }
        }
    }

    private var state: MenuState {
        navigation.menu.state
    }

    private func jump(_ pick: ([String]) -> String?) {
        guard let key = navigation.workspaceKey, let id = pick(navigation.screens?.screens(key)?.sessionIDs ?? []) else { return }
        navigation.openSession(id)
    }
}

extension CompanionTab {
    static let keyed: [CompanionTab] = [.agents, .factory, .backlog, .wiki, .more]
}

extension AppNavigation {
    func shows(_ tab: CompanionTab, _ model: CompanionModel) -> Bool {
        tabs(model).contains(tab)
    }

    var createTitle: String {
        switch tab {
        case .agents, .factory: "New Session"
        case .backlog: "New Task"
        default: "New"
        }
    }

    func canCreate(_ model: CompanionModel) -> Bool {
        guard [.agents, .factory, .backlog].contains(tab), let computer, let connection = model.connection(computer) else { return false }
        let command = [.agents: AgentCommand.new, .factory: AgentCommand.new, .backlog: BacklogCommand.add][tab]
        return connection.canWrite && workspace(for: connection) != nil && command.map(PluginContext(model: model, connection: connection, navigation: self).offers) != false
    }

    func create(_ model: CompanionModel) {
        guard canCreate(model), let computer, let connection = model.connection(computer) else { return }
        let context = PluginContext(model: model, connection: connection, navigation: self)
        switch tab {
        case .agents, .factory:
            if tab != .agents { switchTab(.agents) }
            AgentsPlugin.openNew(context)
        default: BacklogPlugin.openNew(context)
        }
    }

    func canDecide(_ model: CompanionModel, in place: WorkspaceKey? = nil) -> Bool {
        guard let key = place ?? workspaceKey, let connection = model.connection(key.computer), connection.supportsUI else { return false }
        return connection.workspaceUI(key.workspace).sections.contains { $0.id == AgentsPluginInfo.id } == true
    }

    func stepOut() {
        let panes = menu.live.keys?.panes
        guard canEscape else {
            if let panes { return panes.escape() }
            if escapesDeck { closeInbox(listTab) }
            return
        }
        let fromList = menu.panes.listFocused && !readingView
        withAnimation(.easeInOut(duration: 0.3)) { escape() }
        if fromList { panes?.escape() }
    }

    func openInbox() {
        readingView = false
        if !inboxInColumn(listTab), !isTop(.inbox) { push(.inbox) }
    }

    var escapesDeck: Bool { inboxInColumn(listTab) && isTop(.inbox) }
}

struct KeyedAction {
    let label: String
    let run: () -> Void
}

struct PaneKeys {
    let facts: PaneFacts
    let escape: () -> Void
    let go: (PaneArrow) -> Void
}

@MainActor
@Observable
final class PaneFocus {
    var listFocused = false
}

struct SessionKeyActions: Equatable {
    let scope: String
    let enabled: Bool
    let answers: [Int: KeyedAction]
    let send: KeyedAction?
    var stop: KeyedAction?
    var panes: PaneKeys?
    var help: KeyedAction?
    var result: KeyedAction?

    static func == (lhs: SessionKeyActions, rhs: SessionKeyActions) -> Bool {
        lhs.scope == rhs.scope && lhs.enabled == rhs.enabled && lhs.send?.label == rhs.send?.label && lhs.answers.mapValues(\.label) == rhs.answers.mapValues(\.label)
            && lhs.stop?.label == rhs.stop?.label && lhs.panes?.facts == rhs.panes?.facts && (lhs.help == nil) == (rhs.help == nil) && lhs.result?.label == rhs.result?.label
    }

    func pane(_ arrow: PaneArrow) -> AgentsPane? {
        panes.flatMap { PaneLadder.arrow(arrow, $0.facts) }
    }
}

@MainActor
@Observable
final class SessionKeyBoard {
    private struct Entry {
        let id: UUID
        var keys: SessionKeyActions
        var page: StackEntry?
    }

    private var entries: [CompanionTab: [Entry]] = [:]

    func keys(for tab: CompanionTab, top: StackEntry?) -> SessionKeyActions? {
        entries[tab]?.last { $0.page == nil || $0.page == top }?.keys
    }

    func set(_ keys: SessionKeyActions, id: UUID, tab: CompanionTab, page: StackEntry?) {
        if let index = entries[tab]?.firstIndex(where: { $0.id == id }) {
            if entries[tab]?[index].keys != keys { entries[tab]?[index].keys = keys }
            if entries[tab]?[index].page != page { entries[tab]?[index].page = page }
            return
        }
        for other in entries.keys where other != tab { entries[other]?.removeAll { $0.id == id } }
        entries[tab, default: []].append(Entry(id: id, keys: keys, page: page))
    }

    func remove(_ id: UUID) {
        for tab in entries.keys where entries[tab]?.contains(where: { $0.id == id }) == true {
            entries[tab]?.removeAll { $0.id == id }
        }
    }
}

final class SessionKeyToken {
    let id = UUID()
    weak var board: SessionKeyBoard?

    deinit {
        let id = id
        let board = board
        Task { @MainActor in board?.remove(id) }
    }
}

struct SessionKeysRegistration: ViewModifier {
    private struct Registration: Equatable {
        let keys: SessionKeyActions
        let page: StackEntry?
    }

    let keys: SessionKeyActions
    @Environment(AppNavigation.self) private var navigation: AppNavigation?
    @Environment(\.ownerTab) private var ownerTab
    @Environment(\.stackEntry) private var page
    @State private var token = SessionKeyToken()

    func body(content: Content) -> some View {
        content.onChange(of: Registration(keys: keys, page: page), initial: true) { _, registration in
            guard let navigation else { return }
            token.board = navigation.menu.keys
            navigation.menu.keys.set(registration.keys, id: token.id, tab: ownerTab ?? navigation.tab, page: registration.page)
        }
    }
}

struct SessionCommands: Commands {
    let menu: MenuBoard

    var body: some Commands {
        CommandMenu("Session") {
            Button(keys?.send?.label ?? "Send") {
                guard let live = menu.live.keys, live.enabled else { return }
                live.send?.run()
            }
            .keyboardShortcut(.return, modifiers: .command)
            .disabled(keys?.enabled != true || keys?.send == nil)
            if let keys {
                ForEach(keys.answers.keys.sorted(), id: \.self) { digit in
                    if let action = keys.answers[digit] {
                        Button(action.label) {
                            guard let live = menu.live.keys, live.enabled else { return }
                            live.answers[digit]?.run()
                        }
                        .keyboardShortcut(KeyEquivalent(Character(String(digit))), modifiers: .option)
                        .disabled(!keys.enabled)
                    }
                }
            }
            Divider()
            Button("Stop") {
                guard let live = menu.live.keys, live.enabled else { return }
                live.stop?.run()
            }
            .keyboardShortcut(".", modifiers: .command)
            .disabled(keys?.enabled != true || keys?.stop == nil)
            Divider()
            paneButton("Go to List", .left, .leftArrow)
            paneButton("Go to Session", .right, .rightArrow)
            paneButton("Go to Transcript", .up, .upArrow)
            paneButton("Go to Composer", .down, .downArrow)
            ForEach(PaneLadder.controlKeys.sorted { $0.key > $1.key }, id: \.key) { key, arrow in
                paneButton(Self.alternate[arrow] ?? "", arrow, KeyEquivalent(Character(key)), modifiers: .control)
            }
            Divider()
            Button(keys?.result?.label ?? ResultPage.show) {
                menu.live.keys?.result?.run()
            }
            .keyboardShortcut("r", modifiers: [.option, .command])
            .disabled(keys?.result == nil)
            Button("Transcript Keys") {
                menu.live.keys?.help?.run()
            }
            .keyboardShortcut("/", modifiers: .command)
            .disabled(keys?.help == nil)
        }
    }

    private static let alternate: [PaneArrow: String] = [.left: "Go to List (Alternate)", .right: "Go to Session (Alternate)", .up: "Go to Transcript (Alternate)", .down: "Go to Composer (Alternate)"]

    private func paneButton(_ title: String, _ arrow: PaneArrow, _ key: KeyEquivalent, modifiers: EventModifiers = [.option, .command]) -> some View {
        Button(title) {
            menu.live.keys?.panes?.go(arrow)
        }
        .keyboardShortcut(key, modifiers: modifiers)
        .disabled(keys?.pane(arrow) == nil)
    }

    private var keys: SessionKeyActions? {
        menu.state.keys
    }
}
