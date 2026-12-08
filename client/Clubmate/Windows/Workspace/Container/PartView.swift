import AppKit
import SwiftUI

import ClubmateKit

struct PartView: View {
    let store: WorkspaceUIStore
    let part: Part
    let count: Int
    let zoomed: Bool
    let keys: Bool
    let width: CGFloat
    let flash: (ContainerNote?) -> Void

    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private static let hoistWidth: CGFloat = 420

    private var keyed: Bool {
        keys && store.place == .part(part.id)
    }

    private var shape: RoundedRectangle {
        RoundedRectangle(cornerRadius: store.narrow ? 0 : theme.radius.xl, style: .continuous)
    }

    private var session: SessionBar? {
        guard width >= Self.hoistWidth, let activity = part.activity, ActivityID.kind(of: activity) == .session else { return nil }
        let slot = store.viewSlot(of: activity) ?? AgentsSection.mainSlot
        guard let view = store.slot(slot), let header = view.tree.leadingHeader, header.bool("compact") == true else { return nil }
        var props = header.props
        props["icon"] = nil
        return SessionBar(slot: slot, node: SDUINode(type: header.type, id: header.id, props: props, children: header.children), rev: view.rev)
    }

    var body: some View {
        let session = session
        return VStack(spacing: 0) {
            PartHeader(store: store, part: part, count: count, zoomed: zoomed, keyed: keyed, session: session, flash: flash)
            content(hoisted: session != nil)
                .frame(maxWidth: .infinity, minHeight: 0, maxHeight: .infinity, alignment: part.activity.map { ActivityID.kind(of: $0) == .session } == true ? .bottom : .top)
                .clipped()
        }
        .background(theme.background, ignoresSafeAreaEdges: [])
        .clipShape(shape)
        .overlay { ActivityDropTarget(store: store, part: part.id, flash: flash) }
        .overlay {
            if store.dropTarget == part.id, let text = store.dropText {
                ZStack {
                    theme.toneBg(theme.accent)
                    Text(text)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.foreground)
                        .padding(.horizontal, theme.spacing.l)
                        .padding(.vertical, theme.spacing.s)
                        .background(theme.background, in: RoundedRectangle(cornerRadius: theme.radius.l))
                        .overlay(RoundedRectangle(cornerRadius: theme.radius.l).strokeBorder(theme.toneBorder(theme.accent), lineWidth: 1))
                }
                .clipShape(shape)
                .allowsHitTesting(false)
                .testNode("part#\(part.id)/drop", role: "drop", label: text)
            }
        }
        .overlay {
            if let move = store.moveTarget, move.part == part.id {
                MovePreview(move: move, title: part.activity.map(store.title(of:)) ?? "Empty", part: part.id)
                    .clipShape(shape)
                    .allowsHitTesting(false)
            }
        }
        .overlay {
            let blinking = store.blinking == part.id
            let target = store.dropTarget == part.id || store.moveTarget?.part == part.id
            shape
                .strokeBorder(blinking ? theme.borderStrong : target ? theme.accent : keyed ? theme.toneBorder(theme.accent) : theme.border, lineWidth: blinking ? 3 : (keyed || target) ? 1.5 : 1)
                .allowsHitTesting(false)
                .animation(.easeInOut(duration: 0.25), value: blinking)
        }
        .overlay {
            if store.blinking == part.id {
                Color.clear.allowsHitTesting(false).testNode("part#\(part.id)/blink", role: "blink", label: "Already in this tab")
            }
        }
        .overlay {
            if store.movingPart == part.id {
                shape.strokeBorder(theme.borderStrong, style: StrokeStyle(lineWidth: 1.5, dash: [4, 3])).allowsHitTesting(false)
            }
        }
        .opacity(store.movingPart == part.id ? 0.45 : 1)
        .environment(\.guidePaneShown, keys && store.asideShown && GuideTour.isTour(store.slot(AgentsSection.asideSlot)?.tree))
        .testNode("part#\(part.id)", role: keyed ? "pane focused" : "pane", label: part.activity ?? "empty")
    }

    @ViewBuilder private func content(hoisted: Bool) -> some View {
        if let activity = part.activity {
            let slot = "part.\(part.id)/\(activity)"
            switch ActivityID.kind(of: activity) {
            case .nvim:
                NvimPart(store: store, root: ActivityID.nvimRoot(of: activity) ?? "", slot: slot, keyed: keyed)
            case .terminal:
                TerminalPane(store: store, id: ActivityID.terminalID(of: activity) ?? "", slot: slot)
            case .session:
                SessionPart(store: store, slot: store.viewSlot(of: activity) ?? AgentsSection.mainSlot, bound: keys && store.asideShown, width: width, hoisted: hoisted)
            case .page:
                PagePart(store: store, slot: store.viewSlot(of: activity) ?? "", chat: store.chatShown(for: activity) ? store.chatSlot(of: activity) : nil, width: width)
            }
        } else {
            EmptyPartList(store: store, part: part.id, slot: "part.\(part.id)", keyed: keyed)
        }
    }
}

