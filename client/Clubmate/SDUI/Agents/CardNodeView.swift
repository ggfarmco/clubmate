import SwiftUI

import ClubmateKit

struct CardNodeView: View {
    let node: SDUINode

    @Environment(\.theme) private var theme
    @Environment(\.sduiSheet) private var sheet
    @Environment(\.sheetInset) private var sheetInset
    @Environment(\.inTranscript) private var inTranscript
    @Environment(\.formHeader) private var header
    @Environment(\.sduiPage) private var page
    @Environment(\.sduiGutter) private var gutter
    @Environment(\.formDocked) private var docked
    @Environment(\.sduiReading) private var reading

    var body: some View {
        if node.bool("rows") == true {
            rows
        } else if node.quiet {
            AskingCard(node: node)
                .padding(.horizontal, inTranscript ? 0 : edge)
                .padding(.bottom, inTranscript || docked || page ? 0 : theme.spacing.l)
        } else {
            plain
        }
    }

    private var rows: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(node.identifiedChildren.enumerated()), id: \.element.id) { index, child in
                if index > 0 {
                    theme.border.frame(height: 1)
                }
                SDUINodeView(node: child.node)
                    .equatable()
                    .environment(\.sduiGutter, false)
                    .environment(\.cardRowInset, theme.gutter + theme.spacing.s)
                    .padding(child.node.type == "choice" ? 0 : theme.gutter)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .font(theme.ui)
        .frame(maxWidth: .infinity, alignment: .leading)
        .environment(\.quietCard, node.quiet)
        .clipShape(RoundedRectangle(cornerRadius: theme.radius.l))
        .modifier(CardFrame(node: node))
        .padding(.horizontal, inTranscript ? 0 : docked ? theme.gutter * 2 : theme.gutter)
    }

    private var plain: some View {
        let tone = theme.tone(node.string("tone"))
        let fill = sheet ? theme.surface2 : tone.map(theme.toneBg) ?? theme.surface2
        return HStack(alignment: .firstTextBaseline, spacing: theme.spacing.l) {
            if let icon = node.string("icon") {
                Image(systemName: icon)
                    .foregroundStyle(tone ?? (node.string("tone") == "neutral" ? theme.muted : theme.text2))
            }
            VStack(alignment: .leading, spacing: theme.spacing.l) {
                SDUIChildren(node: node)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .environment(\.formHeader, nil)
            .environment(\.sduiGutter, gutter && !page)
            .environment(\.cardFill, fill)
            if let header {
                FormHeaderActionView(header: header)
            }
        }
        .font(theme.ui)
        .padding((reading ? theme.withGutter() : theme).gutter + theme.spacing.s)
        .frame(maxWidth: .infinity, alignment: .leading)
        .modifier(CardFrame(node: node))
        .padding(.horizontal, edge)
    }

    private var edge: CGFloat { sheetInset || page ? theme.gutter : theme.gutter * 2 }
}

private struct CardFrame: ViewModifier {
    let node: SDUINode

    @Environment(\.theme) private var theme
    @Environment(\.sduiSheet) private var sheet

    private var tone: Color? { node.bool("rows") == true && !node.quiet ? nil : theme.tone(node.string("tone")) }

    private var fill: Color {
        if node.quiet { return tone == nil ? theme.surface1 : .clear }
        return tone.map(theme.toneBg) ?? theme.surface2
    }

    private var stroke: Color {
        if node.quiet, tone == nil { return .clear }
        return tone.map(theme.toneBorder) ?? theme.border
    }

    @ViewBuilder func body(content: Content) -> some View {
        if sheet, let tone {
            content
                .background {
                    HStack(spacing: 0) {
                        tone.frame(width: 3)
                        theme.surface2
                    }
                    .clipShape(.rect(cornerRadius: theme.radius.l))
                }
        } else {
            content
                .background(RoundedRectangle(cornerRadius: theme.radius.l).fill(fill))
                .overlay(RoundedRectangle(cornerRadius: theme.radius.l).stroke(stroke, lineWidth: 1))
        }
    }
}

struct AskingCard: View {
    let node: SDUINode

    @Environment(FormState.self) private var form: FormState?
    @Environment(\.formHeader) private var header
    @Environment(\.formDocked) private var docked
    @Environment(\.formAnchor) private var anchor
    @Environment(\.composerDrafts) private var drafts
    @Environment(\.composerFocusSlot) private var focusSlot
    @Environment(\.focusRouter) private var router
    @Environment(\.theme) private var theme

    private static let foldCombo = KeyCombo("opt+q")

    static func foldedAnswer(in form: SDUINode) -> SDUINode? {
        guard form.type == "form", form.bool("dock") == true, let id = form.id, CardFolds.shared.contains(id), form.children.first?.quiet == true else { return nil }
        return answer(in: form)
    }

