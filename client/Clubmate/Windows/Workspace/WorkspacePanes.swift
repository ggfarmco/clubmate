import AppKit
import SwiftUI

import ClubmateKit

struct SlotPane: View {
    let store: WorkspaceUIStore
    let slot: String
    var paneTheme: Theme?
    var hold: TreeHold?
    var sent: ((UIEvent) -> Void)?

    @Environment(AppModel.self) private var app
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var transcripts = TranscriptHost()

    var body: some View {
        let launchKind = store.launchKind(slot)
        ZStack {
            pane
            if let launchKind {
                PaneSkeleton(kind: launchKind, slot: slot)
                    .transition(.opacity)
            }
        }
        .animation(reduceMotion ? nil : .easeOut(duration: StartupHandOver.fade), value: launchKind == nil)
    }

    @ViewBuilder private var pane: some View {
        let view = store.slot(slot)
        if slot != RoutedSlots.status, RoutedSlots.seat(slot) != nil {
            routed
        } else if slot.hasPrefix(AgentsSection.sessionViewPrefix) {
            let shown = view.flatMap { pending($0) ? nil : $0 }
            LoadingGate(key: slot, ready: shown != nil, probe: slot + ".loading") {
                if let shown { tree(shown) }
            }
        } else if let view {
            tree(view)
        } else {
            EmptyNodeView(text: "")
        }
    }

    @ViewBuilder private var routed: some View {
        let screens = app.client.screens(store.workspaceID)
        Group {
            if let screens {
                ScreenPane(screens: screens, slot: slot, keyed: store.place(of: slot) == store.place, hold: hold, sent: sent) { EmptyNodeView(text: "") }
                    .modifier(Dress(store: store, theme: paneTheme, slot: slot))
                    .onChange(of: screens.seat(slot).drawn.flatMap { $0.tree == nil ? nil : $0.defaultParam ?? "" }, initial: true) { screens.defaulted(ScreenRoute.section(slot)) }
            } else {
                EmptyNodeView(text: "")
            }
        }
        .task(id: screens == nil) { screens?.attach() }
        .onChange(of: store.hasSlot(slot)) { store.cacheLayout() }
    }

    private func tree(_ view: SlotView) -> some View {
        SDUIView(node: view.tree, slot: slot, workspaceID: store.workspaceID, rev: view.rev, drafts: store.drafts, opens: { [store, slot] in store.openNewSession(from: slot) }) { [store, hold, sent] event in
            await hold?.act()
            let result = await store.send(event)
            sent?(event)
            if let hold { Task { await hold.acted() } }
            return result
        }
        .equatable()
        .environment(\.transcriptHost, transcripts)
        .environment(\.transcriptStores, store.transcripts)
        .modifier(Dress(store: store, theme: paneTheme, slot: slot))
    }

    private func pending(_ view: SlotView) -> Bool {
        guard view.tree.type == "empty", slot.hasPrefix(AgentsSection.sessionViewPrefix) else { return false }
        return store.pendingSessions.contains(String(slot.dropFirst(AgentsSection.sessionViewPrefix.count)))
    }
}

private struct Dress: ViewModifier {
    let store: WorkspaceUIStore
    let theme: Theme?
    let slot: String

    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var outer

    private var fontKey: String {
        PaneFont.key(slot: slot, composer: store.hasComposer(slot))
    }

    func body(content: Content) -> some View {
        content
            .environment(\.railKeys, store.dockKeys)
            .environment(\.openActivity, { [store] in store.show($0) })
            .environment(\.theme, (theme ?? outer.interface(family: app.settings.paneFontFamily(fontKey), fallback: app.settings.paneFallbackFamily(fontKey), size: app.settings.paneFontSize(fontKey))).stepped(PaneFont.typeStep(slot: slot)))
    }
}

struct SidebarPane: View {
    let store: WorkspaceUIStore
    let slot: String
    let side: SidebarSide
    var lights = false
    var sent: ((UIEvent) -> Void)?
    var hide: (() -> Void)?

    @State private var hold = TreeHold()
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    private var plugin: String? {
        SectionHosting.section(ofSlot: slot, in: store.sections.map(\.id))
    }

    private var title: String {
        store.sections.first { $0.id == plugin }?.title ?? ""
    }

