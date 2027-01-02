import SwiftUI
import UIKit

import ClubmateShared
import CompanionKit

@MainActor
@Observable
final class DecisionDesk {
    struct Press: Equatable {
        let id: String
        let count: Int
    }

    struct Focus: Equatable {
        let id: String
        let on: Bool
        let count: Int
    }

    private(set) var gate = DecisionGuard()
    private(set) var key = ""
    private(set) var pressed: Press?
    private(set) var asksFocus: Focus?
    private(set) var typingIn: String?
    var mark: String?
    var sending: String?
    let page: Bool

    @ObservationIgnored private var free: Set<String> = []
    @ObservationIgnored private var forms: [String: SDUIFormState] = [:]
    @ObservationIgnored private var count = 0

    init(page: Bool = false) {
        self.page = page
    }

    var takes: Bool { gate.takes(key) }

    func form(_ id: String?) -> SDUIFormState {
        let id = id ?? ""
        if let form = forms[id] { return form }
        let form = SDUIFormState()
        forms[id] = form
        return form
    }

    func show(_ decision: Decision) {
        if key != decision.key { typingIn = nil }
        key = decision.key
        free = decision.freeNodes
    }

    func settle(_ key: String) {
        gate.settle(key)
    }

    func allows(_ node: String) -> Bool {
        takes || free.contains(node)
    }

    func press(_ id: String) {
        guard takes else { return }
        count += 1
        pressed = Press(id: id, count: count)
    }

    func focus(_ id: String, _ on: Bool) {
        count += 1
        asksFocus = Focus(id: id, on: on, count: count)
    }

    func typing(_ id: String?, _ focused: Bool) {
        if focused {
            typingIn = id
        } else if typingIn == id {
            typingIn = nil
        }
    }
}

extension EnvironmentValues {
    @Entry var askDocStep: ((DecisionAskDoc) -> AnyView)?
}

struct DecisionNode: View {
    let node: SDUINode
    let context: SDUIContext

    var body: some View {
        if let decision = Decision(node) {
            if decision.page {
                DecisionOwnPage(node: node, decision: decision, context: context)
                    .id(decision.key)
            } else {
                DecisionPage(decision: decision, context: context)
                    .id(decision.key)
            }
        } else {
            SDUIPlaceholder(type: node.type)
        }
    }
}

struct DecisionPage: View {
    let decision: Decision
    let context: SDUIContext

    @State private var seconds = 0
    @State private var settled = false
    @State private var viewHeight = 0.0
    @State private var room = 0.0
    @State private var bodyHeight = 0.0
    @State private var offset = 0.0
    @State private var position = ScrollPosition()
    @State private var scroll = PageScroll()
    @Environment(\.pageParts) private var framed
    @Environment(DecisionDesk.self) private var desk: DecisionDesk?
    @Environment(AppNavigation.self) private var navigation: AppNavigation?
    @Environment(\.sduiForm) private var form
    @Environment(\.sduiKeys) private var keys
    @Environment(\.askDocStep) private var askDocStep
    @Environment(SDUISends.self) private var sends: SDUISends?
    @Environment(\.horizontalSizeClass) private var sizeClass

    private static let columnWidth = 720.0
    private static let docWidth = 780.0
    private static let returnKey = UInt16(36)
    private static let docInset = 24.0
    private static let palePart = 0.45
    private static let step = 60.0

    private var pad: Bool { PadLayout.on(sizeClass) }
    /// A page of the iPad takes the whole width; a request that comes over the work keeps its column.
    private var wide: Bool { pad && decision.page && context.layout != .card }
    private var takes: Bool { desk?.takes != false }
    private var typing: Bool { desk?.typingIn != nil }
    private var commands: [String] {
        guard typing || decision.askDoc != nil else { return [] }
        return decision.freeKeys + (typing ? ["esc"] + decision.answerKeys.filter { KeyCombo($0)?.keyCode == Self.returnKey } : [])
    }
    private var formShown: Bool { !pad && !decision.page && decision.cancel != nil }
    private var parts: PageParts? { decision.page && framed?.number != nil ? framed : nil }
    private var failed: String? { decision.page ? sends?.failed : nil }
    private var title: String { formShown ? decision.form?.title ?? decision.title : decision.title }

