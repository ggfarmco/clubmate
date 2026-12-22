import PhotosUI
import SwiftUI

import CompanionKit

struct SessionDetailView: View {
    let context: PluginContext
    let store: AgentsStore
    let sessionID: String
    var role: SessionRole = .plain
    @Environment(AppNavigation.self) private var navigation
    @Environment(VoiceSession.self) private var voice
    @Environment(VoiceMode.self) private var voiceMode
    @Environment(\.verticalSizeClass) private var verticalSizeClass
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    @Environment(\.ownerTab) private var ownerTab
    @State private var draft = ""
    @State private var attachments: [ComposerAttachment] = []
    @State private var sending = false
    @State private var sent = 0
    @State private var rateFirst = 0
    @State private var failure: String?
    @State private var answeredElsewhere = 0
    @State private var position = ScrollPosition(edge: .bottom)
    @State private var scrolledDock: SessionDock??
    @State private var confirmingClose = false
    @State private var confirmingStop = false
    @State private var confirmingHeaderStop = false
    @State private var showingSettings = false
    @State private var showingInfo = false
    @State private var alwaysAsked: AlwaysAsk?
    @State private var width = 0.0
    @State private var composerFocused = false
    @FocusState private var cardField: String?
    @FocusState private var transcriptFocused: Bool
    @State private var cursor: String?
    @State private var leader = false
    @State private var keysShown = false
    @State private var newNote: String?
    @State private var stopHint = 0
    @State private var page = PageMetrics()
    @State private var reviewing: LandCard?
    @State private var archiving = false
    @State private var window = TranscriptWindow()
    @State private var atBottom = ScrollFlag()
    @State private var scrollY = ScrollOffset()
    @State private var growing: String?
    @State private var scrolled = false
    @State private var scrollPhase = ScrollPhase.idle
    @State private var moreVisible = false
    @State private var draftSeen: Int?
    @State private var showingAsides = false
    @State private var pickedAside: String?
    @State private var asideSheetUp = false
    @State private var pushReady = false
    @State private var sendingBack: SendBackStart?
    @State private var closeQuestion: String?
    @State private var foldingOpen = false
    @State private var showingTour = false
    @State private var stepping: String?
    @State private var columnWidth = 0.0
    @State private var askToast: String?

    private static let pairedWidth = 520.0
    private static let tourPaneWidth = 960.0
    private static let rowsSpace = "transcript-rows"

    private func updateWindow(count: Int, atBottom: Bool) {
        var next = window
        next.update(count: count, atBottom: atBottom)
        if next != window { window = next }
    }

    private func pin(_ rows: [TranscriptRow]) {
        var next = window
        next.pin(rows)
        if next != window { window = next }
    }

    private func drawMore(_ rows: [TranscriptRow], keepingOffset: Bool) {
        var next = window
        next.drawMore(rows)
        guard next != window else { return }
        growing = keepingOffset ? rows[window.drawn(rows)].id : nil
        window = next
    }

    private func drawAtRest(_ rows: [TranscriptRow]) {
        guard scrolled, moreVisible, scrollPhase == .idle, scrollY.value <= 1 else { return }
        var next = window
        next.drawAll(rows)
        guard next != window else { return }
        growing = nil
        window = next
    }

    private var mode: SessionRole {
        role == .plain && store.session(sessionID)?.isAside == true ? .asideFull : role
    }

    var body: some View {
        let session = store.session(sessionID)
        let transcript = store.transcripts[sessionID]
        let blocked = context.connection.blocked
        HStack(spacing: 0) {
            DeferredView { screen }
            if tourPane, let tour = transcript?.tour {
                Divider()
                TourPane(tour: tour, blocked: blocked != nil) { concept, chip in await tourOffer(concept, chip) }
            }
        }
        .onGeometryChange(for: Double.self) { $0.size.width } action: { columnWidth = $0 }
        .sheet(isPresented: $showingTour) {
            if let tour = transcript?.tour {
                TourSheet(tour: tour, blocked: blocked != nil) { concept, chip in await tourOffer(concept, chip) }
            }
        }
        .sheet(item: asideSheet, onDismiss: asideSheetDismissed) { item in
            NavigationStack {
                SessionDetailView(context: context, store: store, sessionID: item.id, role: .asideSheet)
            }
            .presentationDetents([.fraction(0.62)])
            .presentationDragIndicator(.visible)
            .onAppear { asideSheetUp = true }
        }
        .sheet(isPresented: $showingAsides, onDismiss: {
            if let id = pickedAside { store.asidePresentation[sessionID] = .sheet(id) }
            pickedAside = nil
        }) {
            AsideListSheet(asides: store.asides(of: sessionID)) { pickedAside = $0 }
        }
        .sheet(item: $sendingBack) { start in
            if let parent = session?.parentSession {
                SendBackSheet(store: store, aside: sessionID, parent: parent, parentTitle: store.session(parent)?.displayTitle ?? "the session", blocked: blocked, to: start.to)
                    .presentationDetents([.large])
            }
        }
        .navigationDestination(item: asidePushed) { id in
            SessionDetailView(context: context, store: store, sessionID: id, role: .asideFull)
        }
        .confirmationDialog(closeQuestion ?? "", isPresented: Binding(get: { closeQuestion != nil }, set: { if !$0 { closeQuestion = nil } }), titleVisibility: .visible) {
            Button("Send back…") { sendingBack = SendBackStart(to: store.asideAnswers(sessionID) ? .answer : .draft) }
            Button("Close", role: .destructive) { perform { try await closeAside() } }
        }
        .task(id: sessionID) {
            guard role != .plain else { return }
            store.watch(sessionID)
            defer { store.unwatch(sessionID) }
            while !Task.isCancelled { try? await Task.sleep(for: .seconds(3600)) }
        }
        .onChange(of: transcript?.askDraft, initial: true) { _, next in
            guard let next, store.askOnce.take("draft/" + next.id), draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
            draft = next.text
        }
        .onChange(of: transcript?.askNotice, initial: true) { _, next in
            if case .askDoc(let doc, _) = navigation.path.last?.destination, doc == sessionID { return }
            guard let next, store.askOnce.take("notice/" + next.id) else { return }
            withAnimation { askToast = next.text }
        }
        .onChange(of: store.askFocus, initial: true) { _, id in
            guard id == sessionID else { return }
            store.askFocus = nil
            composerFocused = true
        }
        .onChange(of: session?.composerDraft, initial: true) { _, next in
            guard let next else { return }
            if let text = next.apply(local: draft, seen: draftSeen) { draft = text }
            draftSeen = next.rev
        }
        .onChange(of: store.asidePresentation[sessionID]) { _, presentation in
            switch presentation {
            case .full where !asideSheetUp: pushReady = true
            case .kept(let id) where !asideSheetUp:
                store.asidePresentation[sessionID] = nil
                replaceSession(id)
            case .full, .kept: break
            default: pushReady = false
            }
        }
    }

    @ViewBuilder private func loadState(loaded: Bool, empty: Bool) -> some View {
        if !loaded, let failure = store.transcriptErrors[sessionID] {
            ContentUnavailableView {
                Label("Couldn't Load the Transcript", systemImage: "exclamationmark.triangle")
            } description: {
                Text(failure)
            } actions: {
                Button("Try Again") { Task { await store.loadTranscript(sessionID) } }
            }
        } else if !loaded && empty {
            ProgressView()
        } else if empty {
            ContentUnavailableView("No Messages Yet", systemImage: "text.bubble", description: Text("Send the first prompt below."))
        }
    }

