import AppKit
import SwiftUI

import ClubmateKit
import ClubmateShared

struct ChoiceNodeView: View {
    let node: SDUINode

    static let foldWidth: CGFloat = 560
    static let otherOption = "Other"

    private static let numberSize: CGFloat = 18
    static let accentBar: CGFloat = 2
    private static let quoteBar: CGFloat = 2
    private static let otherLines = 6

    private static func oneLine(_ text: String) -> String {
        text.replacing(#/\R+/#, with: " ")
    }

    @Environment(\.openCursor) private var cursor
    @State private var picked: [String] = []
    @State private var otherOn = false
    @State private var otherText = ""
    @State private var focusOther = false
    @State private var ownSent = false
    @FocusState private var otherFocused: Bool
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(FormState.self) private var form: FormState?
    @Environment(\.formNarrow) private var narrow
    @Environment(\.formAccordion) private var accordion
    @Environment(\.cardRowInset) private var rowInset
    @Environment(\.keysFocused) private var keysFocused
    @Environment(\.keysRefocus) private var keysRefocus
    @Environment(\.transcriptReveal) private var transcriptReveal
    @Environment(\.scrollProxy) private var scroll
    @Environment(\.decisionDesk) private var desk
    @Environment(\.sduiReading) private var reading
    @Environment(\.quietKeys) private var quietKeys
    @Environment(\.quietCard) private var quietCard
    @Environment(\.answersFolded) private var answersFolded
    @Environment(\.composerDrafts) private var drafts
    @Environment(\.composerFocusSlot) private var focusSlot
    @Environment(\.focusRouter) private var router
    @Environment(\.theme) private var theme

    private static let sendCombo = KeyCombo("cmd+return")

    private var paged: Bool { desk != nil || reading }
    private var boxed: Bool { paged && quietKeys }
    private var ownField: Bool { quietCard && !serverOpens && !paged }
    private var radio: Bool { node.string("style") == "radio" }
    private var options: [SDUIChoiceOption] { node.choiceOptions() }
    private var other: SDUIChoiceOther? { node.choiceOther() }
    private var question: String? { node.string("text") }
    private var number: Int? { node.props["number"]?.numberValue.flatMap { Int(exactly: $0) } }
    private var picksAtOnce: Bool { node.string("action") != nil }
    private var serverOpens: Bool { node.string("openAction") != nil }

    private var current: Bool {
        guard !serverOpens, let openChoice = form?.openChoice else { return node.bool("open") == true }
        return openChoice == node.id
    }

    private var change: String? { node.string("change") }

    private var folded: Bool { (accordion || change != nil) && form != nil && question != nil && !current && (form?.questions.count ?? 0) > 1 }

    private var followsFolded: Bool {
        guard let form, let id = node.id, let at = form.questions.firstIndex(of: id), at > 0 else { return false }
        return form.questions[at - 1] != form.openChoice
    }

    private var answer: String? {
        var labels = options.filter { picked.contains($0.value) }.map(\.label)
        if otherOn, !otherText.isEmpty { labels.append(otherText) }
        return labels.isEmpty ? nil : labels.joined(separator: ", ")
    }

    private var asideAction: String? { node.string("asideAction") }

    private func ask(_ option: String) -> (() -> Void)? {
        guard let asideAction else { return nil }
        return { dispatch(node, .named(asideAction, .string(option))) }
    }

    var body: some View {
        Group {
            if answersFolded, let other {
                foldedAnswer(other)
            } else if node.bool("pinned") == true {
                PinnedStrip(node: node, options: options, picked: picked) { pick($0) }
                    .disabled(node.bool("disabled") == true)
            } else if folded, let change { changeRow(change) } else if folded { foldedRow } else if paged { page } else { unfolded }
        }
        .id(node.id)
        .onChange(of: current) { _, now in
            guard now, serverOpens || paged, let id = node.id else { return }
            scroll?.scrollTo(id)
            transcriptReveal?.show(id)
        }
        .onChange(of: current, initial: true) { _, now in
            if now, paged { form?.openChoice = node.id }
        }
        .onChange(of: cursor?.field) { _, field in
            guard let field, field == node.id else { return }
            form?.openChoice = field
            scroll?.scrollTo(field)
            transcriptReveal?.show(field)
        }
        .onChange(of: cursor?.stroke) {
            guard let cursor, cursor.field == node.id else { return }
            if cursor.key == "o", other != nil { toggleOther(); return }
            let index = Int(cursor.key).map { $0 - 1 } ?? cursor.option
            if options.indices.contains(index) { pick(options[index].value) }
        }
        .onChange(of: options, initial: true) { restore() }
        .onChange(of: otherText) { _, text in
            if text.contains(where: \.isNewline) { otherText = Self.oneLine(text) }
        }
        .onChange(of: other, initial: true) { old, new in
            if ownField {
                if old?.on != new?.on || old?.value != new?.value { restore() }
                return
            }
            guard let new, !otherFocused else { return }
            if new.on { otherOn = true }
            otherText = new.value ?? otherText
            store()
            if new.focus > (old?.focus ?? 0) {
                focusOther = true
                otherFocused = otherOn
            }
        }
    }

    private func changeRow(_ change: String) -> some View {
        ChoicePressable(radius: 0, probe: "question", press: open) {
            HStack(spacing: theme.spacing.l) {
                if answer == nil {
                    numberMark
                } else {
                    Image(systemName: "checkmark")
                        .foregroundStyle(theme.successInk)
                        .frame(width: Self.numberSize)
                }
                if let title = node.string("title"), !title.isEmpty {
                    Text(title)
                        .foregroundStyle(theme.muted)
                        .lineLimit(1)
                        .fixedSize()
                }
                Text(answer ?? node.string("summary") ?? question ?? "")
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.label)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if answer != nil {
                    Text(change)
                        .underline(color: theme.borderStrong)
                        .foregroundStyle(theme.text2)
                        .fixedSize()
                } else if reading {
                    Image(systemName: "chevron.down")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                }
            }
            .frame(height: theme.control + theme.spacing.xl)
        }
        .overlay(alignment: .top) { if !followsFolded { theme.border.frame(height: 1).offset(y: -1) } }
        .overlay(alignment: .bottom) { theme.border.frame(height: 1) }
        .help(question ?? "")
    }