private struct SessionBar {
    let slot: String
    let node: SDUINode
    let rev: Int64
}

private struct PartHeader: View {
    let store: WorkspaceUIStore
    let part: Part
    let count: Int
    let zoomed: Bool
    let keyed: Bool
    let session: SessionBar?
    let flash: (ContainerNote?) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.m) {
            if let session {
                GlyphTile(mark: TileMark.of(part.activity, in: store), state: state)
                SDUIView(node: session.node, slot: session.slot, workspaceID: store.workspaceID, rev: session.rev, drafts: store.drafts) { [store] event in
                    await store.send(event)
                }
                .environment(\.sduiHeaderPlace, .bar)
                .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
                .clipped()
            } else {
                ViewThatFits(in: .horizontal) {
                    left(worktree: true, word: true)
                    left(worktree: false, word: true)
                    left(worktree: false, word: false)
                }
                .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
            }
            buttons
        }
        .padding(.leading, theme.spacing.l)
        .padding(.trailing, theme.spacing.s)
        .frame(height: theme.header)
        .background(store.movingPart == part.id ? theme.pressed : .clear)
        .contentShape(Rectangle())
        .onTapGesture { [store, part] in store.change(ContainerRules.focus(store.container, part: part.id)) }
        .modifier(MovableHeader(store: store, part: part, flash: flash))
        .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
        .testNode("part#\(part.id)/header", role: "header", label: title)
    }

    private var title: String {
        guard let activity = part.activity else { return "Empty" }
        return ActivityID.kind(of: activity) == .nvim ? "nvim" : store.title(of: activity)
    }

    private var titledBelow: Bool {
        part.activity.map { ActivityID.kind(of: $0) == .session } ?? false
    }

    private var state: ActivityState? {
        part.activity.flatMap { store.activities[$0]?.state }
    }

    private var worktree: String? {
        guard let activity = part.activity, ActivityID.kind(of: activity) != .page, let root = store.root(of: activity) else { return nil }
        return store.worktreeName(root)
    }

    private func left(worktree shown: Bool, word: Bool) -> some View {
        HStack(spacing: theme.spacing.m) {
            GlyphTile(mark: TileMark.of(part.activity, in: store), state: state)
            if !titledBelow {
                Text(title)
                    .font(theme.uiSmall)
                    .foregroundStyle(keyed ? theme.foreground : theme.muted)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .help(title)
                    .layoutPriority(1)
            }
            if shown, let worktree {
                Label(worktree, systemImage: "arrow.triangle.branch")
                    .labelStyle(.titleAndIcon)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
                    .fixedSize()
                    .padding(.horizontal, theme.spacing.m)
                    .frame(height: 20)
                    .background(theme.hover, in: Capsule())
            }
            if let state, let tone = tone(state) {
                if word {
                    Text(Self.word(state))
                        .font(theme.uiSmall)
                        .foregroundStyle(tone)
                        .lineLimit(1)
                        .fixedSize()
                } else {
                    Circle().fill(tone).frame(width: 6, height: 6)
                }
            }
        }
        .fixedSize(horizontal: shown || word, vertical: false)
    }

    private func tone(_ state: ActivityState) -> Color? {
        switch state {
        case .needsYou: theme.warningInk
        case .exited: theme.dangerInk
        default: nil
        }
    }

    private static func word(_ state: ActivityState) -> String {
        switch state {
        case .needsYou: "needs you"
        case .exited: "exited"
        default: ""
        }
    }

    private var buttons: some View {
        let full = count >= Container.partLimit
        return HStack(spacing: 0) {
            button("rectangle.split.2x1", "Split right", AppShortcuts.splitRight, id: "split-right", dim: full) { ContainerRules.split($0, .right) }
            button("rectangle.split.1x2", "Split down", AppShortcuts.splitDown, id: "split-down", dim: full) { ContainerRules.split($0, .down) }
            if !store.narrow {
                button(zoomed ? "arrow.down.right.and.arrow.up.left" : "arrow.up.left.and.arrow.down.right", zoomed ? "Zoom back" : "Zoom", AppShortcuts.zoom, id: "zoom", dim: count < 2, on: zoomed) { ContainerRules.zoom($0) }
            }
            button("xmark", "Close Part", AppShortcuts.close, id: "close", dim: false, more: PartEnd.title(of: part.activity, sessions: false).map { "\($0) \(ShortcutOverrides.shared.label(AppShortcuts.closeSession) ?? "⌥⌘⌫")" }) { [store] in ContainerRules.closePart($0, running: store.runs) }
        }
    }

    private func button(_ icon: String, _ label: String, _ shortcut: Shortcut, id: String, dim: Bool, on: Bool = false, more: String? = nil, rule: @escaping (Container) -> (Container, ContainerNote?)) -> some View {
        Button { [store, part] in
            let focused = ContainerRules.focus(store.container, part: part.id).0
            flash(store.change(rule(focused)))
        } label: {
            Image(systemName: icon)
                .font(.system(size: 11, weight: .regular))
                .foregroundStyle(dim ? theme.faint : on ? theme.foreground : theme.muted)
                .opacity(dim ? 0.8 : 1)
                .frame(width: 22, height: 24)
                .background(on ? theme.pressed : .clear, in: RoundedRectangle(cornerRadius: theme.radius.s))
                .contentShape(Rectangle())
        }
        .buttonStyle(PartButtonStyle())
        .help(id == "close" ? (["\(label) \(ShortcutOverrides.shared.label(shortcut) ?? shortcut.labels[0])"] + [more].compactMap { $0 }).joined(separator: " · ") : "\(label) (\(ShortcutOverrides.shared.label(shortcut) ?? shortcut.labels[0]))")
        .accessibilityLabel(label)
        .testNode("part#\(part.id)/\(id)", role: "button", label: dim ? "\(label) dim" : label)
    }
}

