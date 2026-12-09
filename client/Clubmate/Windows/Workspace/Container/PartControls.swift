import AppKit
import SwiftUI

import ClubmateKit

struct SessionBar {
    let slot: String
    let node: SDUINode
    let rev: Int64
}

@MainActor
enum PartControls {
    static func sessionHeader(of part: Part?, in store: WorkspaceUIStore) -> SessionBar? {
        guard let activity = part?.activity, ActivityID.kind(of: activity) == .session else { return nil }
        let slot = store.viewSlot(of: activity) ?? AgentsSection.mainSlot
        guard let view = store.slot(slot), let header = view.tree.leadingHeader, header.bool("compact") == true else { return nil }
        var props = header.props
        props["icon"] = nil
        return SessionBar(slot: slot, node: SDUINode(type: header.type, id: header.id, props: props, children: header.children), rev: view.rev)
    }

    static func stop(of part: Part?, in store: WorkspaceUIStore) -> UIEvent? {
        guard let bar = sessionHeader(of: part, in: store), let stop = bar.node.headerStop?.node, let action = stop.string("action") else { return nil }
        return UIEvent(workspaceId: store.workspaceID, slot: bar.slot, nodeId: stop.id ?? "", action: action)
    }

    static func unkeyed(_ node: SDUINode) -> SDUINode {
        var props = node.props
        props["shortcut"] = nil
        return SDUINode(type: node.type, id: node.id, props: props, children: node.children.map(unkeyed))
    }

    static func title(of activity: String?, in store: WorkspaceUIStore) -> String {
        guard let activity else { return "Empty" }
        return ActivityID.kind(of: activity) == .nvim ? "nvim" : store.title(of: activity)
    }

    static func help(of activity: String?, in store: WorkspaceUIStore) -> String {
        let title = title(of: activity, in: store)
        guard let activity, ActivityID.kind(of: activity) != .page, let root = store.root(of: activity) else { return title }
        return "\(title) · \(store.worktreeName(root))"
    }

    static func word(_ state: ActivityState?) -> String? {
        switch state {
        case .running: "running"
        case .needsYou: "needs you"
        case .exited: "exited"
        default: nil
        }
    }
}

struct PartButtons: View {
    let store: WorkspaceUIStore
    let part: Part
    let count: Int
    let zoomed: Bool
    var splits = true
    let flash: (ContainerNote?) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        let full = count >= Container.partLimit
        HStack(spacing: 0) {
            if splits {
                button("rectangle.split.2x1", "Split right", AppShortcuts.splitRight, id: "split-right", dim: full) { ContainerRules.split($0, .right) }
                button("rectangle.split.1x2", "Split down", AppShortcuts.splitDown, id: "split-down", dim: full) { ContainerRules.split($0, .down) }
            }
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
                .frame(width: 22, height: 22)
                .background(on ? theme.pressed : .clear, in: RoundedRectangle(cornerRadius: theme.radius.s))
                .contentShape(Rectangle())
        }
        .buttonStyle(PartButtonStyle())
        .help(id == "close" ? (["\(label) \(ShortcutOverrides.shared.label(shortcut) ?? shortcut.labels[0])"] + [more].compactMap { $0 }).joined(separator: " · ") : "\(label) (\(ShortcutOverrides.shared.label(shortcut) ?? shortcut.labels[0]))")
        .accessibilityLabel(label)
        .testNode("part#\(part.id)/\(id)", role: "button", label: dim ? "\(label) dim" : label)
    }
}

struct Hug: Layout {
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let child = subviews.first else { return .zero }
        let ideal = child.sizeThatFits(.unspecified)
        let width = min(ideal.width, proposal.width ?? ideal.width)
        return CGSize(width: width, height: child.sizeThatFits(ProposedViewSize(width: width, height: proposal.height)).height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(width: bounds.width, height: bounds.height))
    }
}

struct PartRule: View {
    @Environment(\.theme) private var theme

