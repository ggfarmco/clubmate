import SwiftUI

import CompanionKit

@MainActor
@Observable
final class WayFlow {
    struct Step: Identifiable {
        let id = UUID()
        let way: BacklogWay
        let task: Int
        let title: String
        var start: BacklogStart?
        var summary: String?

        var number: String { "#\(task)" }
    }

    let context: PluginContext
    let store: BacklogStore
    var sheet: Step?
    var asking: Step?
    var failure: String?
    @ObservationIgnored var landed: String?

    init(context: PluginContext, store: BacklogStore) {
        self.context = context
        self.store = store
    }

    func pick(_ kind: BacklogWay.Kind, _ id: Int) {
        attempt(failing) { [self] in
            guard let task = try await store.get(id), let way = task.top?.way(kind) else {
                failure = "#\(id) has changed. Open it to see what you can do now."
                return
            }
            run(way, task)
        }
    }

    func run(_ way: BacklogWay, _ task: BacklogTask) {
        let discuss = way.kind == .discuss
        run(Step(way: way, task: task.id, title: task.title, start: discuss ? task.top?.discuss : task.primary?.start, summary: task.primary?.summary))
    }

    func run(_ step: Step) {
        let way = step.way
        switch way.kind {
        case .openDiscussion, .openSession:
            if let session = way.session { open(session) }
        case .openCard:
            if let card = way.card { context.navigation.openFactoryPage(CardEntry.page(of: card)) }
        case .start where step.start != nil, .discuss where step.start != nil, .send where way.send?.boards.isEmpty == false:
            sheet = step
        case .wontDo:
            sheet = step
        case .send, .delete:
            break
        default:
            if way.confirm == nil { perform(step) } else { asking = step }
        }
    }

    func perform(_ step: Step) {
        attempt(failing) { [self] in
            try await write(step)
            if let session = landed {
                landed = nil
                open(session)
            }
        }
    }

    func open(_ session: String) {
        context.navigation.reach(.session(session), from: context.navigation.origin())
    }

    func pulled() async {
        if !store.fetched { await store.refresh() }
    }

    private var failing: Binding<String?> {
        Binding(get: { self.failure }, set: { self.failure = $0 })
    }

    private func write(_ step: Step) async throws {
        await pulled()
        let id = step.task
        switch step.way.kind {
        case .start: try await store.start(id)
        case .discuss: landed = try await store.discuss(id)
        case .workHere: try await store.workHere(id)
        case .keep, .endDiscussion: try await store.keep(id)
        case .returnToBacklog: try await store.returnToBacklog(id)
        case .takeBack: try await store.takeBack(id)
        case .release: try await store.release(id)
        case .done: try await store.done(id)
        case .send, .wontDo, .delete, .openDiscussion, .openSession, .openCard: break
        }
    }
}

extension View {
    func wayFlow(_ flow: WayFlow) -> some View {
        modifier(WayFlowSheets(flow: flow))
    }
}

private struct WayFlowSheets: ViewModifier {
    @Bindable var flow: WayFlow

    func body(content: Content) -> some View {
        content
            .sheet(item: $flow.sheet, onDismiss: arrived) { step in
                NavigationStack { page(step) }
                    .presentationDetents([.medium, .large])
            }
            .alert(flow.asking?.way.confirm?.title ?? "", isPresented: Binding(get: { flow.asking != nil }, set: { if !$0 { flow.asking = nil } }), presenting: flow.asking) { step in
                Button(step.way.confirm?.button ?? step.way.plainLabel, role: step.way.confirm?.danger == true ? .destructive : nil) { flow.perform(step) }
                Button("Cancel", role: .cancel) {}
            } message: { step in
                Text(step.way.confirm?.words ?? "")
            }
            .actionFailure($flow.failure)
    }

    private func arrived() {
        guard let session = flow.landed else { return }
        flow.landed = nil
        flow.open(session)
    }

    @ViewBuilder
    private func page(_ step: WayFlow.Step) -> some View {
        let store = flow.store
        let close = { flow.sheet = nil }
        switch step.way.kind {
        case .send:
            SendTaskView(number: step.number, send: step.way.send ?? BacklogSend(boards: []), cancel: close) { board in
                await flow.pulled()
                try await store.send(step.task, to: board)
                close()
            }
        case .discuss:
            DiscussTaskView(number: step.number, options: step.start ?? BacklogStart(), cancel: close) { pick, words in
                flow.landed = try await store.discuss(step.task, agent: pick.agent, model: pick.model, effort: pick.effort, where: pick.place, prompt: words)
                close()
            }
        case .start:
            StartAgentView(number: step.number, summary: step.summary, options: step.start ?? BacklogStart()) { pick, prompt in
                try await store.start(step.task, agent: pick.agent, model: pick.model, effort: pick.effort, mode: pick.mode, where: pick.place, prompt: prompt)
                close()
            } cancel: {
                close()
            }
        case .wontDo:
            CloseTaskView(number: step.number, title: step.title, confirm: step.way.confirm) { reason in
                try await store.close(step.task, reason: reason)
                close()
            } cancel: {
                close()
            }
        default:
            EmptyView()
        }
    }
}