private struct MovableHeader: ViewModifier {
    let store: WorkspaceUIStore
    let part: Part
    let flash: (ContainerNote?) -> Void

    func body(content: Content) -> some View {
        if part.activity != nil {
            content
                .onDrag { [store, part] in PartDrag.begin(part.id, in: store) } preview: { PartGhost(store: store, activity: part.activity) }
                .contextMenu { PartMenu(store: store, part: part.id, flash: flash) }
        } else {
            content
        }
    }
}

private struct PartMenu: View {
    let store: WorkspaceUIStore
    let part: PartID
    let flash: (ContainerNote?) -> Void

    var body: some View {
        let container = store.container
        let tabs = container.tabs.indices.filter { $0 != container.front }
        let others = container.active.parts.filter { $0.id != part }
        entry("Move to New Tab", .newTab)
        if tabs.isEmpty {
            Button("Move to Tab — no other tab") {}.disabled(true)
        } else {
            Menu("Move to Tab") {
                ForEach(tabs, id: \.self) { index in
                    entry("\(index + 1) · \(tabTitle(container.tabs[index]))", .tab(index))
                }
            }
        }
        if container.padShown {
            entry("Move to This Tab", .tab(container.front))
        } else {
            entry("Move to Scratch Pad", .pad)
        }
        if others.isEmpty {
            Button("Swap with — no other part") {}.disabled(true)
        } else {
            Menu("Swap with") {
                ForEach(others) { other in
                    entry(other.activity.map(store.title(of:)) ?? "Empty", .swap(other.id))
                }
            }
        }
        Divider()
        Button("Close Part") { [store, part] in
            flash(store.change(ContainerRules.closePart(ContainerRules.focus(store.container, part: part).0, running: store.runs)))
        }
        .keyboardShortcut(AppShortcuts.close)
        if let title = PartEnd.title(of: container.active.root?.part(part)?.activity) {
            Button(title) { [store, part] in store.onEnd?(part) }
                .keyboardShortcut(AppShortcuts.closeSession)
        }
    }

