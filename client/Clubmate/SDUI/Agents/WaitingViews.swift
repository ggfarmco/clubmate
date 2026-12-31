import SwiftUI

import ClubmateKit
import ClubmateShared

extension EnvironmentValues {
    @Entry var chatHeight: CGFloat?
}

/// Measures the column that holds a transcript, for what stands under it.
struct ChatHeight: ViewModifier {
    let on: Bool

    @State private var height: CGFloat?

    func body(content: Content) -> some View {
        content
            .onGeometryChange(for: CGFloat?.self) { on ? $0.size.height : nil } action: { height = $0 }
            .environment(\.chatHeight, height)
    }
}

struct WaitingNodeView: View {
    let node: SDUINode

    @State private var width: CGFloat = 0
    @State private var height: CGFloat = 0
    @State private var cut: Set<String> = []
    @State private var cursor: WaitingStop?
    @State private var held = false
    // Only the keys bring the focus here: a click on a row leaves it in the composer.
    @State private var entering = false
    @State private var nudge = WaitingNudge()
    @FocusState private var focused: Bool
    @Environment(\.theme) private var theme
    @Environment(\.chatHeight) private var chat
    @Environment(\.composerFocusSlot) private var focusSlot
    @Environment(\.focusRouter) private var router
    @Environment(\.agentsFocus) private var agentsFocus
    @Environment(\.sduiDispatch) private var dispatch

    private var column: AgentsColumn? { agentsFocus == nil ? nil : AgentsColumn(slot: focusSlot) }
    private var limit: CGFloat? { chat.map { $0 * SDUIWaiting.share } }

    private func opened(_ row: SDUIWaitingRow) -> Bool {
        folds(row) && MessageExpansion.shared.expanded.contains(row.id)
    }

    private func folds(_ row: SDUIWaitingRow) -> Bool {
        row.foreign || row.more || cut.contains(row.id)
    }

    private var stops: [WaitingStop] {
        node.identifiedChildren.flatMap { child in
            guard let row = SDUIWaitingRow(child.node) else {
                return [WaitingStop(row: child.id, lands: false)] + child.node.children.filter { $0.type == "button" }.compactMap(\.id).map { WaitingStop(row: child.id, button: $0) }
            }
            let buttons = row.foreign && !opened(row) ? [] : row.buttons.compactMap(\.id)
            return [WaitingStop(row: row.id, lands: folds(row))] + buttons.map { WaitingStop(row: row.id, button: $0) }
        }
    }

    var body: some View {
        let stops = stops
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    ForEach(node.identifiedChildren) { child in
                        if let row = SDUIWaitingRow(child.node) {
                            WaitingRowView(row: row, open: opened(row), folds: folds(row), width: width, limit: limit, cursor: focused ? cursor : nil, nudge: nudge) { hidden in
                                if hidden { cut.insert(row.id) } else { cut.remove(row.id) }
                            }
                            .id(row.id)
                        } else {
                            WaitingHead(node: child.node, cursor: focused ? cursor : nil)
                                .id(child.id)
                        }
                    }
                }
                .environment(\.theme, theme.withoutGutter())
                .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
                // The mark of a row is wider than the row, and the scroll view cuts at its edge.
                .padding(.horizontal, theme.spacing.s + theme.focusRing)
                .padding(.vertical, theme.focusRing)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
            }
            .scrollBounceBehavior(.basedOnSize)
            .frame(height: min(height, limit ?? .infinity))
            .clipped()
            .onChange(of: cursor) { _, cursor in
                if focused, let cursor { proxy.scrollTo(cursor.row) }
            }
        }
        .padding(.horizontal, theme.gutter * 2 - theme.spacing.s - theme.focusRing)
        .padding(.vertical, theme.spacing.s)
        .background(KeepsTyping())
        .focusable(entering)
        .focusEffectDisabled()
        .focused($focused)
        .reportsFocus(.field, focused, slot: focusSlot)
        .keyMonitor(active: focused, fallback: true, handle: key)
        .onFocusPending(router, initial: true) {
            guard let column, router?.take((focusSlot ?? column.slot) + AgentsKeys.queueSuffix) == true else { return }
            cursor = WaitingStop.step(1, from: nil, in: stops)
            entering = true
            Task { focused = true }
        }
        .onChange(of: focused) { _, now in
            if now {
                held = true
            } else {
                entering = false
                // The view goes away with its focus: onDisappear reads held after the focus is gone.
                Task { held = focused }
            }
        }
        .onChange(of: stops) { old, new in
            cursor = WaitingStop.follow(cursor, from: old, to: new)
        }
        .onDisappear { if held { leave() } }
    }

    /// The last message went while the keys were here. A change of session gives the keys away itself.
    private func leave() {
        guard let column, let agentsFocus, let tree = agentsFocus.store.slot(focusSlot ?? column.slot)?.tree,
              let id = node.id, tree.firstNode(type: "waiting") == nil,
              tree.firstNode(type: "transcript")?.id.map(ComposerDrafts.session(of:)) == ComposerDrafts.session(of: id) else { return }
        up(column, agentsFocus)
    }

    private func up(_ column: AgentsColumn, _ focus: AgentsFocus) {
        focus.apply(.focus(focus.layout.transcripts.contains(column) ? .transcript(column) : .composer(column)))
    }

    private func key(_ event: NSEvent) -> Bool {
        guard let column, let agentsFocus, event.modifierFlags.intersection([.command, .control, .option]).isEmpty else { return false }
        let shift = event.modifierFlags.contains(.shift)
        switch event.keyCode {
        case 48:
            if let next = WaitingStop.step(shift ? -1 : 1, from: cursor, in: stops) {
                cursor = next
            } else if shift {
                up(column, agentsFocus)
            } else {
                agentsFocus.apply(.focus(.composer(column)))
            }
        case 49, 36, 76:
            press()
        case 125: read(1)
        case 126: read(-1)
        default: return false
        }
        return true
    }

    private func press() {
        guard let cursor else { return }
        guard let id = cursor.button else {
            if cursor.lands { MessageExpansion.shared.toggle(cursor.row) }
            return
        }
        let buttons = node.identifiedChildren.flatMap { SDUIWaitingRow($0.node)?.buttons ?? $0.node.children }
        guard let button = buttons.first(where: { $0.id == id }) else { return }
        ButtonPress(node: button, dispatch: dispatch, form: nil).click()
    }

    private func read(_ delta: CGFloat) {
        guard let cursor, let row = node.identifiedChildren.lazy.compactMap({ SDUIWaitingRow($0.node) }).first(where: { $0.id == cursor.row }), opened(row) else { return }
        nudge = WaitingNudge(row: row.id, delta: delta * theme.rowLine * 2, serial: nudge.serial + 1)
    }
}