    private static func answer(in node: SDUINode) -> SDUINode? {
        let questions = choices(in: node)
        return questions.count == 1 && questions[0].choiceOther() != nil ? questions[0] : nil
    }

    private static func choices(in node: SDUINode) -> [SDUINode] {
        node.type == "choice" ? [node] : node.children.flatMap(choices)
    }

    private var foldID: String? { docked && form?.actionless == false ? anchor : nil }
    private var folded: Bool { foldID.map(CardFolds.shared.contains) ?? false }

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.l) {
            VStack(alignment: .leading, spacing: theme.spacing.l) {
                head
                if !folded { content }
            }
            .padding(.horizontal, theme.gutter + theme.spacing.l)
            .padding(.vertical, folded ? theme.spacing.l : theme.spacing.xl)
            .frame(maxWidth: .infinity, alignment: .leading)
            .modifier(CardFrame(node: node))
            if folded, let answer = Self.answer(in: node) {
                SDUINodeView(node: answer)
                    .environment(\.answersFolded, true)
            }
        }
        .font(theme.ui)
        .environment(\.formHeader, nil)
        .environment(\.sduiGutter, false)
        .environment(\.quietCard, true)
        .keyMonitor(active: foldID != nil && drafts?.formTyping.elsewhere(than: form?.key) != true) { event in
            guard Self.foldCombo?.fires(on: event) == true else { return false }
            if !event.isARepeat { fold() }
            return true
        }
    }

    private var head: some View {
        HStack(spacing: theme.spacing.l) {
            if let icon = node.string("icon") {
                Image(systemName: icon)
                    .foregroundStyle(theme.tone(node.string("tone")) ?? theme.text2)
            }
            if let title = node.children.first {
                SDUINodeView(node: title)
                    .lineLimit(1)
                    .layoutPriority(1)
            }
            if folded {
                Text(asked)
                    .foregroundStyle(theme.text2)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .help(asked)
            }
            if foldID != nil {
                Spacer(minLength: 0)
                QuietButton(label: folded ? "Show" : "Fold", help: KeyEntryLabel.tooltip(folded ? "Show the question" : "Fold the question", key: Self.foldCombo?.label), press: fold)
                    .testNode("\(anchor ?? "")/fold", role: "button")
            }
        }
    }

    private var asked: String {
        let questions = Self.choices(in: node)
        let at = questions.firstIndex { $0.id == form?.openChoice } ?? 0
        guard questions.indices.contains(at) else { return "" }
        let text = questions[at].string("text") ?? ""
        return questions.count > 1 ? "\(at + 1) of \(questions.count) · \(text)" : text
    }

    @ViewBuilder private var content: some View {
        let children = Array(node.identifiedChildren.dropFirst())
        let foot = foldID == nil ? nil : children.last
        ForEach(foot == nil ? children : children.dropLast()) { child in
            SDUINodeView(node: child.node).equatable().selectableText(child.node)
        }
        if let foot {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: theme.spacing.l) {
                    if let header { FormHeaderActionView(header: header) }
                    Spacer(minLength: 0)
                    SDUINodeView(node: foot.node).fixedSize()
                }
                VStack(alignment: .leading, spacing: theme.spacing.m) {
                    if let header { FormHeaderActionView(header: header) }
                    SDUINodeView(node: foot.node).frame(maxWidth: .infinity, alignment: .trailing)
                }
            }
        }
    }

    private func fold() {
        guard let foldID else { return }
        let own = Self.answer(in: node)?.choiceOther()?.id
        let written = own.map { form?.values[$0] != nil } ?? false
        CardFolds.shared.toggle(foldID)
        guard let focusSlot, let own else { return }
        let target = folded || written ? own : nil
        Task { @MainActor [router] in router?.request(focusSlot, node: target) }
    }
}

struct QuietButton: View {
    let label: String
    var icon: String?
    var help = ""
    let press: () -> Void

    @State private var hovering = false
    @FocusState private var focused: Bool
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: press) {
            HStack(spacing: theme.spacing.s) {
                if let icon { Image(systemName: icon) }
                Text(label)
            }
            .font(theme.uiSmall)
            .foregroundStyle(hovering ? theme.foreground : theme.text2)
            .padding(theme.spacing.chip)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(hovering ? theme.hover : .clear))
            .overlay { if focused { RoundedRectangle(cornerRadius: theme.radius.m).stroke(theme.accent, lineWidth: theme.focusRing) } }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(interactions: .activate)
        .focusEffectDisabled()
        .focused($focused)
        .onKeyPress(keys: [.space, .return]) { _ in
            press()
            return .handled
        }
        .onHover { hovering = $0 }
        .fixedSize()
        .help(help)
        .accessibilityLabel(label)
    }
}

extension EnvironmentValues {
    @Entry var cardFill: Color?
    @Entry var cardRowInset: CGFloat = 0
    @Entry var quietCard = false
    @Entry var answersFolded = false
    @Entry var inTranscript = false
}
