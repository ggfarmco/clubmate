import SwiftUI

import ClubmateClient
import CompanionKit

/// The card over the composer after a discussion changed its task. Its ways are the ones of the task's page, without the way to this chat.
struct TaskAgreedCard: View {
    let discussion: SessionDiscussion
    let space: AgreedCard.Space
    let folded: Bool
    let context: PluginContext
    let screens: WorkspaceScreens
    let changes: () -> Void
    @State private var seat: ScreenSeat
    @State private var asked: String?
    @Environment(ClientHost.self) private var host

    private static let openTalk = "open-discussion"

    init(discussion: SessionDiscussion, space: AgreedCard.Space, folded: Bool, context: PluginContext, screens: WorkspaceScreens, changes: @escaping () -> Void) {
        self.discussion = discussion
        self.space = space
        self.folded = folded
        self.context = context
        self.screens = screens
        self.changes = changes
        _seat = State(initialValue: ScreenSeat(screens))
    }

    private var ref: ScreenRef {
        ScreenRef(workspace: screens.ref, route: CompanionKit.ScreenRoute.backlogTask, params: ["id": String(discussion.task)])
    }

    private var ways: [SDUIChild] {
        guard let model = seat.drawn, let tree = model.tree else { return [] }
        let marked = screens.computer.routes.marked(tree, of: ref.route, open: model.section, on: screens.computer.status).tree
        let ways = marked.firstNode(type: "header")?.headerWays ?? []
        return ways.contains { $0.id == Self.openTalk } ? ways.filter { $0.id != Self.openTalk } : []
    }

    private var sdui: SDUIContext {
        SDUIContext(slot: "backlog.main", send: { [seat] in seat.send($0, $1, $2) }, open: { _ in }, draft: { [seat] in seat.drawn?.set($0, $1) })
    }

    var body: some View {
        let queued = host.waiting(in: screens) { $0.object == Destination.activity(task: discussion.task) }
        DockCard(neutral: true) {
            VStack(alignment: .leading, spacing: 10) {
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("#\(discussion.task) is updated")
                            .font(.subheadline.weight(.semibold))
                        if space == .held {
                            Text("Choose what's next after this request.")
                                .font(.footnote)
                                .foregroundStyle(Color.captionInk)
                        }
                    }
                    Spacer(minLength: 0)
                    if space != .held {
                        Button("See changes", action: changes)
                            .font(.subheadline)
                            .buttonStyle(.borderless)
                            .accessibilityIdentifier("agreed.changes")
                    }
                }
                ForEach(queued) { QueueEntryRow(entry: $0) }
                if space == .full, !folded, queued.allSatisfy(\.needsAnswer) {
                    TaskWays(buttons: ways, wide: false, leads: true) { way in
                        if way.node.askedForm != nil { asked = way.id } else { SDUIPress.run(way.node, context: sdui, form: nil) }
                    }
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
        }
        .modifier(AskedForm(buttons: ways, context: sdui, asked: $asked))
        .modifier(ScreenAsks(seat: seat))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("agreed.card")
        .onChange(of: ref, initial: true) { _, ref in
            seat.move = moved
            seat.open(ref)
        }
        .onDisappear { seat.close() }
    }

    private func moved(_ move: ScreenSeat.Move) {
        guard case .follow(let destination, let key, _) = move, !context.navigation.isTop(destination) else { return }
        context.navigation.follow(destination, in: key)
    }
}