    private var page: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xl) {
            if question != nil {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
                    numberMark
                    Text("\(Text(pageTitle).font(theme.strong))\(note)")
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let question, pageTitle != question {
                    Text(question)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            if let quote = node.string("quote") {
                Text(quote)
                    .foregroundStyle(theme.muted)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
            VStack(alignment: .leading, spacing: boxed ? theme.spacing.m : reading ? theme.spacing.xs : theme.spacing.l) { rows }
                .allowsHitTesting(desk?.takes != false)
        }
        .padding(.vertical, change == nil ? 0 : theme.spacing.xxl)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .top) { if reading, change != nil, !followsFolded { theme.border.frame(height: 1) } }
    }

    private var pageTitle: String {
        node.string("title").flatMap { $0.isEmpty ? nil : $0 } ?? question ?? ""
    }

    @ViewBuilder private var numberMark: some View {
        if let number {
            Text("\(number)")
                .font(theme.uiSmall)
                .foregroundStyle(theme.text2)
                .frame(width: Self.numberSize, height: Self.numberSize)
                .overlay(Circle().stroke(theme.borderStrong, lineWidth: 1))
        }
    }

    private var foldedRow: some View {
        ChoicePressable(radius: theme.radius.m, probe: "question", press: open) {
            HStack(spacing: theme.spacing.m) {
                badges
                Text(node.string("summary") ?? question ?? "")
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
                    .truncationMode(.label)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Text(answer ?? (radio ? "not answered" : "none ticked"))
                    .font(theme.uiSmall)
                    .foregroundStyle(answer == nil ? theme.faint : theme.successInk)
                    .lineLimit(1)
                    .truncationMode(.label)
                Image(systemName: "chevron.down")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
            }
            .padding(.vertical, rowInset > 0 ? theme.spacing.m : theme.spacing.xs)
            .padding(.horizontal, rowInset > 0 ? rowInset : theme.spacing.m)
        }
        .help(question ?? "")
    }

    private var unfolded: some View {
        VStack(alignment: .leading, spacing: theme.spacing.s) {
            if let question {
                HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                    badges
                    Text("\(Text(question).font(quietCard ? theme.title : theme.strong))\(note)")
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                    if quietCard, asideAction != nil {
                        Spacer(minLength: 0)
                        QuietButton(label: "Ask aside", icon: "bubble.left.and.bubble.right", help: "Ask aside: a read-only side conversation about this question") { ask("")?() }
                            .testNode("\(node.id ?? "")/askAside", role: "button")
                    }
                }
            }
            if let quote = node.string("quote") {
                HStack(spacing: theme.spacing.m) {
                    theme.borderStrong.frame(width: Self.quoteBar)
                    Text(quote)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .fixedSize(horizontal: false, vertical: true)
                .padding(.leading, Self.numberSize + theme.spacing.m)
            }
            VStack(alignment: .leading, spacing: 1) { rows }
            .padding(.leading, number == nil ? 0 : Self.numberSize)
        }
        .padding(.leading, number == nil ? 0 : theme.spacing.m)
        .padding(.vertical, rowInset > 0 ? theme.spacing.l : 0)
        .padding(.leading, max(rowInset - theme.spacing.m, 0))
        .padding(.trailing, rowInset)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .leading) {
            if number != nil, current {
                Rectangle().fill(theme.accent).frame(width: Self.accentBar)
            }
        }
    }

    @ViewBuilder private var rows: some View {
        ForEach(options) { option in
            ChoiceRow(probe: option.value, label: option.label, description: option.description, more: option.more, shortcut: option.shortcut, hint: option.hint, radio: radio, on: picked.contains(option.value), inline: !narrow, cursor: keysFocused && node.string("cursor") == option.value, tabStop: !serverOpens, aside: option.aside, ask: ask(option.value), askKey: serverOpens ? "A" : nil, copyText: option.more ? nil : [option.label, option.description ?? ""].filter { !$0.isEmpty }.joined(separator: "\n")) { pick(option.value) }
                .disabled(node.bool("disabled") == true)
        }
        if let other, ownField {
            otherField(other)
                .overlay(alignment: .trailing) {
                    if !otherFocused, otherText.isEmpty, let key = ownCombo(other)?.label {
                        Text(key)
                            .font(theme.uiSmall)
                            .foregroundStyle(theme.faint)
                            .padding(.trailing, theme.spacing.l)
                            .allowsHitTesting(false)
                    }
                }
                .padding(.top, theme.spacing.s)
                .keyMonitor(active: ownCombo(other) != nil) { event in
                    guard ownCombo(other)?.fires(on: event) == true else { return false }
                    enterOwn()
                    return true
                }
                .onFocusPending(router, initial: true) { claim(other) }
        } else if let other {
            VStack(alignment: .leading, spacing: 1) {
                ChoiceRow(probe: "other", label: other.label, description: nil, shortcut: other.shortcut, hint: other.hint, radio: radio, on: otherOn, inline: !narrow, fills: !(otherOn && paged), tabStop: !serverOpens, aside: other.aside, ask: other.aside == nil ? nil : ask(Self.otherOption), press: toggleOther)
                if otherOn, paged {
                    otherField(other)
                        .padding(.leading, theme.spacing.xl + ChoiceMark.size + theme.spacing.m)
                        .padding([.trailing, .bottom], theme.spacing.xl)
                } else if otherOn {
                    otherField(other)
                }
            }
            .modifier(ChoiceBox(shown: boxed && otherOn, on: true))
            .background { if otherOn, paged, !boxed { RowHighlight(fill: theme.selected, bar: theme.accent).padding(.horizontal, reading ? -theme.spacing.l : 0) } }
        }
    }

    private func ownCombo(_ other: SDUIChoiceOther) -> KeyCombo? {
        guard drafts?.formTyping.elsewhere(than: form?.key) != true else { return nil }
        return ShortcutOverrides.shared.combos(other.shortcut, slot: dispatch.slot).first
    }

    private func foldedAnswer(_ other: SDUIChoiceOther) -> some View {
        VStack(alignment: .trailing, spacing: theme.spacing.m) {
            otherField(other)
            CardButton(label: "Send", icon: "paperplane.fill", tone: .primary, disabled: !UIForm.holds(.string(otherText))) { sendOwn() }
                .fixedSize()
        }
        .padding(theme.gutter)
        .background(RoundedRectangle(cornerRadius: theme.radius.l).fill(theme.surface2))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.l).stroke(theme.border, lineWidth: 1))
        .reportsFocus(.composer(running: false, queues: false, steps: AgentsKeys.isAgents(slot: focusSlot)), otherFocused, slot: focusSlot)
        .onFocusPending(router, initial: true) { claim(other) }
    }

    private func claim(_ other: SDUIChoiceOther) {
        guard let focusSlot, answersFolded || router?.pending?.node == other.id,
              !focusSlot.hasPrefix(AgentsSection.sessionViewPrefix) || focusSlot.dropFirst(AgentsSection.sessionViewPrefix.count) == ComposerDrafts.session(of: other.id),
              router?.take(focusSlot, node: other.id) == true else { return }
        Task { @MainActor in enterOwn() }
    }

    private func enterOwn() {
        otherFocused = true
        Task { @MainActor in await FieldCaret.toEndWhenFocused { otherText } }
    }

    private func sendOwn() {
        guard let form else { return }
        let before = form.submissions
        form.submit()
        ownSent = form.submissions > before
    }

    @ViewBuilder
    private var badges: some View {
        if let number {
            Text("\(number)")
                .font(theme.uiSmall)
                .foregroundStyle(answer == nil ? theme.text2 : theme.successInk)
                .frame(width: Self.numberSize, height: Self.numberSize)
                .background(Circle().fill(answer == nil ? Color.clear : theme.toneBg(theme.successInk)))
                .overlay(Circle().stroke(answer == nil ? theme.borderStrong : theme.toneBorder(theme.successInk), lineWidth: 1))
        }
        if let title = node.string("title"), !title.isEmpty {
            Text(title)
                .font(theme.uiSmall)
                .foregroundStyle(theme.text2)
                .lineLimit(1)
                .padding(.horizontal, theme.spacing.s)
                .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(theme.hover))
                .fixedSize()
        }
    }

    private var note: Text {
        guard let note = node.string("note") else { return Text("") }
        return Text("  \(note)").font(theme.uiSmall).foregroundStyle(theme.muted)
    }

    private func otherField(_ other: SDUIChoiceOther) -> some View {
        TextField("", text: Binding(get: { otherText }, set: { typed($0, in: other) }), axis: .vertical)
            .lineLimit(1...Self.otherLines)
            .wrappingFieldHint(other.placeholder ?? "", shown: otherText.isEmpty) { otherFocused = true }
            .focused($otherFocused)
            .modifier(DecisionField(id: other.id, focused: $otherFocused))
            .textFieldStyle(.plain)
            .font(theme.ui)
            .foregroundStyle(ownField && !otherOn ? theme.muted : theme.foreground)
            .clipped()
            .padding(.horizontal, theme.spacing.m)
            .padding(.vertical, theme.spacing.xs)
            .frame(minWidth: 0, maxWidth: .infinity, minHeight: theme.control, alignment: .leading)
            .fieldChrome(focused: otherFocused)
            .padding(.top, theme.spacing.xs)
            .testNode(other.id, role: otherFocused ? "editing" : "field", label: otherText)
            .id(other.id)
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { old, new in
                guard otherFocused, new > old else { return }
                Task { @MainActor in scroll?.scrollTo(other.id) }
            }
            .onSubmit {
                if reading, let next = form?.next { form?.openChoice = next } else { sendOwn() }
                keysRefocus?.take()
            }
            .onChange(of: otherFocused) { _, now in
                form?.focus(other.id, now)
                if now, ownField, !otherOn, UIForm.holds(.string(otherText)) { own(otherText) }
            }
            .keyMonitor(active: ownField && otherFocused, claims: { Self.sendCombo?.fires(on: $0) == true ? .typed : nil }) { event in
                guard Self.sendCombo?.fires(on: event) == true else { return false }
                sendOwn()
                return true
            }
            .onDisappear {
                form?.focus(other.id, false)
                guard ownField, ownSent, let focusSlot else { return }
                Task { @MainActor [router] in router?.request(focusSlot) }
            }
            .modifier(ExitToKeys(refocus: keysRefocus, focused: otherFocused))
            .onAppear {
                guard focusOther else { return }
                focusOther = false
                otherFocused = true
                Task { @MainActor in scroll?.scrollTo(other.id, anchor: .bottom) }
            }
    }

    private var serverSeed: ChoiceSeed {
        ChoiceSeed(picks: options.filter(\.on).map(\.value), other: other.flatMap { $0.on ? $0.value ?? "" : nil })
    }

    private func restoreOwn(_ other: SDUIChoiceOther, in id: String) {
        let server = serverSeed
        let edited = form.map { $0.drafted(id) || $0.drafted(other.id) } ?? false
        let local = edited ? ChoiceSeed(picks: picks(form?.values[id]) ?? [], other: form?.values[other.id]?.stringValue) : nil
        let chosen = ChoiceSeed.resolve(draft: local, server: server, seen: form?.seeds[id])
        form?.seeds[id] = server
        if chosen == server, let note = server.other { form?.parked[other.id] = note }
        picked = chosen.picks
        otherText = chosen.other ?? form?.parked[other.id] ?? otherText
        otherOn = chosen.other.map { UIForm.holds(.string($0)) } ?? false
        store()
    }

    private func picks(_ value: JSONValue?) -> [String]? {
        switch value {
        case .string(let one)?: [one]
        case .array(let many)?: many.compactMap(\.stringValue)
        default: nil
        }
    }

    private func restore() {
        guard let id = node.id else { return }
        if ownField, let other { return restoreOwn(other, in: id) }
        let server = serverSeed
        let draftPicks = picks(form?.draft(id))
        let draftOther = other.flatMap { form?.draft($0.id)?.stringValue }
        let local = draftPicks == nil && draftOther == nil ? nil : ChoiceSeed(picks: draftPicks ?? server.picks, other: draftOther ?? server.other)
        let seen = form?.seeds[id]
        let chosen = ChoiceSeed.resolve(draft: local, server: server, seen: seen)
        let serverWon = local != nil && chosen == server && seen != server
        form?.seeds[id] = server
        picked = chosen.picks
        if other != nil, let text = chosen.other {
            otherOn = true
            otherText = text
        } else if serverWon {
            otherOn = false
        }
        store()
    }

    private var value: JSONValue? {
        if radio { return picked.first.map(JSONValue.string) }
        return .array(picked.map(JSONValue.string))
    }

    private func store() {
        guard let form, let id = node.id else { return }
        form.values[id] = value
        if let other { form.values[other.id] = otherOn ? .string(Self.oneLine(otherText)) : nil }
    }

    private func commit() {
        store()
        guard let form, let id = node.id else { return }
        form.touch(id)
        if let other { form.touch(other.id) }
        if !serverOpens {
            if cursor?.field != id { cursor?.move(id) }
            form.openChoice = id
        }
        form.edited()
    }

    private func pick(_ option: String) {
        guard node.bool("disabled") != true else { return }
        if let cursor {
            cursor.move(node.id)
            cursor.option = options.firstIndex { $0.value == option } ?? 0
        }
        keysRefocus?.take()
        if let id = node.id, options.contains(where: { $0.more && $0.value == option }) {
            dispatch(node, .submit(.object((form?.values ?? [:]).merging([id: .string(option)]) { $1 })))
            return
        }
        if radio {
            picked = [option]
            if !picksAtOnce { otherOn = false }
        } else if picked.contains(option) {
            picked.removeAll { $0 == option }
        } else {
            picked.append(option)
        }
        commit()
        if let form {
            if radio, accordion, !picksAtOnce, !serverOpens, let id = node.id, let next = form.question(after: id) {
                cursor?.move(next)
                form.openChoice = next
            }
            if picksAtOnce { dispatch(node, .submit(.object(form.values))) }
        } else {
            dispatch(node, .submit(value ?? .null))
        }
    }

    private func toggleOther() {
        otherOn = radio || !otherOn
        if radio { picked = [] }
        focusOther = otherOn
        otherFocused = otherOn
        commit()
    }

    private func typed(_ text: String, in other: SDUIChoiceOther) {
        otherText = text
        if ownField { own(text) }
        guard otherOn || ownField else { return }
        store()
        form?.touch(other.id)
        form?.edited(after: FormState.typingDelay)
    }

    private func own(_ text: String) {
        let on = UIForm.holds(.string(text))
        if on, !otherOn, radio { picked = [] }
        otherOn = on
        if let other { form?.parked[other.id] = text }
        commit()
    }

    private func open() {
        cursor?.move(node.id)
        keysRefocus?.take()
        if serverOpens, let id = node.id, let action = node.string("openAction") {
            dispatch(node, .named(action, .string(id)))
        } else {
            form?.openChoice = node.id
        }
    }
}

