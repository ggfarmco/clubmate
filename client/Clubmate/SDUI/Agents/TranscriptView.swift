import AppKit
import SwiftUI

import ClubmateKit
import ClubmateClient

struct ChatScreen {
    let client: ClientWorkspace
    let model: ScreenModel
    /// False: the paths on the page name files of another computer.
    let isLocal: Bool

    @MainActor func key(_ id: String) -> String {
        let ref = model.ref
        return [ref.workspace.computer, ref.workspace.workspace, ref.route, id]
            .map { "\($0.utf8.count):" + $0 }.joined()
    }
}

extension EnvironmentValues {
    @Entry var chatScreen: ChatScreen?
}

struct TranscriptNodeView: View {
    let node: SDUINode

    @Environment(\.chatScreen) private var screen

    var body: some View {
        let quiet = !FullLog.shared.shows(ComposerDrafts.session(of: node.id ?? ""))
        TranscriptPane(node: quiet ? QuietChat.of(node, live: screen.map { $0.model.status == .live } ?? true) : node, whole: node, quiet: quiet)
    }
}

private struct TranscriptPane: View {
    /// What the chat draws.
    let node: SDUINode
    /// The same with each row of the log.
    let whole: SDUINode
    let quiet: Bool

    @Environment(\.chatScreen) private var screen
    @Environment(\.theme) private var theme
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.composerDrafts) private var drafts
    @Environment(\.composerFocusSlot) private var focusSlot
    @Environment(\.focusRouter) private var router
    @Environment(\.agentsFocus) private var agentsFocus
    @Environment(\.transcriptHost) private var paneHost
    @FocusState private var focused: Bool
    @State private var inside = false
    @State private var cursor: String?
    @State private var revealOwner = TranscriptRevealOwner()
    @State private var shared = TranscriptRowShared()
    @State private var ownHost = TranscriptHost()
    @State private var ownStore: TranscriptLayout

    init(node: SDUINode, whole: SDUINode, quiet: Bool) {
        self.node = node
        self.whole = whole
        self.quiet = quiet
        _ownStore = State(initialValue: TranscriptLayout(id: node.id ?? ""))
    }
    @Environment(\.paneFocus) private var panes

    private var column: AgentsColumn? { agentsFocus == nil ? nil : AgentsColumn(slot: focusSlot) }
    private var reading: Bool { column != nil && (focused || inside) }
    private var host: TranscriptHost { paneHost ?? ownHost }

    private var store: TranscriptLayout {
        if let screen, let id = node.id {
            ownStore.restorePosition(key: "chat.position." + screen.key(id), defaults: TestMode.defaults)
        }
        return ownStore
    }

    private var list: TranscriptListView? {
        host.made && host.list.shows(store) ? host.list : nil
    }

    private var ownsFocus: Bool {
        guard let focused = drafts?.focused, let id = node.id else { return true }
        return ComposerDrafts.session(of: focused) == ComposerDrafts.session(of: id)
    }

    private var asideQuote: AsideQuote? {
        guard let action = node.string("asideAction") else { return nil }
        return AsideQuote(action: action, dispatch: dispatch)
    }

    private var personQuote: SDUINode? {
        node.askPerson == nil ? nil : SDUINode(type: node.type, id: node.id)
    }

    private var foldCombos: [KeyCombo] {
        guard node.string("foldShortcut") != nil else { return [] }
        return ShortcutOverrides.shared.combos(node.string("foldShortcut"), slot: dispatch.slot)
    }

    private var session: String { ComposerDrafts.session(of: node.id ?? "") }

    private var logCombos: [KeyCombo] {
        guard whole.children.contains(where: { $0.type == "message" }) else { return [] }
        return ShortcutOverrides.shared.combos(FullLog.key, slot: dispatch.slot)
    }

    private var docked: SDUINode? {
        guard let agentsFocus, let column else { return nil }
        return TranscriptBlocks.docked(in: agentsFocus.store.slot(focusSlot ?? column.slot)?.tree)
    }

    private var reachedFromPrompt: String? {
        guard let column, let panes, case .composer = panes.pane, AgentsColumn(slot: panes.slot) == column else { return nil }
        let blocks = blocks
        return blocks.contains { $0.id == cursor } ? cursor : TranscriptCursor.landing(blocks)
    }

    private var blocks: [TranscriptBlock] {
        TranscriptBlocks.blocks(node, folds: TranscriptFolding.folds, docked: docked)
    }

    private var echoes: [TranscriptItem] {
        let echoes = drafts?.echoes.echoes(session: ComposerDrafts.session(of: node.id ?? "")) ?? []
        guard !echoes.isEmpty else { return [] }
        return SDUINode(type: "transcript", children: echoes.map { SDUINode(type: "message", id: $0.id, props: ["role": .string("user"), "text": .string($0.text), "sending": .bool(true)]) }).transcriptItems()
    }

    var body: some View {
        let store = store
        let asideQuote = asideQuote
        let reached = reachedFromPrompt
        VStack(spacing: 0) {
            TranscriptList(host: host, store: store, shared: shared, echoes: echoes, center: node.bool("center") == true, top: node.bool("top") == true)
                .equatable()
                .overlay {
                    if !store.ready {
                        LoadingGate(key: store.id, ready: false, probe: (node.id ?? "transcript") + ".loading") { EmptyView() }
                    }
                }
            if shared.away == store.id || node.bool("hasAfter") == true {
                ToTheLatest { latest() }
            }
        }
            .onChange(of: TranscriptInput(node: node, theme: TranscriptRowPreparer(theme: theme).key, tools: ToolExpansion.shared.state), initial: true) {
                submit()
            }
            .task(id: TranscriptJump.shared.target) { await findMaterial() }
            .onChange(of: store.applied) {
                applied()
            }
            .onChange(of: ToolExpansion.shared.opened) { _, opened in
                guard let opened, let last = store.rows.last, last.item.contains(opened) else { return }
                list?.bottom()
            }
            .onChange(of: asideQuote, initial: true) { shared.asideQuote = asideQuote }
            .onChange(of: personQuote, initial: true) { _, quote in shared.personQuote = quote }
            .onChange(of: reached, initial: true) { shared.offerFromPrompt = reached }
            .onAppear {
                bind()
                if store.ready { scrollToAnchor() }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .clipped()
            .keyMonitor(active: asideQuote != nil) { event in
                guard let asideQuote, AsideKey.matches(event) else { return false }
                if let prose = NSApp.keyWindow?.firstResponder as? ProseTextView, prose.askAside == nil { return false }
                guard ownsFocus else { return false }
                if let prose = NSApp.keyWindow?.firstResponder as? ProseTextView, let ask = prose.askAside, let quote = prose.selectedQuote {
                    ask(quote)
                    return true
                }
                if reading, let cursor, let block = node.transcriptChild(cursor), block.type == "message", block.messageRole == .agent, let text = block.string("text") {
                    asideQuote.ask(block, text)
                    return true
                }
                guard let last = node.lastAgentMessage, let text = last.string("text") else { return false }
                asideQuote.ask(last, text)
                return true
            }
            .keyMonitor(active: !foldCombos.isEmpty) { event in
                guard foldCombos.contains(where: { $0.fires(on: event) }) else { return false }
                dispatch(node, .named(node.string("foldAction") ?? "collapse", .null))
                return true
            }
            .keyMonitor(active: !logCombos.isEmpty) { event in
                guard logCombos.contains(where: { $0.fires(on: event) }), ownsFocus else { return false }
                FullLog.shared.toggle(session)
                return true
            }
            .focusable(column != nil)
            .focusEffectDisabled()
            .focused($focused)
            .overlay(alignment: .leading) {
                if reading { theme.accent.frame(width: 2).allowsHitTesting(false) }
            }
            .background {
                if column != nil { ResponderInside { inside = $0 } }
            }
            .reportsFocus(.transcript, reading, slot: focusSlot)
            .keyMonitor(active: reading, fallback: true, handle: read)
            .keyMonitor(active: reading, handle: copy)
            .onFocusPending(router, initial: true) {
                guard let column, router?.take((focusSlot ?? column.slot) + AgentsKeys.transcriptSuffix) == true else { return }
                focused = true
            }
            .onChange(of: reading, initial: true) { _, reading in
                if reading, cursor == nil || !blocks.contains(where: { $0.id == cursor }) { cursor = TranscriptCursor.landing(blocks) }
                if !reading { panes?.whichKey = nil }
                showBar()
            }
            .onChange(of: cursor) { showBar() }
            .onDisappear {
                if TranscriptBar.shared.block == cursor { TranscriptBar.shared.block = nil }
            }
    }

    private func latest() {
        if let screen, node.bool("hasAfter") == true {
            store.position = TranscriptPosition()
            screen.client.latest(screen.model.ref)
        }
        list?.bottom()
    }

    private func more(_ older: Bool) {
        guard let screen, let id = node.id, node.bool(older ? "hasBefore" : "hasAfter") == true else { return }
        let ref = screen.model.ref
        let list = { screen.model.tree?.node(id) }
        let held = QuietChat.count(list())
        Task {
            // A page of the log can hold no row of the talk.
            while true {
                let edge = (older ? list()?.children.first : list()?.children.last)?.id
                await screen.client.more(ref, list: id, older ? .older : .newer)
                guard quiet, let now = list(), QuietChat.count(now) == held, now.bool(older ? "hasBefore" : "hasAfter") == true,
                      (older ? now.children.first : now.children.last)?.id != edge else { return }
            }
        }
    }

    private func bind() {
        if let screen, let id = node.id {
            shared.readingRow = { [weak model = screen.model] row in
                model?.readingRows[id] = row
            }
            shared.readingRow(store.position?.row)
        }
        shared.edge = { older in more(older) }
        shared.pick = { id in pick(id) }
        shared.follows = { old in follow(from: old) }
        shared.reveal = TranscriptReveal(owner: revealOwner) { [host, store] id in
            guard host.made, host.list.shows(store), !host.list.reveal(id, .center), hides(id) else { return }
            TranscriptJump.shared.expect(session, row: id)
        }
    }

    private func submit() {
        bind()
        store.submit(node, width: host.made ? host.list.rowWidth : 0, tools: ToolExpansion.shared.state, preparer: TranscriptRowPreparer(theme: theme))
    }

    private func applied() {
        ToolExpansion.shared.prune(whole)
        MessageExpansion.shared.prune(whole)
        scrollToAnchor()
        if quiet, list?.short == true { more(true) }
    }

    private func hides(_ id: String) -> Bool {
        quiet && whole.transcriptChild(id).map(QuietChat.holds) == true
    }

    private func showBar() {
        if reading {
            TranscriptBar.shared.block = cursor
        } else if TranscriptBar.shared.block == cursor {
            TranscriptBar.shared.block = nil
        }
    }

    private func pick(_ id: String) {
        guard column != nil, blocks.contains(where: { $0.id == id }) else { return }
        cursor = id
        if !reading { focused = true }
    }

    private func follow(from old: SDUINode?) -> Bool {
        let same = QuietChat.same(old, node)
        guard reading || !same else { return true }
        let folds = TranscriptFolding.folds
        let docked = docked
        let before = TranscriptBlocks.blocks(SDUINode(type: node.type, id: node.id, children: old?.children ?? []), folds: folds, docked: docked)
        let after = TranscriptBlocks.blocks(node, folds: folds, docked: docked)
        guard same else {
            cursor = TranscriptCursor.settle(cursor, from: before, to: after, after: true)
            return true
        }
        let follow = TranscriptCursor.follow(cursor, from: before, to: after, next: quiet)
        cursor = follow.cursor
        if follow.newer > 0 { panes?.flash(TranscriptNote.newer(follow.newer)) }
        return follow.follows
    }

    private func copy(_ event: NSEvent) -> Bool {
        guard CopyKey.matches(event), let cursor else { return false }
        if CopyKey.hasSelection(event.window?.firstResponder) { return false }
        guard let markdown = TranscriptBlocks.markdown(cursor, in: node, docked: docked) else { return false }
        Clipboard.copy(markdown)
        panes?.flash(CopyKey.note, for: .seconds(2))
        return true
    }

    private func step(_ step: TranscriptStep, column: AgentsColumn) {
        let blocks = blocks
        guard let command = TranscriptCursor.resolve(step, cursor: cursor, in: blocks) else { return }
        switch command {
        case .cursor(let id):
            reveal(id)
        case .expand(let id):
            if let block = blocks.first(where: { $0.id == id }) { TranscriptFolding.set(block, expanded: true, in: node) }
        case .collapse(let id, let to):
            if let block = blocks.first(where: { $0.id == id }) { TranscriptFolding.set(block, expanded: false, in: node) }
            reveal(to)
        case .press(let id):
            if id == docked?.id {
                router?.request((focusSlot ?? column.slot) + AgentsKeys.cardSuffix)
            } else if let button = node.transcriptChild(id), button.type == "button" {
                dispatch(button, .click)
            } else if let card = node.transcriptChild(id), card.type == "toolOffer", let agentsFocus {
                ToolOffer.take(card, store: agentsFocus.store, panes: panes)
            }
        case .top(let id, let earlier):
            more(true)
            if let earlier, let button = node.transcriptChild(earlier) { dispatch(button, .click) }
            cursor = id
            list?.reveal(id, .top)
        case .bottom(let id):
            cursor = id
            latest()
        }
    }

    private func reveal(_ id: String) {
        cursor = id
        if id == blocks.first?.id { more(true) }
        if id == blocks.last?.id { more(false) }
        guard id != docked?.id else { return }
        list?.reveal(id, .nearest)
    }

    private func chord(_ chord: TranscriptChord?, column: AgentsColumn, focus: AgentsFocus) {
        switch chord {
        case .first: step(.first, column: column)
        case .file: openFile()
        case .go(let go): focus.go(go, from: column)
        case nil: break
        }
    }

    private func openFile() {
        guard let cursor, let block = node.transcriptChild(cursor), let action = TranscriptBlocks.file(block) else {
            panes?.flash(TranscriptNote.noFile, for: .seconds(2))
            return
        }
        dispatch(block, .named(action.action, action.value))
    }

    private func read(_ event: NSEvent) -> Bool {
        if (event.window?.firstResponder as? NSTextView)?.isEditable == true { return false }
        let flags = event.modifierFlags
        guard let column, let agentsFocus else { return false }
        if panes?.whichKey != nil {
            panes?.whichKey = nil
            guard flags.intersection([.command, .control, .option]).isEmpty else { return false }
            chord(TranscriptChord.resolve(event.keyCode, shift: flags.contains(.shift)), column: column, focus: agentsFocus)
            return true
        }
        guard let key = TranscriptKey.resolve(keyCode: event.keyCode, characters: event.charactersIgnoringModifiers, command: flags.contains(.command), control: flags.contains(.control), option: flags.contains(.option), shift: flags.contains(.shift)) else { return false }
        switch key {
        case .type: agentsFocus.apply(.focus(.composer(column)))
        case .page(let delta):
            list?.page(delta)
        case .step(let move):
            step(move, column: column)
        case .leader:
            panes?.whichKey = TranscriptChord.whichKey(open: cursor.flatMap(node.transcriptChild).flatMap(TranscriptBlocks.file)?.label)
        case .help:
            panes?.keysShown.toggle()
        case .queue:
            return agentsFocus.toQueue(column)
        }
        return true
    }

    private var material: String? {
        guard let target = TranscriptJump.shared.target,
              target.session == ComposerDrafts.session(of: node.id ?? "") else { return nil }
        return target.row
    }

    private func findMaterial() async {
        guard let row = material, let screen, let id = node.id else { return }
        // The client can have dropped newer rows after a long scroll up.
        for older in [false, true] {
            while !Task.isCancelled, material == row, let tree = screen.model.tree?.node(id) {
                if tree.node(row) != nil { return scrollToAnchor() }
                guard tree.bool(older ? "hasBefore" : "hasAfter") == true,
                      let edge = (older ? tree.children.first : tree.children.last)?.id else { break }
                await screen.client.more(screen.model.ref, list: id, older ? .older : .newer)
                let children = screen.model.tree?.node(id)?.children
                if (older ? children?.first : children?.last)?.id == edge { break }
            }
        }
        if !Task.isCancelled, material == row { TranscriptJump.shared.forget() }
    }

    private func scrollToAnchor() {
        let store = store
        if let material, hides(material) { return FullLog.shared.set(session, true) }
        guard let anchor = TranscriptAnchor(node, material: material) else {
            store.anchorSeen = nil
            return
        }
        let key = "\(anchor.id)#\(anchor.rev)"
        guard store.anchorSeen != key, let list else { return }
        guard material != nil || node.bool("anchorPinned") != true || list.following else {
            store.anchorSeen = key
            return
        }
        if let group = node.foldedGroup(holding: anchor.id, tools: ToolExpansion.shared.state) {
            ToolExpansion.shared.toggle(group: group)
            return
        }
        guard list.reveal(anchor.id, .top) else { return }
        store.anchorSeen = material == nil ? key : nil
        if TranscriptJump.shared.land(in: ComposerDrafts.session(of: node.id ?? ""), on: list.row(of: anchor.id)) { shared.away = store.id }
    }
}