    var body: some View {
        theme.border.frame(width: 1, height: theme.uiSize + 2)
    }
}

struct MiniRing: View {
    let context: SDUIHeaderContext

    @Environment(\.theme) private var theme

    var body: some View {
        ZStack {
            Circle().stroke(theme.border, lineWidth: 1.4)
            Circle()
                .trim(from: 0, to: min(1, CGFloat(context.fill) / 100))
                .stroke(theme.tone(context.tone) ?? theme.muted, style: StrokeStyle(lineWidth: 1.4, lineCap: .round))
                .rotationEffect(.degrees(-90))
        }
        .frame(width: 11, height: 11)
        .frame(width: 14, height: 14)
        .help("Context \(context.fill)%")
    }
}

struct NameTag: View {
    let store: WorkspaceUIStore
    let part: Part
    let count: Int
    let keys: Bool
    let zoomed: Bool
    let width: CGFloat
    let flash: (ContainerNote?) -> Void
    let rest: (CGFloat) -> Void

    @State private var hovering = false
    @State private var held = false
    @State private var menus = 0
    @State private var open = false
    @Environment(\.theme) private var theme

    private var state: ActivityState? {
        part.activity.flatMap { store.activities[$0]?.state }
    }

    var body: some View {
        let session = PartControls.sessionHeader(of: part, in: store)
        let needsYou = state == .needsYou
        let pinned = hovering || held || menus > 0
        Hug {
            HStack(spacing: open ? 6 : 5) {
                GlyphTile(mark: TileMark.of(part.activity, in: store), state: state, small: true)
                if open {
                    opened(session)
                } else {
                    resting(session)
                }
            }
            .padding(.leading, open ? theme.spacing.m : theme.spacing.s)
            .padding(.trailing, open ? 3 : theme.spacing.s)
            .frame(height: open ? 26 : 22)
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { if !open { rest($0) } }
        .background {
            Capsule().fill(theme.surface3)
                .overlay { if needsYou { Capsule().fill(theme.toneBg(theme.warningInk)) } }
        }
        .overlay(Capsule().strokeBorder(needsYou ? theme.toneBorder(theme.warningInk) : keys && store.place == .part(part.id) ? theme.toneBorder(theme.accent) : theme.borderStrong, lineWidth: 1))
        .background {
            if keys, !open, let session {
                header(session)
                    .frame(width: 1, height: 1)
                    .clipped()
                    .opacity(0)
                    .allowsHitTesting(false)
                    .accessibilityHidden(true)
                    .environment(\.testProbesHidden, true)
            }
        }
        .shadow(color: .black.opacity(0.18), radius: 3, y: 1)
        .contentShape(Capsule())
        .onTapGesture { [store, part] in store.change(ContainerRules.focus(store.container, part: part.id)) }
        .modifier(MovablePart(store: store, part: part, flash: flash))
        .onHover { hovering = $0 }
        .onReceive(NotificationCenter.default.publisher(for: NSMenu.didBeginTrackingNotification)) { _ in if open { menus += 1 } }
        .onReceive(NotificationCenter.default.publisher(for: NSMenu.didEndTrackingNotification)) { _ in menus = max(0, menus - 1) }
        .task(id: pinned) {
            try? await Task.sleep(for: .milliseconds(pinned ? 150 : 300))
            guard !Task.isCancelled else { return }
            withAnimation(.easeOut(duration: 0.12)) { open = pinned }
        }
        .environment(\.tagHold) { held = $0 }
        .help(PartControls.help(of: part.activity, in: store))
        .accessibilityElement(children: .contain)
        .testNode("part#\(part.id)/tag", role: open ? "tag open" : keys ? "tag keys" : "tag", label: PartControls.title(of: part.activity, in: store))
        .frame(maxWidth: max(width - 12, 40), alignment: .trailing)
        .padding(.top, 6)
        .padding(.trailing, 6)
    }

    @ViewBuilder private func resting(_ session: SessionBar?) -> some View {
        if let context = session?.node.headerContext {
            MiniRing(context: context)
            if keys {
                Text("\(context.fill)%")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.tone(context.tone) ?? theme.muted)
                    .monospacedDigit()
                    .fixedSize()
            }
        }
        if keys, zoomed {
            Button { [store, part] in
                flash(store.change(ContainerRules.zoom(ContainerRules.focus(store.container, part: part.id).0)))
            } label: {
                Image(systemName: "arrow.down.right.and.arrow.up.left")
                    .font(.system(size: 9, weight: .regular))
                    .foregroundStyle(theme.foreground)
                    .frame(width: 16, height: 16)
                    .background(theme.pressed, in: RoundedRectangle(cornerRadius: theme.radius.s))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help("Zoom back (\(ShortcutOverrides.shared.label(AppShortcuts.zoom) ?? AppShortcuts.zoom.labels[0]))")
            .testNode("part#\(part.id)/unzoom", role: "button", label: "Zoom back")
        }
    }

    private enum HeaderFit {
        case full, folded, none
    }

    private func opened(_ session: SessionBar?) -> some View {
        ViewThatFits(in: .horizontal) {
            openRow(session, word: true, splits: true, fit: .full)
            openRow(session, word: false, splits: true, fit: .full)
            openRow(session, word: false, splits: false, fit: .full)
            openRow(session, word: false, splits: false, fit: .folded)
            openRow(session, word: false, splits: false, fit: .none)
        }
    }

    private func openRow(_ session: SessionBar?, word shown: Bool, splits: Bool, fit: HeaderFit) -> some View {
        HStack(spacing: 6) {
            Text(PartControls.title(of: part.activity, in: store))
                .font(theme.uiSmall)
                .fontWeight(.semibold)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.tail)
                .frame(idealWidth: fit == .full ? nil : 48, maxWidth: 200, alignment: .leading)
                .layoutPriority(fit == .none ? 0 : 1)
            if shown, let word = PartControls.word(state) {
                Text(word)
                    .font(theme.uiSmall)
                    .foregroundStyle(state == .needsYou ? theme.warningInk : state == .exited ? theme.dangerInk : theme.muted)
                    .lineLimit(1)
                    .fixedSize()
            }
            if let session, fit != .none {
                PartRule()
                header(session)
                    .fixedSize()
                    .environment(\.sduiHeaderFolded, fit == .folded)
            }
            PartRule()
            PartButtons(store: store, part: part, count: count, zoomed: zoomed, splits: splits, flash: flash)
                .fixedSize()
        }
    }

