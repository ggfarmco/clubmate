import SwiftUI

import ClubmateClient
import ClubmateKit

struct ScreenPane<Absent: View>: View {
    let screens: WorkspaceScreens
    let slot: String
    var stopShown = true
    var keyed = false
    var hold: TreeHold?
    var sent: ((UIEvent) -> Void)?
    var drafts: ComposerDrafts?
    var opens: (@MainActor @Sendable () -> OpeningSession)?
    var change: (SDUINode) -> SDUINode = { $0 }
    var own: @MainActor (UIEvent) -> Bool = { _ in false }
    @ViewBuilder let absent: Absent

    @Environment(AppModel.self) private var app
    @Environment(EventBanner.self) private var banner: EventBanner?

    @Environment(\.focusRouter) private var router
    @Environment(\.theme) private var theme

    private static var refused: String { "Can't load this page" }

    private struct Pictures: Equatable {
        let ref: ScreenRef
        let revision: Int64
        let live: Bool
    }

    var body: some View {
        let seat = screens.seat(slot)
        let model = seat.drawn
        VStack(spacing: 0) {
            if let model, let tree = model.tree {
                let marked = screens.routes.marked(change(contentTree(seat, tree)), on: screens.status())
                if stopShown, case .stopped(let stop) = model.status {
                    ScreenStopStrip(stop: stop, name: name(stop)) { restart(stop) }
                } else if let refusal = seat.refusal {
                    ScreenStrip(id: "screen.refused", text: Self.refused + " · " + refusal, tone: theme.dangerInk, action: ("Try again", { screens.retry(slot) }))
                } else if let reason = marked.line {
                    ScreenStrip(id: "screen.offline", text: reason, tone: theme.muted, action: nil)
                }
                // While the new page loads, the old tree still belongs to its own address.
                let address = seat.ref == model.ref ? slot : seat.slot
                SDUIView(node: marked.tree, slot: SectionRoute.slot(address, drawing: model.ref), workspaceID: screens.key, rev: model.revision, drafts: drafts ?? seat.drafts, opens: opens) { @MainActor [screens, slot, own, hold, sent] event in
                    await hold?.act()
                    if !own(event) { screens.send(event, from: slot) }
                    sent?(event)
                    if let hold { Task { await hold.acted() } }
                    return .success(.null)
                }
                .equatable()
                .id(SectionRoute.of(ScreenRoute.section(slot)) == nil ? nil : ScreenSeat.page(model.ref))
            } else if stopShown, let model, case .stopped(let stop) = model.status {
                PaneStateView(icon: "exclamationmark.triangle", text: stop.title(name(stop)), detail: stop.detail(), action: stop.canRestart ? "Restart" : nil, running: stop.isRestarting, keyed: keyed) { restart(stop) }
            } else if let refusal = seat.refusal {
                PaneStateView(icon: "exclamationmark.triangle", text: Self.refused, detail: refusal, action: "Try again", keyed: keyed) { screens.retry(slot) }
            } else if stopShown, let model, model.status == .missing, screens.status().state != .connecting {
                PaneStateView(icon: "wifi.slash", text: CopyLine.missingHeading(on: "Mac"), detail: CopyLine.missing("this page", from: screens.status().computer), action: "Try again", keyed: keyed) { app.retry(screens.key) }
                    .testNode("screen.missing", role: "state", label: model.ref.route)
            } else {
                absent
            }
        }
        .screenFields(screens, slot)
        .onAppear { seat.banner = banner }
        // The previous page can take the pane focus while its replacement loads.
        .onChange(of: model?.ref.route == "factory.card" ? model?.tree?.paneFocusOwner : nil, initial: true) { _, id in
            guard keyed, let model, model.ref == seat.ref, let id,
                  router?.pending?.node == nil else { return }
            router?.request(SectionRoute.slot(slot, drawing: model.ref), node: id)
        }
        .onChange(of: model?.tree == nil ? nil : model?.revision, initial: true) { _, drawn in
            if drawn != nil { Interactions.mark("slot " + slot) }
        }
        .onChange(of: seat.unfiltered, initial: true) { _, ref in
            if ref != nil { banner?.show(ScreenRefusal.offline(action: seat.filterWord).text(nil, on: LinkStatus(computer: screens.status().computer))) }
        }
        .onChange(of: seat.isGone ? model?.ref : nil, initial: true) { _, gone in
            if let gone, gone.route != ScreenRoute.doc { screens.leave(gone) }
        }
        .task(id: model.map { Pictures(ref: $0.ref, revision: $0.revision, live: $0.status == .live) }) { await seat.loadPictures() }
        .modifier(ScreenAppear(screens: screens, slot: slot))
        .testNode("screen:\(slot)", role: "screen", label: model.map(Self.words) ?? "closed")
    }