    private var unsent: String? {
        guard let gone = decision.gone, let form else { return nil }
        let texts = gone.fields.compactMap { form.draft($0)?.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty }
        return texts.isEmpty ? nil : texts.joined(separator: "\n")
    }

    private var buttons: [SDUINode] {
        decision.actions.children.filter { button in button.string("showsWith").map { form?.values[$0] != nil } ?? true }
    }

    var body: some View {
        page
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .onGeometryChange(for: Double.self) { $0.size.height } action: { room = $0 }
            .environment(\.sduiInset, 0)
            .environment(\.sduiInScroll, true)
            .environment(\.pageScroll, scroll)
            .modifier(DecisionKeys(on: pad, listens: !typing && decision.askDoc == nil, settled: desk?.takes == true, commands: commands, press: press))
            .modifier(DecisionTitle(parts: parts, scroll: scroll, context: context, title: title, count: decision.count))
            .navigationBarBackButtonHidden(formShown)
            .toolbar { bar }
            .onChange(of: decision.rows.compactMap(\.id), initial: true) { _, rows in
                if desk?.mark.map(rows.contains) != true { desk?.mark = nil }
            }
            .task(id: takes) { focusStep() }
            .background(PushSettled(again: true) {
                settled = true
                focusStep()
            })
            .onDisappear {
                settled = false
                if let field = desk?.typingIn { desk?.focus(field, false) }
            }
            .onChange(of: decision.typing) { focusStep() }
            .task(id: decision.gone) { await leave() }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier(takes ? "decision" : "decision.armed")
    }

    @ToolbarContentBuilder
    private var bar: some ToolbarContent {
        if formShown, let cancel = decision.cancel {
            ToolbarItem(placement: .topBarLeading) {
                Button(cancel.label) { fire(cancel) }
            }
        } else if pad, !decision.page, let navigation, navigation.detail(navigation.listTab).count <= 1 {
            ToolbarItem(placement: .topBarLeading) {
                Button(decision.back, systemImage: "chevron.backward") { navigation.pop() }
                    .accessibilityIdentifier("decision.back")
            }
        }
        if let later = decision.later, !formShown {
            ToolbarItem(placement: .topBarTrailing) {
                Button(later.label) { fire(later) }
                    .accessibilityIdentifier("decision.later")
            }
        }
    }

    @ViewBuilder
    private var page: some View {
        if let ask = decision.askDoc, let askDocStep {
            VStack(spacing: 0) {
                VStack(alignment: .leading, spacing: 12) {
                    place
                    if let error = decision.error { errorLine(error) }
                }
                .frame(maxWidth: Self.docWidth, alignment: .leading)
                .padding(.horizontal, Self.docInset)
                .padding(.vertical, 8)
                .frame(maxWidth: .infinity, alignment: .leading)
                askDocStep(ask)
                    .allowsHitTesting(takes)
            }
        } else if decision.rests {
            ScrollView {
                column { content }
                    .padding(.vertical, 16)
                    .frame(maxWidth: .infinity, minHeight: viewHeight)
            }
            .onGeometryChange(for: Double.self) { $0.size.height - $0.safeAreaInsets.top - $0.safeAreaInsets.bottom } action: { viewHeight = $0 }
            .glassFoot { actions }
        } else {
            ScrollView {
                column { content }
                    .padding(.top, 8)
                    .padding(.bottom, 24)
                    .onGeometryChange(for: Double.self) { $0.size.height } action: { bodyHeight = $0 }
            }
            .scrollPosition($position)
            .scrollDismissesKeyboard(.interactively)
            .onScrollGeometryChange(for: Double.self) { $0.contentOffset.y + $0.contentInsets.top } action: { _, now in offset = now }
            .onScrollGeometryChange(for: Double.self) { $0.containerSize.height - $0.contentInsets.top - $0.contentInsets.bottom } action: { _, now in viewHeight = now }
            .glassFoot { actions }
        }
    }