@MainActor @Observable
final class TranscriptJump {
    static let shared = TranscriptJump()
    static let shown = Duration.milliseconds(1500)

    private(set) var lit: String?
    struct Target: Equatable {
        let session: String
        let row: String
    }
    private(set) var target: Target?
    @ObservationIgnored private var fade: Task<Void, Never>?

    func expect(_ session: String, row: String) {
        target = Target(session: session, row: row)
    }

    func forget() {
        target = nil
    }

    func land(in session: String, on row: String?) -> Bool {
        guard let row, target?.session == session else { return false }
        target = nil
        lit = row
        fade?.cancel()
        fade = Task {
            try? await Task.sleep(for: Self.shown)
            guard !Task.isCancelled else { return }
            Motion.disclose { self.lit = nil }
        }
        return true
    }
}

private struct ToTheLatest: View {
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            HStack(spacing: theme.spacing.s) {
                Image(systemName: "arrow.down")
                Text("To the latest")
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.foreground)
            .padding(.horizontal, theme.gutter)
            .frame(height: theme.control)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering ? theme.hover : theme.surface1))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.m).stroke(theme.borderStrong, lineWidth: 1))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .testNode("transcript.latest", role: "button", label: "To the latest")
        .padding(.vertical, theme.spacing.m)
        .frame(maxWidth: .infinity)
    }
}