    @ViewBuilder private var screen: some View {
        let _ = StackBudget.check("SessionDetailView.screen")
        let transcript = store.transcripts[sessionID]
        let entries = store.entries(sessionID)
        let session = store.session(sessionID)
        let repos = store.repos(sessionID)
        let screen = SessionScreen(entries: entries, session: session, request: store.request(sessionID), repos: repos, askBar: transcript?.askBar, askDock: transcript?.askDock)
        let blocked = context.connection.blocked
        let queued = store.queue?.item(sessionID)
        let rows = screen.rows
        let skip = window.skip(rows)
        let drawn = window.drawn(rows)
        let anchor = growing ?? (drawn < rows.count ? rows[drawn].id : nil)
        let cardTyping = typingInCard(screen)
        let echoes = entries.count { $0.isOutgoing }
        let keySend: (() -> Void)? = cardTyping ? nil : { if !openNextKey(), !continueStep() { send() } }
        let keyStop = stopKey(session)
        let keyPanes = paneKeys(session, hasMessages: !entries.isEmpty, cardTyping: cardTyping)
        let answerDocked = switch screen.dock {
        case .permission, .docked, .elicitation, .quiz, .connect, .land: true
        case .open(let card): !closing && (!folded(card) || store.openDraft(sessionID).unfolded)
        default: false
        }
        let parent = session?.aside == nil ? session?.parentSession.flatMap(store.session) : nil
        let leadCard = session?.aside != nil || parent != nil
        DeferredView {
            ScrollView {
                VStack(alignment: .leading, spacing: 10) {
                    if let session, let aside = session.aside {
                        ForkedFromCard(anchor: aside.anchor, panel: transcript?.asidePanel)
                    } else if let parent {
                        StartedByCard(parent: parent) { reachSession(parent.id) }
                    }
                    if leadCard && entries.isEmpty && transcript == nil {
                        loadState(loaded: false, empty: true)
                            .frame(maxWidth: .infinity)
                            .padding(.vertical, 24)
                    }
                    if let earlier = window.earlier(rows) {
                        EarlierRowsButton(left: earlier, page: TranscriptWindow.page) { window.showEarlier(rows) }
                    }
                    if drawn > skip {
                        Color.clear
                            .frame(height: 1)
                            .onScrollVisibilityChange(threshold: 0.01) { visible in
                                moreVisible = visible
                                guard visible, scrolled else { return }
                                switch scrollPhase {
                                case .interacting, .decelerating: drawMore(rows, keepingOffset: true)
                                case .idle: drawAtRest(rows)
                                default: break
                                }
                            }
                    }
                    if drawn < rows.count {
                        TranscriptBlocks(blocks: Self.blocks(Array(rows[drawn...]), paired: width >= Self.pairedWidth), anchor: anchor, space: Self.rowsSpace) { old, new in
                            guard growing != nil, new != old else { return }
                            growing = nil
                            position.scrollTo(y: scrollY.value + new - old)
                        }
                        .equatable()
                    }
                    if let session, !session.isClosed, !session.docsWaiting.isEmpty, context.connection.supports(DocsCommand.read) {
                        WaitingDocs(cards: session.docsWaiting) { card in openWaiting(card) }
                            .id("docs.waiting")
                    }
                    if let steps = transcript?.steps, session?.isClosed != true {
                        StepControlsRow(steps: steps, wide: stopInHeader, blocked: blocked != nil, busy: stepping) { action in await stepAct(action, steps: steps) }
                            .id("guide.steps")
                    }
                    if let repos {
                        ReposCardView(card: repos, fold: store.reposFold(sessionID), blocked: blocked) {
                            var fold = store.reposFold(sessionID)
                            fold.toggle(repos)
                            store.setReposFold(fold, session: sessionID)
                        } toggleRow: { row in
                            var fold = store.reposFold(sessionID)
                            fold.toggle(row)
                            store.setReposFold(fold, session: sessionID)
                        } run: { action, row in
                            run(action, row: row)
                        } archive: {
                            archiving = true
                        }
                        if case .land = screen.dock {
                            Text("Nothing lands until you say so. The next screen lists the commits and has its own Merge.")
                                .font(.footnote)
                                .foregroundStyle(Color.captionInk)
                                .padding(.horizontal, 4)
                        }
                    }
                    if session?.status == .error, let line = session?.failure?.line, !line.isEmpty {
                        Label(line, systemImage: "xmark.circle")
                            .font(.footnote)
                            .foregroundStyle(Color.dangerInk)
                    }
                    if let session, !failureButtons.isEmpty || !session.failureOnMac(context.connection.computer.name).isEmpty {
                        FailureActionsView(buttons: failureButtons, onMac: session.failureOnMac(context.connection.computer.name), blocked: blocked) { action in
                            perform {
                                if let next = try await store.recover(sessionID, with: action) {
                                    replaceSession(next)
                                }
                            }
                        }
                    }
                    if reviewable {
                        ReviewedActionView(blocked: blocked) {
                            perform { try await store.reviewed(sessionID) }
                        }
                    }
                    if let round = session?.heldRound {
                        HeldRoundLine(round: round) { run in pushRun(run) }
                    } else if session?.status == .running, session?.turnHeld != true, session?.callHeld != true, session?.slotWaits != true {
                        HStack(spacing: 8) {
                            ProgressView()
                            Text("Working…").foregroundStyle(Color.captionInk)
                        }
                        .font(.callout)
                        .id("working")
                    } else if store.refreshing.contains(sessionID) {
                        UpdatingLine()
                            .id("updating")
                    }
                }
                .coordinateSpace(.named(Self.rowsSpace))
                .wholeWidth()
                .padding(.horizontal)
                .padding(.vertical, 12)
                .frame(maxWidth: 820)
                .onGeometryChange(for: Double.self) { $0.size.width } action: { width = $0 }
                .frame(maxWidth: .infinity)
                .onChange(of: rows.count, initial: true) { _, count in
                    if transcript != nil { updateWindow(count: count, atBottom: atBottom.value) }
                    pin(rows)
                }
            }
            .environment(\.subagentStop, context.connection.supports("agents.stop-subagent") ? SubagentStop(session: sessionID, enabled: blocked == nil) { id in
                do {
                    try await store.stopSubagent(id, in: sessionID)
                    return true
                } catch {
                    failure = Self.message(error)
                    return false
                }
            } : nil)
            .safeAreaInset(edge: .top, spacing: 0) {
                if mode == .asideFull, let pinned = transcript?.pinned, let session, let parent = session.parentSession {
                    AsideStrip(pinned: pinned, panel: transcript?.asidePanel, anchorOption: session.aside?.anchor.option, blocked: blocked) { value in
                        perform { try await store.asidePick(sessionID, parent: parent, value: value) }
                    } other: {
                        sendingBack = SendBackStart(to: .answer)
                    }
                } else if mode == .plain, !(answerDocked && verticalSizeClass == .compact) {
                    RequestBannerHost()
                        .padding(.horizontal)
                        .padding(.vertical, 6)
                        .frame(maxWidth: 820)
                        .frame(maxWidth: .infinity)
                        .background(Color.ground)
                }
            }
            .environment(\.folderRemove, blocked == nil && context.connection.supports(TaskCommand.folderRemove) ? FolderRemove(key: sessionID) { path in
                do {
                    failure = try await store.removeFolder(path)
                    await context.connection.refreshWorkspaces()
                } catch {
                    failure = Self.message(error)
                }
            } : nil)
            .environment(\.openDoc, docOpener)
            .environment(\.openAskDoc, Opener(key: "\(context.connection.computer.id)/\(store.workspace)/\(sessionID)/ask") { request in openAskDoc(request) })
            .environment(\.askDocAct, askDocActor(blocked))
            .environment(\.foldScope, sessionID)
            .environment(\.openTask, taskOpener)
            .environment(\.openCard, cardOpener)
            .environment(\.openSession, Opener(key: "\(context.connection.computer.id)/\(store.workspace)/\(sessionID)") { id in reachSession(id) })
            .environment(\.toolCallLoader, ToolCallLoader(session: sessionID) { [store, sessionID] id in await store.toolCall(id, in: sessionID) })
            .environment(\.imageStore, context.connection.supports(AgentsStore.imageCommand) ? store : nil)
            .environment(\.imageSession, sessionID)
            .transcriptViewers(key: "\(context.connection.computer.id)/\(store.workspace)/\(sessionID)", store: context.connection.supports(AgentsStore.imageCommand) ? store : nil)
            .onScrollGeometryChange(for: Bool.self) { geometry in
                TranscriptWindow.atBottom(offset: geometry.contentOffset.y, insetTop: geometry.contentInsets.top, container: geometry.containerSize.height, content: geometry.contentSize.height)
            } action: { _, bottom in
                atBottom.value = bottom
                if transcript != nil { updateWindow(count: rows.count, atBottom: bottom) }
            }
            .onScrollGeometryChange(for: ScrollGeometry.self) { $0 } action: { _, new in
                scrollY.value = new.contentOffset.y + new.contentInsets.top
                page.viewport = new.containerSize.height - new.contentInsets.top - new.contentInsets.bottom
                page.bottom = new.contentSize.height + new.contentInsets.top + new.contentInsets.bottom - new.containerSize.height
                drawAtRest(rows)
                if new.contentSize.height < new.containerSize.height { drawMore(rows, keepingOffset: false) }
                if !scrolled, !moreVisible, new.contentSize.height > new.containerSize.height, TranscriptWindow.atBottom(offset: new.contentOffset.y, insetTop: new.contentInsets.top, container: new.containerSize.height, content: new.contentSize.height) { scrolled = true }
            }
            .onScrollPhaseChange { _, phase in
                scrollPhase = phase
                switch phase {
                case .interacting, .decelerating:
                    scrolled = true
                    if moreVisible { drawMore(rows, keepingOffset: true) }
                case .idle:
                    drawAtRest(rows)
                default:
                    break
                }
            }
            .scrollPosition($position)
            .defaultScrollAnchor(.bottom)
            .scrollDismissesKeyboard(.interactively)
            .scrollEdgeEffectStyle(.soft, for: .top)
            .background(Color.ground)
            .overlay {
                if !leadCard {
                    loadState(loaded: transcript != nil, empty: entries.isEmpty)
                }
            }
            .modifier(PaneFocusMark(focused: $transcriptFocused, label: "Transcript has keyboard focus", id: "transcript.focus") { press in
                transcriptPress(press, escape: keyPanes?.escape, rows: rows, drawn: drawn)
            })
            .modifier(CursorWatch(focused: transcriptFocused, rows: rows.map(\.id), cursor: cursor, keysShown: $keysShown) { focused in
                focusChanged(focused, rows: Array(rows[drawn...]))
            } rowsChanged: { old in
                rowsChanged(old, rows: rows, drawn: drawn)
            } cursorChanged: {
                showBar()
            })
            .simultaneousGesture(TapGesture().onEnded {
                if composerFocused || cardField != nil {
                    composerFocused = false
                    cardField = nil
                } else if cardDock(screen) == "open", blocked == nil {
                    foldOpen()
                }
            })
        }
        .safeAreaInset(edge: .bottom) {
            DeferredView {
                VStack(spacing: 10) {
                    docBanner
                    if transcript != nil, let failure = store.transcriptErrors[sessionID] {
                        RefreshFailedBanner(message: failure) {
                            Task { await store.loadTranscript(sessionID, incremental: true) }
                        }
                    }
                    ForEach(store.queue?.notes(session: sessionID) ?? []) { note in
                        QueueNoteRow(note: note) { store.queue?.dismiss(note) }
                            .padding(.horizontal, 12)
                            .frame(maxWidth: 820)
                    }
                    if let queued, queued.kind != .connect {
                        QueuedLine(item: queued, queuedLine: context.connection.queuedLine) {
                            store.queue?.cancel(queued)
                        }
                        .padding(12)
                        .background(Color.surface1, in: .rect(cornerRadius: 20))
                        .padding(.horizontal, 12)
                        .frame(maxWidth: 820)
                    }
                    stopHintBanner
                    if leader {
                        CursorNote(text: TranscriptLeader.whichKey, id: "transcript.leader")
                            .transition(.opacity)
                    } else if let askToast {
                        askNote(askToast)
                    } else if let newNote {
                        CursorNote(text: newNote, id: "transcript.newer")
                            .transition(.opacity)
                            .task(id: newNote) {
                                try? await Task.sleep(for: .seconds(StopHint.seconds))
                                withAnimation { self.newNote = nil }
                            }
                    }
                    if answeredElsewhere > 0 {
                        AnsweredElsewhereBanner()
                            .transition(.opacity)
                            .task(id: answeredElsewhere) {
                                try? await Task.sleep(for: .seconds(3))
                                withAnimation { answeredElsewhere = 0 }
                            }
                    }
                    if let agreed = screen.agreed { agreedCard(agreed) }
                    if let session, !session.isClosed, let dock = screen.dock {
                        Group {
                            switch dock {
                            case .permission(let request, let more):
                                PermissionCard(request: request, more: more, agentName: session.agentName, place: session.worktreeName, blocked: blocked, askAlways: alwaysAsked) { option in
                                    try await answer(sessionID, request: request.id, option: option)
                                }
                                .id(request.id)
                            case .docked(let card):
                                PermissionCard(request: card.permission, more: 0, agentName: session.agentName, place: session.worktreeName, blocked: blocked, askAlways: alwaysAsked) { option in
                                    try await answer(card.session, request: card.permission.id, option: option)
                                }
                                .id(card.session + "/" + card.permission.id)
                            case .elicitation(let question):
                                ElicitationCard(question: question, agentName: session.agentName, blocked: blocked, draft: Binding(get: { store.elicitationDraft(sessionID, request: question.id) }, set: { store.setElicitationDraft($0, session: sessionID, request: question.id) }), folded: questionFold(question), focused: $cardField, composer: draft, askInDoc: {
                                    try await store.askInDoc(sessionID, question: question, composer: draft)
                                    draft = ""
                                }) { action, answers in
                                    try await store.respond(sessionID, request: question.id, action: action, answers: answers)
                                }
                                .environment(\.openDoc, docOpener)
                                .id(question.id)
                            case .quiz(let quiz):
                                QuizCard(quiz: quiz, draft: Binding(get: { store.quizDraft(quiz.request) }, set: { store.setQuizDraft($0, request: quiz.request) }), wide: horizontalSizeClass == .regular, blocked: blocked, composerEmpty: draft.isEmpty) { action in
                                    try await store.quiz(sessionID, request: quiz.request, action)
                                } words: {
                                    composerFocused = true
                                } type: { typed in
                                    draft += typed
                                    composerFocused = true
                                }
                                .id(quiz.request)
                            case .question(let question):
                                QuestionCard(question: question, agentName: session.agentName, subagent: session.parentSession != nil)
                            case .onMac(let text):
                                AnswerOnMacRow(text: text)
                            case .askDoc, .askDock:
                                askDocDock(dock)
                            case .connect(let card):
                                ConnectRepoCard(card: card, blocked: blocked, canQueue: context.connection.queues, queued: queued?.request == card.request ? queued : nil, queuedLine: context.connection.queuedLine, draft: Binding(get: { store.connectDraft(card.request) }, set: { store.setConnectDraft($0, request: card.request) })) { answers in
                                    do {
                                        if try await store.answerConnect(sessionID, card: card, answers: answers) == .sent { sent += 1 }
                                    } catch AnswerError.alreadyAnswered {
                                        withAnimation { answeredElsewhere += 1 }
                                    }
                                } undo: {
                                    if let queued { store.queue?.cancel(queued) }
                                }
                                .id(card.request)
                            case .land(let card) where card.choice:
                                LandChoiceCard(card: card, blocked: blocked) { action in
                                    do {
                                        try await store.land(sessionID, card: card, action: action)
                                    } catch AnswerError.alreadyAnswered {
                                        withAnimation { answeredElsewhere += 1 }
                                    }
                                }
                                .id(card.request)
                            case .land(let card):
                                LandDock(card: card, later: store.landLater.contains(card.request), session: repos?.row(named: card.name)?.session, blocked: blocked) {
                                    reviewing = card
                                } openSession: { session in
                                    pushSession(session)
                                } notNow: { later in
                                    withAnimation {
                                        if later { store.landLater.insert(card.request) } else { store.landLater.remove(card.request) }
                                    }
                                }
                            case .open(let card):
                                if closing {
                                    OpenClosingLine(count: session.openCount, agentName: session.agentName) {
                                        withAnimation { store.undoNoOpen(sessionID) }
                                    }
                                } else {
                                    OpenItemsCard(card: card, count: session.openCount, folded: folded(card), blocked: blocked, draft: Binding(get: { store.openDraft(sessionID) }, set: { store.setOpenDraft($0, session: sessionID) }), focused: $cardField, fold: { Motion.disclose { store.foldOpen(sessionID) } }) {
                                        try await store.laterOpen(sessionID)
                                    } send: {
                                        try await store.answerOpen(sessionID, items: card.items)
                                        sent += 1
                                    } no: {
                                        withAnimation {
                                            store.noOpenSoon(sessionID) { failure = Self.message($0) }
                                        }
                                    }
                                }
                            }
                        }
                        .padding(.horizontal, 12)
                        .frame(maxWidth: 820)
                        .transition(.move(edge: .bottom).combined(with: .opacity))
                    }
                    if let session, session.isAside, !session.isClosed, mode != .plain {
                        AsideActions(blocked: blocked) {
                            sendingBack = SendBackStart(to: store.asideAnswers(sessionID) ? .answer : .draft)
                        } keep: {
                            keepAside()
                        }
                    }
                    if case .quiz(let quiz) = screen.dock, let confidence = quiz.confidence, !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                        QuizRating(label: confidence.label, levels: confidence.levels, value: confidence.sends ? store.quizDraft(quiz.request).rating : confidence.value ?? store.quizDraft(quiz.request).rating, nudge: rateFirst) { value in
                            var quizDraft = store.quizDraft(quiz.request)
                            quizDraft.rating = value
                            store.setQuizDraft(quizDraft, request: quiz.request)
                            if !confidence.sends { perform { try await store.quiz(sessionID, request: quiz.request, .rate(value)) } }
                        }
                    }
                    if let session {
                        composer(session, screen: screen, blocked: blocked, answerDocked: answerDocked, hidden: cardTyping, escape: keyPanes?.escape, go: keyPanes?.go)
                    }
                }
                .animation(.snappy, value: screen.dock)
                .animation(.snappy, value: screen.agreed)
                .animation(.snappy, value: navigation.typing)
                .animation(.snappy, value: store.openedDocs[sessionID])
                .onChange(of: screen.quizzes) { before, now in
                    for left in before.subtracting(now) { store.setQuizDraft(QuizDraft(), request: left) }
                }
                .voiceDock()
            }
        }
        .environment(\.asideEntry, asideEntry(session, blocked: blocked))
        .environment(\.quizAction, blocked == nil ? { request, action in perform { try await store.quiz(sessionID, request: request, action) } } : nil)
        .environment(\.askedDocAction, blocked == nil ? { request, action in perform { try await store.respond(sessionID, request: request, action: action) } } : nil)
        .navigationTitle(session?.displayTitle ?? "Session")
        .toolbarTitleDisplayMode(.inline)
        .toolbar {
            if mode != .plain {
                if !inAskColumn { asideToolbar(session) }
            } else {
            if let session {
                if stopInHeader {
                    ToolbarItem(placement: .principal) {
                        PadHeader(title: session.displayTitle) {
                            TimelineView(.periodic(from: .now, by: SessionHeader.tick(session))) { timeline in
                                SessionHeader.subtitle(session, mac: context.model.tag(context.connection.computer.id), mode: true, now: timeline.date)
                                    + (transcript?.tour.map { Text(" · " + $0.stepLabel).foregroundStyle(Color.captionInk) } ?? Text(""))
                            }
                        }
                    }
                    .sharedBackgroundVisibility(.hidden)
                } else {
                    ToolbarItem(placement: .principal) {
                        if let tour = transcript?.tour {
                            Button { showingTour = true } label: {
                                SessionHeader(session: session, mac: context.model.tag(context.connection.computer.id), step: tour.stepLabel)
                            }
                            .buttonStyle(.plain)
                            .accessibilityHint("Shows the reading tour")
                            .accessibilityIdentifier("guide.header")
                        } else {
                            SessionHeader(session: session, mac: context.model.tag(context.connection.computer.id))
                        }
                    }
                }
            }
            if stopInHeader, !tourPane, let tour = transcript?.tour {
                ToolbarItem(placement: .primaryAction) {
                    TourStrip(tour: tour, blocked: blocked != nil) { concept, chip in await tourOffer(concept, chip) }
                }
            }
            if stopInHeader, session?.isTurnActive == true {
                ToolbarItem(placement: .primaryAction) {
                    Button("Stop", systemImage: "stop.fill") { confirmingHeaderStop = true }
                        .stopConfirmation(agentName: session?.agentName, isPresented: $confirmingHeaderStop) {
                            perform { try await store.cancel(sessionID) }
                        }
                }
            }
            if voiceHere, !PadLayout.on(horizontalSizeClass) {
                ToolbarItem(placement: .primaryAction) {
                    Button("Voice on", systemImage: "mic.fill") { navigation.voiceCall = true }
                        .tint(Color.successInk)
                        .accessibilityIdentifier("voice.on")
                }
            }
            ToolbarItem(placement: .primaryAction) {
                Menu("More", systemImage: "ellipsis") {
                    if let card = session?.card, session?.isCardEntry != true, hasFactory {
                        Button("Back to the card", systemImage: "chevron.left") {
                            navigation.openFactoryPage(CardEntry.page(of: card.id))
                        }
                        .accessibilityIdentifier("session.backToCard")
                        Divider()
                    }
                    if let chain = session?.handoffChain, !chain.isEmpty {
                        Menu("Handoff chain", systemImage: "clock.arrow.circlepath") {
                            ForEach(Array(chain.enumerated()), id: \.element.session) { index, entry in
                                Button { replaceSession(entry.session) } label: {
                                    Text("\(index + 1). \(entry.title)")
                                    Text(chainDetail(entry))
                                }
                                .disabled(entry.session == sessionID)
                            }
                        }
                        Divider()
                    } else if let from = session?.handoffFrom {
                        Button("Earlier session", systemImage: "clock.arrow.circlepath") { replaceSession(from) }
                        Divider()
                    }
                    if case .open = screen.dock {
                        Button("To Backlog", systemImage: "tray.and.arrow.down") {
                            perform { try await store.backlogOpen(sessionID) }
                        }
                        .disabled(blocked != nil)
                    }
                    if session?.archivable == true, context.connection.supports(TaskCommand.archive) {
                        Button("Archive Task…", systemImage: "archivebox") { archiving = true }
                    }
                    if session?.mayAsk == true, session?.isClosed == false, context.connection.supports(OpenCommand.convert) {
                        Button("Turn into Items", systemImage: "checklist") {
                            perform { try await store.convertOpen(sessionID) }
                        }
                        .disabled(blocked != nil)
                    }
                    if let docs = docsList?.docs, !docs.isEmpty {
                        Menu("Docs", systemImage: "doc.richtext") {
                            ForEach(docs) { doc in
                                Button {
                                    open(doc: doc.path)
                                } label: {
                                    Label(doc.name, systemImage: doc.symbol)
                                    if let folder = doc.folder {
                                        Text(folder)
                                    }
                                }
                            }
                        }
                    }
                    if !stopInHeader, session?.isTurnActive == true {
                        Button("Stop…", systemImage: "stop.circle") { confirmingStop = true }
                    }
                    if session?.isClosed == false && context.connection.supports("agents.config") {
                        Button("Session Settings", systemImage: "slider.horizontal.3") { showingSettings = true }
                    }
                    if session != nil {
                        Button("Session Info", systemImage: "info.circle") { showingInfo = true }
                            .accessibilityIdentifier("session.info.open")
                    }
                    Button("Refresh", systemImage: "arrow.clockwise") {
                        Task { await store.loadTranscript(sessionID) }
                    }
                    if session?.isClosed == false {
                        Button("Close Session…", systemImage: "archivebox", role: .destructive) { confirmingClose = true }
                    }
                }
            }
            if store.asides(of: sessionID).count >= 2 {
                ToolbarItem(placement: .primaryAction) {
                    AsidesPill(count: store.asides(of: sessionID).count) { showingAsides = true }
                }
            }
            }
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            if inAskColumn, let session {
                HStack(spacing: 8) {
                    AsideHeader(session: session, place: "")
                    Spacer(minLength: 0)
                    Button("Close Aside", systemImage: "xmark") { askClose() }
                        .accessibilityIdentifier("aside.close")
                        .labelStyle(.iconOnly)
                        .buttonStyle(.glass)
                        .buttonBorderShape(.circle)
                        .disabled(context.connection.blocked != nil)
                }
                .padding(.horizontal, 12)
                .frame(height: 50)
            }
        }
        .sheet(isPresented: $showingSettings) {
            SessionSettingsView(store: store, sessionID: sessionID)
        }
        .sheet(isPresented: $showingInfo) {
            if let session = store.session(sessionID) {
                SessionInfoView(session: session, context: store.transcripts[sessionID]?.usage.map { "\($0.percent)%" } ?? "—", computerID: context.connection.computer.id)
            }
        }
        .sheet(item: $reviewing, content: reviewSheet)
        .sheet(isPresented: $archiving, content: archiveSheet)
        .stopConfirmation(agentName: session?.agentName, isPresented: $confirmingStop) {
            perform { try await store.cancel(sessionID) }
        }
        .confirmationDialog("Close this session?", isPresented: $confirmingClose, titleVisibility: .visible) {
            Button("Close Session", role: .destructive) {
                perform { try await store.close(sessionID) }
            }
        } message: {
            Text("The agent stops when no other session uses its worktree. The transcript stays readable.")
        }
        .alert("Something Went Wrong", isPresented: failureShown) {
            Button("OK") { failure = nil }
        } message: {
            Text(failure ?? "")
        }
        .safeAreaInset(edge: .trailing, spacing: 0) {
            if voiceHere, PadLayout.on(horizontalSizeClass) { voiceModeView(column: true) }
        }
        .fullScreenCover(isPresented: Binding(get: { navigation.voiceCall && voiceHere && !PadLayout.on(horizontalSizeClass) }, set: { navigation.voiceCall = $0 })) {
            voiceModeView(column: false)
        }
        .sensoryFeedback(.impact(weight: .medium), trigger: sent)
        .sessionKeys(scope: sessionID, enabled: context.connection.state == .online || opensNext, pending: store.pendingPermission(sessionID), answer: { request, option in
            perform { try await answer(sessionID, request: request.id, option: option) }
        }, confirmAlways: { alwaysAsked = AlwaysAsk(option: $0) }, send: keySend, sendLabel: opensNext ? "Open new session" : "Send", stop: keyStop, panes: keyPanes, help: { keysShown = true })
        .followingRows(entries.count, echoes: echoes, atBottom: { atBottom.value }) {
            withAnimation { position.scrollTo(edge: .bottom) }
        }
        .onChange(of: cardDock(screen)) {
            cardField = nil
        }
        .task(id: screen.dock) {
            guard scrolledDock != .some(screen.dock) else { return }
            scrolledDock = .some(screen.dock)
            try? await Task.sleep(for: .milliseconds(150))
            withAnimation { position.scrollTo(edge: .bottom) }
        }
        .task(id: sessionID) {
            await docsList?.refresh()
        }
        .task(id: session?.taskFinished == true) {
            store.opened(sessionID)
        }
        .task(id: planDue, loadPlan)
    }

    private var asideSheet: Binding<AsideItem?> {
        Binding(get: {
            guard mode == .plain, case .sheet(let id) = store.asidePresentation[sessionID], liveAside(id) else { return nil }
            return AsideItem(id: id)
        }, set: { item in
            if item == nil, case .sheet = store.asidePresentation[sessionID] { store.asidePresentation[sessionID] = nil }
        })
    }

    private var asidePushed: Binding<String?> {
        Binding(get: {
            guard mode == .plain, pushReady, case .full(let id) = store.asidePresentation[sessionID], liveAside(id) else { return nil }
            return id
        }, set: { id in
            guard id == nil else { return }
            pushReady = false
            if case .full(let aside) = store.asidePresentation[sessionID] { store.asidePresentation[sessionID] = .sheet(aside) }
        })
    }

    private func liveAside(_ id: String) -> Bool {
        store.session(id).map { $0.isAside && !$0.isClosed } ?? false
    }

    private func asideSheetDismissed() {
        asideSheetUp = false
        switch store.asidePresentation[sessionID] {
        case .full: pushReady = true
        case .kept(let id):
            store.asidePresentation[sessionID] = nil
            replaceSession(id)
        default: break
        }
    }

    private func asideEntry(_ session: AgentSession?, blocked: String?) -> AsideEntry? {
        guard mode == .plain, let session, session.canAside, !session.isAside, blocked == nil, context.connection.supports(AsideCommand.ask) else { return nil }
        return AsideEntry(key: sessionID) { anchor in
            perform {
                let id = try await store.askAside(sessionID, anchor: anchor)
                store.asidePresentation[sessionID] = .sheet(id)
            }
        } mark: { anchor in
            guard let option = anchor.option else { return nil }
            let transcript = store.transcripts[sessionID]
            let mark = if let request = anchor.elicitation, let field = anchor.field, let key = Self.fieldKey(transcript, request: request, index: field) {
                transcript?.optionAside(elicitation: request, field: key, option: option)
            } else if let item = anchor.open {
                transcript?.optionAside(open: item, option: option)
            } else {
                nil as OptionAside?
            }
            return mark.map { store.session($0.id)?.aside?.state ?? $0.state }
        }
    }

    private static func fieldKey(_ transcript: AgentTranscript?, request: String, index: Int) -> String? {
        for entry in transcript?.entries ?? [] {
            if case .elicitation(let question) = entry.content, question.id == request, question.request.fields.indices.contains(index) {
                return question.request.fields[index].key
            }
        }
        return nil
    }

    @ToolbarContentBuilder
    private func asideToolbar(_ session: AgentSession?) -> some ToolbarContent {
        if let session {
            ToolbarItem(placement: .principal) {
                AsideHeader(session: session, place: asideHeaderPlace)
            }
        }
        ToolbarItemGroup(placement: .primaryAction) {
            if mode == .asideSheet, !askDocAside {
                Button("Full Screen", systemImage: "arrow.up.left.and.arrow.down.right") { moveAside { .full($0) } }
                    .accessibilityIdentifier("aside.expand")
            } else if mode != .asideSheet {
                Button("Beside", systemImage: "arrow.down.right.and.arrow.up.left") { collapseAside() }
                    .accessibilityIdentifier("aside.collapse")
            }
            Button("Close Aside", systemImage: "xmark") { askClose() }
                .accessibilityIdentifier("aside.close")
                .disabled(context.connection.blocked != nil)
        }
    }

    private func moveAside(_ next: (String) -> AsidePresentation) {
        guard let parent = store.session(sessionID)?.parentSession else { return }
        store.asidePresentation[parent] = next(sessionID)
    }

    private func collapseAside() {
        guard let parent = asideParent else { return }
        let pushed = store.asidePresentation[parent] == .full(sessionID)
        store.asidePresentation[parent] = .sheet(sessionID)
        if !pushed { replaceSession(parent) }
    }

    private var asideParent: String? {
        store.session(sessionID)?.parentSession ?? store.transcripts[sessionID]?.session.parentSession
    }

    private func askClose() {
        guard context.connection.supports(AsideCommand.busy) else {
            closeQuestion = "Close this aside?"
            return
        }
        perform {
            if let question = try await store.closeAsk(sessionID) {
                closeQuestion = question
            } else {
                try await closeAside()
            }
        }
    }

    private func closeAside() async throws {
        let parent = asideParent
        try await store.close(sessionID)
        guard let parent else { return }
        store.asidePresentation[parent] = nil
        if role == .plain { replaceSession(parent) }
        await store.loadTranscript(parent, incremental: true)
    }

    private var asideHeaderPlace: String {
        if askDocAside { return "" }
        return mode == .asideSheet ? (store.transcripts[sessionID]?.asidePanel?.place ?? "an aside") + " · swipe down to the card" : "read-only · Plan"
    }

    private var inAskColumn: Bool {
        mode == .asideSheet && askDocAside && navigation.askColumn
    }

    private var askDocAside: Bool {
        store.session(sessionID)?.aside?.anchor.askDoc != nil
    }

    private func keepAside() {
        let parent = asideParent
        let fromDoc = askDocAside
        perform {
            try await store.asideKeep(sessionID)
            guard let parent else { return }
            if role != .plain, !fromDoc { store.asidePresentation[parent] = .kept(sessionID) }
            await store.loadTranscript(parent, incremental: true)
        }
    }

    private var failureShown: Binding<Bool> {
        Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })
    }

    private var planDue: Bool {
        store.session(sessionID)?.archivable == true && context.connection.state == .online
    }

    @Sendable private func loadPlan() async {
        guard planDue else { return }
        try? await store.loadArchivePlan(sessionID)
    }

    private func reviewSheet(_ card: LandCard) -> some View {
        LandReviewSheet(card: card, store: store, blocked: context.connection.blocked) { tip in
            do {
                try await store.land(sessionID, card: card, action: LandCard.merge, tip: tip)
            } catch AnswerError.alreadyAnswered {
                withAnimation { answeredElsewhere += 1 }
            }
        }
    }

    private func archiveSheet() -> some View {
        ArchiveSheet(plan: store.archivePlans[sessionID], mac: context.connection.computer.name, unavailable: context.connection.queues) { plan, mode in
            let (_, kept) = try await store.archive(sessionID, plan: plan, mode: mode)
            if !kept.isEmpty { failure = kept.joined(separator: "\n") }
        }
        .task {
            guard !context.connection.queues else { return }
            do {
                try await store.loadArchivePlan(sessionID)
            } catch {
                failure = Self.message(error)
            }
        }
    }

    @ViewBuilder private var docBanner: some View {
        if let path = store.openedDocs[sessionID] {
            DocOpenedBanner(name: URL(filePath: path).lastPathComponent) {
                open(doc: path)
            } dismiss: {
                withAnimation { store.dismissOpenedDoc(sessionID) }
            }
            .transition(.move(edge: .bottom).combined(with: .opacity))
            .task(id: path) {
                try? await Task.sleep(for: .seconds(8))
                withAnimation { store.dismissOpenedDoc(sessionID) }
            }
        }
    }

    private var failureButtons: [FailureAction] {
        store.session(sessionID)?.failureButtons(supported: context.connection.supports) ?? []
    }

    private var reviewable: Bool {
        store.session(sessionID)?.review == true && context.connection.supports(AgentsStore.reviewedCommand)
    }

    private var stopInHeader: Bool {
        navigation.layout != .compact
    }

    private static func blocks(_ rows: [TranscriptRow], paired: Bool) -> [[TranscriptRow]] {
        var blocks: [[TranscriptRow]] = []
        for row in rows {
            if paired, case .tools = row, let last = blocks.last, last.count == 1, case .entry(let entry) = last[0], case .plan = entry.content {
                blocks[blocks.count - 1].append(row)
            } else {
                blocks.append([row])
            }
        }
        return blocks
    }

    private var docsList: DocsListStore? {
        guard context.connection.supports(DocsCommand.list), context.connection.supports(DocsCommand.read) else { return nil }
        return context.model.docs(computer: context.connection.computer.id, workspace: store.workspace, session: sessionID)
    }

    private func askDocActor(_ blocked: String?) -> AskDocAct? {
        guard blocked == nil else { return nil }
        return AskDocAct(key: "\(context.connection.computer.id)/\(store.workspace)/\(sessionID)/act") { request, action in askAct(request, action) }
    }

    private var docOpener: Opener? {
        guard context.connection.supports(DocsCommand.read) else { return nil }
        return Opener(key: "\(context.connection.computer.id)/\(store.workspace)/\(sessionID)") { path in open(doc: path) }
    }

    private var hasFactory: Bool {
        context.connection.workspaceUI(store.workspace).sections.contains { $0.id == FactoryPluginInfo.id }
    }

    private var cardOpener: Opener? {
        guard hasFactory else { return nil }
        return Opener(key: "\(context.connection.computer.id)/\(store.workspace)") { [navigation] card in navigation.openFactoryPage(CardEntry.page(of: card)) }
    }

    private var taskOpener: Opener? {
        guard BacklogPluginInfo.requiredCommands.allSatisfy(context.connection.supports) else { return nil }
        let computer = context.connection.computer.id
        let workspace = store.workspace
        let model = context.model
        return Opener(key: "\(computer)/\(workspace)") { target in
            Task { @MainActor in
                let backlog = model.backlog(computer: computer, workspace: workspace)
                if let backlog, !backlog.fetched || MarkdownTaskLink.id(target).flatMap(backlog.task) == nil { await backlog.refresh() }
                guard let task = (backlog.map({ $0.detail(link: target) }) ?? MarkdownTaskLink.id(target).map(String.init)).flatMap(Int.init) else { return }
                navigation.push(Destination.task(task), from: navigation.origin(), in: WorkspaceKey(computer: computer, workspace: workspace))
            }
        }
    }

    private func pushSession(_ session: String) {
        context.navigation.push(Destination.session(session), from: context.navigation.origin())
    }

    private func pushRun(_ run: String) {
        context.navigation.push(Destination.run(run), from: context.navigation.origin())
    }

    private func chainDetail(_ entry: HandoffChainEntry) -> String {
        if entry.session == sessionID { return "This session" }
        let start = entry.createdAt.map { date in
            Calendar.current.isDateInToday(date) ? date.formatted(date: .omitted, time: .shortened) : date.formatted(.dateTime.day().month(.abbreviated).hour().minute())
        }
        return [entry.state, start].compactMap { $0 }.joined(separator: " · ")
    }

    private func continued(_ session: AgentSession) -> HandoffNext? {
        if let next = session.continued { return next }
        guard session.isClosed, let to = session.handoffTo, store.session(to) != nil else { return nil }
        return HandoffNext(session: to, text: "Continued in a new session")
    }

    private func replaceSession(_ session: String) {
        context.navigation.replaceTop(Destination.session(session))
    }

    @ViewBuilder
    private func agreedCard(_ card: AgreedCard) -> some View {
        if let backlog = context.model.backlog(computer: context.connection.computer.id, workspace: store.workspace) {
            TaskAgreedCard(card: card, folded: composerFocused && context.navigation.typing, context: context, store: backlog) {
                context.navigation.reach(.task(card.discussion.task), from: context.navigation.origin())
            }
            .padding(.horizontal, 12)
            .frame(maxWidth: 820)
            .transition(.move(edge: .bottom).combined(with: .opacity))
        }
    }

    private func reachSession(_ session: String) {
        context.navigation.reach(Destination.session(session), from: context.navigation.origin())
    }

    private func openAskDoc(_ request: String) {
        navigation.push(.askDoc(session: sessionID, request: request), from: navigation.origin())
    }

    private func openAskDocOnce(_ request: String) {
        if case .askDoc = navigation.path.last?.destination { return }
        openAskDoc(request)
    }

    private func askNote(_ text: String) -> some View {
        CursorNote(text: text, id: "askdoc.notice")
            .transition(.opacity)
            .task(id: text) {
                try? await Task.sleep(for: .seconds(4))
                withAnimation { askToast = nil }
            }
    }

    @ViewBuilder private func askDocDock(_ dock: SessionDock) -> some View {
        switch dock {
        case .askDoc(let bar):
            AskDocBarView(bar: bar) { openAskDoc(bar.request) }
        case .askDock(let dock):
            askDockView(dock)
        default:
            EmptyView()
        }
    }

    private func askDockView(_ dock: AskDock) -> some View {
        AskDockView(dock: dock, keys: horizontalSizeClass == .regular, undoKey: draft.isEmpty && cardField == nil) { action in
            askAct(dock.request, action)
        } next: { id in
            navigation.openSession(id)
        } close: {
            askAct(dock.request, AskAction(op: "sentSeen", label: ""))
        }
        .id("askdock/" + dock.request)
    }

    private func askAct(_ request: String, _ action: AskAction) {
        if action.op == "undo" { openAskDocOnce(request) }
        perform {
            try await store.askOp(AskDocKey(session: sessionID, request: request), action.op)
            switch action.op {
            case "reopen":
                openAskDocOnce(request)
            case "change":
                if let copy = store.askDocWaiting(sessionID, besides: request) { openAskDocOnce(copy) }
            default:
                break
            }
        }
    }

    private func openWaiting(_ card: DocCard) {
        open(doc: card.path)
        guard context.connection.supports(AgentCommand.docSeen) else { return }
        let store = store
        let session = sessionID
        Task { await store.docSeen(card.path, in: session) }
    }

    private func open(doc path: String) {
        store.dismissOpenedDoc(sessionID)
        let (file, anchor) = DocsStore.split(path)
        navigation.openLink(file, anchor: anchor, from: navigation.origin())
    }

    private func questionFold(_ question: Elicitation) -> Binding<Bool> {
        let key = QuestionFolds.key(session: sessionID, elicitation: question.id)
        return Binding(get: { QuestionFolds.device.isFolded(key) }, set: { QuestionFolds.device.set($0, for: key) })
    }

    private func folded(_ card: OpenCard) -> Bool {
        card.later || store.openDraft(sessionID).folding || store.session(sessionID)?.isTurnActive == true
    }

    private func foldOpen() {
        guard !foldingOpen else { return }
        foldingOpen = true
        Motion.disclose { store.foldOpen(sessionID) }
        perform {
            defer { foldingOpen = false }
            try await store.laterOpen(sessionID)
        }
    }

    private var closing: Bool {
        store.closingOpen.contains(sessionID)
    }

    private func answersGoWith(_ screen: SessionScreen) -> Bool {
        guard attachments.isEmpty, !closing, case .open(let card) = screen.dock else { return false }
        return !store.openDraft(sessionID).answered(card.items).isEmpty
    }

    private func composer(_ session: AgentSession, screen: SessionScreen, blocked: String?, answerDocked: Bool, hidden: Bool, escape: (() -> Void)?, go: ((PaneArrow) -> Void)?) -> some View {
        ComposerView(
            draft: $draft,
            dictation: sessionID,
            attachments: $attachments,
            focused: $composerFocused,
            session: session,
            enabled: blocked == nil || context.connection.queues,
            blocked: answerDocked || !failureButtons.isEmpty || reviewable ? nil : context.connection.queueNote ?? blocked,
            sending: sending,
            wide: stopInHeader,
            hint: answersGoWith(screen) ? "Your answers go with it" : quizPlaceholder(screen),
            ask: store.transcripts[sessionID]?.askComposer,
            askChipClose: { request in perform { try await store.askOp(AskDocKey(session: sessionID, request: request), "reopen") } },
            trailing: session.isAside ? "Plan" : nil,
            reopen: { action in
                perform {
                    if let next = try await store.recover(sessionID, with: action) {
                        replaceSession(next)
                    }
                }
            },
            continued: continued(session),
            offline: context.connection.state != .online,
            openNext: replaceSession,
            escape: escape,
            go: go,
            send: send
        )
        .frame(height: hidden ? 0 : nil, alignment: .top)
        .opacity(hidden ? 0 : 1)
        .disabled(hidden)
        .accessibilityHidden(hidden)
        .onChange(of: composerFocused) { _, focused in
            if focused { navigation.menu.panes.listFocused = false }
        }
    }

    @ViewBuilder private var stopHintBanner: some View {
        if stopHint > 0 {
            StopHintBanner()
                .transition(.opacity)
                .task(id: stopHint) {
                    try? await Task.sleep(for: .seconds(Self.stopHintSeconds))
                    withAnimation { stopHint = 0 }
                }
        }
    }

    private static var stopHintSeconds: Double {
        #if DEBUG
        let asked = UserDefaults.standard.double(forKey: "stopHintSeconds")
        if asked > 0 { return asked }
        #endif
        return StopHint.seconds
    }

    private var presenting: Bool {
        showingSettings || showingInfo || showingAsides || archiving || reviewing != nil || sendingBack != nil || closeQuestion != nil
            || confirmingStop || confirmingHeaderStop || confirmingClose || asideSheet.wrappedValue != nil
    }

    private func paneKeys(_ session: AgentSession?, hasMessages: Bool, cardTyping: Bool) -> PaneKeys? {
        guard let session, !presenting, voice.phase != .sending, voice.phase != .confirm else { return nil }
        let facts = PaneFacts(
            hasMessages: hasMessages,
            canType: !session.isClosed && !cardTyping,
            listReachable: navigation.layout != .compact && (ownerTab ?? navigation.tab) == .agents && mode != .asideSheet,
            turnRunning: session.isTurnActive
        )
        return PaneKeys(facts: facts) {
            guard !WindowCover.shown else { return }
            guard !navigation.canEscape else { return navigation.stepOut() }
            stepOut(facts)
        } go: { arrow in
            guard !WindowCover.shown, let pane = PaneLadder.arrow(arrow, facts) else { return }
            focusPane(pane)
        }
    }

    private func stepOut(_ facts: PaneFacts) {
        let from: AgentsPane? = navigation.menu.panes.listFocused ? .list : composerFocused ? .composer : transcriptFocused ? .transcript : nil
        let step = PaneLadder.escape(from: from, facts)
        focusPane(step.pane)
        if step.leftRunningPrompt, StopHint.take(from: .standard) {
            withAnimation { stopHint += 1 }
        }
    }

    private func focusPane(_ pane: AgentsPane) {
        switch pane {
        case .composer:
            navigation.menu.panes.listFocused = false
            transcriptFocused = false
            composerFocused = true
        case .transcript:
            navigation.menu.panes.listFocused = false
            composerFocused = false
            transcriptFocused = true
            Task {
                try? await Task.sleep(for: .milliseconds(150))
                if !composerFocused { transcriptFocused = true }
            }
        case .list:
            composerFocused = false
            transcriptFocused = false
            if !navigation.listShown {
                withAnimation(.easeInOut(duration: 0.3)) { navigation.toggleList() }
            }
            navigation.menu.panes.listFocused = true
        }
    }

    private func stopKey(_ session: AgentSession?) -> (() -> Void)? {
        guard session?.isTurnActive == true else { return nil }
        return { askStop() }
    }

    private func askStop() {
        if stopInHeader && mode == .plain {
            confirmingHeaderStop = true
        } else {
            confirmingStop = true
        }
    }

    private func transcriptKey(_ press: KeyPress, rows: [TranscriptRow], all: [TranscriptRow]) -> KeyPress.Result {
        if press.modifiers == .command, press.characters == "c" {
            guard let cursor, let text = TranscriptCursorRows.markdown(cursor, in: rows) else { return .ignored }
            UIPasteboard.general.string = text
            return .handled
        }
        guard press.modifiers.isDisjoint(with: [.command, .control, .option]) else {
            leader = false
            return .ignored
        }
        if leader {
            leader = false
            if let chord = TranscriptLeader.resolve(press.characters) { go(chord, rows: rows, all: all) }
            return .handled
        }
        let arrow: TranscriptArrow? = switch press.key {
        case .downArrow: .down
        case .upArrow: .up
        case .leftArrow: .left
        case .rightArrow: .right
        case .return: .enter
        case .space: .space
        default: nil
        }
        guard let key = TranscriptPress.resolve(press.characters, arrow: arrow, shift: press.modifiers.contains(.shift)) else { return .ignored }
        switch key {
        case .page(let direction): pageBy(Double(direction))
        case .type: focusPane(.composer)
        case .leader: leader = true
        case .help: keysShown = true
        case .answer(let characters): answerBare(characters)
        case .step(let step): stepCursor(step, rows: rows, all: all)
        }
        return .handled
    }

    private func transcriptPress(_ press: KeyPress, escape: (() -> Void)?, rows: [TranscriptRow], drawn: Int) -> KeyPress.Result {
        guard let escape, press.key == .escape || (press.key == "[" && press.modifiers == .control) else { return transcriptKey(press, rows: Array(rows[drawn...]), all: rows) }
        if leader {
            leader = false
        } else {
            escape()
        }
        return .handled
    }

    private func focusChanged(_ focused: Bool, rows: [TranscriptRow]) {
        let blocks = cursorBlocks(rows)
        if focused, cursor == nil || !blocks.contains(where: { $0.id == cursor }) { cursor = TranscriptCursor.landing(blocks) }
        if !focused { leader = false }
        showBar()
    }

    private func rowsChanged(_ old: [String], rows: [TranscriptRow], drawn: Int) {
        FoldStore.shared.prune(scope: sessionID, keep: TranscriptCursorRows.ids(rows))
        guard transcriptFocused else { return }
        let kept = Set(old)
        let follow = TranscriptCursor.follow(cursor, from: cursorBlocks(rows.filter { kept.contains($0.id) }), to: cursorBlocks(Array(rows[drawn...])))
        cursor = follow.cursor
        if follow.newer > 0 { withAnimation { newNote = TranscriptNote.newer(follow.newer) } }
    }

    private func cursorBlocks(_ rows: [TranscriptRow]) -> [TranscriptBlock] {
        TranscriptCursorRows.blocks(rows, open: { FoldStore.shared.isOpen($0, $1, scope: sessionID) }, listed: navigation.layout == .compact ? nil : ToolGroupRow.listed)
    }

    private func showBar() {
        if transcriptFocused {
            CursorBar.shared.block = cursor
        } else if CursorBar.shared.block == cursor {
            CursorBar.shared.block = nil
        }
    }

    private func stepCursor(_ step: TranscriptStep, rows: [TranscriptRow], all: [TranscriptRow]) {
        guard let command = TranscriptCursor.resolve(step, cursor: cursor, in: cursorBlocks(rows)) else { return }
        switch command {
        case .cursor(let id):
            reveal(id, rows: rows)
        case .expand(let id):
            FoldStore.shared.set(id, true, scope: sessionID)
        case .collapse(let id, let to):
            FoldStore.shared.set(id, false, scope: sessionID)
            reveal(to, rows: rows)
        case .press:
            break
        case .top(let id, _):
            if window.earlier(all) != nil { window.showEarlier(all) }
            reveal(id, rows: rows)
        case .bottom(let id):
            cursor = id
            withAnimation { position.scrollTo(edge: .bottom) }
        }
    }

    private func reveal(_ id: String, rows: [TranscriptRow]) {
        cursor = id
        scrolled = true
        let row = TranscriptCursorRows.row(of: id, in: rows) ?? id
        withAnimation(.easeInOut(duration: 0.2)) { position.scrollTo(id: row, anchor: .center) }
    }

    private func answerBare(_ characters: String) {
        guard let request = store.pendingPermission(sessionID), let digit = request.bareDigit(characters) else { return }
        navigation.menu.live.keys?.answers[digit]?.run()
    }

    private func go(_ chord: TranscriptLeader, rows: [TranscriptRow], all: [TranscriptRow]) {
        let current = navigation.selected(.agents)
        let target: String?
        switch chord {
        case .first:
            return stepCursor(.first, rows: rows, all: all)
        case .tree:
            return focusPane(.list)
        case .composer:
            return focusPane(.composer)
        case .jump(let n):
            target = SessionJumps.numbered(store.shownSections).dropFirst(n - 1).first
        case .needs(let by):
            target = SessionJumps.step(SessionJumps.needs(store.sessions), from: current, by: by)
        case .last:
            target = navigation.lastSession.flatMap { store.session($0) }.flatMap { $0.isClosed ? nil : $0.id }
        }
        if let target { navigation.openSession(target) }
    }

    private func pageBy(_ direction: Double) {
        scrolled = true
        let target = scrollY.value + direction * max(80, page.viewport - 60)
        withAnimation(.easeInOut(duration: 0.25)) {
            if target >= page.bottom {
                position.scrollTo(edge: .bottom)
            } else {
                position.scrollTo(y: max(0, target))
            }
        }
    }

    private func typingInCard(_ screen: SessionScreen) -> Bool {
        cardField != nil && !voice.active && cardDock(screen) != nil
    }

    private func cardDock(_ screen: SessionScreen) -> String? {
        switch screen.dock {
        case .elicitation(let question): question.id
        case .open(let card) where !closing && (!folded(card) || store.openDraft(sessionID).unfolded): "open"
        default: nil
        }
    }

    private var tourPane: Bool {
        mode == .plain && stopInHeader && columnWidth >= Self.tourPaneWidth
    }

    private var opensNext: Bool {
        store.session(sessionID).map { $0.isClosed && continued($0)?.session != nil } ?? false
    }

    private func openNextKey() -> Bool {
        guard let session = store.session(sessionID), session.isClosed, let id = continued(session)?.session else { return false }
        replaceSession(id)
        return true
    }

    private func continueStep() -> Bool {
        guard draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, attachments.isEmpty, context.connection.blocked == nil, stepping == nil,
              let steps = store.transcripts[sessionID]?.steps, let action = steps.actions.first(where: { $0.primary && $0.enabled }) else { return false }
        Task { await stepAct(action, steps: steps) }
        return true
    }

    private func stepAct(_ action: StepControls.Action, steps: StepControls) async {
        guard stepping == nil else { return }
        stepping = action.id
        defer { stepping = nil }
        if let aside = steps.openAside(action) {
            store.asidePresentation[sessionID] = .sheet(aside)
            return
        }
        do {
            if let aside = try await store.stepAct(sessionID, action: action) {
                store.asidePresentation[sessionID] = .sheet(aside)
            }
        } catch {
            failure = Self.message(error)
        }
    }

    private func tourOffer(_ concept: TourMap.Concept, _ chip: TourMap.Chip) async {
        do {
            try await store.tourOffer(sessionID, concept: concept.id, offer: chip)
        } catch {
            failure = Self.message(error)
        }
        showingTour = false
    }

    private func quizPlaceholder(_ screen: SessionScreen) -> String? {
        if case .quiz(let quiz) = screen.dock { quiz.labels.sayIt } else { nil }
    }

    private func send() {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        let attached = attachments
        guard !text.isEmpty || !attached.isEmpty else { return }
        let typed = draft
        let screen = SessionScreen(entries: store.entries(sessionID), session: store.session(sessionID), request: store.request(sessionID), repos: store.repos(sessionID), askBar: store.transcripts[sessionID]?.askBar, askDock: store.transcripts[sessionID]?.askDock)
        if case .quiz(let quiz) = screen.dock, attached.isEmpty {
            let local = store.quizDraft(quiz.request).rating
            guard quiz.confidence?.needsRating != true || local != nil else {
                rateFirst += 1
                return
            }
            let rating = local ?? quiz.confidence?.value
            sending = true
            draft = ""
            Task {
                do {
                    try await store.quiz(sessionID, request: quiz.request, .send(text: text, confidence: rating))
                    sent += 1
                } catch {
                    if draft.isEmpty { draft = typed }
                    failure = Self.message(error)
                }
                sending = false
            }
            return
        }
        var answering: [OpenItem]?
        if answersGoWith(screen), case .open(let card) = screen.dock { answering = card.items }
        sending = true
        draft = ""
        attachments = []
        Task {
            do {
                try await store.flushNoOpen(sessionID)
                if let answering {
                    try await store.answerOpen(sessionID, items: answering, note: text)
                } else {
                    try await store.send(text, attachments: attached, to: sessionID)
                }
                sent += 1
            } catch {
                if draft.isEmpty { draft = typed }
                if attachments.isEmpty { attachments = attached }
                failure = Self.message(error)
            }
            sending = false
        }
    }

    private var voiceHere: Bool {
        (voiceMode.running || voiceMode.status == .linkLost) && (voiceMode.conversation?.session ?? sessionID) == sessionID
    }

    private func voiceModeView(column: Bool) -> some View {
        VoiceModeView(
            title: store.session(sessionID)?.displayTitle ?? "Session",
            computer: context.connection.computer.name,
            request: store.pendingPermission(sessionID),
            column: column,
            answer: { request, option in perform { try await answer(sessionID, request: request.id, option: option.optionId) } },
            minimise: { navigation.voiceCall = false }
        )
    }

    private func answer(_ session: String, request: String, option: String) async throws {
        do {
            try await store.answer(session, request: request, option: option)
        } catch AnswerError.alreadyAnswered {
            withAnimation { answeredElsewhere += 1 }
            return
        }
        sent += 1
    }

    private func run(_ action: ReposCard.Action, row: ReposCard.Row) {
        switch action.kind {
        case .session:
            if let session = row.session { pushSession(session) }
        case .fix:
            guard let path = row.path else { return }
            perform { try await store.repoFix(sessionID, repo: path) }
        case .leave:
            guard let path = row.path else { return }
            perform { try await store.repoLeave(sessionID, repo: path) }
        }
    }

    private func perform(_ work: @escaping @MainActor () async throws -> Void) {
        Task {
            do {
                try await work()
            } catch {
                failure = Self.message(error)
            }
        }
    }

    private static func message(_ error: any Error) -> String {
        (error as? RemoteError)?.message ?? error.localizedDescription
    }
}

