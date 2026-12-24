import SwiftUI

import ClubmateDocument
import CompanionKit

private struct TaskDetail: Equatable {
    let task: BacklogTask?
    var fresh = false
    var failed = false
}

private struct TaskFetch: Equatable {
    let task: BacklogTask
    let online: Bool
    let retry: Int
    let cards: Int
}

struct TaskDetailView: View {
    let context: PluginContext
    let store: BacklogStore
    let taskID: Int
    @State private var editing = false
    @State private var failure: String?
    @State private var closing: BacklogTask?
    @State private var flow: WayFlow
    @State private var detail: TaskDetail?
    @State private var retries = 0
    @Environment(\.colorScheme) private var scheme
    @Environment(\.openURL) private var openURL
    @Environment(\.horizontalSizeClass) private var sizeClass

    init(context: PluginContext, store: BacklogStore, taskID: Int) {
        self.context = context
        self.store = store
        self.taskID = taskID
        _flow = State(initialValue: WayFlow(context: context, store: store))
    }

    private var top: BacklogTop? {
        detail?.task?.top
    }

    private var offersWays: Bool {
        context.connection.supports(BacklogCommand.discuss)
    }

    var body: some View {
        Group {
            if let task = store.task(taskID) {
                content(task)
                    .environment(\.rowFaintInk, .faint)
                    .toolbar {
                        ToolbarItem(placement: .primaryAction) {
                            Button("Edit") { editing = true }
                                .disabled(!context.connection.canWrite || detail?.fresh != true)
                        }
                        ToolbarItem(placement: .primaryAction) {
                            Menu("More", systemImage: "ellipsis") {
                                ShowInButton()
                                TaskActions(task: task, store: store, agentStart: context.connection.supports(BacklogCommand.start), discusses: offersWays, page: top != nil, failure: $failure, close: closes ? { closing = $0 } : nil) { kind in
                                    if let full = detail?.task, let way = top?.way(kind) { flow.run(way, full) } else { flow.pick(kind, taskID) }
                                }
                            }
                            .disabled(!context.connection.canWrite)
                        }
                    }
                    .sheet(isPresented: $editing) {
                        NavigationStack {
                            TaskEditorView(store: store, connection: context.connection, task: detail?.task ?? task) { _ in editing = false }
                        }
                    }
            } else if store.fetched {
                ContentUnavailableView("Task Not Found", systemImage: "checklist", description: Text("It was deleted or moved out of this workspace."))
            } else if let error = store.error {
                ContentUnavailableView("Task Unavailable", systemImage: "checklist", description: Text(error))
            } else if store.fetched {
                ContentUnavailableView("Task Not Found", systemImage: "checklist")
            } else {
                ProgressView()
            }
        }
        .navigationTitle(store.task(taskID)?.number ?? "Task")
        .navigationBarTitleDisplayMode(.inline)
        .transcriptViewers(key: "task/\(taskID)", store: nil)
        .closeTask($closing, store: store)
        .actionFailure($failure)
        .wayFlow(flow)
        .task(id: context.connection.state == .online) { await store.refreshIfStale() }
    }

    private var closes: Bool {
        context.connection.supports(BacklogCommand.close)
    }

    @ViewBuilder
    private func wontDoButton(_ task: BacklogTask) -> some View {
        if closes {
            Button("Won't do", systemImage: BacklogStatus.wontDo.symbol) { closing = task }
                .buttonStyle(.glass)
        }
    }