    private func column<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 12, content: content)
            .frame(maxWidth: wide ? .infinity : Self.columnWidth, alignment: .leading)
            .padding(.horizontal, wide ? PadLayout.margin : 20)
            .frame(maxWidth: .infinity)
    }

    @ViewBuilder
    private var content: some View {
        if formShown, let step = decision.form {
            if let crumb = decision.crumb { Text(crumb) }
            if let error = decision.error { errorLine(error) }
            DecisionFormView(form: step, context: context, stacked: true)
                .allowsHitTesting(takes)
                .opacity(takes ? 1 : Self.palePart)
        } else if let left = decision.left {
            Button { context.run { await $0.fire(left.node, .click) } } label: { DecisionRow(node: left.node, marked: false) }
                .buttonStyle(.plain)
                .background(Color.surface1, in: .rect(cornerRadius: 22))
                .accessibilityIdentifier("decision.left")
            VStack(alignment: .leading, spacing: 12) { asked }
                .opacity(Self.palePart)
                .allowsHitTesting(false)
                .accessibilityHidden(true)
        } else {
            asked
        }
    }

    @ViewBuilder
    private var asked: some View {
        Group {
            place
            if parts == nil { crumb }
            if let heading = decision.heading {
                Text(heading)
                    .font(.title2.bold())
                    .textSelection(.enabled)
                    .accessibilityIdentifier("decision.heading")
                    .onGeometryChange(for: Double.self) { -$0.frame(in: .scrollView).maxY } action: { scroll.moved($0, past: 0) }
            }
            if parts != nil { crumb.foregroundStyle(Color.captionInk) }
            if let notice = decision.notice {
                Label(notice, systemImage: "clock")
                    .fontWeight(.semibold)
                    .foregroundStyle(Color.warningInk)
            }
            if let unsent { lost(unsent) }
            ForEach(decision.body.identifiedChildren) { child in
                block(child.node)
            }
            .allowsHitTesting(takes)
            if decision.gone != nil, unsent == nil {
                Text("Next request in \(max(seconds, 1)) s.")
            }
        }
    }

    @ViewBuilder
    private func block(_ node: SDUINode) -> some View {
        let rows = node.children.filter { $0.type != "divider" }
        if node.type == "stack", !rows.isEmpty, rows.allSatisfy({ $0.type == "button" && $0.bool("fill") == true }) {
            VStack(spacing: 0) {
                ForEach(Array(rows.enumerated()), id: \.element.id) { index, row in
                    if index > 0 { Divider().padding(.leading, 52).padding(.trailing, 16) }
                    SDUINodeView(node: row, context: context)
                }
            }
            .background(Color.surface1, in: .rect(cornerRadius: 22))
            .clipShape(.rect(cornerRadius: 22))
        } else {
            SDUINodeView(node: node, context: context)
        }
    }

    @ViewBuilder
    private var place: some View {
        if let place = decision.place {
            Button { if let open = decision.open { fire(open) } } label: {
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    if let icon = decision.icon {
                        Image(systemName: icon)
                            .foregroundStyle(Color.tone(decision.tone) ?? Color.captionInk)
                    }
                    TimelineView(.periodic(from: .now, by: 30)) { timeline in
                        Text(decision.since.map { "\(place) · \(WorkspaceSummary.age($0, now: timeline.date))" } ?? place)
                            .foregroundStyle(parts == nil ? Color.captionInk : Color.tone(decision.tone) ?? Color.captionInk)
                            .multilineTextAlignment(.leading)
                    }
                    Spacer(minLength: 8)
                    if decision.open != nil {
                        Image(systemName: "chevron.right")
                            .font(.footnote.weight(.semibold))
                            .foregroundStyle(Color.captionInk)
                    }
                }
                .font(.subheadline)
                .frame(minHeight: 32)
                .contentShape(.rect.inset(by: decision.page ? -6 : 0))
            }
            .buttonStyle(.plain)
            .allowsHitTesting(decision.open != nil)
            .accessibilityRemoveTraits(decision.open == nil ? .isButton : [])
            .accessibilityHint(decision.open?.label ?? "")
            .accessibilityIdentifier("decision.open")
        }
    }

    @ViewBuilder
    private var crumb: some View {
        // The bar of a page in a frame has the link already.
        let epic = parts == nil ? decision.epic : nil
        if decision.crumb != nil || epic != nil {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                if let crumb = decision.crumb {
                    Text(crumb)
                        .textSelection(.enabled)
                }
                if let epic { EpicLink(epic: epic) }
            }
        }
    }

    private func lost(_ text: String) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Your text was not sent:")
                .foregroundStyle(Color.captionInk)
            Text(text)
                .textSelection(.enabled)
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.surface1, in: .rect(cornerRadius: 22))
                .accessibilityIdentifier("decision.unsent")
        }
    }

    private func errorLine(_ error: String) -> some View {
        Label(error, systemImage: "exclamationmark.triangle")
            .foregroundStyle(Color.dangerInk)
            .textSelection(.enabled)
            .accessibilityIdentifier("decision.error")
    }

    /// The page of a thing that ended can have nothing left to press.
    private var footed: Bool { failed != nil || decision.left != nil || decision.form != nil || !buttons.isEmpty || !decision.foot.children.isEmpty }

    private var foot: some View {
        DecisionFoot(decision: decision, buttons: buttons, failed: failed, context: context, pad: pad, room: room)
            .allowsHitTesting(takes)
            .opacity(takes ? 1 : Self.palePart)
            .frame(maxWidth: wide ? .infinity : Self.columnWidth)
            .padding(.horizontal, wide ? PadLayout.margin : 16)
            .padding(.vertical, 12)
            .modifier(FootCard(on: failed != nil || decision.form != nil || !decision.foot.children.isEmpty))
            .frame(maxWidth: .infinity)
    }

    @ViewBuilder
    private var actions: some View {
        if decision.page {
            if footed { foot }
        } else if !formShown, !decision.actions.children.isEmpty, decision.form != nil || !buttons.isEmpty || decision.error != nil {
            column {
                if let error = decision.error { errorLine(error) }
                Group {
                    if let step = decision.form {
                        DecisionFormView(form: step, context: context, stacked: !pad)
                    } else {
                        DecisionButtons(buttons: shownButtons, picked: form?.pickedLabel, context: context, stacked: !pad)
                    }
                }
                .allowsHitTesting(takes)
                .opacity(takes ? 1 : Self.palePart)
            }
            .padding(.vertical, 12)
            .modifier(FootCard(on: decision.error != nil || decision.form != nil))
        } else if !formShown, let error = decision.error {
            column { errorLine(error) }
                .padding(.vertical, 12)
                .modifier(FootCard(on: true))
        }
    }

    private var shownButtons: [SDUINode] {
        guard let unsent else { return buttons }
        let copy = SDUINode(type: "button", id: "decision.copy", props: ["label": .string("Copy my text"), "copy": .string(unsent), "variant": .string("secondary")])
        return buttons.map { button in
            var button = button
            button.props["variant"] = .string("primary")
            return button
        } + [copy]
    }

    private func fire(_ link: DecisionLink) {
        context.run { await $0.fire(link.node, .click) }
    }

    /// A field that takes the focus while the page still moves in stays under the keyboard.
    private func focusStep() {
        guard takes, settled, let desk else { return }
        if decision.typing, let field = decision.field, decision.cancel != nil || HardwareKeys.shared.connected {
            desk.focus(field, true)
        }
    }

    private func leave() async {
        guard let gone = decision.gone, unsent == nil else { return }
        seconds = Int(gone.after.rounded(.up))
        while seconds > 0 {
            try? await Task.sleep(for: .seconds(1))
            guard !Task.isCancelled else { return }
            seconds -= 1
        }
        context.run { await $0.fire(gone.node, .click) }
    }

    private func press(_ press: DecisionKey) -> Bool {
        guard let desk else { return false }
        if desk.gate.drops(kind(press), repeats: press.repeats, on: decision.key) { return true }
        if let link = [decision.later, decision.open].compactMap(\.self).first(where: { press.fires($0.key) }) {
            fire(link)
            return true
        }
        if press.fires("esc") { return leaves() }
        if let unsent, press.fires("cmd+c") {
            UIPasteboard.general.string = unsent
            return true
        }
        let bare = press.bare
        guard !typing || !bare else { return false }
        if let keys, decision.button(firing: press.fires) == nil, let action = keys.string("action"), let combo = combos(keys).first(where: press.fires) {
            context.run { await $0.fire(keys, .named(action, .string(combo))) }
            return true
        }
        for choice in decision.choices where form?.unfolded(choice) == true {
            if let option = choice.choiceOptions().first(where: { press.fires($0.shortcut) }) {
                form?.pick(option.value, in: choice)
                return true
            }
            if let other = choice.choiceOther(), press.fires(other.shortcut) {
                form?.toggleOther(in: choice)
                desk.focus(other.id, true)
                return true
            }
        }
        if let id = decision.button(firing: press.fires)?.id {
            desk.press(id)
            return true
        }
        return bare ? moves(press) : false
    }

    private func combos(_ keys: SDUINode) -> [String] {
        keys.props["keys"]?.arrayValue?.compactMap(\.stringValue) ?? []
    }

    private func kind(_ press: DecisionKey) -> DecisionGuard.Press {
        if press.fires("return") { return typing ? .other : .answer }
        if press.fires("esc") || decision.freeKeys.contains(where: press.fires) { return .free }
        if typing, press.bare { return .other }
        if (decision.answerKeys + (keys.map(combos) ?? [])).contains(where: press.fires) { return .answer }
        return .other
    }

    private func leaves() -> Bool {
        if let cancel = decision.cancel {
            fire(cancel)
        } else if let field = desk?.typingIn {
            desk?.focus(field, false)
        } else {
            navigation?.pop()
        }
        return true
    }

    private func moves(_ press: DecisionKey) -> Bool {
        let rows = decision.rows.compactMap(\.id)
        if press.fires("return") {
            guard let id = desk?.mark ?? decision.enter else { return false }
            desk?.press(id)
        } else if let way = press.fires("down") ? 1 : press.fires("up") ? -1 : nil {
            if rows.count > 1 {
                let index = desk?.mark.flatMap(rows.firstIndex) ?? decision.enter.flatMap(rows.firstIndex) ?? 0
                desk?.mark = rows[min(max(index + way, 0), rows.count - 1)]
            } else if let form, let next = decision.question(from: form.openChoice, by: way) {
                form.openChoice = next
            } else {
                position.scrollTo(y: min(max(offset + Double(way) * Self.step, 0), max(bodyHeight - viewHeight, 0)))
            }
        } else {
            return false
        }
        return true
    }
}

