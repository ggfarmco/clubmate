import SwiftUI

import ClubmateKit

struct TabBar: View {
    let store: WorkspaceUIStore
    let lights: Bool
    let showSidebar: (() -> Void)?
    let flash: (ContainerNote?) -> Void

    @Environment(\.theme) private var theme
    @Environment(\.paneGap) private var gap

    static let height: CGFloat = 32

    var body: some View {
        let container = store.container
        HStack(spacing: theme.spacing.s) {
            if let showSidebar {
                Button(action: showSidebar) {
                    Image(systemName: "sidebar.left")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.text2)
                        .frame(width: 24, height: 24)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help("Show sidebar (\(ShortcutOverrides.shared.label(AppShortcuts.toggleSidebar) ?? "⌃⌘S"))")
                .accessibilityLabel("Show sidebar")
                .testNode("tabs/sidebar", role: "button", label: "Show sidebar")
            }
            ViewThatFits(in: .horizontal) {
                if container.tabs.count <= 4 { capsules(.full) }
                capsules(.shortTitles)
                capsules(.noTitles)
                capsules(.onePadTile)
                capsules(.twoPartTiles)
                capsules(.onePartTile)
                capsules(.oneTile)
            }
            .frame(minWidth: 0, alignment: .leading)
            .frame(height: Self.height)
            .clipped()
            .layoutPriority(1)
            WindowDragArea()
                .frame(minWidth: theme.spacing.xl, maxWidth: .infinity)
                .testNode("tabs/drag", role: "drag", label: "Move the window")
            Button { [store] in
                flash(store.change(ContainerRules.newTab(store.container)))
            } label: {
                Image(systemName: "plus")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.text2)
                    .frame(width: 24, height: 24)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .background(Capsule().fill(store.moveTarget == .newTab ? theme.pressed : .clear))
            .overlay {
                if !container.padShown { MoveDropTarget(store: store, target: .newTab, flash: flash) }
            }
            .opacity(container.tabs.count >= Container.tabLimit ? 0.4 : 1)
            .help("New tab (\(ShortcutOverrides.shared.label(AppShortcuts.newTab) ?? "⌘T"))")
            .accessibilityLabel("New tab")
            .testNode("tab.new", role: "button", label: "New tab")
        }
        .padding(.leading, lights ? WindowLights.inset - gap : 3)
        .padding(.trailing, 3)
        .frame(height: Self.height)
        .frame(maxWidth: .infinity)
        .background(Capsule().fill(theme.hover))
        .testNode("tabs", role: "tabs", label: "\(container.tabs.count)")
    }

    private func capsules(_ step: ChipStep) -> some View {
        let container = store.container
        return HStack(spacing: theme.spacing.xs) {
            ForEach(Array(container.tabs.enumerated()), id: \.element.id) { index, tab in
                TabCapsule(store: store, index: index, tab: tab, front: index == container.front, step: index == container.front ? .full : step, flash: flash) { [store] pad in
                    flash(store.change(ContainerRules.pickTab(store.container, index, pad: pad)))
                } close: { [store] in
                    flash(store.closeTab(index))
                } move: { [store] from in
                    flash(store.change(ContainerRules.moveTab(store.container, from: from, to: index), focus: false))
                }
            }
        }
    }
}

private struct TabCapsule: View {
    let store: WorkspaceUIStore
    let index: Int
    let tab: ClubmateKit.Tab
    let front: Bool
    let step: ChipStep
    let flash: (ContainerNote?) -> Void
    let pick: (Bool) -> Void
    let close: () -> Void
    let move: (Int) -> Void

    @State private var hovering = false
    @State private var target = false
    @Environment(\.theme) private var theme
    @Environment(\.keyHint) private var keyHint

    private var key: Int? {
        ContainerRules.tabKey(index: index, count: store.container.tabs.count)
    }

    private var digit: Int? {
        keyHint == .tabs ? key : nil
    }

    private var keyLabel: String {
        key.map { "⌘\($0)" } ?? ""
    }

    private var titled: Bool {
        front || step.titleWidth != nil
    }