    private func content(_ task: BacklogTask) -> some View {
        let full = detail?.task ?? task
        return ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                ForEach(store.queued(taskID)) { queued in
                    QueuedLine(item: queued, queuedLine: context.connection.queuedLine, sendAgain: { attempt($failure) { try await store.sendAgain(queued) } }) { store.queue.cancel(queued) }
                        .padding(12)
                        .background(.quaternary.opacity(0.5), in: .rect(cornerRadius: 12))
                }
                HStack(spacing: 8) {
                    Label(task.status.label, systemImage: task.status.symbol)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Color.captionInk)
                    if let glyph = task.priority.glyph {
                        Text("\(glyph) \(task.priority.label)")
                            .font(.subheadline)
                            .foregroundStyle(Color.captionInk)
                            .accessibilityLabel("\(task.priority.label) priority")
                    }
                }
                Text(task.title)
                    .font(.title2.bold())
                    .textSelection(.enabled)
                if top != nil {
                    if let state = top?.state { TaskStateLine(state: state) }
                } else if offersWays, detail?.failed != true {
                    EmptyView()
                } else {
                    ownerLines(task)
                }
                buttons(task)
                if !full.tags.isEmpty {
                    VStack(alignment: .leading, spacing: 16) {
                        HStack(alignment: .firstTextBaseline, spacing: 14) {
                            Text("Tags")
                            Text(full.tags.joined(separator: ", "))
                                .foregroundStyle(Color.captionInk)
                        }
                        .font(.subheadline)
                        .accessibilityElement(children: .combine)
                        Divider()
                    }
                }
                if !task.note.isEmpty {
                    Text(task.note)
                        .font(.callout)
                        .textSelection(.enabled)
                        .padding(12)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(.quaternary.opacity(0.5), in: .rect(cornerRadius: 12))
                }
                if !full.description.isEmpty, detail != nil {
                    if let html = full.descriptionHtml {
                        DocumentWebView(content: DocumentContent(path: "", html: html, rev: html.hashValue), theme: .phone(dark: scheme == .dark), size: .fit, onLink: follow)
                    } else {
                        MarkdownView(text: full.description)
                            .textSelection(.enabled)
                    }
                } else if detail?.failed == true, detail?.task == nil {
                    HStack {
                        Text("Couldn't load the description")
                            .foregroundStyle(Color.captionInk)
                        Spacer()
                        Button("Retry") { retries += 1 }
                            .buttonStyle(.borderless)
                            .disabled(context.connection.state != .online)
                    }
                    .font(.footnote)
                    .accessibilityIdentifier("taskBodyFailed")
                }
                if let full = detail?.task, !full.links.isEmpty {
                    TaskSection(title: "Links", count: full.links.count) {
                        ForEach(full.links) { link in
                            Button { context.navigation.push(.task(link.task), from: context.navigation.origin()) } label: {
                                TaskRefRow(symbol: (link.status ?? .other).symbol, label: "#\(link.task) \(link.title ?? "")", detail: link.detail, chevron: true, stacked: true)
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
                if let full = detail?.task, !full.cards.isEmpty {
                    TaskSection(title: "Cards", count: full.cards.count) {
                        ForEach(full.cards) { cardRow($0, task: full.id) }
                    }
                }
                if let full = detail?.task, !full.attachments.isEmpty {
                    TaskSection(title: "Attachments", count: full.attachments.count) {
                        ForEach(Array(full.attachments.enumerated()), id: \.offset) { _, attachment in
                            if opensHere(attachment) {
                                Button { open(attachment) } label: {
                                    TaskRefRow(symbol: attachment.symbol, label: attachment.label, detail: attachment.kindWord, chevron: true)
                                }
                                .buttonStyle(.plain)
                            } else {
                                TaskRefRow(symbol: attachment.symbol, label: attachment.label, detail: "on the Mac", chevron: false)
                            }
                        }
                    }
                }
                if let full = detail?.task, !full.history.isEmpty {
                    TaskSection(title: "Owners", count: full.history.count) {
                        ForEach(Array(full.history.enumerated()), id: \.offset) { _, event in
                            if let session = event.session {
                                Button { openSession(session) } label: { OwnerRow(event: event) }
                                    .buttonStyle(.plain)
                            } else {
                                OwnerRow(event: event)
                            }
                        }
                    }
                }
                Text(footer(task))
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            .padding()
            .frame(maxWidth: 720, alignment: .leading)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .refreshable { await store.refresh() }
        .task(id: TaskFetch(task: task, online: context.connection.state == .online, retry: retries, cards: store.cardChanges)) {
            if detail == nil, let saved = store.saved(task.id) {
                detail = TaskDetail(task: saved)
            }
            let full = try? await store.get(task.id)
            guard !Task.isCancelled else { return }
            detail = TaskDetail(task: full ?? detail?.task, fresh: full != nil || detail?.fresh == true, failed: full == nil)
        }
        .onChange(of: store.arrival) { _, arrival in
            guard let arrival, arrival.task == taskID, flow.sheet == nil, !editing else { return }
            store.arrival = nil
            openSession(arrival.session)
        }
    }

    @ViewBuilder
    private func ownerLines(_ task: BacklogTask) -> some View {
        if task.status == .inProgress, let owner = BacklogPlugin.owner(task, context: context) {
            Label("In progress by \(([owner] + [detail?.task?.ownerState].compactMap { $0 }).joined(separator: " · "))", systemImage: "person.crop.circle")
                .font(.callout)
                .foregroundStyle(Color.captionInk)
        }
        if let last = detail?.task?.lastOwner, task.status != .inProgress || task.claimedBy != last.session {
            lastOwner(last)
        }
    }

    private func follow(_ link: DocumentLink) {
        switch link {
        case .external(let url):
            openURL(url)
        case .doc(let path, _):
            if let destination = Destination.numbered(path) { context.navigation.push(destination, from: context.navigation.origin()) }
        case .file, .anchor, .ignore:
            break
        }
    }

    private func cardRow(_ card: BacklogCard, task: Int) -> some View {
        let opens = card.opens == true
        return Button { if opens { context.navigation.push(.section(id: FactoryPluginInfo.id, item: CardEntry.page(of: card.id)), from: context.navigation.origin()) } } label: {
            TaskRefRow(symbol: card.icon, label: card.label, detail: card.detail ?? "", chevron: opens, stacked: true)
                .foregroundStyle(opens ? Color.primary : Color.captionInk)
        }
        .buttonStyle(.plain)
        .allowsHitTesting(opens || detaches(card))
        .contextMenu {
            if detaches(card) {
                Button("Detach", systemImage: "minus.circle") { perform { try await store.detach(card: card, from: task) } }
            }
        }
    }

    private func detaches(_ card: BacklogCard) -> Bool {
        card.own != true && context.connection.supports(BacklogCommand.detachCard) && context.connection.canWrite
    }

    private func opensHere(_ attachment: BacklogAttachment) -> Bool {
        switch attachment.opens {
        case .url: URL(string: attachment.ref) != nil
        case .doc: attachment.path != nil && context.navigation.workspace(for: context.connection) != nil
        default: false
        }
    }

    private func open(_ attachment: BacklogAttachment) {
        switch attachment.opens {
        case .url:
            if let url = URL(string: attachment.ref) { openURL(url) }
        case .doc:
            guard let path = attachment.path else { return }
            let (file, anchor) = DocsStore.split(path)
            context.navigation.openLink(file, anchor: anchor, from: context.navigation.origin())
        default:
            break
        }
    }

    @ViewBuilder
    private func buttons(_ task: BacklogTask) -> some View {
        Group {
            if let full = detail?.task, let top = full.top {
                offered(top, full)
            } else if offersWays, detail?.failed != true {
                Color.clear
                    .frame(height: 52)
            } else if task.place != nil {
                EmptyView()
            } else if let primary = detail?.task?.primary, [.todo, .idea, .inProgress].contains(task.status) {
                VStack(alignment: .leading, spacing: 8) {
                    primaryButton(primary, task)
                    if primary.action == .start, let summary = primary.summary, !summary.isEmpty {
                        Text("Passes the \(summary)")
                            .font(.footnote)
                            .foregroundStyle(Color.captionInk)
                    }
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 10) {
                            secondaryButtons(primary, task)
                        }
                        VStack(alignment: .leading, spacing: 8) {
                            secondaryButtons(primary, task)
                        }
                    }
                }
            } else {
                legacyButtons(task)
            }
        }
        .disabled(top == nil && !context.connection.canWrite)
    }

    @ViewBuilder
    private func offered(_ top: BacklogTop, _ task: BacklogTask) -> some View {
        let writes = context.connection.canWrite
        VStack(alignment: .leading, spacing: 8) {
            if !top.actions.isEmpty {
                TaskWays(top.actions, wide: sizeClass == .regular, writes: writes) { flow.run($0, task) }
            }
            if task.status.closed || task.status == .notNow {
                Button(task.status.closed ? "Reopen" : "Move to Todo", systemImage: task.status.closed ? "arrow.counterclockwise" : "circle") { perform { try await store.move(task.id, to: .todo) } }
                    .buttonStyle(.glass)
                    .disabled(!writes)
            }
        }
    }

    @ViewBuilder
    private func secondaryButtons(_ primary: BacklogPrimary, _ task: BacklogTask) -> some View {
        if task.status == .inProgress {
            if task.claimedByUser {
                Button("Release", systemImage: "arrow.uturn.backward") { perform { try await store.release(task.id) } }
                    .buttonStyle(.glass)
            } else if primary.action != .takeback {
                Button("Take back", systemImage: "person") { perform { try await store.takeBack(task.id) } }
                    .buttonStyle(.glass)
            }
        }
        Button("Done", systemImage: "checkmark") { perform { try await store.done(task.id) } }
            .buttonStyle(.glass)
        wontDoButton(task)
    }

    @ViewBuilder
    private func primaryButton(_ primary: BacklogPrimary, _ task: BacklogTask) -> some View {
        switch primary.action {
        case .start:
            Button(primary.label, systemImage: "play.fill") {
                flow.run(BacklogWay(kind: .start, label: primary.label), detail?.task ?? task)
            }
            .buttonStyle(.glassProminent)
        case .reveal:
            Button { reveal(primary) } label: {
                Label(primary.label, systemImage: primary.run == nil ? "sparkles" : "point.3.connected.trianglepath.dotted")
                    .lineLimit(1)
            }
            .buttonStyle(.glassProminent)
            .disabled(primary.session == nil)
        case .takeback:
            Button(primary.label, systemImage: "person") { perform { try await store.takeBack(task.id) } }
                .buttonStyle(.glassProminent)
        case .other:
            EmptyView()
        }
    }

    private func reveal(_ primary: BacklogPrimary) {
        guard let session = primary.session else { return }
        openSession(session)
    }

    private func openSession(_ session: String) {
        flow.open(session)
    }

    @ViewBuilder
    private func lastOwner(_ last: BacklogOwnerEvent) -> some View {
        let line = Label {
            Text("Last owner: \(last.who) · \(OwnerRow.detail(last))")
        } icon: {
            Image(systemName: "clock.arrow.circlepath")
        }
        .font(.callout)
        .foregroundStyle(Color.captionInk)
        if let session = last.session {
            Button { openSession(session) } label: {
                HStack {
                    line
                        .frame(maxWidth: .infinity, alignment: .leading)
                    RowChevron()
                }
                .frame(minHeight: 44)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
        } else {
            line
        }
    }

    private func legacyButtons(_ task: BacklogTask) -> some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 10) {
                legacyRow(task)
            }
            VStack(alignment: .leading, spacing: 8) {
                legacyRow(task)
            }
        }
    }

    @ViewBuilder
    private func legacyRow(_ task: BacklogTask) -> some View {
        switch task.status {
        case .todo, .idea:
            if context.connection.supports(BacklogCommand.start) {
                Button("Start agent", systemImage: "play.fill") { perform { try await store.start(task.id) } }
                    .buttonStyle(.glassProminent)
            } else {
                Button("Start", systemImage: "play.fill") { perform { try await store.claim(task.id) } }
                    .buttonStyle(.glassProminent)
            }
            Button("Done", systemImage: "checkmark") { perform { try await store.done(task.id) } }
                .buttonStyle(.glass)
            wontDoButton(task)
        case .inProgress:
            Button("Done", systemImage: "checkmark") { perform { try await store.done(task.id) } }
                .buttonStyle(.glassProminent)
            Button("Release", systemImage: "arrow.uturn.backward") { perform { try await store.release(task.id) } }
                .buttonStyle(.glass)
            wontDoButton(task)
        case .notNow:
            Button("Move to Todo", systemImage: "circle") { perform { try await store.move(task.id, to: .todo) } }
                .buttonStyle(.glass)
            wontDoButton(task)
        case .done:
            Button("Reopen", systemImage: "arrow.counterclockwise") { perform { try await store.move(task.id, to: .todo) } }
                .buttonStyle(.glass)
        case .wontDo:
            Button("Reopen", systemImage: "arrow.counterclockwise") { perform { try await store.move(task.id, to: .todo) } }
                .buttonStyle(.glass)
            Button("Done", systemImage: "checkmark") { perform { try await store.done(task.id) } }
                .buttonStyle(.glass)
        case .other:
            EmptyView()
        }
    }

    private func footer(_ task: BacklogTask) -> String {
        var parts: [String] = []
        if let created = task.createdAt {
            let by = task.createdBy == "user" ? "you" : task.createdBy.isEmpty ? nil : task.createdBy
            parts.append("Added \(created.formatted(.relative(presentation: .named)))" + (by.map { " by \($0)" } ?? ""))
        }
        if let updated = task.updatedAt, updated != task.createdAt {
            parts.append("updated \(updated.formatted(.relative(presentation: .named)))")
        }
        return parts.joined(separator: " · ")
    }

    private func perform(_ action: @escaping @MainActor () async throws -> Void) {
        attempt($failure, action)
    }
}