    var body: some View {
        ResizablePane(id: slot + "/resize", side: side, saved: SidebarWidth.of(store.sidebarWidth), range: SidebarWidth.range) { [store] width in
            store.sidebarWidth = width
        } content: {
            VStack(spacing: 0) {
                SidebarHeader(store: store, title: title, lights: lights, side: side, hide: hide)
                SlotPane(store: store, slot: slot, hold: hold, sent: sent)
                    .id(slot)
                    .environment(\.sidebarSlot, slot)
                    .environment(\.needsPassed, plugin == AgentsSection.id ? NeedsPassed(store: store) : nil)
                    .environment(\.sidebarRowPicked, SidebarRowPick(store: store, plugin: plugin))
                    .environment(\.sidebarField, store.textFieldID(slot))
                    .environment(\.sidebarTabs, store.firstTabs(slot))
                    .environment(\.treeHold, hold)
                    .background { PointerInside { hold.hover($0) } }
                    .overlay {
                        if hold.gate.holding { Color.clear.allowsHitTesting(false).testNode("\(slot).holding", role: "state", label: "holding") }
                    }
            }
            .background(theme.surface1, ignoresSafeAreaEdges: [])
        }
    }
}

final class PaneMarkerView: NSView {
    var slot = ""

    override func hitTest(_ point: NSPoint) -> NSView? { nil }
}

struct PaneMarker: NSViewRepresentable {
    let slot: String

    @MainActor static let views = NSHashTable<PaneMarkerView>.weakObjects()

    func makeNSView(context: Context) -> PaneMarkerView {
        let view = PaneMarkerView()
        view.slot = slot
        Self.views.add(view)
        return view
    }

    func updateNSView(_ view: PaneMarkerView, context: Context) {
        view.slot = slot
    }

    @MainActor static func holds(_ slot: String, _ responder: NSResponder?) -> Bool {
        guard let view = responder as? NSView, let window = view.window, view !== window.contentView, view !== window.contentView?.superview else { return false }
        let frame = view.convert(view.bounds, to: nil)
        let shown = frame.intersection(view.convert(view.visibleRect, to: nil))
        let rect = shown.isEmpty ? frame : shown
        let point = NSPoint(x: rect.midX, y: rect.midY)
        return views.allObjects.contains { $0.slot == slot && $0.window === window && !$0.isHiddenOrHasHiddenAncestor && $0.convert($0.bounds, to: nil).contains(point) }
    }
}

private struct ResizablePane<Content: View>: View {
    let id: String
    let side: SidebarSide
    let saved: CGFloat
    let range: ClosedRange<Double>
    let commit: (Double) -> Void
    @ViewBuilder let content: Content

    @Environment(\.theme) private var theme
    @Environment(\.paneGap) private var gap
    @State private var dragStart: CGFloat?
    @State private var dragWidth: CGFloat?
    @State private var hovering = false

    private var width: CGFloat {
        min(max(dragWidth ?? saved, range.lowerBound), range.upperBound)
    }

    var body: some View {
        HStack(spacing: 0) {
            if side == .right { handle }
            content
                .frame(width: width, alignment: .leading)
                .clipped()
                .paneCard(gap > 0)
            if side == .left { handle }
        }
    }

    private var handle: some View {
        (gap > 0 ? Color.clear : theme.border)
            .frame(width: max(1, gap))
            .overlay {
                Color.clear
                    .frame(width: 7)
                    .contentShape(Rectangle())
                    .onHover(perform: hover)
                    .gesture(resize)
                    .testNode(id, role: "divider")
            }
            .zIndex(1)
    }

    private var resize: some Gesture {
        DragGesture(minimumDistance: 1, coordinateSpace: .global)
            .onChanged { drag in
                let start = dragStart ?? width
                dragStart = start
                let delta = side == .left ? drag.translation.width : -drag.translation.width
                dragWidth = min(max(start + delta, range.lowerBound), range.upperBound)
            }
            .onEnded { _ in
                if let dragWidth { commit(Double(dragWidth)) }
                dragStart = nil
                dragWidth = nil
            }
    }

    private func hover(_ inside: Bool) {
        guard inside != hovering else { return }
        hovering = inside
        if inside { NSCursor.resizeLeftRight.push() } else { NSCursor.pop() }
    }
}

struct MainFocus: ViewModifier {
    let store: WorkspaceUIStore
    let slot: String

    @FocusState private var focused: Bool
    @Environment(\.focusRouter) private var router
    @Environment(\.surfaceDeck) private var deck

    private var surface: String? {
        store.surfaceSessionID(slot)
    }

    func body(content: Content) -> some View {
        let surface = surface
        let composer = store.hasComposer(slot)
        let loaded = store.hasSlot(slot)
        return content
            .focusable(surface == nil)
            .focusEffectDisabled()
            .focused($focused)
            .environment(\.composerFocusSlot, slot)
            .onFocusPending(router, initial: true) { claim() }
            .onChange(of: slot) { claim() }
            .onChange(of: surface) { claim() }
            .onChange(of: composer) { claim() }
            .onChange(of: loaded) { claim() }
    }

    private func claim() {
        guard store.hasSlot(slot), !store.hasComposer(slot), store.slot(slot)?.tree.hasAskDocument != true, router?.take(slot) == true else { return }
        if let surface { deck?.focus(surface) } else { focused = true }
    }
}