    private var padFront: Bool {
        tab.padShown
    }

    private var padThings: [Part] {
        tab.pad.parts.filter { $0.activity != nil }
    }

    private var pocketShown: Bool {
        guard step.padLimit > 0 else { return false }
        return !padThings.isEmpty || front
    }

    private func needsYou(_ part: Part) -> Bool {
        part.activity.flatMap { store.activities[$0]?.state } == .needsYou
    }

    var body: some View {
        let narrow = store.narrow && front
        HStack(spacing: theme.spacing.m) {
            partTiles(narrow: narrow)
            if pocketShown { Pocket(store: store, index: index, tab: tab, front: front, things: padThings, limit: step.padLimit, narrow: narrow, flash: flash) { pick(true) } }
            if front {
                FrontControls(store: store, index: index, title: title, flash: flash)
            } else if titled {
                Text(title)
                    .font(theme.uiSmall)
                    .foregroundStyle(hovering ? theme.foreground : theme.text2)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .frame(maxWidth: step.titleWidth ?? 0, alignment: .leading)
                    .fixedSize(horizontal: true, vertical: false)
                    .padding(.leading, theme.spacing.xs)
            }
        }
        .padding(.leading, theme.spacing.s)
        .padding(.trailing, front ? 3 : titled ? theme.spacing.xl : theme.spacing.s)
        .frame(height: 26)
        .background {
            if front {
                Capsule().fill(theme.pressed)
                    .overlay(Capsule().strokeBorder(theme.borderStrong, lineWidth: 1).mask(alignment: .top) { Rectangle().frame(height: 1) })
            } else if hovering || target || store.moveTarget == .tab(index) {
                Capsule().fill(theme.hover)
            }
        }
        .overlay(alignment: .trailing) {
            if titled, !front {
                Button(action: close) {
                    Image(systemName: "xmark")
                        .font(.system(size: 9, weight: .semibold))
                        .foregroundStyle(theme.muted)
                        .frame(width: 14, height: 14)
                        .background(theme.surface3, in: Circle())
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .opacity(hovering ? 1 : 0)
                .padding(.trailing, theme.spacing.s)
                .help("Close tab (\(ShortcutOverrides.shared.label(AppShortcuts.closeTab) ?? "⇧⌘W"))")
                .accessibilityLabel("Close tab")
                .testNode("tab#\(index + 1)/close", role: "button", label: "Close tab")
            }
        }
        .contentShape(Capsule())
        .help(keyLabel.isEmpty ? title : "\(title) \(keyLabel)")
        .background {
            if !store.container.padShown, !tilesTakeSwaps { MoveDropTarget(store: store, target: .tab(index), flash: flash) }
        }
        .onHover { hovering = $0 }
        .onTapGesture { pick(false) }
        .draggable(TabDrag.payload(index))
        .dropDestination(for: String.self) { items, _ in
            guard let from = items.first.flatMap(TabDrag.index) else { return false }
            move(from)
            return true
        } isTargeted: { target = $0 }
        .accessibilityElement(children: .contain)
        .accessibilityAddTraits(front ? [.isButton, .isSelected] : .isButton)
        .testNode("tab#\(index + 1)", role: front ? "tab selected" : "tab", label: title)
    }

    @ViewBuilder private func partTiles(narrow: Bool) -> some View {
        let parts = step == .oneTile ? tab.layout.parts + padThings : tab.layout.parts
        let keys = parts.firstIndex { $0.id == (padFront ? tab.pad.keys : tab.layout.keys) } ?? 0
        let (tiles, more) = ChipTiles.pick(parts, limit: step.partLimit, lead: keys, needsYou: needsYou)
        HStack(spacing: 2) {
            HStack(spacing: -GlyphTile.overlap) {
                ForEach(Array(tiles.enumerated()), id: \.element.id) { position, part in
                    let tile = GlyphTile(mark: TileMark.of(part.activity, in: store), state: part.activity.flatMap { store.activities[$0]?.state }, ring: (front && !padFront && part.id == tab.layout.keys) || (front && store.moveTarget == .swap(part.id)), digit: position == 0 ? digit : nil, dim: padFront)
                    Group {
                        if front {
                            Button { [store] in
                                if padFront { store.change(ContainerRules.pickTab(store.container, index, pad: false)) }
                                store.change(ContainerRules.focus(store.container, part: part.id))
                            } label: { tile }
                                .buttonStyle(.plain)
                                .help(PartControls.help(of: part.activity, in: store))
                                .modifier(MovablePart(store: store, part: part, flash: flash))
                                .testNode("tile#\(part.id)", role: "button", label: part.activity ?? "empty")
                        } else {
                            tile
                        }
                    }
                    .overlay {
                        if tilesTakeSwaps { MoveDropTarget(store: store, target: .swap(part.id), flash: flash) }
                    }
                    .zIndex(position == 0 && digit != nil ? Double(Container.partLimit + 2) : front && !padFront && part.id == tab.layout.keys ? Double(Container.partLimit + 1) : Double(Container.partLimit - position))
                }
            }
            if more > 0 { MoreCount(count: more, dim: padFront) }
        }
    }

    private var tilesTakeSwaps: Bool {
        front && !padFront && (store.narrow || tab.layout.zoom != nil)
    }

    private var title: String {
        let activity = padFront ? tab.pad.keysPart?.activity ?? tab.layout.keysPart?.activity : tab.layout.keysPart?.activity
        return activity.map(store.title(of:)) ?? "Empty"
    }
}

private struct Pocket: View {
    let store: WorkspaceUIStore
    let index: Int
    let tab: ClubmateKit.Tab
    let front: Bool
    let things: [Part]
    let limit: Int
    let narrow: Bool
    let flash: (ContainerNote?) -> Void
    let pick: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme
    @Environment(\.keyHint) private var keyHint