/// A click here would give the first responder to the window's hosting view and end the typing in the composer.
private struct KeepsTyping: NSViewRepresentable {
    func makeNSView(context: Context) -> KeepsTypingView { KeepsTypingView() }
    func updateNSView(_ view: KeepsTypingView, context: Context) {}
}

private final class KeepsTypingView: NSView {
    private var monitor: Any?

    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard window != nil, monitor == nil else { return }
        monitor = LocalEvents.monitor([.leftMouseDown]) { [weak self] event in
            self?.pressed(event)
            return false
        }
    }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        super.viewWillMove(toWindow: newWindow)
        guard newWindow == nil, let monitor else { return }
        NSEvent.removeMonitor(monitor)
        self.monitor = nil
    }

    private func pressed(_ event: NSEvent) {
        guard let window, event.window === window, bounds.contains(convert(event.locationInWindow, from: nil)),
              let field = window.firstResponder as? NSTextView, field.isEditable else { return }
        Task { @MainActor in
            // A selection in the open text keeps the focus it took.
            guard window.firstResponder === window.contentView || window.firstResponder === window, field.window === window else { return }
            window.makeFirstResponder(field)
        }
    }
}

/// ↑ and ↓ scroll the text of the row that the cursor is on.
private struct WaitingNudge: Equatable {
    var row = ""
    var delta: CGFloat = 0
    var serial = 0
}

private struct WaitingHead: View {
    let node: SDUINode
    let cursor: WaitingStop?

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(spacing: theme.spacing.l) {
            ForEach(node.identifiedChildren) { child in
                if child.node.type == "button" {
                    WaitingButton(node: child.node, cursor: cursor)
                } else {
                    Text(child.node.string("text") ?? "")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                    Spacer(minLength: 0)
                }
            }
        }
        .frame(minHeight: theme.control)
    }
}

private struct WaitingButton: View {
    let node: SDUINode
    let cursor: WaitingStop?

    @Environment(\.theme) private var theme

    var body: some View {
        SDUINodeView(node: node)
            .equatable()
            .fixedSize()
            .overlay {
                if cursor?.button != nil, cursor?.button == node.id {
                    RoundedRectangle(cornerRadius: theme.radius.m).stroke(theme.accent, lineWidth: theme.focusRing).padding(.horizontal, -theme.spacing.s)
                }
            }
    }
}

private struct WaitingRowView: View {
    let row: SDUIWaitingRow
    let open: Bool
    let folds: Bool
    let width: CGFloat
    let limit: CGFloat?
    let cursor: WaitingStop?
    let nudge: WaitingNudge
    let cutChanged: (Bool) -> Void

    @State private var hovering = false
    @State private var scroll = ScrollPosition()
    @State private var offset: CGFloat = 0
    @State private var wanted: CGFloat = 0
    @State private var given: CGFloat = 0
    @Environment(\.theme) private var theme