private struct ChoiceBox: ViewModifier {
    let shown: Bool
    let on: Bool

    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        content
            .background { if shown { RoundedRectangle(cornerRadius: theme.radius.m).fill(on ? theme.selected : theme.background) } }
            .overlay { if shown { RoundedRectangle(cornerRadius: theme.radius.m).strokeBorder(on ? theme.accent : theme.border) } }
    }
}

private struct ChoiceRow: View {
    let probe: String
    let label: String
    let description: String?
    var more = false
    let shortcut: String?
    var hint: String?
    let radio: Bool
    let on: Bool
    let inline: Bool
    var fills = true
    var cursor = false
    var tabStop = true
    var aside: SDUIChoiceAside?
    var ask: (() -> Void)?
    var askKey: String?
    var copyText: String?
    let press: () -> Void

    @State private var hovering = false
    @Environment(\.decisionDesk) private var desk
    @Environment(\.sduiReading) private var reading
    @Environment(\.composerDrafts) private var drafts
    @Environment(\.chatKeys) private var chatKeys
    @Environment(\.quietKeys) private var quietKeys
    @Environment(\.quietCard) private var quietCard
    @Environment(\.sduiDispatch) private var dispatch
    @Environment(FormState.self) private var form: FormState?
    @Environment(\.theme) private var theme