    private var raised: Bool {
        tab.padShown
    }

    private var dragging: Bool {
        store.movingPart != nil && !store.container.padShown
    }

    private var targeted: Bool {
        store.moveTarget == (front ? .pad : .padOf(index))
    }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 8, style: .continuous)
        let lead = things.firstIndex { $0.id == tab.pad.keys } ?? 0
        let picked = ChipTiles.pick(things, limit: limit, lead: lead) { part in part.activity.flatMap { store.activities[$0]?.state } == .needsYou }
        Button(action: pick) {
            HStack(spacing: theme.spacing.xs) {
                HStack(spacing: -GlyphTile.smallOverlap) {
                    if things.isEmpty {
                        GlyphTile(mark: .blank, hint: front && keyHint == .tabs ? "J" : nil, small: true)
                    } else {
                        ForEach(Array(picked.tiles.enumerated()), id: \.element.id) { position, part in
                            tile(part, hint: position == 0 && front && keyHint == .tabs ? "J" : nil)
                                .zIndex(Double(Container.partLimit - position))
                        }
                    }
                }
                if picked.more > 0 { MoreCount(count: picked.more, dim: !raised) }
            }
            .padding(.horizontal, 3)
            .frame(minWidth: dragging ? 44 : nil, minHeight: dragging ? TabBar.height : 22)
            .background {
                if targeted {
                    shape.fill(theme.toneBg(theme.accentInk))
                } else if raised {
                    shape.fill(theme.pressed)
                        .overlay(shape.strokeBorder(theme.borderStrong, lineWidth: 1).mask(alignment: .top) { Rectangle().frame(height: 1) })
                        .shadow(color: .black.opacity(0.25), radius: 2, y: 1)
                } else if hovering || dragging {
                    shape.fill(theme.hover)
                }
            }
            .overlay(shape.strokeBorder(targeted ? theme.accent : theme.borderStrong, style: StrokeStyle(lineWidth: 1, dash: dragging && !targeted ? [3, 3] : [])))
            .contentShape(shape)
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .overlay {
            if dragging { MoveDropTarget(store: store, target: front ? .pad : .padOf(index), flash: flash) }
        }
        .help(dragging ? "Drop to move to the scratch pad" : front ? "Scratch pad \(ShortcutOverrides.shared.label(AppShortcuts.scratch) ?? "⌘J")" : "Scratch pad")
        .accessibilityLabel("Scratch pad")
        .testNode("tab#\(index + 1)/pocket", role: raised ? "pocket raised" : "pocket", label: things.isEmpty ? "empty" : things.compactMap(\.activity).joined(separator: ","))
    }