extension SDUIFormState {
    func unfolded(_ choice: SDUINode) -> Bool {
        guard choice.string("change") != nil, questions.count > 1 else { return true }
        guard choice.string("openAction") == nil, let openChoice else { return choice.bool("open") == true }
        return openChoice == choice.id
    }
}

struct DecisionRow: View {
    let node: SDUINode
    let marked: Bool

    private var opens: Bool { node.bool("disabled") != true }

    var body: some View {
        HStack(spacing: 12) {
            if let icon = node.string("icon") {
                Image(systemName: icon)
                    .foregroundStyle(Color.captionInk)
                    .frame(width: 24)
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(node.string("label") ?? "")
                    .foregroundStyle(opens ? Color.primary : Color.captionInk)
                    .multilineTextAlignment(.leading)
                if let detail = node.string("detail"), !detail.isEmpty {
                    Text(detail)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
            }
            Spacer(minLength: 8)
            if opens {
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.captionInk)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, minHeight: 52, alignment: .leading)
        .background(marked ? Color.selectedRow : .clear)
        .contentShape(.rect)
    }
}

private struct DecisionTitle: ViewModifier {
    let parts: PageParts?
    let scroll: PageScroll
    let context: SDUIContext
    let title: String
    let count: String?

    @State private var width = 0.0

