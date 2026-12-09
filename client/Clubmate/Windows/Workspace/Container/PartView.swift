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

    @State private var tagWidth: CGFloat = 0
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private var keyed: Bool {
        keys && store.place == .part(part.id)
    }

    private var shape: RoundedRectangle {
        RoundedRectangle(cornerRadius: store.narrow ? 0 : theme.radius.xl, style: .continuous)
    }

    private var tagged: Bool {
        keys || (!zoomed && count > 1 && !store.narrow)
    }

    var body: some View {
        content(hoisted: PartControls.sessionHeader(of: part, in: store) != nil)
        .environment(\.headerTrailingInset, tagged ? tagWidth + 6 : 0)
        .frame(maxWidth: .infinity, minHeight: 0, maxHeight: .infinity, alignment: part.activity.map { ActivityID.kind(of: $0) == .session } == true ? .bottom : .top)
        .clipped()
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
        .overlay(alignment: .topTrailing) {
            if tagged { NameTag(store: store, part: part, count: count, keys: keys, zoomed: zoomed, width: width, flash: flash) { tagWidth = $0 } }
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
