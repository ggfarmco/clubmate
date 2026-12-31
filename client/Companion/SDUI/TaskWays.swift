import SwiftUI

import ClubmateClient
import CompanionKit

/// The header of a page whose object has a state and ways to go on: the title, the state, the ways and what waits to be sent.
struct WaysHeader: View {
    let node: SDUINode
    let context: SDUIContext
    @State private var asked: String?
    @Environment(\.objectQueue) private var queue
    @Environment(\.sduiInset) private var inset
    @Environment(\.horizontalSizeClass) private var sizeClass

    static func fits(_ node: SDUINode) -> Bool {
        node.headerState != nil && node.string("number") != nil && node.string("field") != nil
    }

    private var more: [SDUIChild] {
        let ways = Set(node.headerWays.map(\.id))
        return node.headerButtons.filter { !ways.contains($0.id) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(node.string("title") ?? "")
                .font(.title2.bold())
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityAddTraits(.isHeader)
                .accessibilityIdentifier("page.title")
            if let state = node.headerState, !state.idle { TaskStateLine(state: state) }
            TaskWays(buttons: node.headerWays, wide: PadLayout.on(sizeClass), press: press)
            QueueRows(entries: queue)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, inset)
        .modifier(AskedForm(buttons: node.headerButtons, context: context, asked: $asked))
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Menu("More Actions", systemImage: "ellipsis") {
                    ShowInButton()
                    ForEach(more) { child in
                        Button(child.node.string("label") ?? "", systemImage: child.node.string("icon") ?? "", role: child.node.bool("overflow") == true ? .destructive : nil) { press(child) }
                            .disabled(child.node.bool("disabled") == true)
                    }
                    Divider()
                    MenuEntries(entries: node.titleMenu.filter { !$0.children.isEmpty }) { entry in
                        context.run { await $0.fire(node, .named(entry.action, entry.item.map(JSONValue.string) ?? .null)) }
                    }
                }
            }
        }
    }

    private func press(_ child: SDUIChild) {
        if child.node.askedForm != nil { asked = child.id } else { SDUIPress.run(child.node, context: context, form: nil) }
    }
}

struct TaskStateLine: View {
    let state: SDUIHeaderState

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                place.lineLimit(1)
                words.lineLimit(1)
            }
            VStack(alignment: .leading, spacing: 2) {
                place
                words
            }
        }
        .font(.subheadline)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("task.state")
    }

    private var place: some View {
        Text(state.place.replacingOccurrences(of: "card #", with: "card\u{00a0}#"))
            .fontWeight(.semibold)
    }

    @ViewBuilder
    private var words: some View {
        if let text = state.text, !text.isEmpty {
            Text(text)
                .foregroundStyle(Color.tone(state.tone) ?? Color.captionInk)
        }
    }
}

struct TaskWays: View {
    let lead: SDUIChild?
    let rest: [SDUIChild]
    let wide: Bool
    let press: (SDUIChild) -> Void

    /// Without `leads` the primary button leads; with it the first one does.
    init(buttons: [SDUIChild], wide: Bool, leads: Bool = false, press: @escaping (SDUIChild) -> Void) {
        let lead = leads ? buttons.first : buttons.first { $0.node.string("variant") == "primary" }
        self.lead = lead
        rest = buttons.filter { $0.id != lead?.id }
        self.wide = wide
        self.press = press
    }

    private var quiet: SDUIChild? {
        rest.count == 1 ? rest.first { $0.node.string("variant") == "ghost" } : nil
    }