extension View {
    func stopConfirmation(agentName: String?, isPresented: Binding<Bool>, stop: @escaping () -> Void) -> some View {
        confirmationDialog("Stop \(agentName ?? "the agent")?", isPresented: isPresented, titleVisibility: .visible) {
            Button("Stop", role: .destructive, action: stop)
        } message: {
            Text("The current turn ends now. The session stays open for your next message.")
        }
    }
}

struct TranscriptBlocks: View, Equatable {
    let blocks: [[TranscriptRow]]
    let anchor: String?
    let space: String
    let moved: @MainActor (Double, Double) -> Void

    nonisolated static func == (a: Self, b: Self) -> Bool {
        a.blocks == b.blocks && a.anchor == b.anchor && a.space == b.space
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(blocks, id: \.[0].id) { block in
                Group {
                    if block.count == 2 {
                        HStack(alignment: .top, spacing: 10) {
                            RowView(row: block[0]).equatable()
                            RowView(row: block[1]).equatable()
                        }
                    } else {
                        RowView(row: block[0]).equatable()
                    }
                }
                .background {
                    if block.contains(where: { $0.id == anchor }) {
                        Color.clear.onGeometryChange(for: Double.self) { $0.frame(in: .named(space)).minY } action: { old, new in
                            moved(old, new)
                        }
                    }
                }
            }
        }
    }
}