    private func entry(_ title: String, _ target: PartMove) -> some View {
        let note = ContainerRules.movePart(store.container, part, to: target).1
        return Button(note.map { "\(title) — \(Self.reason($0))" } ?? title) { [store, part] in flash(store.move(part, to: target)) }
            .disabled(note != nil)
    }

    private static func reason(_ note: ContainerNote) -> String {
        switch note {
        case .tabLimit: "9 tabs"
        case .tabFull, .padFull, .partLimit: "has 4 parts"
        case .alreadyInThatTab, .alreadyOnPad, .alreadyInTab: "shows it"
        case .noWorktree, .nvimRuns, .terminalRuns: note.text
        }
    }

    private func tabTitle(_ tab: ClubmateKit.Tab) -> String {
        tab.layout.keysPart?.activity.map(store.title(of:)) ?? "Empty"
    }
}

private struct PartGhost: View {
    let store: WorkspaceUIStore
    let activity: String?

    @Environment(\.theme) private var theme

    var body: some View {
        let title = activity.map { ActivityID.kind(of: $0) == .nvim ? "nvim" : store.title(of: $0) } ?? "Empty"
        HStack(spacing: theme.spacing.m) {
            GlyphTile(mark: TileMark.of(activity, in: store), state: activity.flatMap { store.activities[$0]?.state })
            Text(title)
                .font(theme.uiSmall)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.tail)
                .frame(maxWidth: 220, alignment: .leading)
                .fixedSize()
        }
        .padding(.horizontal, theme.spacing.m)
        .frame(height: 26)
        .background(Capsule().fill(theme.surface3))
        .overlay(Capsule().strokeBorder(theme.borderStrong, lineWidth: 1))
    }
}

private struct MovePreview: View {
    let move: PartMove
    let title: String
    let part: PartID

    @Environment(\.theme) private var theme

    private var text: String {
        guard case .edge(_, let side) = move else { return "Drop to swap with \(title)" }
        switch side {
        case .left: return "Drop to put left of \(title)"
        case .right: return "Drop to put right of \(title)"
        case .up: return "Drop to put above \(title)"
        case .down: return "Drop to put below \(title)"
        }
    }

    private var alignment: Alignment {
        guard case .edge(_, let side) = move else { return .center }
        switch side {
        case .left: return .leading
        case .right: return .trailing
        case .up: return .top
        case .down: return .bottom
        }
    }

    var body: some View {
        GeometryReader { geo in
            let across = alignment == .leading || alignment == .trailing
            let size = alignment == .center ? geo.size : across ? CGSize(width: geo.size.width / 2, height: geo.size.height) : CGSize(width: geo.size.width, height: geo.size.height / 2)
            ZStack {
                theme.toneBg(theme.accent)
                Text(text)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .padding(.horizontal, theme.spacing.l)
                    .padding(.vertical, theme.spacing.s)
                    .background(theme.background, in: RoundedRectangle(cornerRadius: theme.radius.l))
                    .overlay(RoundedRectangle(cornerRadius: theme.radius.l).strokeBorder(theme.toneBorder(theme.accent), lineWidth: 1))
                    .padding(theme.spacing.l)
            }
            .frame(width: size.width, height: size.height)
            .frame(width: geo.size.width, height: geo.size.height, alignment: alignment)
        }
        .testNode("part#\(part)/move", role: "drop", label: text)
    }
}