private struct TranscriptInput: Equatable {
    let node: SDUINode
    let theme: String
    let tools: ToolExpansionState
}

final class TranscriptRevealOwner {}

struct TranscriptReveal: Equatable {
    let owner: TranscriptRevealOwner
    let show: @MainActor (String) -> Void

    nonisolated static func == (lhs: TranscriptReveal, rhs: TranscriptReveal) -> Bool {
        lhs.owner === rhs.owner
    }
}

extension EnvironmentValues {
    @Entry var transcriptReveal: TranscriptReveal?
}

struct TranscriptItemView: View, Equatable {
    let item: TranscriptItem

    nonisolated static func == (lhs: TranscriptItemView, rhs: TranscriptItemView) -> Bool {
        lhs.item == rhs.item
    }

    var body: some View {
        let _ = TranscriptCounters.bodies += 1
        switch item {
        case let .node(child) where child.node.type == QuietChat.working:
            WorkingLine(node: child.node)
        case let .node(child):
            if child.node.flushRow {
                SDUINodeView(node: child.node).equatable().selectableText(child.node)
                    .environment(\.sduiGutter, false)
                    .environment(\.sduiFlush, true)
            } else {
                SDUINodeView(node: child.node).equatable().selectableText(child.node)
            }
        case let .action(child), let .member(child, _, _): ToolActionLine(id: child.id, node: child.node, expanded: ToolExpansion.shared.state.isExpanded(card: child.id)).equatable()
        case let .actions(_, cards, _): ToolActionsView(cards: cards)
        }
    }
}