struct TaskStateLine: View {
    let state: BacklogState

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
        if !state.text.isEmpty {
            Text(state.text)
                .foregroundStyle(Color.tone(state.tone) ?? Color.captionInk)
        }
    }
}

struct TaskWays: View {
    let lead: BacklogWay?
    let rest: [BacklogWay]
    var wide = false
    let writes: Bool
    let run: (BacklogWay) -> Void

    init(lead: BacklogWay?, rest: [BacklogWay], wide: Bool = false, writes: Bool, run: @escaping (BacklogWay) -> Void) {
        self.lead = lead
        self.rest = rest
        self.wide = wide
        self.writes = writes
        self.run = run
    }

    init(_ ways: [BacklogWay], wide: Bool, writes: Bool, run: @escaping (BacklogWay) -> Void) {
        let lead = ways.first(where: \.primary)
        self.init(lead: lead, rest: ways.filter { $0.kind != lead?.kind }, wide: wide, writes: writes, run: run)
    }

    private var quiet: BacklogWay? {
        rest.count == 1 ? rest.first { $0.kind.leaves } : nil
    }

    var body: some View {
        if wide {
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
            if way.kind == quiet?.kind {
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
                        if way.kind != rest.first?.kind { Divider() }
                        plain(way) {
                            HStack {
                                label(way)
                                Spacer(minLength: 8)
                                if way.kind.picks {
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

    private func button(_ way: BacklogWay, whole: Bool = false) -> some View {
        Button { run(way) } label: {
            Label(way.plainLabel, systemImage: way.icon ?? "arrow.right")
                .fontWeight(.semibold)
                .foregroundStyle(off(way) ? AnyShapeStyle(.secondary) : AnyShapeStyle(Color.onAccent))
                .lineLimit(1)
                .frame(maxWidth: whole ? .infinity : nil, minHeight: whole ? 36 : 34)
        }
        .buttonStyle(.glassProminent)
        .buttonBorderShape(.capsule)
        .disabled(off(way))
        .accessibilityIdentifier("way." + way.kind.rawValue)
    }

    private func quietButton(_ way: BacklogWay) -> some View {
        plain(way) {
            Text(way.label)
                .foregroundStyle(Color.captionInk)
                .frame(minHeight: 44)
                .padding(.horizontal, 12)
        }
    }

    private func plain(_ way: BacklogWay, @ViewBuilder label: () -> some View) -> some View {
        Button { run(way) } label: { label().contentShape(.rect) }
            .buttonStyle(.plain)
            .disabled(off(way))
            .opacity(off(way) ? 0.5 : 1)
            .accessibilityIdentifier("way." + way.kind.rawValue)
    }

    private func label(_ way: BacklogWay) -> some View {
        HStack(spacing: 12) {
            Image(systemName: way.icon ?? "arrow.right")
                .font(.subheadline)
                .frame(width: 22)
            VStack(alignment: .leading, spacing: 2) {
                Text(way.plainLabel)
                if let brief = way.brief {
                    Text(brief)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                }
            }
            .lineLimit(1)
        }
        .frame(minHeight: 44)
    }

    private func off(_ way: BacklogWay) -> Bool {
        !writes && !way.kind.opens
    }
}

struct TaskAgreedCard: View {
    let discussion: SessionDiscussion
    let space: AgreedCard.Space
    let folded: Bool
    let changes: () -> Void
    @State private var flow: WayFlow

    init(discussion: SessionDiscussion, space: AgreedCard.Space, folded: Bool, context: PluginContext, store: BacklogStore, changes: @escaping () -> Void) {
        self.discussion = discussion
        self.space = space
        self.folded = folded
        self.changes = changes
        _flow = State(initialValue: WayFlow(context: context, store: store))
    }

    private var number: String {
        "#\(discussion.task)"
    }

    var body: some View {
        let queued = flow.store.queued(discussion.task)
        let ways = discussion.ways
        DockCard(neutral: true) {
            VStack(alignment: .leading, spacing: 10) {
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("\(number) is updated")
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
                ForEach(queued) { item in
                    QueuedLine(item: item, queuedLine: flow.context.connection.queuedLine, sendAgain: { again(item) }) { flow.store.queue.cancel(item) }
                }
                if space == .full, !folded, queued.allSatisfy({ $0.failure != nil }) {
                    TaskWays(lead: ways.first, rest: Array(ways.dropFirst()), writes: flow.context.connection.canWrite) { way in
                        flow.run(WayFlow.Step(way: way, task: discussion.task, title: discussion.title))
                    }
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
        }
        .wayFlow(flow)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("agreed.card")
        .task { await flow.pulled() }
    }

    private func again(_ item: QueuedAction) {
        attempt(Bindable(flow).failure) { try await flow.store.sendAgain(item) }
    }
}

private struct SendTaskView: View {
    let number: String
    let send: BacklogSend
    let cancel: () -> Void
    let submit: @MainActor (BacklogBoard) async throws -> Void
    @State private var board: String?
    @State private var sending = false
    @State private var failure: String?

    private var picked: BacklogBoard? {
        send.boards.first { $0.id == board } ?? send.boards.first
    }

    var body: some View {
        Form {
            Section {
                ForEach(send.boards) { option in
                    Button { board = option.id } label: { row(option) }
                        .buttonStyle(.plain)
                        .accessibilityAddTraits(option.id == picked?.id ? .isSelected : [])
                }
            }
            Section {
                LabeledContent("Includes", value: send.includes)
            } footer: {
                Text(send.text)
                    .foregroundStyle(send.cut ? Color.warningInk : Color.captionInk)
            }
        }
        .navigationTitle("Send \(number)")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            SheetActions(title: "Send", sending: sending, disabled: picked == nil, cancel: cancel) {
                guard let picked else { return }
                sending = true
                attempt($failure) {
                    defer { sending = false }
                    try await submit(picked)
                }
            }
        }
        .actionFailure($failure)
    }

    private func row(_ option: BacklogBoard) -> some View {
        HStack(spacing: 12) {
            Text(option.title)
                .fontWeight(option.id == picked?.id ? .semibold : .regular)
            Spacer(minLength: 8)
            if let step = option.firstStep, !step.isEmpty {
                Text("First step · \(step)")
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
            }
            Image(systemName: "checkmark")
                .foregroundStyle(.tint)
                .opacity(option.id == picked?.id ? 1 : 0)
        }
        .contentShape(.rect)
    }
}

private struct DiscussTaskView: View {
    let number: String
    let options: BacklogStart
    let cancel: () -> Void
    let submit: @MainActor (StartPick, String) async throws -> Void
    @State private var pick: StartPick
    @State private var words = ""
    @State private var sending = false
    @State private var failure: String?

    init(number: String, options: BacklogStart, cancel: @escaping () -> Void, submit: @escaping @MainActor (StartPick, String) async throws -> Void) {
        self.number = number
        self.options = options
        self.cancel = cancel
        self.submit = submit
        _pick = State(initialValue: StartPick(options))
    }

    private var agent: BacklogAgent? {
        options.agents.first { $0.value == pick.agent }
    }

    var body: some View {
        Form {
            Section {
                StartAgentRows(options: options, efforts: (agent?.efforts.count ?? 0) > 1, pick: $pick)
                StartChoiceRow(title: "Where", choices: StartChoice.list(options.where), selection: $pick.place)
            }
            Section {
                TextField("What would you like to discuss? (Optional)", text: $words, axis: .vertical)
                    .lineLimit(2...8)
                    .accessibilityIdentifier("discussWords")
            } footer: {
                if let owns = options.owns { Text(owns) }
            }
        }
        .navigationTitle("Discuss \(number)")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            SheetActions(title: "Discuss", sending: sending, disabled: agent?.blocked != nil, cancel: cancel) {
                sending = true
                attempt($failure) {
                    defer { sending = false }
                    try await submit(pick, words)
                }
            }
        }
        .actionFailure($failure)
    }
}

private struct SheetActions: ToolbarContent {
    let title: String
    let sending: Bool
    let disabled: Bool
    let cancel: () -> Void
    let submit: () -> Void

    var body: some ToolbarContent {
        ToolbarItem(placement: .cancellationAction) {
            Button("Cancel", action: cancel)
        }
        ToolbarItem(placement: .confirmationAction) {
            if sending {
                ProgressView()
            } else {
                Button(action: submit) {
                    Text(title)
                        .foregroundStyle(disabled ? AnyShapeStyle(.secondary) : AnyShapeStyle(Color.onAccent))
                }
                .buttonStyle(.glassProminent)
                .disabled(disabled)
            }
        }
    }
}