extension View {
    func followingRows(_ count: Int, echoes: Int, atBottom: @escaping () -> Bool, follow: @escaping () -> Void) -> some View {
        onChange(of: count) {
            if atBottom() { follow() }
        }
        .onChange(of: echoes) { old, new in
            if new > old { follow() }
        }
    }

    func wholeWidth() -> some View {
        WholeWidth { self }
    }
}

private struct WholeWidth: Layout {
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        subviews.first?.sizeThatFits(ProposedViewSize(width: proposal.width?.rounded(.down), height: proposal.height)) ?? .zero
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(width: proposal.width?.rounded(.down), height: proposal.height))
    }
}

struct SessionHeader: View {
    let session: AgentSession
    var mac: MacTag?
    var step: String?

    var body: some View {
        VStack(spacing: 1) {
            Text(session.displayTitle)
                .font(.headline)
                .lineLimit(1)
            TimelineView(.periodic(from: .now, by: Self.tick(session))) { timeline in
                (Self.subtitle(session, mac: mac, now: timeline.date) + (step.map { Text(" · " + $0).foregroundStyle(Color.captionInk) } ?? Text("")))
                    .font(.footnote)
                    .lineLimit(1)
            }
        }
        .frame(maxWidth: 260)
        .accessibilityElement(children: .combine)
    }

