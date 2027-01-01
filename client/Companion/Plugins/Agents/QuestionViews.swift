import SwiftUI

import CompanionKit

struct QuestionCard: View {
    let question: String
    let agentName: String
    let subagent: Bool
    @State private var height: CGFloat = 0

    var body: some View {
        DockCard {
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 12) {
                    DockBadge(symbol: "questionmark.bubble.fill")
                    Text("\(agentName) is asking")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Color.warningInk)
                }
                if !question.isEmpty {
                    ScrollView {
                        Text(Markdown.inline(question))
                            .font(.title3.weight(.semibold))
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
                    }
                    .frame(maxHeight: height)
                    .scrollBounceBehavior(.basedOnSize)
                }
                Text(subagent ? "Paused until you answer. Your reply resumes the subagent." : "Paused until you answer.")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
        }
        .accessibilityElement(children: .combine)
    }
}

struct AnswerOnMacRow: View {
    let text: String
    @Environment(\.computerWord) private var computer

    var body: some View {
        DockCard {
            HStack(spacing: 12) {
                DockBadge(symbol: "laptopcomputer")
                VStack(alignment: .leading, spacing: 2) {
                    Text(text)
                        .font(.subheadline.weight(.semibold))
                        .lineLimit(2)
                    Text("Answer on the \(computer)")
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
        }
        .accessibilityElement(children: .combine)
    }
}

extension EnvironmentValues {
    @Entry var askedDocAction: ((String, String) -> Void)?
}

struct AskedRow: View {
    let question: Elicitation
    @Environment(\.askedDocAction) private var askedDocAction

    var body: some View {
        if let asked = question.askedDoc {
            AskedDocRecord(asked: asked, act: askedDocAction.map { act in { act(question.id, $0) } })
        } else {
            summary
        }
    }

    private var summary: some View {
        Label {
            Text((question.answer ?? "No longer pending") + " · " + question.request.message)
                .lineLimit(1)
                .truncationMode(.tail)
        } icon: {
            Image(systemName: question.response?.action == "accept" ? "checkmark" : question.response == nil ? "clock" : "xmark")
        }
        .font(.footnote)
        .foregroundStyle(Color.captionInk)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct ElicitationCard: View {
    let question: Elicitation
    let agentName: String
    let blocked: String?
    @Binding var draft: ElicitationDraft
    @Binding var folded: Bool
    var focused: FocusState<String?>.Binding
    var composer = ""
    var askInDoc: (@MainActor () async throws -> Void)?
    let send: @MainActor (String, [Elicitation.Answer]) async throws -> Void
    @State private var sending = false
    @State private var askedDoc = 0
    @ScaledMetric(relativeTo: .subheadline) private var docRing: CGFloat = 32
    @State private var failure: String?
    @State private var bodyHeight: CGFloat = 0
    @State private var armedPage: Int?
    @State private var armToken = 0
    @Environment(\.openURL) private var openURL
    @Environment(\.openDoc) private var openDoc
    @Environment(\.asideEntry) private var asideEntry
    @Environment(\.verticalSizeClass) private var verticalSizeClass
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass

    var body: some View {
        Group {
            if folded {
                bar
            } else {
                card
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("elicitation-card")
        .onAppear { rearm() }
        .onChange(of: folded) {
            if folded { focused.wrappedValue = nil }
            rearm()
        }
    }

    private var card: some View {
        DockCard(top: 6) {
            VStack(alignment: .leading, spacing: 12) {
                if !(verticalSizeClass == .compact && focused.wrappedValue != nil) {
                    VStack(spacing: 6) {
                        Capsule()
                            .fill(Color.faint)
                            .frame(width: 36, height: 5)
                            .frame(maxWidth: .infinity)
                            .accessibilityHidden(true)
                        header
                    }
                    .contentShape(.rect)
                    .gesture(DragGesture(minimumDistance: 12).onEnded { value in
                        if value.translation.height > 24 || value.predictedEndTranslation.height > 120 { setFolded(true) }
                    })
                    .accessibilityElement(children: .contain)
                    .accessibilityIdentifier("question-grab")
                }
                ScrollViewReader { proxy in
                    ScrollView {
                        VStack(alignment: .leading, spacing: 12) {
                            message
                            if question.isURL {
                                link
                            } else {
                                docs
                                fields
                            }
                        }
                        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { bodyHeight = $0 }
                    }
                    .frame(maxHeight: bodyHeight)
                    .scrollBounceBehavior(.basedOnSize)
                    .id(page)
                    .task(id: focused.wrappedValue) {
                        guard let field = focused.wrappedValue else { return }
                        try? await Task.sleep(for: .milliseconds(350))
                        withAnimation { proxy.scrollTo(field, anchor: .bottom) }
                    }
                    .onChange(of: draft.texts) {
                        guard let field = focused.wrappedValue else { return }
                        proxy.scrollTo(field, anchor: .bottom)
                    }
                }
                actions
                if let blocked {
                    Text(blocked)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(2)
                }
                if let failure {
                    Label(failure, systemImage: "exclamationmark.triangle.fill")
                        .font(.footnote)
                        .foregroundStyle(Color.danger)
                }
            }
        }
    }

    private var bar: some View {
        let summary = question.foldSummary(draft, agentName: agentName)
        return Button {
            setFolded(false)
        } label: {
            HStack(spacing: 12) {
                DockBadge(symbol: question.isURL ? "person.badge.key.fill" : "questionmark.bubble.fill")
                VStack(alignment: .leading, spacing: 1) {
                    Text(summary.title)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Color.warningInk)
                    Text(Markdown.inline(summary.detail))
                        .font(.caption)
                        .foregroundStyle(Color.captionInk)
                }
                .lineLimit(1)
                Spacer(minLength: 0)
                foldChevron("chevron.up")
            }
            .padding(.leading, 14)
            .padding(.trailing, 6)
            .frame(minHeight: 56)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background {
                RoundedRectangle(cornerRadius: 20)
                    .fill(Color.surface1)
                    .overlay(RoundedRectangle(cornerRadius: 20).fill(Color.warning.opacity(0.10)))
            }
            .overlay(RoundedRectangle(cornerRadius: 20).strokeBorder(Color.warning.opacity(0.55), lineWidth: 1))
            .contentShape(.rect(cornerRadius: 20))
        }
        .buttonStyle(.plain)
        .keyboardShortcut("q", modifiers: .option)
        .simultaneousGesture(DragGesture(minimumDistance: 12).onEnded { value in
            if value.translation.height < -24 { setFolded(false) }
        })
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(summary.title)
        .accessibilityValue(summary.detail)
        .accessibilityHint("Shows the question")
        .accessibilityAddTraits(.isButton)
        .accessibilityIdentifier("question-bar")
    }

    private func foldChevron(_ symbol: String) -> some View {
        Image(systemName: symbol)
            .font(.footnote.weight(.bold))
            .foregroundStyle(Color.captionInk)
            .frame(width: 30, height: 30)
            .background(Color.surface2, in: .circle)
            .frame(width: 32, height: 44)
            .contentShape(.rect)
    }

    private var foldButton: some View {
        Button {
            setFolded(true)
        } label: {
            foldChevron("chevron.down")
        }
        .buttonStyle(.plain)
        .keyboardShortcut("q", modifiers: .option)
        .fixedSize()
        .layoutPriority(2)
        .accessibilityLabel("Fold")
        .accessibilityHint("Folds the question to one line so you can read the chat")
        .accessibilityIdentifier("question-fold")
    }

    private func setFolded(_ fold: Bool) {
        withAnimation(.snappy) { folded = fold }
    }

    private func rearm() {
        armToken += 1
        let token = armToken
        armedPage = nil
        Task {
            try? await Task.sleep(for: .milliseconds(600))
            if armToken == token { armedPage = page }
        }
    }

    private var header: some View {
        ViewThatFits(in: .horizontal) {
            headerRow(count: true, wraps: false)
            headerRow(count: false, wraps: false)
            headerRow(count: false, wraps: true)
        }
    }

    private func headerRow(count: Bool, wraps: Bool) -> some View {
        HStack(spacing: 8) {
            HStack(spacing: 10) {
                DockBadge(symbol: question.isURL ? "person.badge.key.fill" : "questionmark.bubble.fill")
                Text(question.isURL ? "\(agentName) needs you to sign in" : "\(agentName) is asking")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Color.warningInk)
                    .fixedSize(horizontal: !wraps, vertical: true)
            }
            .contentShape(.rect)
            .onTapGesture { setFolded(true) }
            Spacer(minLength: 0)
            if paged {
                stepper(count: count)
            }
            if let askDoc {
                askDocButton(askDoc)
            }
            foldButton
        }
    }

    private var askDoc: Elicitation.AskDocAction? {
        question.isURL || askInDoc == nil ? nil : question.request.askDoc
    }

    private func askDocButton(_ action: Elicitation.AskDocAction) -> some View {
        let wide = horizontalSizeClass == .regular
        return Button {
            askedDoc += 1
            run { try await askInDoc?() }
        } label: {
            Group {
                if wide {
                    Label(action.label, systemImage: action.glyph)
                        .font(.subheadline.weight(.semibold))
                        .lineLimit(1)
                        .padding(.horizontal, 12)
                        .frame(minHeight: 32)
                        .overlay(Capsule().strokeBorder(Color.accentLine, lineWidth: 1))
                } else {
                    Image(systemName: action.glyph)
                        .font(.subheadline.weight(.semibold))
                        .frame(width: docRing, height: docRing)
                        .overlay(Circle().strokeBorder(Color.accentLine, lineWidth: 1))
                        .frame(minWidth: 44, minHeight: 44)
                }
            }
            .foregroundStyle(Color.accentColor)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .fixedSize()
        .layoutPriority(2)
        .modifier(KeyShortcut(key: action.key))
        .disabled(!enabled || sending)
        .opacity(enabled ? 1 : 0.5)
        .sensoryFeedback(.impact(weight: .light), trigger: askedDoc)
        .accessibilityLabel(action.label)
        .accessibilityHint(action.hint(question.answeredTitles(question.askDocAnswers(draft, composer: composer))))
        .accessibilityIdentifier("elicitation.askdoc")
    }

    private var enabled: Bool {
        blocked == nil
    }

    private var armed: Bool {
        armedPage == page
    }

    private var answerable: Bool {
        enabled && armed && !sending
    }

    private var questions: [Elicitation.Question] {
        question.questions
    }

    private var paged: Bool {
        questions.count > 1
    }

    private var page: Int {
        min(draft.page, max(questions.count - 1, 0))
    }

    private func stepper(count: Bool) -> some View {
        HStack(spacing: 8) {
            HStack(spacing: 6) {
                ForEach(questions.indices, id: \.self) { index in
                    Capsule()
                        .fill(index == page ? Color.primary : Color.faint)
                        .frame(width: index == page ? 18 : 7, height: 7)
                }
            }
            if count {
                Text("\(page + 1) of \(questions.count)")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .fixedSize()
            }
        }
        .fixedSize()
    }

    @ViewBuilder
    private var message: some View {
        if paged {
            Text(Markdown.inline(question.request.message))
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled)
        } else {
            Text(Markdown.inline(question.request.message))
                .font(.title3.weight(.semibold))
                .fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled)
        }
    }

    @ViewBuilder
    private var docs: some View {
        if let openDoc {
            ForEach(question.docs) { card in
                DocCardButton(card: card) { openDoc(card.path) }
            }
        }
    }

    @ViewBuilder
    private var link: some View {
        if let url = question.request.url {
            CodeBlock(text: url, lines: 2)
        }
    }

    private var fields: some View {
        let single = question.singleChoice
        return VStack(alignment: .leading, spacing: 12) {
            ForEach(paged ? [questions[page]] : questions) { item in
                let field = item.field
                VStack(alignment: .leading, spacing: 6) {
                    if paged {
                        Text(Markdown.inline(heading(field)))
                            .font(.title3.weight(.semibold))
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                            .padding(.bottom, 6)
                    } else if field.key != single?.key, !field.title.isEmpty || !field.description.isEmpty {
                        Text(heading(field))
                            .font(.footnote.weight(.semibold))
                            .foregroundStyle(Color.captionInk)
                            .textSelection(.enabled)
                    }
                    input(field, single: field.key == single?.key)
                    if let other = item.other {
                        otherRow(other, of: field, single: field.key == single?.key)
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var labels: Elicitation.Labels { question.request.labels }

    private func heading(_ field: Elicitation.Field) -> String {
        field.description.isEmpty || field.type == "text" ? field.label : field.description
    }

    @ViewBuilder
    private func input(_ field: Elicitation.Field, single: Bool, placeholder: String? = nil) -> some View {
        switch field.type {
        case "choice", "multi":
            ForEach(field.options) { option in
                let selected = draft.picks[field.key, default: []].contains(option.value)
                let anchor = AsideAnchor(elicitation: question.id, field: question.request.fields.firstIndex { $0.key == field.key }, option: option.value)
                Button {
                    if single {
                        submit("accept", draft.answers(question.request.fields, picking: option, in: field))
                    } else {
                        draft.toggle(field, option)
                    }
                } label: {
                    ChoiceRow(title: option.label, detail: option.description, symbol: symbol(field, selected: selected, single: single), selected: selected, aside: asideEntry?.mark(anchor))
                }
                .buttonStyle(.plain)
                .disabled(!answerable)
                .accessibilityAddTraits(selected ? .isSelected : [])
                .optionMenu(anchor, title: option.label, detail: option.description)
            }
        case "boolean":
            Toggle(field.label, isOn: Binding(get: { draft.toggles[field.key] ?? false }, set: { draft.toggles[field.key] = $0 }))
        default:
            TextField(placeholder ?? (field.type == "text" ? (field.description.isEmpty ? field.label : field.description) : field.label), text: Binding(get: { draft.texts[field.key] ?? "" }, set: { draft.texts[field.key] = $0 }), axis: .vertical)
                .lineLimit(1...4)
                .keyboardType(field.type == "text" ? .default : .decimalPad)
                .focused(focused, equals: field.key)
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .background(Color.surface2, in: .rect(cornerRadius: 14))
                .id(field.key)
        }
    }

    @ViewBuilder
    private func otherRow(_ other: Elicitation.Field, of field: Elicitation.Field, single: Bool) -> some View {
        let open = draft.opened.contains(other.key)
        Button {
            draft.toggleOther(other)
            focused.wrappedValue = open ? nil : other.key
        } label: {
            ChoiceRow(title: labels.other, symbol: symbol(field, selected: open, single: single), selected: open, muted: true)
        }
        .buttonStyle(.plain)
        .disabled(!answerable)
        .accessibilityAddTraits(open ? .isSelected : [])
        if open {
            input(other, single: false, placeholder: labels.answer)
        }
    }

    private func symbol(_ field: Elicitation.Field, selected: Bool, single: Bool) -> String? {
        single ? nil : ChoiceRow.symbol(multi: field.type == "multi", selected: selected)
    }

    @ViewBuilder
    private var actions: some View {
        if question.isURL {
            VStack(spacing: 10) {
                PrimaryCapsule(title: "Open") {
                    guard let link = question.request.url, let url = URL(string: link), MarkdownLinkPolicy.allows(url) else { return }
                    openURL(url)
                    submit("accept", [])
                }
                PlainCapsule(title: "Decline", tint: Color.danger) { submit("decline", []) }
            }
            .answering(answerable, enabled: enabled)
        } else if paged {
            HStack(spacing: 10) {
                Group {
                    if page == 0 {
                        skip
                    } else {
                        PlainCapsule(title: labels.back, tint: .primary) { turn(to: page - 1) }
                            .disabled(!armed)
                    }
                }
                .frame(maxWidth: 110)
                if page < questions.count - 1 {
                    PrimaryCapsule(title: labels.next) { turn(to: page + 1) }
                        .disabled(!armed)
                } else {
                    sendButton
                }
            }
        } else {
            HStack(spacing: 10) {
                if question.singleChoice == nil || !draft.opened.isEmpty {
                    sendButton
                }
                skip
            }
        }
    }

    private var skip: some View {
        PlainCapsule(title: labels.skip, tint: .primary) { submit("decline", []) }
            .answering(answerable, enabled: enabled)
    }

    private var sendButton: some View {
        let canSend = question.canSend(draft)
        return PrimaryCapsule(title: labels.send) { submit("accept", draft.answers(question.request.fields)) }
            .answering(answerable && canSend, enabled: enabled && canSend)
    }

    private func turn(to target: Int) {
        focused.wrappedValue = nil
        draft.page = target
        rearm()
    }

    private func submit(_ action: String, _ answers: [Elicitation.Answer]) {
        run { try await send(action, answers) }
    }

    private func run(_ work: @escaping @MainActor () async throws -> Void) {
        sending = true
        failure = nil
        Task {
            do {
                try await work()
            } catch {
                failure = (error as? RemoteError)?.message ?? error.localizedDescription
                sending = false
            }
        }
    }
}