    func body(content: Content) -> some View {
        if let parts {
            content
                .onGeometryChange(for: Double.self) { $0.size.width } action: { width = $0 }
                .modifier(PageFrameBar(parts: parts, scroll: scroll, context: context, width: width))
        } else {
            content
                .navigationTitle(title)
                .navigationSubtitle(count ?? "")
                .toolbarTitleDisplayMode(.inline)
        }
    }
}

private extension [SDUINode] {
    var wholeRows: Int { count == 4 ? 2 : 1 }
}

private struct DecisionButtons: View {
    let buttons: [SDUINode]
    let picked: String?
    let context: SDUIContext
    let stacked: Bool

    var body: some View {
        if stacked {
            VStack(spacing: 10) {
                row(Array(buttons.prefix(buttons.wholeRows)))
                let rest = Array(buttons.dropFirst(buttons.wholeRows))
                if !rest.isEmpty {
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 10) { row(rest) }
                        VStack(spacing: 10) { row(rest) }
                    }
                }
                if let picked { caption(picked) }
            }
            .environment(\.sduiWideButtons, true)
        } else {
            FlowLayout(spacing: 10) {
                row(buttons)
                if let picked {
                    caption(picked)
                        .frame(minHeight: 44)
                }
            }
        }
    }

    private func row(_ buttons: [SDUINode]) -> some View {
        ForEach(Array(buttons.enumerated()), id: \.offset) { _, node in button(node) }
    }

    private func button(_ node: SDUINode) -> some View {
        SDUINodeView(node: node, context: context)
    }

    private func caption(_ text: String) -> some View {
        Text(text)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .frame(maxWidth: stacked ? .infinity : nil)
    }
}