    var body: some View {
        if lead == nil, rest.isEmpty {
            EmptyView()
        } else if wide {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 24) {
                    if let lead { button(lead) }
                    others
                }
                .fixedSize(horizontal: true, vertical: false)
                VStack(alignment: .leading, spacing: 6) {
                    if let lead { button(lead) }
                    HStack(spacing: 24) { others }
                        .fixedSize(horizontal: true, vertical: false)
                }
                column
            }
        } else {
            column
        }
    }

    private var others: some View {
        ForEach(rest) { way in
            if way.id == quiet?.id {
                quietButton(way)
            } else {
                plain(way) { label(way) }
            }
        }
    }

    private var column: some View {
        VStack(spacing: 6) {
            if let lead { button(lead, whole: true) }
            if let quiet {
                quietButton(quiet)
                    .frame(maxWidth: .infinity)
            } else {
                VStack(spacing: 0) {
                    ForEach(rest) { way in
                        if way.id != rest.first?.id { Divider() }
                        plain(way) {
                            HStack {
                                label(way, brief: true)
                                Spacer(minLength: 8)
                                if asks(way) {
                                    RowChevron(always: true).environment(\.rowFaintInk, .faint)
                                }
                            }
                            .frame(minHeight: 52)
                        }
                    }
                }
                .padding(.horizontal, 12)
            }
        }
    }

    private func button(_ way: SDUIChild, whole: Bool = false) -> some View {
        Button { press(way) } label: {
            Label(title(way), systemImage: icon(way))
                .fontWeight(.semibold)
                .foregroundStyle(off(way) ? AnyShapeStyle(.secondary) : AnyShapeStyle(Color.onAccent))
                .lineLimit(1)
                .frame(maxWidth: whole ? .infinity : nil, minHeight: whole ? 36 : 34)
        }
        .buttonStyle(.glassProminent)
        .buttonBorderShape(.capsule)
        .disabled(off(way))
        .accessibilityIdentifier("way." + way.id)
    }

    private func quietButton(_ way: SDUIChild) -> some View {
        plain(way) {
            Text(title(way))
                .foregroundStyle(Color.captionInk)
                .frame(minHeight: 44)
                .padding(.horizontal, 12)
        }
    }

    private func plain(_ way: SDUIChild, @ViewBuilder label: () -> some View) -> some View {
        Button { press(way) } label: { label().contentShape(.rect) }
            .buttonStyle(.plain)
            .disabled(off(way))
            .opacity(off(way) ? 0.5 : 1)
            .accessibilityIdentifier("way." + way.id)
    }

    private func label(_ way: SDUIChild, brief: Bool = false) -> some View {
        HStack(spacing: 12) {
            Image(systemName: icon(way))
                .font(.subheadline)
                .frame(width: 22)
            VStack(alignment: .leading, spacing: 2) {
                Text(title(way))
                    .lineLimit(1)
                if brief, let help = way.node.string("help"), !help.isEmpty {
                    Text(help)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .multilineTextAlignment(.leading)
                }
            }
        }
        .padding(.vertical, 4)
        .frame(minHeight: 44)
    }

    private func title(_ way: SDUIChild) -> String { way.node.string("label") ?? "" }
    private func icon(_ way: SDUIChild) -> String { way.node.string("icon") ?? "arrow.right" }
    private func off(_ way: SDUIChild) -> Bool { way.node.bool("disabled") == true }

    /// A way that opens a form before it acts: `tap` is an action of this device, here the sheet.
    private func asks(_ way: SDUIChild) -> Bool {
        way.node.askedForm != nil || way.node.string("action") == "tap"
    }
}

/// What waits to be sent, or needs an answer, for the object of a page.
struct QueueRows: View {
    let entries: [ClubmateClient.QueuedAction]
    var bordered = false

    var body: some View {
        ForEach(entries) { entry in
            QueueEntryRow(entry: entry)
                .modifier(QueueGround(bordered: bordered))
        }
    }
}

/// The ground of a row that lies over the page. A page with a ground of the same colour needs the border.
struct QueueGround: ViewModifier {
    var bordered = false

    func body(content: Content) -> some View {
        content
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .background(Color.surface1, in: .rect(cornerRadius: 22))
            .overlay { if bordered { RoundedRectangle(cornerRadius: 22).strokeBorder(Color.border, lineWidth: 1) } }
    }
}

extension EnvironmentValues {
    @Entry var objectQueue: [ClubmateClient.QueuedAction] = []
    @Entry var formSends = false
}

extension ClientHost {
    /// The entries of a workspace that a person should see: one that goes out as usual is not shown.
    func waiting(in screens: WorkspaceScreens?, where fits: (ClubmateClient.QueuedAction) -> Bool) -> [ClubmateClient.QueuedAction] {
        guard let outbox, let screens else { return [] }
        let online = screens.computer.status.state == .online
        return outbox.entries(in: screens.ref).filter { fits($0) && !OutboxWords.onTheWay([$0], online: online) }
    }
}