    private var paged: Bool { desk != nil || reading }
    private var boxed: Bool { paged && quietKeys }
    private var leadHint: String? { quietCard && radio && !on ? hint : nil }

    private static let inlineGap = "   "
    private static let advised = " (Recommended)"

    private var title: Text {
        guard quietCard, label.hasSuffix(Self.advised) else { return Text(label) }
        return Text("\(label.dropLast(Self.advised.count))\(Text("  Recommended").font(theme.uiSmall).foregroundStyle(theme.accentInk))")
    }

    private var quiet: Bool { reading && chatKeys?.held == true || drafts?.formTyping.elsewhere(than: form?.key) == true }
    private var combo: KeyCombo? { quiet ? nil : ShortcutOverrides.shared.combos(shortcut, slot: dispatch.slot).first }

    private var showsAsk: Bool { ask != nil && aside == nil && (hovering || cursor) }

    var body: some View {
        ChoicePressable(radius: boxed || reading ? theme.radius.m : theme.radius.s, fill: on && fills && desk == nil && !boxed ? theme.selected : nil, bleed: reading && !boxed ? theme.spacing.l : 0, selected: on, combo: combo, tabStop: tabStop, probe: probe, press: press) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                ChoiceMark(radio: radio, on: on)
                    .opacity(more || leadHint != nil ? 0 : 1)
                    .overlay { if let leadHint { Text(leadHint.uppercased()).font(theme.uiSmall).foregroundStyle(theme.muted) } }
                    .alignmentGuide(.firstTextBaseline) { $0[.bottom] - 2 }
                text
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if aside != nil || showsAsk {
                    asideControl.hidden()
                }
                if let key, paged {
                    KeyCapLabel(label: key)
                } else if let key {
                    Text(key)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.faint)
                }
            }
            .padding(.vertical, paged ? theme.spacing.l : quietCard ? theme.spacing.m : inline ? theme.spacing.xs : theme.spacing.s)
            .padding(.horizontal, boxed || desk != nil ? theme.spacing.xl : reading ? 0 : theme.spacing.m)
            .overlay {
                if cursor {
                    RoundedRectangle(cornerRadius: theme.radius.s).stroke(theme.accent, lineWidth: theme.focusRing)
                }
            }
        }
        .modifier(ChoiceBox(shown: boxed && fills, on: on))
        .help(quietKeys ? KeyEntryLabel.tooltip(label, key: combo?.label ?? hint) : "")
        .overlay(alignment: .leading) {
            if on, fills, reading, !boxed { Capsule().fill(theme.accent).frame(width: RowHighlight.barWidth).padding(.vertical, theme.spacing.s).offset(x: -theme.spacing.l) }
        }
        .overlay(alignment: .trailing) {
            if aside != nil || showsAsk {
                asideControl
                    .padding(.trailing, theme.spacing.m + keyWidth)
            }
        }
        .onHover { hovering = $0 }
        .contextMenu {
            if let ask {
                Button(aside == nil ? "Ask aside" : "Open aside", action: ask)
            }
            if let copyText {
                Button("Copy") { Clipboard.copy(copyText) }
            }
        }
        .accessibilityLabel(label)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private var key: String? { quietKeys || quietCard && radio && hint != nil ? nil : combo?.label ?? hint }

    private var keyWidth: CGFloat {
        guard let key else { return 0 }
        return CGFloat(key.count) * 7 + theme.spacing.m
    }

    @ViewBuilder
    private var asideControl: some View {
        if let aside {
            AsideMark(state: aside.state, press: ask ?? {})
                .testNode("\(probe)/aside", role: "button")
        } else {
            AsideAskButton(key: askKey, press: ask ?? {})
                .testNode("\(probe)/askAside", role: "button")
        }
    }

    @ViewBuilder
    private var text: some View {
        if let description, !description.isEmpty {
            if inline, !paged {
                Text("\(title.foregroundStyle(theme.foreground))\(Self.inlineGap)\(Text(description).font(theme.uiSmall).foregroundStyle(theme.muted))")
            } else {
                VStack(alignment: .leading, spacing: paged ? theme.spacing.xs : 0) {
                    title.font(boxed ? theme.strong : theme.ui).foregroundStyle(theme.foreground)
                    Text(description)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                }
            }
        } else {
            title.font(boxed ? theme.strong : theme.ui).foregroundStyle(more ? theme.text2 : theme.foreground)
        }
    }
}