private struct PartButtonStyle: ButtonStyle {
    @State private var hovering = false
    @Environment(\.theme) private var theme

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .background(hovering || configuration.isPressed ? theme.hover : .clear, in: RoundedRectangle(cornerRadius: theme.radius.s))
            .onHover { hovering = $0 }
    }
}

private struct SessionPart: View {
    let store: WorkspaceUIStore
    let slot: String
    let bound: Bool
    let width: CGFloat
    let hoisted: Bool

    @Environment(\.theme) private var theme
    @Environment(\.sduiClientAction) private var outer

    private static let minWidth: CGFloat = 320

    var body: some View {
        let full = bound && width < Self.minWidth * 2
        HStack(spacing: 0) {
            if !full {
                SlotPane(store: store, slot: slot)
                    .environment(\.sduiHeaderPlace, hoisted ? .hoisted : .inline)
                    .environment(\.composerFocusSlot, slot)
                    .background(PaneMarker(slot: slot))
                    .modifier(MainFocus(store: store, slot: slot))
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            if bound {
                BoundColumn(store: store, full: full, width: width, minWidth: Self.minWidth)
            }
        }
        .environment(\.sduiClientAction, ClientAction(key: "split/\(store.workspaceID)/\(outer?.key ?? "")") { [store, outer] action in
            guard action == SDUIClientAction.hideSplit else { return outer?(action) ?? false }
            store.hideAside()
            return true
        })
    }
}

private struct BoundColumn: View {
    let store: WorkspaceUIStore
    let full: Bool
    let width: CGFloat
    let minWidth: CGFloat

    @State private var dragWidth: CGFloat?
    @State private var dragStart: CGFloat?
    @Environment(\.theme) private var theme

    private var limit: CGFloat { max(minWidth, width - minWidth) }

    private var current: CGFloat {
        min(max(dragWidth ?? CGFloat(store.asideWidth ?? Double(width / 2)), minWidth), limit)
    }

    var body: some View {
        let slot = AgentsSection.asideSlot
        HStack(spacing: 0) {
            if !full {
                theme.border
                    .frame(width: 1)
                    .overlay {
                        Color.clear
                            .frame(width: 7)
                            .contentShape(Rectangle())
                            .gesture(resize)
                            .testNode(slot + "/resize", role: "divider")
                    }
                    .zIndex(1)
            }
            SlotPane(store: store, slot: slot)
                .environment(\.composerFocusSlot, slot)
                .background(PaneMarker(slot: slot))
                .focusedValue(\.focusedPane, slot)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .frame(width: full ? nil : current)
        .frame(maxWidth: full ? .infinity : nil, maxHeight: .infinity)
    }

    private var resize: some Gesture {
        DragGesture(minimumDistance: 1, coordinateSpace: .global)
            .onChanged { drag in
                let start = dragStart ?? current
                dragStart = start
                dragWidth = min(max(start - drag.translation.width, minWidth), limit)
            }
            .onEnded { [store] _ in
                if let dragWidth { store.asideWidth = Double(dragWidth) }
                dragStart = nil
                dragWidth = nil
            }
    }
}

private struct PagePart: View {
    let store: WorkspaceUIStore
    let slot: String
    let chat: String?
    let width: CGFloat

    @Environment(\.theme) private var theme
    @Environment(\.sduiClientAction) private var outer
    @Environment(\.focusRouter) private var router

