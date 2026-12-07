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
                if container.tabs.count <= 4 { capsules(title: 140) }
                capsules(title: 48)
                capsules(title: 0)
            }
            .frame(minWidth: 0, alignment: .leading)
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

    private func capsules(title: CGFloat) -> some View {
        let container = store.container
        return HStack(spacing: theme.spacing.xs) {
            ForEach(Array(container.tabs.enumerated()), id: \.element.id) { index, tab in
                TabCapsule(store: store, index: index, tab: tab, front: !container.padShown && index == container.front, dim: container.padShown, titleWidth: title, flash: flash) { [store] in
                    flash(store.change(ContainerRules.goToTab(store.container, index)))
                } close: { [store] in
                    flash(store.closeTab(index))
                } move: { [store] from in
                    flash(store.change(ContainerRules.moveTab(store.container, from: from, to: index), focus: false))
                }
            }
            if container.padShown {
                PadCapsule(store: store)
            } else if store.movingPart != nil {
                PadDropChip(store: store, flash: flash)
            }
        }
    }
}

private struct TabCapsule: View {
    let store: WorkspaceUIStore
    let index: Int
    let tab: ClubmateKit.Tab
    let front: Bool
    let dim: Bool
    let titleWidth: CGFloat
    let flash: (ContainerNote?) -> Void
    let pick: () -> Void
    let close: () -> Void
    let move: (Int) -> Void

    @State private var hovering = false
    @State private var target = false
    @Environment(\.theme) private var theme
    @Environment(\.keyHint) private var keyHint

    private static let tiles = 4

    private var key: Int? {
        ContainerRules.tabKey(index: index, count: store.container.tabs.count)
    }

    private var digit: Int? {
        keyHint == .tabs && !dim ? key : nil
    }

    private var keyLabel: String {
        key.map { "⌘\($0)" } ?? ""
    }

    var body: some View {
        let parts = tab.layout.parts
        let narrow = store.narrow && front
        HStack(spacing: theme.spacing.m) {
            HStack(spacing: -GlyphTile.overlap) {
                ForEach(Array(parts.prefix(Self.tiles).enumerated()), id: \.element.id) { position, part in
                    let tile = GlyphTile(mark: TileMark.of(part.activity, in: store), state: part.activity.flatMap { store.activities[$0]?.state }, ring: (narrow && part.id == tab.layout.keys) || (front && store.moveTarget == .swap(part.id)), digit: position == 0 ? digit : nil)
                    Group {
                        if narrow {
                            Button { [store] in store.change(ContainerRules.focus(store.container, part: part.id)) } label: { tile }
                                .buttonStyle(.plain)
                                .help(part.activity.map(store.title(of:)) ?? "Empty")
                                .testNode("tile#\(part.id)", role: "button", label: part.activity ?? "empty")
                        } else {
                            tile
                        }
                    }
                    .overlay {
                        if tilesTakeSwaps { MoveDropTarget(store: store, target: .swap(part.id), flash: flash) }
                    }
                    .zIndex(position == 0 && digit != nil ? Double(Self.tiles + 2) : narrow && part.id == tab.layout.keys ? Double(Self.tiles + 1) : Double(Self.tiles - position))
                }
            }
            if !dim, front || titleWidth > 0 {
                Text(title)
                    .font(theme.uiSmall)
                    .foregroundStyle(front || hovering ? theme.foreground : theme.text2)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .frame(maxWidth: front ? 220 : titleWidth, alignment: .leading)
                    .fixedSize(horizontal: true, vertical: false)
            }
        }
        .padding(.horizontal, theme.spacing.m)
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
            if !dim {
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
        .overlay {
            if !dim, !tilesTakeSwaps { MoveDropTarget(store: store, target: .tab(index), flash: flash) }
        }
        .opacity(dim ? 0.45 : 1)
        .onHover { hovering = $0 }
        .onTapGesture(perform: pick)
        .draggable(TabDrag.payload(index))
        .dropDestination(for: String.self) { items, _ in
            guard let from = items.first.flatMap(TabDrag.index) else { return false }
            move(from)
            return true
        } isTargeted: { target = $0 }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(front ? [.isButton, .isSelected] : .isButton)
        .testNode("tab#\(index + 1)", role: front ? "tab selected" : "tab", label: title)
    }

    private var tilesTakeSwaps: Bool {
        front && (store.narrow || tab.layout.zoom != nil)
    }

    private var title: String {
        tab.layout.keysPart?.activity.map(store.title(of:)) ?? "Empty"
    }
}

private struct PadCapsule: View {
    let store: WorkspaceUIStore

    @Environment(\.theme) private var theme

    var body: some View {
        let parts = store.container.pad.parts
        Button { [store] in store.change(ContainerRules.togglePad(store.container)) } label: {
            HStack(spacing: theme.spacing.m) {
                HStack(spacing: -GlyphTile.overlap) {
                    GlyphTile(mark: .pad)
                        .zIndex(4)
                    ForEach(Array(parts.compactMap(\.activity).prefix(3).enumerated()), id: \.element) { position, activity in
                        GlyphTile(mark: TileMark.of(activity, in: store), state: store.activities[activity]?.state)
                            .zIndex(Double(3 - position))
                    }
                }
                Text("Scratch pad")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                KeyCapLabel(label: ShortcutOverrides.shared.label(AppShortcuts.scratch) ?? "⌘J")
                Text("back")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
            }
            .padding(.horizontal, theme.spacing.m)
            .frame(height: 26)
            .background(Capsule().fill(theme.pressed))
            .overlay(Capsule().strokeBorder(theme.borderStrong, lineWidth: 1).mask(alignment: .top) { Rectangle().frame(height: 1) })
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .help("Hide the scratch pad")
        .testNode("pad", role: "tab selected", label: "Scratch pad")
    }
}

private struct PadDropChip: View {
    let store: WorkspaceUIStore
    let flash: (ContainerNote?) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        let on = store.moveTarget == .pad
        HStack(spacing: theme.spacing.m) {
            GlyphTile(mark: .pad)
            Text("Scratch pad")
                .font(theme.uiSmall)
                .foregroundStyle(on ? theme.foreground : theme.text2)
                .lineLimit(1)
                .fixedSize()
        }
        .padding(.horizontal, theme.spacing.m)
        .frame(height: 26)
        .background(Capsule().fill(on ? theme.toneBg(theme.accent) : .clear))
        .overlay(Capsule().strokeBorder(on ? theme.accent : theme.border, style: StrokeStyle(lineWidth: 1, dash: on ? [] : [3, 3])))
        .overlay { MoveDropTarget(store: store, target: .pad, flash: flash) }
        .help("Drop to move to the scratch pad")
        .testNode("pad.drop", role: "drop", label: "Scratch pad")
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