private struct ChoiceMark: View {
    let radio: Bool
    let on: Bool

    @Environment(\.theme) private var theme

    static let size: CGFloat = 13
    private static let line: CGFloat = 1.5
    private static let dotInset: CGFloat = 3.5
    private static let tickSize: CGFloat = 8

    var body: some View {
        Group {
            if radio {
                ZStack {
                    Circle().strokeBorder(on ? theme.accent : theme.borderStrong, lineWidth: Self.line)
                    if on {
                        Circle().fill(theme.accent).padding(Self.dotInset)
                    }
                }
            } else {
                ZStack {
                    if on {
                        RoundedRectangle(cornerRadius: theme.radius.s).fill(theme.accent)
                        Image(systemName: "checkmark")
                            .resizable()
                            .scaledToFit()
                            .frame(width: Self.tickSize, height: Self.tickSize)
                            .foregroundStyle(theme.onAccent)
                    } else {
                        RoundedRectangle(cornerRadius: theme.radius.s).strokeBorder(theme.borderStrong, lineWidth: Self.line)
                    }
                }
            }
        }
        .frame(width: Self.size, height: Self.size)
    }
}

private struct ChoicePressable<Label: View>: View {
    let radius: CGFloat
    var fill: Color?
    var bleed: CGFloat = 0
    var selected = false
    var combo: KeyCombo?
    var tabStop = true
    var probe = ""
    let press: () -> Void
    @ViewBuilder let label: () -> Label

