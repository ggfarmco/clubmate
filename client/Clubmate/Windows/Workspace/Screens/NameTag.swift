import AppKit
import SwiftUI

import ClubmateKit

struct TagHeader {
    let node: SDUINode
    let rev: Int64

    @MainActor
    init?(slot: String, in store: WorkspaceUIStore) {
        guard let view = store.slot(slot), let header = view.tree.leadingHeader, header.bool("compact") == true else { return nil }
        node = header
        rev = view.rev
    }

    var rests: Bool {
        node.headerContext != nil || !node.headerRest.isEmpty || node.headerBadges().contains(where: \.waits)
    }

    var hidden: SDUINode {
        SDUINode(type: node.type, id: node.id, props: node.props, children: node.children.filter { $0.bool("rest") != true })
    }
}

enum TagKind: Equatable {
    case session(String)
    case aside
    case chat
}

struct HeaderExtra: Equatable {
    let id: String
    let icon: String
    let help: String
    let run: @MainActor () -> Void

    nonisolated static func == (lhs: HeaderExtra, rhs: HeaderExtra) -> Bool {
        lhs.id == rhs.id && lhs.icon == rhs.icon && lhs.help == rhs.help
    }
}

struct NameTag: View {
    let store: WorkspaceUIStore
    let kind: TagKind
    let slot: String
    let keyed: Bool
    let width: CGFloat
    let rest: (CGFloat) -> Void

    @State private var hovering = false
    @State private var held = false
    @State private var menus = 0
    @State private var open = false
    @Environment(\.theme) private var theme

    static let inset: CGFloat = 6
    static let restHeight: CGFloat = 22

    private var activity: String? {
        switch kind {
        case .session(let activity): activity
        case .aside: nil
        case .chat: store.columnSession.map(ActivityID.session)
        }
    }

    private var state: ActivityState? {
        activity.flatMap { store.activities[$0]?.state }
    }

    var body: some View {
        let header = TagHeader(slot: slot, in: store)
        let needsYou = state == .needsYou
        let pinned = hovering || held || menus > 0
        Hug {
            HStack(spacing: open ? 6 : 5) {
                mark(header)
                if let header {
                    if open {
                        row(header.node, header.rev, place: .tag)
                    } else if header.rests {
                        row(header.node, header.rev, place: .resting(keyed: keyed))
                    }
                } else if open {
                    Text(title(header))
                        .font(theme.uiSmall)
                        .fontWeight(.semibold)
                        .foregroundStyle(theme.foreground)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .frame(maxWidth: 240, alignment: .leading)
                        .fixedSize(horizontal: true, vertical: false)
                }
            }
            .padding(.leading, theme.spacing.s)
            .padding(.trailing, open || header?.node.headerRest.isEmpty == false ? 3 : theme.spacing.s)
            .frame(height: height)
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { if !open { rest($0) } }
        .background {
            shape.fill(theme.surface3)
                .overlay { if needsYou { shape.fill(theme.toneBg(theme.warningInk)) } }
        }
        .overlay(shape.strokeBorder(needsYou ? theme.toneBorder(theme.warningInk) : keyed ? theme.toneBorder(theme.accent) : theme.borderStrong, lineWidth: 1))
        .background {
            if !open, let header {
                row(header.hidden, header.rev, place: .tag)
                    .frame(width: 1, height: 1)
                    .clipped()
                    .opacity(0)
                    .allowsHitTesting(false)
                    .accessibilityHidden(true)
                    .environment(\.testProbesHidden, true)
            }
        }
        .shadow(color: .black.opacity(0.18), radius: 3, y: 1)
        .contentShape(shape)
        .onTapGesture { [store, kind] in
            if case .session = kind { store.focus(.main) } else { store.focus(.column) }
        }
        .background { PointerInside { hovering = $0 } }
        .onReceive(NotificationCenter.default.publisher(for: NSMenu.didBeginTrackingNotification)) { _ in if open { menus += 1 } }
        .onReceive(NotificationCenter.default.publisher(for: NSMenu.didEndTrackingNotification)) { _ in menus = max(0, menus - 1) }
        .task(id: pinned) {
            try? await Task.sleep(for: .milliseconds(pinned ? 150 : 300))
            guard !Task.isCancelled else { return }
            withAnimation(.easeOut(duration: 0.12)) { open = pinned }
        }
        .environment(\.tagHold) { held = $0 }
        .help(help(header))
        .accessibilityElement(children: .contain)
        .testNode(id, role: open ? "tag open" : keyed ? "tag keys" : "tag", label: title(header))
        .frame(maxWidth: max(width - 2 * Self.inset, 40), alignment: .trailing)
        .padding(.top, Self.inset)
        .padding(.trailing, Self.inset)
    }

    private var height: CGFloat { open ? 26 : Self.restHeight }

    private var shape: RoundedRectangle {
        RoundedRectangle(cornerRadius: height / 2, style: .circular)
    }

    private var id: String {
        if case .session = kind { return "screen.main/tag" }
        return "screen.column/tag"
    }

    @ViewBuilder private func mark(_ header: TagHeader?) -> some View {
        if kind == .aside {
            Image(systemName: SymbolName.resolve(header?.node.string("icon") ?? "bubble.left"))
                .font(theme.uiSmall)
                .foregroundStyle(theme.text2)
                .frame(width: GlyphTile.smallSize, height: GlyphTile.smallSize)
        } else {
            GlyphTile(mark: TileMark.of(activity, in: store), state: state, small: true)
        }
    }

    private func title(_ header: TagHeader?) -> String {
        header?.node.string("title") ?? activity.map(store.title(of:)) ?? ""
    }

    private func help(_ header: TagHeader?) -> String {
        ([title(header)] + [activity.flatMap(store.root(of:)).map(store.worktreeName)].compactMap(\.self)).joined(separator: " · ")
    }

    private func row(_ node: SDUINode, _ rev: Int64, place: SDUIHeaderPlace) -> some View {
        Hug {
            SDUIView(node: node, slot: slot, workspaceID: store.workspaceID, rev: rev, drafts: store.drafts) { [store] event in
                await store.send(event)
            }
            .environment(\.sduiHeaderPlace, place)
            .environment(\.sduiHeaderExtra, extra)
        }
    }

    private var extra: HeaderExtra? {
        let key = ShortcutOverrides.shared.label(AppShortcuts.scratch).map { " (\($0))" } ?? ""
        switch kind {
        case .session(let activity):
            guard let root = store.root(of: activity) else { return nil }
            return HeaderExtra(id: "nvim", icon: "chevron.left.forwardslash.chevron.right", help: "nvim of \(store.worktreeName(root))\(key)") { [store] in store.toggleCode() }
        case .chat:
            return HeaderExtra(id: "agents", icon: "sparkle", help: "Show on Agents\(key)") { [store] in store.toggleCode() }
        case .aside:
            return nil
        }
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
        subviews.first?.place(at: CGPoint(x: bounds.minX, y: bounds.midY), anchor: .leading, proposal: ProposedViewSize(width: bounds.width, height: bounds.height))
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

struct TagButton: View {
    let extra: HeaderExtra

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: extra.run) {
            Image(systemName: extra.icon)
                .font(.system(size: 11, weight: .regular))
                .foregroundStyle(hovering ? theme.foreground : theme.muted)
                .frame(width: 22, height: 22)
                .background(hovering ? theme.hover : .clear, in: RoundedRectangle(cornerRadius: theme.radius.s))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help(extra.help)
        .accessibilityLabel(extra.help)
        .testNode("tag.\(extra.id)", role: "button", label: extra.help)
    }
}