extension SDUINode {
    var flushRow: Bool {
        switch type {
        case "shots": true
        case "stack": flushStack
        case "text": true
        case "button": bool("keyCap") == true && string("variant") == "ghost"
        default: false
        }
    }
}

extension TranscriptItem {
    func contains(_ id: String) -> Bool {
        if case let .actions(_, cards, _) = self, cards.contains(where: { $0.id == id }) { return true }
        return self.id == id
    }
}

private struct TranscriptAnchor: Equatable {
    let id: String
    let rev: Int

    init?(_ node: SDUINode, material: String?) {
        guard let id = material ?? node.string("anchor") else { return nil }
        self.id = id
        rev = node.props["anchorRev"]?.numberValue.flatMap { Int(exactly: $0) } ?? 0
    }
}

struct AsideQuote: Equatable {
    let action: String
    let dispatch: SDUIDispatch

    @MainActor
    func ask(_ message: SDUINode, _ quote: String) {
        dispatch(message, .named(action, .object(["quote": .string(quote)])))
    }
}

enum AsideKey {
    static let character = "\\"

    static func matches(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        return flags == .command && event.charactersIgnoringModifiers == character
    }
}

extension EnvironmentValues {
    @Entry var asideQuote: AsideQuote?
    /// The transcript that offers Ask a person, without its rows.
    @Entry var personQuote: SDUINode?
    @Entry var askAside: ((String?) -> Void)?
    @Entry var askPerson: ((String?) -> Void)?
    @Entry var proseClick: (() -> Void)?
}

enum CopyKey {
    static let note = "Copied as Markdown"

    static func matches(_ event: NSEvent) -> Bool {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        return flags == .command && event.charactersIgnoringModifiers?.lowercased() == "c"
    }

    /// A selection in a SwiftUI `Text` is in a private view, not an `NSTextView`: it enables Copy only while it has one.
    @MainActor static func hasSelection(_ responder: NSResponder?) -> Bool {
        if let text = responder as? NSTextView { return text.selectedRange().length > 0 }
        let copy = #selector(NSText.copy(_:))
        guard let responder, responder.responds(to: copy) else { return false }
        return (responder as AnyObject).validateMenuItem?(NSMenuItem(title: "", action: copy, keyEquivalent: "")) == true
    }
}