    static func tick(_ session: AgentSession) -> TimeInterval {
        session.askHoldUntil == nil ? 30 : 1
    }

    static func subtitle(_ session: AgentSession, mac: MacTag?, mode: Bool = false, now: Date) -> Text {
        let detail = [session.headerDetail, (mode ? session.shareDetail : session.shareLabel) ?? "", mode ? session.modeLabel ?? "" : ""].filter { !$0.isEmpty }.joined(separator: " · ")
        if let word = session.askHeader(now: now) {
            return Text(word).foregroundStyle(session.askHoldUntil == nil ? Color.warningInk : Color.accent)
                + (mac != nil || !detail.isEmpty ? Text(" · ") + mac.lead(detail) : Text("")).foregroundStyle(Color.captionInk)
        }
        if let wait = session.slotHeaderLine(whole: mode, now: now) {
            return Text(wait).foregroundStyle(Color.captionInk)
                + (mac != nil || !detail.isEmpty ? Text(" · ") + mac.lead(detail) : Text("")).foregroundStyle(Color.captionInk)
        }
        if !session.state.needsYou, let held = session.landing?.headerParts {
            return Text(held.lead).foregroundStyle(Color.captionInk) + Text(held.accent).foregroundStyle(Color.accentColor) + Text(held.rest).foregroundStyle(Color.captionInk)
                + (mac != nil ? Text(" · ") + mac.lead("") : Text("")).foregroundStyle(Color.captionInk)
        }
        let activity = session.headerActivity(now: now).map { Text(" · " + $0).foregroundStyle(Color.captionInk) } ?? Text("")
        let open = session.openLabel.map { Text(" · ").foregroundStyle(Color.captionInk) + Text($0).foregroundStyle(Color.warningInk) } ?? Text("")
        let done = session.openLabel != nil || session.archivable
        let tint = session.state.needsYou ? Color.warningInk : done ? Color.successInk : Color.captionInk
        let ungated = session.ungated.map { Text(" · " + $0.badge).foregroundStyle(Color.captionInk) } ?? Text("")
        return Text(session.headerState).foregroundStyle(tint)
            + ungated
            + activity
            + open
            + (mac != nil || !detail.isEmpty ? Text(" · ") + mac.lead(detail) : Text("")).foregroundStyle(Color.captionInk)
    }
}