    @State private var hovering = false
    @State private var keyboardFocus = false
    @FocusState private var focused: Bool
    @Environment(\.decisionDesk) private var desk
    @Environment(\.theme) private var theme

    private func act() {
        if desk?.takes != false { press() }
    }

    var body: some View {
        Button(action: act) {
            label()
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(RoundedRectangle(cornerRadius: radius).fill(fill ?? (hovering ? theme.hover : .clear)).padding(.horizontal, -bleed))
                .overlay {
                    if keyboardFocus {
                        RoundedRectangle(cornerRadius: radius)
                            .stroke(theme.accent, lineWidth: theme.focusRing)
                    }
                }
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(tabStop, interactions: .activate)
        .focusEffectDisabled()
        .focused($focused)
        .onChange(of: focused) { _, now in
            keyboardFocus = now && !ButtonNodeView.mouseEvents.contains(NSApp.currentEvent?.type ?? .keyDown)
        }
        .onKeyPress(keys: [.space, .return]) { _ in
            act()
            return .handled
        }
        .onHover { hovering = $0 }
        .keyMonitor(active: combo != nil, overTerminals: combo?.passesTerminals == true) { event in
            guard combo?.fires(on: event) == true, desk?.leavesToSidebar(combo) != true else { return false }
            if !event.isARepeat { act() }
            return true
        }
        .testRow(probe, label: probe, selected: selected, focused: keyboardFocus, hovered: hovering)
    }
}

private struct AsideMark: View {
    let state: String
    let press: () -> Void