    var body: some View {
        HStack(spacing: 0) {
            SlotPane(store: store, slot: slot)
                .background(PaneMarker(slot: slot))
                .modifier(MainFocus(store: store, slot: slot))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            if let chat {
                theme.border.frame(width: 1)
                SlotPane(store: store, slot: chat)
                    .environment(\.composerFocusSlot, chat)
                    .environment(\.sduiInsetButtons, true)
                    .background(PaneMarker(slot: chat))
                    .environment(\.barNote, hint(chat))
                    .frame(width: CGFloat(ChatColumn.width(saved: store.chatWidth, limit: Double(width / 2))))
                    .environment(\.sduiClientAction, ClientAction(key: "chat/\(store.workspaceID)/\(outer?.key ?? "")") { [store, outer] action in
                        guard action == SDUIClientAction.hideChat else { return outer?(action) ?? false }
                        store.hideChat()
                        return true
                    })
            }
        }
    }

    private func hint(_ chat: String) -> BarNote? {
        guard store.chatHintShown, chat == ChatColumn.slot(for: ChatHint.section) else { return nil }
        return BarNote(text: ChatHint.text, action: ChatHint.dismiss) { [store, router] in
            store.dismissChatHint()
            router?.request(chat)
        }
    }
}

struct NvimPart: View {
    let store: WorkspaceUIStore
    let root: String
    let slot: String
    let keyed: Bool

    @State private var instance: NvimInstance?
    @State private var loaded = false
    @FocusState private var focused: Bool
    @Environment(\.theme) private var theme
    @Environment(\.focusRouter) private var router
    @Environment(\.surfaceDeck) private var deck

    var body: some View {
        Group {
            if let instance, !instance.session.isEmpty, instance.state != "exited" {
                SurfaceHost(sessionID: instance.session, slot: slot)
            } else if loaded {
                PaneStateView(text: text, action: action, running: instance?.state == "starting", keyed: keyed && store.popup == nil, act: start)
                    .focusable()
                    .focusEffectDisabled()
                    .focused($focused)
                    .reportsFocus(.keys(""), focused, slot: slot)
                    .simultaneousGesture(TapGesture().onEnded { focused = true })
            } else {
                theme.background
            }
        }
        .background(PaneMarker(slot: slot))
        .onFocusPending(router, initial: true) { claim() }
        .onChange(of: instance?.session) { claim() }
        .task(id: root) { await watch() }
    }

    private var drawn: Bool {
        guard let instance else { return false }
        return !instance.session.isEmpty && instance.state != "exited"
    }

    private func claim() {
        guard let pending = router?.pending, pending.slot == slot else { return }
        if drawn, let session = instance?.session {
            guard router?.take(slot) == true else { return }
            deck?.focus(session)
        } else if loaded, router?.take(slot) == true {
            focused = true
        }
    }

    private var text: String {
        switch instance?.state {
        case nil: "nvim is not running"
        case "exited": "nvim exited"
        default: "Starting nvim…"
        }
    }

    private var action: String? {
        switch instance?.state {
        case nil: "Start"
        case "exited": "Restart"
        default: nil
        }
    }

    private func watch() async {
        let events = await store.events(NvimInstances.topic)
        if case .success(let list) = await store.run(CommandInvocation(id: NvimInstances.command, args: .object([:]))) {
            instance = NvimInstances.find(root, in: NvimInstances.list(list))
        }
        loaded = true
        claim()
        if instance == nil || instance?.state == "exited", store.startedRestored(root) { start() }
        guard let events else { return }
        for await event in events where event.workspace.isEmpty || event.workspace == store.workspaceID {
            instance = NvimInstances.find(root, in: NvimInstances.list(event.payload))
        }
    }

    private func start() {
        let invocation = CommandInvocation(id: RowSplit.nvimStartCommand, args: .object(["root": .string(root)]))
        Task { [store] in _ = await store.run(invocation) }
    }
}

enum PartEnd {
    static func title(of activity: String?, sessions: Bool = true) -> String? {
        switch activity.map(ActivityID.kind(of:)) {
        case .nvim: "Quit nvim"
        case .terminal: "Close Terminal"
        case .session: sessions ? "Close Session" : nil
        default: nil
        }
    }
}