struct FailureActionsView: View {
    let buttons: [FailureAction]
    let onMac: [String]
    let blocked: String?
    let run: (FailureAction) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !buttons.isEmpty {
                HStack(spacing: 8) {
                    ForEach(buttons) { action in
                        Button { run(action) } label: {
                            Label(action.label, systemImage: action.icon)
                                .font(.footnote.weight(.semibold))
                        }
                        .buttonStyle(.glass)
                    }
                }
                .disabled(blocked != nil)
            }
            ForEach(onMac, id: \.self) { line in
                Label(line, systemImage: "desktopcomputer")
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            if let blocked, !buttons.isEmpty {
                Text(blocked)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(2)
            }
        }
        .padding(.leading, 2)
    }
}

struct ReviewedActionView: View {
    let blocked: String?
    let run: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: run) {
                Label("Reviewed", systemImage: "checkmark")
                    .font(.footnote.weight(.semibold))
            }
            .buttonStyle(.glass)
            .disabled(blocked != nil)
            if let blocked {
                Text(blocked)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(2)
            }
        }
        .padding(.leading, 2)
    }
}

struct StartedByCard: View {
    let parent: AgentSession
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: 12) {
                Image(systemName: "chevron.left")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.captionInk)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Started by")
                        .font(.subheadline)
                        .foregroundStyle(Color.captionInk)
                    Text(parent.displayTitle)
                        .lineLimit(1)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .frame(minHeight: 44)
            .background(Color.surface1, in: .rect(cornerRadius: 20))
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityHint("Opens the parent session")
    }
}