    private var narrow: Bool { width > 0 && width < SDUIWaiting.toAgentFrom * theme.uiSize / Theme.baseSize }
    private var lead: CGFloat { theme.uiSize * 1.5 }
    private var here: Bool { cursor?.row == row.id }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let reason = row.reason {
                small(reason)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.top, theme.spacing.m)
            }
            if row.foreign || narrow {
                line
                if !row.foreign { actions.padding(.leading, folds ? lead : 0) }
            } else {
                HStack(spacing: theme.spacing.xl) {
                    line
                    actions
                }
            }
            if open {
                text
                if row.foreign { note.padding(.leading, narrow ? 0 : lead) }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .onChange(of: wanted > given + 0.5) { _, cut in cutChanged(cut) }
    }

    private func small(_ words: String) -> some View {
        Text(words)
            .font(theme.uiSmall)
            .foregroundStyle(theme.muted)
    }

    @ViewBuilder private var line: some View {
        if folds {
            Button { MessageExpansion.shared.toggle(row.id) } label: {
                HStack(spacing: 0) {
                    DisclosureChevron(expanded: open)
                        .foregroundStyle(hovering ? theme.foreground : theme.muted)
                        .frame(width: lead, alignment: .leading)
                    if open { head } else { start }
                }
                .frame(maxWidth: .infinity, minHeight: theme.control, alignment: .leading)
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering ? theme.hover : .clear).padding(.horizontal, -theme.spacing.s))
                .overlay {
                    if here, cursor?.button == nil {
                        RoundedRectangle(cornerRadius: theme.radius.m).stroke(theme.accent, lineWidth: theme.focusRing).padding(.horizontal, -theme.spacing.s)
                    }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .focusable(false)
            .onHover { hovering = $0 }
            .accessibilityLabel([row.title, row.start, row.meta()].compactMap { $0 }.joined(separator: ", "))
            .accessibilityValue(open ? "Expanded" : "Collapsed")
        } else {
            start.frame(maxWidth: .infinity, minHeight: theme.control, alignment: .leading)
        }
    }

    private var start: some View {
        HStack(spacing: theme.spacing.m) {
            if let from = row.from {
                AtMostWidth(SDUIWaiting.nameWidth(width, timing: row.timing != nil && !narrow)) {
                    HStack(spacing: theme.spacing.s) {
                        small(SDUIWaiting.from).fixedSize()
                        small(from).truncationMode(.tail).help(from)
                        if !narrow { small(SDUIWaiting.toAgent).fixedSize() }
                    }
                    .lineLimit(1)
                }
                .padding(.trailing, theme.spacing.xs)
                .layoutPriority(1)
            } else if let by = row.by {
                small(by).fixedSize().padding(.trailing, theme.spacing.xs)
            }
            if !row.start.isEmpty {
                Text(row.start)
                    .font(theme.ui)
                    .foregroundStyle(hovering ? theme.foreground : theme.text2)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { given = $0 }
                    .background {
                        Text(row.start).font(theme.ui).lineLimit(1).fixedSize().hidden()
                            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { wanted = $0 }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            if let meta = row.meta(timing: !narrow) {
                small(meta).lineLimit(1).fixedSize()
            }
        }
    }

    @ViewBuilder private var head: some View {
        let title = small(row.title)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
        if narrow {
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                title
                if let meta = row.meta() { small(meta) }
            }
            .padding(.bottom, theme.spacing.xs)
        } else {
            HStack(spacing: theme.spacing.m) {
                title
                if let meta = row.meta() { small(meta).fixedSize() }
            }
        }
    }

    private var text: some View {
        CappedScroll(limit: SDUIWaiting.textHeight(line: theme.rowLine, limit: limit.map(Double.init), around: theme.control * 3)) {
            Text(row.text)
                .font(theme.ui)
                .foregroundStyle(theme.text2)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .scrollPosition($scroll)
        .onScrollGeometryChange(for: CGFloat.self) { $0.contentOffset.y } action: { offset = $1 }
        .onChange(of: nudge) { _, nudge in
            if nudge.row == row.id { scroll.scrollTo(y: max(0, offset + nudge.delta)) }
        }
        .padding(.leading, lead)
        .padding(.bottom, theme.spacing.s)
    }

    private var actions: some View {
        HStack(spacing: theme.spacing.xl) {
            ForEach(row.buttons, id: \.id) { WaitingButton(node: $0, cursor: cursor) }
        }
    }

    @ViewBuilder private var note: some View {
        let words = small(row.note ?? "").fixedSize(horizontal: false, vertical: true)
        if narrow || row.reason != nil {
            words
            actions
        } else {
            HStack(spacing: theme.spacing.l) {
                words
                Spacer(minLength: 0)
                actions
            }
            .frame(minHeight: theme.control)
        }
    }
}