    @Environment(\.theme) private var theme

    private var ink: Color {
        switch state {
        case "thinking": theme.accentInk
        case "asks": theme.warningInk
        case "sent": theme.successInk
        default: theme.muted
        }
    }

    var body: some View {
        Button(action: press) {
            HStack(spacing: theme.spacing.xs) {
                Image(systemName: "bubble.left.and.bubble.right")
                Text("aside")
            }
            .font(theme.uiSmall)
            .foregroundStyle(ink)
            .padding(.horizontal, theme.spacing.s)
            .background(Capsule().fill(theme.surface2))
            .overlay(Capsule().stroke(theme.border, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .help("Open the aside about this option")
    }
}

private struct AsideAskButton: View {
    let key: String?
    let press: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: press) {
            HStack(spacing: theme.spacing.xs) {
                Image(systemName: "bubble.left.and.bubble.right")
                Text("Ask aside")
                if let key {
                    Text(key)
                        .foregroundStyle(theme.faint)
                        .padding(.horizontal, theme.spacing.xs)
                        .overlay(RoundedRectangle(cornerRadius: theme.radius.s).stroke(theme.border, lineWidth: 1))
                }
            }
            .font(theme.uiSmall)
            .foregroundStyle(theme.text2)
            .padding(.horizontal, theme.spacing.s)
            .background(Capsule().fill(theme.surface2))
            .overlay(Capsule().stroke(theme.border, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .help("Ask aside: a read-only side conversation about this option")
    }
}

private struct PinnedStrip: View {
    let node: SDUINode
    let options: [SDUIChoiceOption]
    let picked: [String]
    let pick: (String) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            HStack(alignment: .firstTextBaseline, spacing: theme.spacing.m) {
                Image(systemName: "exclamationmark.circle")
                    .foregroundStyle(theme.warningInk)
                if let note = node.string("note") {
                    Text(note)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.warningInk)
                        .lineLimit(1)
                        .truncationMode(.label)
                        .help(note)
                }
                if let title = node.string("title"), !title.isEmpty {
                    Text(title)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.text2)
                        .lineLimit(1)
                        .padding(.horizontal, theme.spacing.s)
                        .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(theme.hover))
                        .fixedSize()
                }
                Text(node.string("text") ?? "")
                    .font(theme.strong)
                    .foregroundStyle(theme.foreground)
                    .fixedSize(horizontal: false, vertical: true)
                    .layoutPriority(1)
            }
            FlowLayout(spacing: theme.spacing.s) {
                ForEach(Array(options.enumerated()), id: \.element.id) { index, option in
                    PinnedChip(number: index + 1, label: option.label, on: picked.contains(option.value), marked: option.aside != nil) { pick(option.value) }
                        .testRow(option.value, label: option.value, selected: picked.contains(option.value), focused: false, hovered: false)
                }
            }
            if let quote = node.string("quote") {
                Text(quote)
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(theme.spacing.l)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(theme.toneBg(theme.warningInk)))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.m).stroke(theme.toneBorder(theme.warningInk), lineWidth: 1))
    }
}

private struct PinnedChip: View {
    let number: Int
    let label: String
    let on: Bool
    let marked: Bool
    let press: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: press) {
            HStack(spacing: theme.spacing.s) {
                Text("\(number)")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.faint)
                Text(label)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.label)
                if marked {
                    Image(systemName: "bubble.left.and.bubble.right")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.accentInk)
                }
            }
            .padding(.horizontal, theme.spacing.m)
            .padding(.vertical, theme.spacing.xs)
            .background(RoundedRectangle(cornerRadius: theme.radius.s).fill(on ? theme.selected : hovering ? theme.hover : theme.surface2))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.s).stroke(on || marked ? theme.accent : theme.border, lineWidth: 1))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(label)
    }
}