struct AnsweredElsewhereBanner: View {
    var body: some View {
        Label("Already answered", systemImage: "checkmark.circle")
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .glassEffect(in: .capsule)
    }
}

struct DocOpenedBanner: View {
    let name: String
    let open: () -> Void
    let dismiss: () -> Void

    var body: some View {
        HStack(spacing: 10) {
            Button(action: dismiss) {
                Label {
                    Text("Opened \(name)").lineLimit(1).truncationMode(.middle)
                } icon: {
                    Image(systemName: "doc.richtext")
                }
                .font(.footnote)
                .foregroundStyle(Color.captionInk)
                .frame(maxWidth: .infinity, minHeight: 32, alignment: .leading)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityHint("Dismisses")
            Button("Open", action: open)
                .font(.footnote.weight(.semibold))
                .buttonStyle(.glass)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .glassEffect(in: .rect(cornerRadius: 18))
        .padding(.horizontal, 12)
        .frame(maxWidth: 820)
    }
}

struct RefreshFailedBanner: View {
    let message: String
    let retry: () -> Void

    var body: some View {
        HStack(spacing: 10) {
            Label {
                Text("Couldn't refresh: \(message)").lineLimit(2)
            } icon: {
                Image(systemName: "exclamationmark.triangle")
            }
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            Spacer(minLength: 0)
            Button("Retry", action: retry)
                .font(.footnote.weight(.semibold))
                .buttonStyle(.glass)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .glassEffect(in: .rect(cornerRadius: 18))
        .padding(.horizontal, 12)
        .frame(maxWidth: 820)
    }
}

struct ComposerView: View {
    @Binding var draft: String
    let dictation: String
    @Binding var attachments: [ComposerAttachment]
    @Binding var focused: Bool
    let session: AgentSession?
    let enabled: Bool
    var blocked: String? = nil
    var canSend = true
    let sending: Bool
    var wide = false
    var hint: String?
    var ask: AskComposer?
    var askChipClose: (String) -> Void = { _ in }
    var trailing: String?
    var reopen: (FailureAction) -> Void = { _ in }
    var continued: HandoffNext?
    var offline = false
    var openNext: (String) -> Void = { _ in }
    var escape: (() -> Void)?
    var go: ((PaneArrow) -> Void)?
    let send: () -> Void
    @State private var picked: [PhotosPickerItem] = []
    @State private var importing = 0
    @State private var choosingPhotos = false
    @State private var choosingFiles = false
    @State private var tooLarge = false
    @State private var caret = ComposerCaret()
    @Environment(VoiceSession.self) private var voice

    private var attachedBytes: Int {
        attachments.reduce(0) { $0 + $1.bytes }
    }

    private var empty: Bool {
        draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && attachments.isEmpty
    }

    private func closedLabel(short: Bool) -> some View {
        let auto = session?.autoClosed == true
        return Label(short ? (auto ? "Auto-closed" : "Closed") : (auto ? "Closed automatically" : "This session is closed"), systemImage: "archivebox")
            .font(.callout)
            .foregroundStyle(Color.captionInk)
            .lineLimit(1)
            .padding(.horizontal, 18)
            .padding(.vertical, 12)
            .glassEffect()
    }

    @ViewBuilder
    private var reopenButton: some View {
        if let action = session?.reopen {
            Button(action.label, systemImage: action.icon) { reopen(action) }
                .font(.callout.weight(.semibold))
                .lineLimit(1)
                .buttonStyle(.glassProminent)
                .controlSize(.large)
                .disabled(!enabled || blocked != nil)
        }
    }

    private func continuedCaption(_ next: HandoffNext) -> some View {
        Text(next.caption(offline: offline))
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .multilineTextAlignment(.center)
            .lineLimit(2)
            .accessibilityIdentifier("handoff.caption")
    }

    @ViewBuilder
    private func openNextButton(_ id: String, plain: Bool, wide: Bool) -> some View {
        let button = Button { openNext(id) } label: {
            Label("Open new session", systemImage: "arrow.turn.down.right")
                .lineLimit(wide ? nil : 1)
                .frame(maxWidth: wide ? .infinity : nil, minHeight: 30)
        }
        .font(.callout.weight(.semibold))
        .controlSize(.regular)
        .accessibilityIdentifier("handoff.open")
        if plain {
            button.buttonStyle(.glass)
        } else {
            button.buttonStyle(.glassProminent)
        }
    }

    private func continuedFooter(_ next: HandoffNext) -> some View {
        VStack(spacing: 10) {
            continuedCaption(next)
            if let id = next.session {
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 10) { ComposerMic(); openNextButton(id, plain: next.plain, wide: false) }
                    VStack(spacing: 10) { openNextButton(id, plain: next.plain, wide: true); ComposerMic() }
                }
            } else {
                closedLabel(short: false)
            }
        }
        .padding(.horizontal, 16)
        .padding(.bottom, 8)
    }

    private var placeholder: String {
        hint ?? session?.composerPlaceholder ?? "What should the agent do?"
    }

    var body: some View {
        if session?.isClosed == true, let continued {
            continuedFooter(continued)
        } else if session?.isClosed == true {
            HStack(spacing: 10) {
                ComposerMic()
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 10) { closedLabel(short: false); reopenButton }
                    HStack(spacing: 10) { closedLabel(short: true); reopenButton }
                    reopenButton
                }
            }
            .padding(.bottom, 8)
        } else {
            GlassEffectContainer(spacing: 10) {
                VStack(alignment: .leading, spacing: 8) {
                    if let hint = session?.composerHint {
                        Text(hint)
                            .font(.caption)
                            .foregroundStyle(Color.captionInk)
                            .lineLimit(1)
                            .padding(.leading, 4)
                            .accessibilityIdentifier("composer.hint")
                    }
                    if !attachments.isEmpty || importing > 0 {
                        AttachmentsRow(attachments: $attachments, importing: importing)
                            .disabled(!enabled)
                    }
                    HStack(alignment: .bottom, spacing: 10) {
                        ComposerMic(into: dictation)
                        if let id = session?.id { VoiceModeEntry(session: id) }
                        Menu {
                            Button("Photos or Videos", systemImage: "photo.on.rectangle") { choosingPhotos = true }
                            Button("Files", systemImage: "folder") { choosingFiles = true }
                        } label: {
                            Label("Attach", systemImage: "photo")
                                .labelStyle(.iconOnly)
                                .font(.body.weight(.semibold))
                                .frame(width: 30, height: 30)
                        }
                        .buttonStyle(.glass)
                        .buttonBorderShape(.circle)
                        .accessibilityLabel("Attach")
                        .disabled(!enabled)
                        .photosPicker(isPresented: $choosingPhotos, selection: $picked, maxSelectionCount: 4, matching: .any(of: [.images, .videos]))
                        .fileImporter(isPresented: $choosingFiles, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
                            if case .success(let urls) = result { addFiles(urls) }
                        }
                        VStack(alignment: .leading, spacing: 6) {
                            if let ask, let chip = ask.chip {
                                AskComposerChip(text: chip) { askChipClose(ask.request) }
                            }
                            ComposerTextView(text: $draft, caret: caret, focused: $focused, placeholder: placeholder, enabled: enabled, pasteImage: paste, escape: escape, go: go)
                                .overlay(alignment: .topLeading) {
                                    if draft.isEmpty {
                                        Text(placeholder)
                                            .foregroundStyle(Color(uiColor: .placeholderText))
                                            .lineLimit(1)
                                            .allowsHitTesting(false)
                                            .accessibilityHidden(true)
                                    }
                                }
                                .overlay(alignment: .trailing) {
                                    if let trailing, draft.isEmpty {
                                        Text(trailing)
                                            .font(.caption)
                                            .foregroundStyle(Color.captionInk)
                                            .allowsHitTesting(false)
                                    }
                                }
                        }
                            .padding(.horizontal, 16)
                            .padding(.vertical, 11)
                            .glassEffect(.regular, in: .rect(cornerRadius: 22))
                            .disabled(!enabled)
                        if !(wide && empty && !sending) {
                            sendButton
                                .disabled(!enabled)
                        }
                    }
                    if let suggestion = session?.suggestion, draft.isEmpty, attachments.isEmpty, blocked == nil {
                        SuggestedPrompt(text: suggestion) { draft = suggestion }
                    }
                    if let caption = blocked ?? sizeCaption ?? ask?.caption ?? session?.composerCaption {
                        Text(caption)
                            .font(.caption)
                            .foregroundStyle(Color.captionInk)
                            .lineLimit(ask?.caption == nil ? 1 : 2)
                            .padding(.leading, 4)
                    }
                }
            }
            .onChange(of: picked) { _, items in
                guard !items.isEmpty else { return }
                picked = []
                importing += items.count
                Task {
                    for item in items {
                        if let attachment = await ComposerMedia.load(item) {
                            attachments.append(attachment)
                        }
                        importing -= 1
                    }
                }
            }
            .onAppear {
                if session == nil { focused = true }
            }
            .onChange(of: voice.dictated, initial: true) { old, new in insertDictation(shown: old == new) }
            .padding(.horizontal, 12)
            .padding(.bottom, 8)
            .frame(maxWidth: 820)
        }
    }

    private var sendButton: some View {
        Button(action: submit) {
            Group {
                if sending {
                    ProgressView()
                } else {
                    Image(systemName: "arrow.up").font(.body.weight(.bold))
                }
            }
            .frame(width: 30, height: 30)
        }
        .buttonStyle(.glassProminent)
        .buttonBorderShape(.circle)
        .disabled(!canSend || empty || sending || importing > 0 || attachedBytes > ComposerAttachment.maxBytes)
        .accessibilityLabel(ask?.send ?? session?.sendLabel ?? "Send")
    }

    private func insertDictation(shown: Bool) {
        guard let dictated = voice.take(dictation) else { return }
        let inserted = Dictation.insert(dictated.text, into: draft, at: caret.offset)
        caret.requested = inserted.caret
        draft = inserted.text
        guard dictated.send, !shown, enabled, canSend, !sending, importing == 0, attachedBytes <= ComposerAttachment.maxBytes else { return }
        submit()
    }

    private func submit() {
        focused = false
        send()
    }

    private var sizeCaption: String? {
        guard tooLarge || attachedBytes > ComposerAttachment.maxBytes else { return nil }
        return "Attachments are limited to \(ByteCountFormatter.string(fromByteCount: Int64(ComposerAttachment.maxBytes), countStyle: .file)) per message"
    }

    private func addFiles(_ urls: [URL]) {
        tooLarge = false
        for url in urls {
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            let size = (try? url.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
            guard attachedBytes + size <= ComposerAttachment.maxBytes, let data = try? Data(contentsOf: url) else {
                tooLarge = true
                continue
            }
            attachments.append(.file(name: url.lastPathComponent, data: data))
        }
    }

    private func paste(_ data: Data) {
        if let jpeg = PhotoEncoder.jpeg(data) { attachments.append(.photo(jpeg)) }
    }
}

