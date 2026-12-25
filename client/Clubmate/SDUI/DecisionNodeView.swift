import AppKit
import SwiftUI

import ClubmateKit
import ClubmateShared

@MainActor
@Observable
final class DecisionDesk {
    fileprivate(set) var gate = DecisionGuard()
    fileprivate(set) var key = ""
    fileprivate(set) var rows: [String] = []
    fileprivate(set) var typingIn: String?
    var mark: String?
    var field: String?

    @ObservationIgnored fileprivate var sidebarKeyed: () -> Bool = { false }

    var takes: Bool { gate.takes(key) }
    var typing: Bool { typingIn != nil }

    func typing(_ id: String, _ focused: Bool) {
        if focused {
            typingIn = id
        } else if typingIn == id {
            typingIn = nil
        }
    }

    func leavesToSidebar(_ combo: KeyCombo?) -> Bool {
        combo?.bare == true && sidebarKeyed()
    }
}

extension EnvironmentValues {
    @Entry var decisionDesk: DecisionDesk?
}

struct DecisionNodeView: View {
    let node: SDUINode

    var body: some View {
        if let decision = Decision(node) {
            DecisionPage(decision: decision)
                .id(decision.key)
        }
    }
}

private struct DecisionPage: View {
    let decision: Decision

    @State private var desk = DecisionDesk()
    @State private var seconds = 0
    @State private var bodyHeight: CGFloat = 0
    @State private var viewHeight: CGFloat = 0
    @State private var offset: CGFloat = 0
    @State private var position = ScrollPosition()
    @State private var hovering = false
    @Environment(FormState.self) private var form: FormState?
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(\.sduiClientAction) private var clientAction
    @Environment(\.paneFocus) private var panes
    @Environment(\.keysFocused) private var keysFocused
    @Environment(\.keysRefocus) private var keysRefocus
    @Environment(\.pageBar) private var bar
    @Environment(\.quietKeys) private var quietKeys
    @Environment(\.theme) private var theme

    private static let columnWidth: CGFloat = 720
    private static let palePart: CGFloat = 0.45
    private static let quoteBar: CGFloat = 2
    private static let step: CGFloat = 60
    private static let backKey = KeyCombo("cmd+[")
    private static let copyKey = KeyCombo("cmd+c")

    private var scrolls: Bool { bodyHeight > viewHeight + 1 }

    private var unsent: String? {
        guard let gone = decision.gone, let form else { return nil }
        let texts = gone.fields.compactMap { form.draft($0)?.stringValue?.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty }
        return texts.isEmpty ? nil : texts.joined(separator: "\n")
    }

    private var guarded: SDUIDispatch {
        var guarded = dispatch
        let sink = dispatch.sink
        guarded.sink = { [desk] event in
            await desk.takes ? sink(event) : .success(.null)
        }
        return guarded
    }