private struct DecisionFormView: View {
    let form: DecisionForm
    let context: SDUIContext
    let stacked: Bool

    var body: some View {
        if form.oneLine {
            HStack(alignment: .bottom, spacing: 10) {
                SDUINodeView(node: form.fields[0], context: context)
                SDUINodeView(node: form.sends[0].button, context: context)
            }
        } else {
            VStack(alignment: .leading, spacing: 12) {
                if !stacked, let title = form.title { Text(title).font(.headline) }
                ForEach(Array(form.leads.enumerated()), id: \.offset) { _, lead in
                    Text(lead)
                        .foregroundStyle(Color.captionInk)
                        .fixedSize(horizontal: false, vertical: true)
                }
                ForEach(Array(form.fields.enumerated()), id: \.offset) { _, field in
                    SDUINodeView(node: field, context: context)
                }
                if stacked {
                    ForEach(Array(form.sends.filter { !cancels($0) }.enumerated()), id: \.offset) { _, send in
                        SDUINodeView(node: send.button, context: context)
                            .environment(\.sduiWideButtons, true)
                        if let caption = send.caption { note(caption).frame(maxWidth: .infinity) }
                    }
                } else {
                    FlowLayout(spacing: 10) {
                        ForEach(Array(form.sends.enumerated()), id: \.offset) { _, send in
                            SDUINodeView(node: send.button, context: context)
                        }
                    }
                    ForEach(Array(form.sends.enumerated()), id: \.offset) { _, send in
                        if let caption = send.caption { note("\(send.button.string("label") ?? ""): \(caption)") }
                    }
                }
            }
        }
    }

    private func cancels(_ send: DecisionForm.Send) -> Bool {
        send.button.string("variant") == "ghost"
    }

    private func note(_ text: String) -> some View {
        Text(text)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .multilineTextAlignment(.center)
    }
}
