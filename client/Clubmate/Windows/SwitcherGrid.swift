import AppKit
import SwiftUI

import ClubmateKit

struct SwitcherGridView: View {
    let windowID: String

    @Environment(AppModel.self) private var app
    @Environment(WindowRouter.self) private var windows
    @Environment(WorkspaceActions.self) private var actions
    @Environment(\.theme) private var theme
    @State private var highlight: Int?
    @State private var hovered: Int?
    @State private var picking = false
    @State private var pickCursor = 0

    static let tile = CGSize(width: 240, height: 150)
    private static let spacing: CGFloat = 16
    private static let padding: CGFloat = 24

    private var workspaces: [String] {
        let all = windows.window(windowID)?.workspaces ?? []
        return all.filter { app.workspace($0)?.home == true } + all.filter { app.workspace($0)?.home != true }
    }

    private var current: Int {
        let count = workspaces.count
        if let highlight { return min(highlight, count) }
        return windows.window(windowID)?.active.flatMap(workspaces.firstIndex) ?? count
    }

    var body: some View {
        GeometryReader { proxy in
            let columns = columns(width: proxy.size.width)
            ZStack {
                Color.black.opacity(0.4)
                    .ignoresSafeArea()
                    .contentShape(Rectangle())
                    .onTapGesture { windows.hideSwitcher() }
                ViewThatFits(in: .vertical) {
                    content(columns: columns)
                    ScrollView { content(columns: columns) }
                }
                .background(theme.surface3)
                .clipShape(RoundedRectangle(cornerRadius: theme.radius.xl))
                .overlay(RoundedRectangle(cornerRadius: theme.radius.xl).stroke(theme.borderStrong, lineWidth: 1))
                .shadow(color: .black.opacity(0.35), radius: 16, y: 6)
                .padding(Self.padding)
            }
            .accessibilityElement(children: .contain)
            .accessibilityLabel("Workspace switcher")
            .accessibilityAddTraits(.isModal)
            .background(SwitcherKeys())
            .keyMonitor(active: true, overTerminals: true) { event in
                guard let key = SwitcherKeys.key(event) else { return false }
                handle(key, columns: columns)
                return true
            }
        }
    }

    private func columns(width: CGFloat) -> Int {
        let available = width - Self.padding * 4 + Self.spacing
        return max(1, min(workspaces.count + 1, Int(available / (Self.tile.width + Self.spacing))))
    }

    @ViewBuilder private func content(columns: Int) -> some View {
        if picking {
            WelcomeView(windowID: windowID, cursor: pickEntries.indices.contains(pickCursor) ? pickEntries[pickCursor] : nil) { windows.hideSwitcher() }
                .padding(Self.padding)
        } else {
            panel(columns: columns)
        }
    }

    private var pickEntries: [WelcomeEntry] {
        WelcomeEntry.all(app.workspaces)
    }

    private func panel(columns: Int) -> some View {
        let count = workspaces.count
        return VStack(alignment: .leading, spacing: Self.spacing) {
            ForEach(Array(stride(from: 0, through: count, by: columns)), id: \.self) { start in
                HStack(alignment: .top, spacing: Self.spacing) {
                    ForEach(start..<min(start + columns, count + 1), id: \.self) { index in
                        tile(index)
                    }
                }
            }
        }
        .padding(Self.padding)
    }