struct TaskSection<Content: View>: View {
    let title: String
    let count: Int
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("\(title) · \(count)")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Color.captionInk)
                .padding(.bottom, 6)
            VStack(alignment: .leading, spacing: 0) {
                content()
            }
            .padding(.horizontal, 12)
            .background(.quaternary.opacity(0.5), in: .rect(cornerRadius: 12))
        }
    }
}

struct TaskRefRow: View {
    let symbol: String
    let label: String
    let detail: String
    let chevron: Bool
    var stacked = false

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: symbol)
                .foregroundStyle(Color.captionInk)
                .frame(width: 20)
            if stacked {
                VStack(alignment: .leading, spacing: 2) {
                    Text(label)
                        .lineLimit(2)
                    Text(detail)
                        .font(.subheadline)
                        .foregroundStyle(Color.captionInk)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.vertical, 6)
            } else {
                Text(label)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Text(detail)
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
                    .fixedSize()
            }
            if chevron {
                RowChevron()
            }
        }
        .frame(minHeight: 44)
        .contentShape(.rect)
    }
}

struct OwnerRow: View {
    let event: BacklogOwnerEvent

    static func detail(_ event: BacklogOwnerEvent) -> Text {
        let what = Text(event.what).foregroundStyle(event.danger ? Color.dangerInk : Color.captionInk)
        guard let at = event.at else { return what }
        return Text("\(what) · \(time(at))")
    }

    static func time(_ date: Date) -> String {
        Calendar.current.isDateInToday(date) ? date.formatted(date: .omitted, time: .shortened) : date.formatted(.dateTime.day().month(.abbreviated).hour().minute())
    }

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: event.danger ? "xmark.circle" : event.session == nil ? "person" : "sparkles")
                .foregroundStyle(event.danger ? Color.dangerInk : Color.captionInk)
                .frame(width: 20)
            VStack(alignment: .leading, spacing: 2) {
                Text(event.who)
                    .lineLimit(1)
                Self.detail(event)
                    .font(.subheadline)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.vertical, 6)
            if event.session != nil {
                RowChevron()
            }
        }
        .frame(minHeight: 44)
        .contentShape(.rect)
    }
}