    private func name(_ stop: PluginStop) -> String {
        app.hosts.host(screens.key)?.pluginName(stop.plugin) ?? stop.plugin.capitalized
    }

    private func restart(_ stop: PluginStop) {
        app.hosts.host(screens.key)?.restart(plugin: stop.plugin, banner: banner)
    }

    private func contentTree(_ seat: ScreenSeat, _ tree: SDUINode) -> SDUINode {
        var result = seat.dressed(tree)
        if seat.drawn?.ref.route == "agents.list" {
            // Settings renders the folder tree. The main pane renders setup.
            result.children.removeAll { $0.type == "empty" && $0.id != "noSessions" || $0.node(type: "tree", id: "folders") != nil }
        }
        return result
    }

    private static func words(_ model: ScreenModel) -> String {
        let params = model.ref.params.sorted { $0.key < $1.key }.map { "\($0.key)=\($0.value)" }.joined(separator: "&")
        let status = switch model.status {
        case .loading: "loading"
        case .live: "live"
        case .copy: "copy"
        case .missing: "missing"
        case .stopped(let stop): "stopped:\(stop.state)"
        case .gone: "gone"
        }
        return "\(model.ref.route)?\(params) · \(status) · \(model.revision)\(model.tree == nil ? " · empty" : "")"
    }
}

struct ScreenAppear: ViewModifier {
    let screens: WorkspaceScreens?
    let slot: String

    func body(content: Content) -> some View {
        content.onChange(of: screens?.seat(slot).drawn?.sight, initial: true) { _, sight in
            if sight != nil { screens?.appear(slot) }
        }
    }
}

extension View {
    func screenFields(_ screens: WorkspaceScreens?, _ slot: String) -> some View {
        let type: (@MainActor (String, JSONValue) -> Void)? = if let screens { { screens.seat(slot).drawn?.set($0, $1) } } else { nil }
        return environment(\.screenField, type)
            .environment(\.chatScreen, screens.flatMap { space in
                space.seat(slot).drawn.map { ChatScreen(client: space.client, model: $0, isLocal: WorkspaceKey(space.key).isLocal) }
            })
    }
}

struct ScreenStopStrip: View {
    let stop: PluginStop
    let name: String
    let restart: () -> Void

    @Environment(\.theme) private var theme

    static func height(_ theme: Theme) -> CGFloat { theme.control }

    var body: some View {
        ScreenStrip(
            id: "screen.stopped",
            text: [stop.title(name), stop.reason?.split(separator: "\n").joined(separator: " ")].compactMap(\.self).joined(separator: " · "),
            label: stop.title(name),
            help: stop.lastError,
            tone: stop.isRestarting ? theme.warningInk : theme.dangerInk,
            action: stop.canRestart ? ("Restart", restart) : nil,
        )
    }
}

struct ScreenStrip: View {
    let id: String
    let text: String
    var label: String?
    var help = ""
    let tone: Color
    let action: (label: String, act: () -> Void)?

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.m) {
            Text(text)
                .font(theme.uiSmall)
                .foregroundStyle(theme.text2)
                .lineLimit(1)
                .truncationMode(.tail)
                .help(help)
            Spacer(minLength: theme.spacing.m)
            if let action {
                Button(action.label, action: action.act)
                    .buttonStyle(.plain)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.accentInk)
                    .testNode(id + "/" + action.label.lowercased(), role: "button", label: action.label)
            }
        }
        .padding(.horizontal, theme.gutter)
        .frame(height: ScreenStopStrip.height(theme))
        .background(theme.toneBg(tone))
        .testNode(id, role: "text", label: label ?? text)
    }
}

extension EnvironmentValues {
    @Entry var screenField: (@MainActor (String, JSONValue) -> Void)?
}