    var body: some View {
        VStack(spacing: 0) {
            if let bar {
                PageHeader(bar: bar, title: decision.title) { header }
            } else {
                header
                    .padding(.leading, theme.spacing.l)
                    .padding(.trailing, theme.spacing.xxl)
                    .padding(.vertical, theme.spacing.l)
                theme.border.frame(height: 1)
            }
            if decision.fill {
                column { place }
                    .padding(.top, theme.spacing.section)
                ForEach(decision.body.identifiedChildren) { SDUINodeView(node: $0.node) }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .allowsHitTesting(desk.takes)
                if let error = decision.error { column { errorLine(error) } }
            } else {
                scroll
                column { actions }
                    .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 0)
            }
            column { foot }
                .padding(.vertical, theme.spacing.xl)
                .fixedSize(horizontal: false, vertical: true)
                .allowsHitTesting(desk.takes)
        }
        .font(theme.ui)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .environment(\.sduiGutter, false)
        .environment(\.sduiInsetButtons, false)
        .environment(\.sduiDispatch, guarded)
        .environment(\.decisionDesk, desk)
        .keyMonitor(active: true, gate: true, handle: handle)
        .onChange(of: decision.key, initial: true) { _, key in
            desk.key = key
            desk.sidebarKeyed = { [weak panes] in panes?.inSidebar == true }
        }
        .onChange(of: decision.rows.compactMap(\.id), initial: true) { _, rows in
            desk.rows = rows
            if desk.mark.map(rows.contains) != true { desk.mark = decision.enter }
        }
        .onChange(of: decision.enter) { last, enter in
            if desk.rows.isEmpty || desk.mark == last { desk.mark = enter }
        }
        .task {
            try? await Task.sleep(for: DecisionGuard.hold)
            guard !Task.isCancelled else { return }
            desk.gate.settle(decision.key)
            focusField()
            if !decision.typing, panes?.inSidebar != true { keysRefocus?.take() }
        }
        .onChange(of: decision.typing) { focusField() }
        .task(id: decision.gone) { await leave() }
        .testNode("decision", role: desk.takes ? "page" : "page armed", label: decision.heading ?? decision.title)
    }

    private func column<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        content()
            .frame(maxWidth: Self.columnWidth, alignment: .leading)
            .padding(.horizontal, theme.spacing.section)
            .frame(maxWidth: .infinity)
    }

    private var backKey: String { decision.fill || desk.typing ? "⌘[" : "esc" }

    private var header: some View {
        HStack(spacing: theme.spacing.xl) {
            Button(action: back) {
                HStack(spacing: theme.spacing.m) {
                    Image(systemName: "chevron.left")
                        .font(theme.uiSmall)
                    Text(decision.back)
                        .lineLimit(1)
                        .truncationMode(.label)
                    if !quietKeys { KeyCapLabel(label: backKey) }
                }
                .foregroundStyle(theme.text2)
                .padding(.horizontal, theme.spacing.l)
                .frame(height: theme.control)
                .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering ? theme.pressed : theme.hover))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .focusable(false)
            .onHover { hovering = $0 }
            .help(quietKeys ? KeyEntryLabel.tooltip(decision.back, key: backKey) : decision.back)
            .testNode("decision.back", role: "button", label: decision.back)
            Text(decision.title)
                .font(theme.title)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .fixedSize()
            if let count = decision.count {
                Text(count)
                    .foregroundStyle(theme.muted)
                    .lineLimit(1)
                    .fixedSize()
            }
            Spacer(minLength: 0)
            if let later = decision.later { DecisionLinkView(link: later, dispatch: dispatch) }
        }
        .font(theme.ui)
    }

    private var scroll: some View {
        ScrollViewReader { proxy in
            ScrollView {
                column {
                    VStack(alignment: .leading, spacing: theme.spacing.xl) {
                        place
                        if let heading = decision.heading {
                            Text(heading)
                                .font(theme.page)
                                .foregroundStyle(theme.foreground)
                                .textSelection(.enabled)
                                .fixedSize(horizontal: false, vertical: true)
                                .padding(.bottom, theme.spacing.s)
                                .testNode("decision.heading", role: "text", label: heading)
                        }
                        if let notice = decision.notice {
                            Label(notice, systemImage: "clock")
                                .foregroundStyle(theme.warningInk)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        if let unsent { lost(unsent) }
                        ForEach(decision.body.identifiedChildren) { child in
                            SDUINodeView(node: child.node)
                        }
                        .allowsHitTesting(desk.takes)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(.top, theme.spacing.section)
                .padding(.bottom, theme.spacing.xxl)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { bodyHeight = $0 }
            }
            .environment(\.scrollProxy, proxy)
            .scrollPosition($position)
            .onScrollGeometryChange(for: CGFloat.self) { $0.contentOffset.y } action: { _, now in offset = now }
        }
        .frame(maxHeight: max(bodyHeight, 1))
        .clipped()
        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { viewHeight = $0 }
        .layoutPriority(1)
    }

    private var place: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xl) {
            HStack(spacing: theme.spacing.l) {
                if let icon = decision.icon {
                    Image(systemName: SymbolName.resolve(icon))
                        .foregroundStyle(theme.tone(decision.tone) ?? theme.muted)
                }
                if let place = decision.place {
                    Text(place)
                        .foregroundStyle(theme.text2)
                        .lineLimit(1)
                        .truncationMode(.label)
                        .help(place)
                }
                Spacer(minLength: theme.spacing.xl)
                if let open = decision.open { DecisionLinkView(link: open, dispatch: dispatch) }
            }
            if let crumb = decision.crumb {
                Text(crumb)
                    .foregroundStyle(theme.text2)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .font(theme.ui)
    }

    private func lost(_ text: String) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.xl) {
            Text("Your text was not sent:")
                .foregroundStyle(theme.text2)
            HStack(spacing: theme.spacing.xl) {
                theme.borderStrong.frame(width: Self.quoteBar)
                Text(text)
                    .foregroundStyle(theme.foreground)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .fixedSize(horizontal: false, vertical: true)
            .testNode("decision.unsent", role: "text", label: text)
        }
        .font(theme.ui)
    }

    private func errorLine(_ error: String) -> some View {
        Label(error, systemImage: "exclamationmark.triangle")
            .font(theme.ui)
            .foregroundStyle(theme.dangerInk)
            .textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
            .testNode("decision.error", role: "text", label: error)
    }

    private var actions: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xl) {
            if scrolls { theme.border.frame(height: 1) }
            if let error = decision.error { errorLine(error) }
            if decision.gone != nil, unsent == nil {
                Text("Next request in \(max(seconds, 1)) s.")
                    .font(theme.ui)
                    .foregroundStyle(theme.text2)
            }
            row
                .allowsHitTesting(desk.takes)
                .opacity(desk.takes ? 1 : Self.palePart)
        }
    }

    @ViewBuilder private var row: some View {
        let children = decision.actions.identifiedChildren
        if children.allSatisfy({ $0.node.type == "button" }) {
            FlowLayout(spacing: theme.spacing.l) {
                ForEach(children) { child in
                    SDUINodeView(node: unsent == nil ? child.node : primary(child.node))
                }
                if let unsent {
                    SDUINodeView(node: SDUINode(type: "button", id: "decision.copy", props: ["label": .string("Copy my text"), "copy": .string(unsent), "variant": .string("secondary"), "hint": .string("cmd+c")]))
                }
                if let picked = form?.pickedLabel {
                    Text(picked)
                        .font(theme.ui)
                        .foregroundStyle(theme.muted)
                        .frame(height: theme.control)
                }
            }
        } else {
            ForEach(children) { SDUINodeView(node: $0.node) }
        }
    }

    private func primary(_ button: SDUINode) -> SDUINode {
        var button = button
        button.props["variant"] = .string("primary")
        return button
    }

    private var foot: some View {
        HStack(spacing: theme.spacing.l) {
            ForEach(decision.foot.identifiedChildren) { child in
                switch child.node.type {
                case "spacer": Spacer(minLength: theme.spacing.xl)
                case "icon": Image(systemName: SymbolName.resolve(child.node.string("name") ?? "")).foregroundStyle(theme.muted)
                case "button": DecisionLinkView(link: DecisionLink(child.node), dispatch: dispatch, underlined: true)
                default: SDUINodeView(node: child.node)
                }
            }
        }
        .font(theme.uiSmall)
    }

    private func focusField() {
        guard decision.typing, desk.takes, !decision.fill else { return }
        guard desk.typing || !(NSApp.keyWindow?.firstResponder is NSText) else { return }
        desk.field = decision.field
    }

    private func leave() async {
        guard let gone = decision.gone, unsent == nil else { return }
        seconds = Int(gone.after.rounded(.up))
        while seconds > 0 {
            try? await Task.sleep(for: .seconds(1))
            guard !Task.isCancelled else { return }
            seconds -= 1
        }
        dispatch(gone.node, .click)
    }

    private func back() {
        _ = clientAction?(SDUIClientAction.closeDecision)
    }

    private func handle(_ event: NSEvent) -> Bool {
        let typing = event.window?.firstResponder is NSTextView
        let press = press(event, typing: typing)
        if desk.gate.drops(press, repeats: event.isARepeat, on: decision.key) { return true }
        if let link = [decision.later, decision.open].compactMap(\.self).first(where: { fires($0.key, event) }) {
            dispatch(link.node, .click)
            return true
        }
        if Self.backKey?.fires(on: event, overMenu: true) == true {
            back()
            return true
        }
        if let unsent, !typing, Self.copyKey?.fires(on: event, overMenu: true) == true {
            Clipboard.copy(unsent)
            return true
        }
        guard panes?.inSidebar != true, event.modifierFlags.intersection([.command, .control, .option, .shift]).isEmpty else { return false }
        if event.keyCode == Keys.esc { return leaves(event, typing: typing) }
        return !typing && !keysFocused && moves(event)
    }

    private func press(_ event: NSEvent, typing: Bool) -> DecisionGuard.Press {
        if [Keys.enter, Keys.pad].contains(event.keyCode) { return .answer }
        if event.keyCode == Keys.esc || Self.backKey?.fires(on: event, overMenu: true) == true { return .free }
        if decision.freeKeys.contains(where: { fires($0, event) }) { return .free }
        if decision.answerKeys.contains(where: { fires($0, event) }) { return .answer }
        guard !typing else { return .other }
        if event.keyCode == Keys.space { return .answer }
        return !desk.takes && event.modifierFlags.intersection([.command, .control]).isEmpty ? .answer : .other
    }

    private func fires(_ key: String?, _ event: NSEvent) -> Bool {
        ShortcutOverrides.shared.combos(key, slot: dispatch.slot).contains { $0.fires(on: event) }
    }

    private func leaves(_ event: NSEvent, typing: Bool) -> Bool {
        if typing, !desk.typing { return false }
        if (event.window?.firstResponder as? NSTextInputClient)?.hasMarkedText() == true { return false }
        if let cancel = decision.cancel {
            dispatch(cancel.node, .click)
            return true
        }
        guard !typing else { return false }
        back()
        return true
    }

    private func moves(_ event: NSEvent) -> Bool {
        switch event.keyCode {
        case Keys.enter, Keys.pad:
            guard let button = decision.button(desk.mark ?? decision.enter) else { return false }
            ButtonPress(node: button, dispatch: guarded, form: form, client: clientAction, desk: desk).click()
        case Keys.up, Keys.down:
            let way = event.keyCode == Keys.down ? 1 : -1
            if desk.rows.count > 1, let mark = desk.mark, let index = desk.rows.firstIndex(of: mark) {
                desk.mark = desk.rows[min(max(index + way, 0), desk.rows.count - 1)]
                return true
            }
            if let form, let next = decision.question(from: form.openChoice, by: way) {
                form.openChoice = next
                return true
            }
            return scroll(by: CGFloat(way) * Self.step)
        case Keys.pageUp: return scroll(by: -viewHeight * 0.9)
        case Keys.pageDown: return scroll(by: viewHeight * 0.9)
        default: return false
        }
        return true
    }

    private func scroll(by delta: CGFloat) -> Bool {
        guard scrolls, !decision.fill else { return false }
        position.scrollTo(y: min(max(offset + delta, 0), bodyHeight - viewHeight))
        return true
    }

    private enum Keys {
        static let enter: UInt16 = 36
        static let pad: UInt16 = 76
        static let space: UInt16 = 49
        static let esc: UInt16 = 53
        static let down: UInt16 = 125
        static let up: UInt16 = 126
        static let pageUp: UInt16 = 116
        static let pageDown: UInt16 = 121
    }
}

private struct DecisionLinkView: View {
    let link: DecisionLink?
    let dispatch: SDUIDispatch
    var underlined = false

    @State private var hovering = false
    @Environment(\.quietKeys) private var quietKeys
    @Environment(\.theme) private var theme

    private var key: String? { ShortcutOverrides.shared.label(link?.key, slot: dispatch.slot) }

    var body: some View {
        if let link {
            Button { dispatch(link.node, .click) } label: {
                HStack(spacing: theme.spacing.m) {
                    Text(link.label)
                        .underline(underlined, color: theme.borderStrong)
                        .foregroundStyle(hovering ? theme.foreground : theme.text2)
                        .lineLimit(1)
                    if let key, !quietKeys {
                        Text(key)
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.muted)
                    }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .fixedSize()
            .onHover { hovering = $0 }
            .help(quietKeys ? KeyEntryLabel.tooltip(link.label, key: key) : "")
            .testNode(link.id, role: "button", label: link.label)
        }
    }
}