    @ViewBuilder private func tile(_ part: Part, hint: String?) -> some View {
        let tile = GlyphTile(mark: TileMark.of(part.activity, in: store), state: part.activity.flatMap { store.activities[$0]?.state }, ring: front && raised && part.id == tab.pad.keys, hint: hint, small: true, dim: !raised)
        if narrow {
            Button { [store] in
                if !raised { store.change(ContainerRules.pickTab(store.container, index, pad: true)) }
                store.change(ContainerRules.focus(store.container, part: part.id))
            } label: { tile }
                .buttonStyle(.plain)
                .help(part.activity.map(store.title(of:)) ?? "Empty")
                .testNode("padtile#\(part.id)", role: "button", label: part.activity ?? "empty")
        } else {
            tile
        }
    }
}

private struct FrontControls: View {
    let store: WorkspaceUIStore
    let index: Int
    let title: String
    let flash: (ContainerNote?) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        let layout = store.container.active
        let part = layout.keysPart
        let session = PartControls.sessionHeader(of: part, in: store)
        HStack(spacing: theme.spacing.m) {
            Group {
                if let session {
                    Hug {
                        SDUIView(node: session.node, slot: session.slot, workspaceID: store.workspaceID, rev: session.rev, drafts: store.drafts) { [store] event in
                            await store.send(event)
                        }
                        .environment(\.sduiHeaderPlace, .bar)
                        .environment(\.guidePaneShown, store.asideShown && GuideTour.isTour(store.slot(AgentsSection.asideSlot)?.tree))
                    }
                } else {
                    Text(title)
                        .font(theme.uiSmall)
                        .fontWeight(part?.activity == nil ? .regular : .semibold)
                        .foregroundStyle(part?.activity == nil ? theme.muted : theme.foreground)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .frame(maxWidth: 240, alignment: .leading)
                        .fixedSize(horizontal: true, vertical: false)
                }
            }
            .padding(.leading, theme.spacing.xs)
            .contextMenu { TabMenu(store: store, flash: flash) }
            .testNode("tab#\(index + 1)/title", role: "title", label: title)
            if let part {
                PartRule()
                PartButtons(store: store, part: part, count: layout.parts.count, zoomed: layout.zoom == part.id, flash: flash)
            }
        }
        .frame(height: 22)
    }
}

private struct TabMenu: View {
    let store: WorkspaceUIStore
    let flash: (ContainerNote?) -> Void

    var body: some View {
        Button("New Tab") { [store] in flash(store.change(ContainerRules.newTab(store.container))) }
            .keyboardShortcut(AppShortcuts.newTab)
        Button("Close Tab") { [store] in flash(store.closeTab(store.container.front)) }
            .keyboardShortcut(AppShortcuts.closeTab)
        if !store.container.padShown {
            Button("Show Scratch Pad") { [store] in flash(store.change(ContainerRules.pickTab(store.container, store.container.front, pad: true))) }
                .keyboardShortcut(AppShortcuts.scratch)
        }
    }
}

private struct MoreCount: View {
    let count: Int
    let dim: Bool

    @Environment(\.theme) private var theme

    var body: some View {
        Text("+\(count)")
            .font(.system(size: 10, weight: .medium))
            .foregroundStyle(theme.muted)
            .fixedSize()
            .opacity(dim ? 0.45 : 1)
            .testNode("more", role: "count", label: "+\(count)")
    }
}

enum TabDrag {
    private static let prefix = "clubmate-tab:"

    static func payload(_ index: Int) -> String {
        prefix + String(index)
    }

    static func index(_ payload: String) -> Int? {
        payload.hasPrefix(prefix) ? Int(payload.dropFirst(prefix.count)) : nil
    }
}