struct HeldRoundLine: View {
    let round: HeldRound
    let open: (String) -> Void

    var body: some View {
        if let run = round.run {
            Button { open(run) } label: { line }
                .buttonStyle(.plain)
                .accessibilityIdentifier("held-round")
        } else {
            line
        }
    }

    private var line: some View {
        Text(round.text)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(.rect)
            .id("held-round")
    }
}

private final class ScrollFlag {
    var value = true
}

private final class ScrollOffset {
    var value = 0.0
}

@MainActor
private enum WindowCover {
    static var shown: Bool {
        UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.flatMap(\.windows).contains { $0.isKeyWindow && $0.rootViewController?.presentedViewController != nil }
    }
}

private final class PageMetrics {
    var viewport = 0.0
    var bottom = 0.0
}

private struct PaneFocusMark: ViewModifier {
    var focused: FocusState<Bool>.Binding
    let label: String
    let id: String
    let key: (KeyPress) -> KeyPress.Result

    func body(content: Content) -> some View {
        content
            .background {
                Color.clear
                    .focusable()
                    .focused(focused)
                    .focusEffectDisabled()
                    .onKeyPress(phases: .down, action: key)
                    .accessibilityHidden(true)
            }
            .overlay(alignment: .leading) {
                if focused.wrappedValue {
                    PaneBar(label: label, id: id)
                }
            }
    }
}

struct PaneBar: View {
    let label: String
    let id: String

    var body: some View {
        Capsule()
            .fill(Color.accentColor)
            .frame(width: 2)
            .padding(.vertical, 8)
            .accessibilityElement()
            .accessibilityLabel(label)
            .accessibilityIdentifier(id)
    }
}

struct StopHintBanner: View {
    var body: some View {
        Text(StopHint.text)
            .font(.footnote)
            .foregroundStyle(Color.captionInk)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .glassEffect(in: .capsule)
            .accessibilityIdentifier("stopHint")
    }
}

private struct CursorWatch: ViewModifier {
    let focused: Bool
    let rows: [String]
    let cursor: String?
    @Binding var keysShown: Bool
    let focusChanged: (Bool) -> Void
    let rowsChanged: ([String]) -> Void
    let cursorChanged: () -> Void

    func body(content: Content) -> some View {
        content
            .onChange(of: focused) { _, now in focusChanged(now) }
            .onChange(of: rows) { old, _ in rowsChanged(old) }
            .onChange(of: cursor) { cursorChanged() }
            .sheet(isPresented: $keysShown) {
                PaneKeysSheet { keysShown = false }
            }
    }
}

struct AskComposerChip: View {
    let text: String
    let close: () -> Void

    var body: some View {
        HStack(spacing: 6) {
            Text(text)
                .font(.caption2.weight(.semibold))
                .foregroundStyle(Color.warningInk)
                .lineLimit(2)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.vertical, 2)
            Button("Reopen doc", systemImage: "xmark", action: close)
                .labelStyle(.iconOnly)
                .font(.caption2.weight(.bold))
                .foregroundStyle(Color.warningInk)
                .buttonStyle(.plain)
                .frame(minWidth: 24, minHeight: 24)
                .contentShape(.rect)
                .accessibilityIdentifier("askdoc.chip.close")
        }
        .padding(.leading, 10)
        .padding(.trailing, 4)
        .background(Color.warning.opacity(0.14), in: .rect(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Color.warning.opacity(0.55), lineWidth: 1))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("askdoc.chip")
    }
}

extension QuestionFolds {
    static let device = QuestionFolds(defaults: UserDefaults.standard.string(forKey: "fixtures") == nil ? .standard : nil)
}