    private func header(_ session: SessionBar) -> some View {
        Hug {
            SDUIView(node: keys ? session.node : PartControls.unkeyed(session.node), slot: session.slot, workspaceID: store.workspaceID, rev: session.rev, drafts: store.drafts) { [store] event in
                await store.send(event)
            }
            .environment(\.sduiHeaderPlace, .tag)
        }
    }
}

struct MovablePart: ViewModifier {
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

struct PartMenu: View {
    let store: WorkspaceUIStore
    let part: PartID
    let flash: (ContainerNote?) -> Void

    var body: some View {
        let container = store.container
        let tabs = container.tabs.indices.filter { $0 != container.front }
        let others = container.active.parts.filter { $0.id != part }
        if container.active.keys != part || store.place != .part(part) {
            Button("Give It the Keys") { [store, part] in store.change(ContainerRules.focus(store.container, part: part)) }
        }
        if let stop = PartControls.stop(of: container.active.root?.part(part), in: store) {
            Button("Stop") { [store] in Task { _ = await store.send(stop) } }
            Divider()
        }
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

struct PartGhost: View {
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


struct PartButtonStyle: ButtonStyle {
    @State private var hovering = false
    @Environment(\.theme) private var theme

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .background(hovering || configuration.isPressed ? theme.hover : .clear, in: RoundedRectangle(cornerRadius: theme.radius.s))
            .onHover { hovering = $0 }
    }
}