    private func tile(_ index: Int) -> some View {
        let workspace = workspaces.indices.contains(index) ? workspaces[index] : nil
        let highlighted = index == current
        return VStack(alignment: .leading, spacing: theme.spacing.m) {
            preview(workspace)
                .frame(width: Self.tile.width, height: Self.tile.height)
                .clipShape(RoundedRectangle(cornerRadius: 6))
                .overlay(
                    RoundedRectangle(cornerRadius: 6)
                        .stroke(highlighted ? theme.accent : theme.border, lineWidth: highlighted ? 2 : 1)
                )
                .overlay(alignment: .topTrailing) {
                    if let workspace, highlighted || hovered == index {
                        closeButton(workspace, highlighted: highlighted)
                    }
                }
            HStack(spacing: theme.spacing.m) {
                if let workspace, workspace == windows.window(windowID)?.active {
                    Circle().fill(theme.accent).frame(width: 6, height: 6)
                }
                if let workspace, app.workspace(workspace)?.home == true {
                    Image(systemName: "house")
                        .font(.system(size: 12))
                        .foregroundStyle(theme.muted)
                        .accessibilityHidden(true)
                }
                let computer = workspace.flatMap(app.computer)
                if let computer { ComputerGlyph(computer: computer, size: theme.uiSize + 1, quiet: !highlighted) }
                PlaceName(name: workspace.map { app.workspace($0)?.name ?? $0 } ?? "Open", computer: computer, quiet: !highlighted)
                    .font(theme.ui)
                    .foregroundStyle(highlighted ? theme.foreground : theme.muted)
                if let workspace {
                    UnreadBadge(count: app.notifications.count(workspace))
                        .fixedSize()
                }
            }
        }
        .frame(width: Self.tile.width, alignment: .leading)
        .contentShape(Rectangle())
        .onHover { inside in
            if inside {
                hovered = index
            } else if hovered == index {
                hovered = nil
            }
        }
        .onTapGesture { choose(index) }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(workspace.map { app.placeName($0) ?? $0 } ?? "Open")
        .accessibilityAddTraits(workspace != nil && workspace == windows.window(windowID)?.active ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction { choose(index) }
        .accessibilityActions {
            if let workspace {
                Button("Close workspace") { close(workspace) }
            }
        }
        .testNode("switcher#\(workspace ?? "open")", role: "button", label: workspace.map { app.placeName($0) ?? $0 } ?? "Open")
    }

    private func closeButton(_ workspace: String, highlighted: Bool) -> some View {
        Button { close(workspace) } label: {
            Image(systemName: "xmark")
                .font(theme.uiSmallStrong)
                .foregroundStyle(highlighted ? theme.text2 : theme.muted)
                .frame(width: theme.rowHeight, height: theme.rowHeight)
                .background(Circle().fill(theme.surface3))
                .overlay(Circle().stroke(theme.borderStrong, lineWidth: 1))
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .help("Close from this window")
        .padding(theme.spacing.s)
        .testNode("switcher.close#\(workspace)", role: "button", label: "Close workspace")
    }

    @ViewBuilder private func preview(_ workspace: String?) -> some View {
        if let workspace {
            let session = app.sessions.existing(workspace)
            if let image = session?.thumbnail {
                Image(nsImage: image)
                    .resizable()
                    .aspectRatio(contentMode: .fill)
                    .frame(width: Self.tile.width, height: Self.tile.height, alignment: .top)
            } else {
                placeholder(section(session))
            }
        } else {
            Image(systemName: "plus")
                .font(.system(size: 28, weight: .light))
                .foregroundStyle(theme.muted)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(theme.surface1)
        }
    }

    private func section(_ session: WorkspaceSession?) -> SectionInfo? {
        guard let store = session?.store else { return nil }
        return store.sections.first { $0.id == store.selectedSection }
    }

    private func placeholder(_ section: SectionInfo?) -> some View {
        VStack(spacing: theme.gutter) {
            Image(systemName: SymbolName.resolve(section?.icon ?? "", fallback: "square.grid.2x2"))
                .font(.system(size: 28, weight: .light))
            if let section {
                Text(section.title).font(theme.uiSmall)
            }
        }
        .foregroundStyle(theme.muted)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(theme.surface1)
    }

    private func handle(_ key: SwitcherKey, columns: Int) {
        switch key {
        case .arrow(let arrow):
            if picking {
                switch arrow {
                case .up: pickCursor = SwitcherGrid.step(cursor: pickCursor, count: pickEntries.count, by: -1)
                case .down: pickCursor = SwitcherGrid.step(cursor: pickCursor, count: pickEntries.count, by: 1)
                case .left, .right: break
                }
                return
            }
            highlight = SwitcherGrid.move(highlight: current, count: workspaces.count, columns: columns, key: arrow)
        case .choose:
            if picking {
                if pickEntries.indices.contains(pickCursor), actions.pick(pickEntries[pickCursor], in: windowID) {
                    windows.hideSwitcher()
                }
            } else {
                choose(current)
            }
        case .dismiss:
            if picking { picking = false } else { windows.hideSwitcher() }
        case .close:
            if !picking, workspaces.indices.contains(current) { close(workspaces[current]) }
        }
    }

    private func close(_ workspace: String) {
        windows.closeWorkspace(workspace, in: windowID)
    }

    private func choose(_ index: Int) {
        guard workspaces.indices.contains(index) else {
            pickCursor = pickEntries.firstIndex { if case .workspace = $0 { true } else { false } } ?? 0
            picking = true
            return
        }
        windows.activateFromSwitcher(workspaces[index], in: windowID)
    }
}

struct UnreadBadge: View {
    let count: Int

    @Environment(\.theme) private var theme

    var body: some View {
        if count > 0 {
            Text("\(count)")
                .font(theme.uiSmall.monospacedDigit())
                .foregroundStyle(theme.text2)
                .padding(.horizontal, theme.spacing.m)
                .background(Capsule().fill(theme.pressed))
                .accessibilityLabel(count == 1 ? "1 needs you" : "\(count) need you")
        }
    }
}

enum SwitcherKey {
    case arrow(SwitcherGrid.Arrow)
    case choose
    case dismiss
    case close
}

private struct SwitcherKeys: NSViewRepresentable {
    static func key(_ event: NSEvent) -> SwitcherKey? {
        let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
        if let arrow = ListKeys.gridArrow(
            keyCode: event.keyCode,
            control: flags.contains(.control),
            command: flags.contains(.command),
            option: flags.contains(.option)
        ) {
            return .arrow(arrow)
        }
        guard flags.isEmpty else { return nil }
        switch event.keyCode {
        case 123: return .arrow(.left)
        case 124: return .arrow(.right)
        case 125: return .arrow(.down)
        case 126: return .arrow(.up)
        case 36, 76: return .choose
        case 53: return .dismiss
        case 51, 117: return .close
        default: return nil
        }
    }

    func makeNSView(context: Context) -> SwitcherKeyView {
        SwitcherKeyView()
    }

    func updateNSView(_ view: SwitcherKeyView, context: Context) {}
}

final class SwitcherKeyView: NSView {
    private weak var previous: NSView?

    override var acceptsFirstResponder: Bool { true }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard let window else { return }
        previous = window.firstResponder as? NSView
        window.makeFirstResponder(self)
    }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        if newWindow == nil, let window, window.firstResponder === self {
            window.makeFirstResponder(previous?.window === window ? previous : nil)
        }
        super.viewWillMove(toWindow: newWindow)
    }

    override func keyDown(with event: NSEvent) {}
}

@MainActor
enum WorkspaceThumbnail {
    static func capture(_ window: NSWindow) -> NSImage? {
        guard let root = window.contentView, root.bounds.width > 0, root.bounds.height > 0 else { return nil }
        let tile = SwitcherGridView.tile
        let scale = min(1, max(tile.width / root.bounds.width, tile.height / root.bounds.height))
        guard let rep = WindowImage.bitmap(window, scale: scale) else { return nil }
        let size = NSSize(width: (root.bounds.width * scale).rounded(), height: (root.bounds.height * scale).rounded())
        rep.size = size
        let image = NSImage(size: size)
        image.addRepresentation(rep)
        return image
    }
}