/// All choices come from the same cached New screen as the first message.
struct NewSessionOptions: View {
    let node: SDUINode
    @Binding var choices: [String: String]

    private typealias Row = [String: JSONValue]

    private func rows(_ value: JSONValue?) -> [Row] {
        value?.arrayValue?.compactMap(\.objectValue) ?? []
    }

    private var root: String { choices["root"] ?? node.string("root") ?? "" }
    private var agent: String { choices["agent"] ?? node.string("agent") ?? "" }
    private var places: Row { node.props["places"]?.objectValue ?? [:] }
    private var worktrees: [Row] { rows(places["worktrees"]) }
    private var repo: String {
        worktrees.first { $0["path"]?.stringValue == root }?["repo"]?.stringValue ?? root
    }
    private var agents: [Row] { rows(node.props["agents"]?.objectValue?[repo]) }

    @State private var choosing = false
    @State private var query = ""
    @Environment(\.theme) private var theme
    @FocusState private var searching: Bool

    private func select(_ path: String, branch: String? = nil) {
        choices = ["root": path, "agent": agent]
        choices["branch"] = branch
        choosing = false
    }

    private func matches(_ text: String) -> Bool {
        query.isEmpty || text.localizedCaseInsensitiveContains(query)
    }

    private var picker: some View {
        let branches = rows(places["branches"]).filter { $0["repo"]?.stringValue == repo }
        let name = query.trimmingCharacters(in: .whitespacesAndNewlines)
        let canCreate = !name.isEmpty && rows(places["repos"]).contains { $0["repo"]?.stringValue == repo }
        return VStack(alignment: .leading, spacing: theme.gutter) {
            TextField("New session in… worktree or branch", text: $query)
                .focused($searching)
            ScrollView {
                LazyVStack(alignment: .leading, spacing: theme.gutter) {
                    ForEach(node.props["folders"]?.arrayValue?.compactMap(\.stringValue) ?? [], id: \.self) { path in
                        if matches(path) { Button(path) { select(path) } }
                    }
                    ForEach(worktrees.indices, id: \.self) { index in
                        let row = worktrees[index]
                        if let path = row["path"]?.stringValue {
                            let label = row["label"]?.stringValue ?? path
                            if matches(label) || matches(path) {
                                Button([label, row["word"]?.stringValue, row["reason"]?.stringValue].compactMap { $0 }.joined(separator: " · ")) { select(path) }
                                    .disabled(row["missing"]?.boolValue == true)
                                    .help(path)
                            }
                        }
                    }
                    ForEach(branches.indices, id: \.self) { index in
                        if let branch = branches[index]["name"]?.stringValue, matches(branch) {
                            Button(branch) { select(repo, branch: branch) }
                        }
                    }
                    if canCreate && !branches.contains(where: { $0["name"]?.stringValue == name }) {
                        Button("New branch… " + name) { select(repo, branch: name) }
                            .keyboardShortcut(.return, modifiers: .command)
                    }
                }
                .buttonStyle(.borderless)
            }
            .frame(maxHeight: 280)
        }
        .padding(theme.gutter)
        .frame(width: 420)
        .onAppear {
            query = ""
            searching = true
        }
    }

    var body: some View {
        HStack {
            Button {
                choosing = true
            } label: {
                Text(choices["branch"] ?? (root as NSString).lastPathComponent).lineLimit(1)
                Image(systemName: "chevron.down")
            }
            .buttonStyle(.borderless)
            .popover(isPresented: $choosing) { picker }
            Menu(agent) {
                ForEach(agents.indices, id: \.self) { index in
                    let row = agents[index]
                    if let id = row["agent"]?.stringValue {
                        let reason = row["blocked"]?.stringValue
                        Button([row["label"]?.stringValue ?? id, reason].compactMap { $0 }.joined(separator: " · ")) {
                            choices = choices.filter { ["root", "branch"].contains($0.key) }
                            choices["agent"] = id
                        }.disabled(reason != nil)
                    }
                }
            }
            if let current = agents.first(where: { $0["agent"]?.stringValue == agent }) {
                ForEach(["model", "mode", "effort"], id: \.self) { key in
                    let values = rows(current[key + "s"])
                    if !values.isEmpty {
                        Menu(choices[key] ?? key.capitalized) {
                            Button("Default") { choices[key] = nil }
                            ForEach(values.indices, id: \.self) { index in
                                if let value = values[index]["value"]?.stringValue {
                                    Button(values[index]["label"]?.stringValue ?? value) { choices[key] = value }
                                }
                            }
                        }
                    }
                }
            }
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
    }
}
