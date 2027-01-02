import AppKit
import Observation
import UserNotifications

import ClubmateClient
import ClubmateKit

@MainActor
@Observable
final class Notifications: NSObject, UNUserNotificationCenterDelegate {
    typealias Run = @MainActor (String, CommandInvocation) async -> Result<JSONValue, ClubmateError>

    nonisolated private static let workspaceKey = "workspace"
    nonisolated private static let sessionKey = "session"
    nonisolated private static let ownerKey = "owner"
    nonisolated private static let openSectionKey = "openSection"
    nonisolated private static let openPageKey = "openPage"
    nonisolated private static let addressKey = "address"
    private static let saveDelay = Duration.milliseconds(500)
    private static let listWait = Duration.seconds(3)
    private static let noCommand = -32004

    private(set) var hub: NotificationHub
    private(set) var systemOff = false
    private(set) var agents: [String: AgentTally] = [:]

    /// Two computers can name a session alike, so each one has a memory of its own. The key of this Mac is nil.
    @ObservationIgnored private var notifiers: [String?: AgentNotifier] = [:]
    @ObservationIgnored private var lists: [String: AgentSessionList] = [:]
    @ObservationIgnored private let fetches = Coalescer<String, [AgentSession]?>()
    @ObservationIgnored private lazy var waiting = LatestFetch { [weak self] in await self?.fetchWaiting() ?? true }
    @ObservationIgnored private var listener: Task<Void, Never>?
    @ObservationIgnored private var checks: Task<Void, Never>?
    @ObservationIgnored private var saving: Task<Void, Never>?
    @ObservationIgnored private var generation: UInt64 = 0
    @ObservationIgnored private var asked = false
    @ObservationIgnored private let writer: InboxWriter
    @ObservationIgnored private let run: Run
    @ObservationIgnored private let focus: @MainActor () -> HubFocus
    @ObservationIgnored private let workspaces: @MainActor () -> Set<String>
    @ObservationIgnored private let known: @MainActor (String?) -> Set<String>
    @ObservationIgnored private let workspaceName: @MainActor (String) -> String?
    @ObservationIgnored private let reveal: @MainActor (String, String?, String?, NotifyOpen?, String?) -> Void

    init(
        store: URL,
        run: @escaping Run,
        focus: @escaping @MainActor () -> HubFocus,
        workspaces: @escaping @MainActor () -> Set<String>,
        known: @escaping @MainActor (String?) -> Set<String>,
        workspaceName: @escaping @MainActor (String) -> String?,
        reveal: @escaping @MainActor (String, String?, String?, NotifyOpen?, String?) -> Void
    ) {
        var inbox = NotificationInbox.load(from: store)
        inbox.prune(now: Date())
        hub = NotificationHub(inbox: inbox)
        writer = InboxWriter(url: store)
        self.run = run
        self.focus = focus
        self.workspaces = workspaces
        self.known = known
        self.workspaceName = workspaceName
        self.reveal = reveal
        super.init()
        UNUserNotificationCenter.current().delegate = self
        for name in [NSApplication.didResignActiveNotification, NSWindow.didResignKeyNotification] {
            NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.checkOpenWorkspaces() }
            }
        }
        for name in [NSApplication.didBecomeActiveNotification, NSWindow.didBecomeKeyNotification] {
            NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.focusChanged() }
            }
        }
        NotificationCenter.default.addObserver(forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.refreshSystemState() }
        }
        refreshSystemState()
        updateBadge()
    }

    /// The Inbox screen of one computer.
    private struct Bell {
        weak var space: WorkspaceScreens?
        let model: ScreenModel
        let queue: Outbox
        let watch: Task<Void, Never>
        var sent = Set<String>()
        /// Another computer tells here which of its sessions wait. It has no event for that. This Mac takes only the questions between people.
        var activity: JSONValue?
    }

    @ObservationIgnored private var bells: [String?: Bell] = [:]

    func subscribe(_ space: WorkspaceScreens, queue: Outbox, of computer: String?) {
        guard bells[computer]?.space !== space else { return }
        bells[computer]?.watch.cancel()
        let model = space.client.open(space.screen(NotificationHub.route))
        let watch = Task { [weak self] in
            for await tree in Observations({ model.tree }) {
                guard let self, self.bells[computer]?.model === model else { return }
                guard let list = tree?.props, let notices = list[NotificationHub.notices]?.arrayValue else { continue }
                hub.mergeNotices(notices, from: computer, focus: focus())
                waits(list["activity"], on: computer)
                changed()
            }
        }
        bells[computer] = Bell(space: space, model: model, queue: queue, watch: watch)
    }

    private func waits(_ activity: JSONValue?, on computer: String?) {
        guard let activity, bells[computer]?.activity != activity else { return }
        bells[computer]?.activity = activity
        guard computer != nil else { return waiting.ask() }
        list(activity, on: computer, from: Date())
        checkOpenWorkspaces(of: computer)
    }

    private func list(_ activity: JSONValue, on computer: String?, from start: Date) {
        let known = known(computer)
        let rows = computer == nil ? HubRow.list(activity, questions: bells[nil]?.activity, known: known) : HubRow.list(activity, known: known, on: computer)
        hub.list(rows, known: known, on: computer, from: start)
    }

    private func sendReads() {
        for (computer, bell) in bells {
            let ref = bell.model.ref, pending = hub.readsToSend(to: computer), ids = pending.subtracting(bell.sent)
            bells[computer]?.sent.formIntersection(pending)
            guard !ids.isEmpty else { continue }
            bells[computer]?.sent.formUnion(ids)
            let act = ScreenAct(workspace: ref.workspace.workspace, route: ref.route, node: NotificationHub.notices,
                                action: "opened", value: .object(["ids": .array(ids.sorted().map(JSONValue.string))]),
                                requestId: "rq_" + UUID().uuidString.lowercased())
            let entry = QueuedAction(act: act, computer: ref.workspace.computer, object: ref.route, title: "Mark read", at: Date(), quiet: true)
            Task { [weak self] in
                do { try await bell.queue.enqueue(entry) }
                catch {
                    self?.bells[computer]?.sent.subtract(ids)
                    clientLog.error("cannot keep Inbox read marks: \(error)")
                }
            }
        }
    }

    func count(_ workspace: String) -> Int {
        hub.count(workspace)
    }

    func adopt(_ client: CoreClient) {
        listener?.cancel()
        let lastSeq = hub.inbox.lastSeq
        listener = Task { [weak self] in
            let after = await Self.resumePoint(client, lastSeq: lastSeq)
            if after == .max { self?.hub.inbox.forgetSeq() }
            guard let agents = try? await client.busEvents(pattern: Topic.agentsChanged),
                  let plugins = try? await client.busEvents(pattern: Topic.pluginChanged),
                  let posted = try? await client.busEvents(pattern: Topic.notifyPosted, after: after) else { return }
            self?.checkOpenWorkspaces()
            self?.waiting.ask()
            let agentChanges = Task { [weak self] in
                for await event in agents {
                    self?.waiting.ask()
                    await self?.agentsChanged(event)
                }
            }
            let pluginChanges = Task { [weak self] in
                for await _ in plugins {
                    self?.waiting.ask()
                }
            }
            for await event in posted {
                await self?.posted(event)
            }
            agentChanges.cancel()
            pluginChanges.cancel()
        }
    }

    /// A notice of another computer. The place in its events says nothing about those of this Mac.
    func heard(_ event: BusEvent, on computer: String) {
        guard let note = HubNotification.posted(event.payload) else { return }
        Task { await post(note.on(computer), quiet: NotifyPosted(event.payload)?.quiet == true) }
    }

    private func posted(_ event: BusEvent) async {
        hub.inbox.record(seq: Int64(event.seq))
        changed()
        if let note = HubNotification.posted(event.payload) { await post(note, quiet: NotifyPosted(event.payload)?.quiet == true) }
    }

    private func agentsChanged(_ event: BusEvent) async {
        guard !event.workspace.isEmpty, let fields = event.payload.objectValue else { return }
        switch fields["kind"]?.stringValue {
        case "status", "resolved":
            if fields["requestKind"]?.stringValue == "gate", let session = fields["session"]?.stringValue {
                withdraw(hub.handleGateAnswered(workspace: event.workspace, session: session, request: fields["request"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }))
            }
            if fields["requestKind"]?.stringValue == "end", let session = fields["session"]?.stringValue {
                withdraw(hub.handleTurnEnded(workspace: event.workspace, session: session))
            }
            await checkAgents(event.workspace, session: fields["session"]?.stringValue)
        case "deleted":
            if let session = fields["session"]?.stringValue { agentDeleted(event.workspace, session) }
            await tally(event.workspace)
        default:
            await tally(event.workspace)
        }
    }

    private func fetchWaiting() async -> Bool {
        let start = Date()
        switch await run("", CommandInvocation(id: AgentCommand.activity)) {
        case .success(let reply):
            list(reply, on: nil, from: start)
        case .failure(.rpc(code: Self.noCommand, _)):
            hub.unlist()
        case .failure:
            return false
        }
        changed()
        return true
    }

    func focusChanged() {
        var next = hub.inbox
        next.handleShown(focus())
        guard next != hub.inbox else { return }
        hub.inbox = next
        changed()
    }

    func settle() {
        hub.settle()
    }

    func handle(_ id: String) {
        hub.inbox.handle(id)
        changed()
    }

    func handleStuck() {
        hub.inbox.handleStuck()
        changed()
    }

    func open(_ entry: InboxEntry) {
        handle(entry.id)
        let note = entry.note
        reveal(note.workspace, note.session, note.owner, answer(note) ?? note.open, note.address)
    }

    /// Only the request of a card has its answer in Agents, and a question in a document beside its passage. Another notice opens what it names.
    private func answer(_ note: HubNotification) -> NotifyOpen? {
        if let question = note.question { return hub.answer(workspace: note.workspace, session: question) }
        guard note.kind == .needsInput, let session = note.session else { return nil }
        return hub.answer(workspace: note.workspace, session: session)
    }

    /// A banner can start the app. Then the click waits a moment for the list of what waits.
    private func clicked(_ id: String) async -> NotifyOpen? {
        guard let note = hub.inbox.entries.first(where: { $0.id == id })?.note, note.question != nil || note.kind == .needsInput && note.session.map(CardEntry.matches) == true else { return nil }
        let computer = WorkspaceKey(note.workspace).computer
        _ = await Observed.first(within: Self.listWait) { [weak self] in self?.hub.listedAt[computer] }
        return answer(note)
    }

    func open(_ item: HubRow) {
        if let talk = item.row.session.talk, !talk.session.isEmpty { return reveal(item.workspace, talk.session, AgentNotifier.section, nil, nil) }
        let session = item.row.session.id
        reveal(item.workspace, session, nil, hub.answer(workspace: item.workspace, session: session) ?? item.row.target, nil)
    }

    func keep(_ workspaces: Set<String>, on computer: String? = nil) {
        hub.keep(workspaces, on: computer)
        if computer == nil { waiting.ask() } else if let activity = bells[computer]?.activity { list(activity, on: computer, from: Date()) }
        changed()
    }

    /// The pairing is gone: its Inbox goes with it.
    func forget(_ computer: String) {
        bells.removeValue(forKey: computer)?.watch.cancel()
        notifiers[computer] = nil
        hub.unlist(computer)
        keep([], on: computer)
    }

    func keepOpen(_ workspaces: Set<String>) {
        let added = workspaces.subtracting(agents.keys)
        agents = agents.filter { workspaces.contains($0.key) }
        lists = lists.filter { workspaces.contains($0.key) }
        if !added.isEmpty { checkOpenWorkspaces() }
    }

    func tally(_ workspace: String) async {
        guard let all = await sessions(workspace) else { return }
        agents[workspace] = AgentTally(all)
        await askAtFirstSession(all)
    }

    private func sessions(_ workspace: String) async -> [AgentSession]? {
        await fetches.run(workspace) { [weak self] in await self?.fetch(workspace) }
    }

    private func fetch(_ workspace: String) async -> [AgentSession]? {
        guard case .success(let reply) = await run(workspace, CommandInvocation(id: AgentCommand.sessions, args: (lists[workspace] ?? AgentSessionList()).args)) else { return nil }
        var list = lists[workspace] ?? AgentSessionList()
        guard (try? list.apply(reply)) != nil else { return nil }
        lists[workspace] = list
        return list.items
    }

    private func agentDeleted(_ workspace: String, _ session: String) {
        try? lists[workspace]?.replace([], for: session)
        withdraw(hub.handleResolved(workspace: workspace, session: session, sessions: []) + hub.handleTurnEnded(workspace: workspace, session: session))
    }

    private func withdraw(_ ids: [String]) {
        guard !ids.isEmpty else { return }
        changed()
        guard !TestMode.current else { return }
        UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: ids)
    }

    private static func resumePoint(_ client: CoreClient, lastSeq: Int64) async -> Int64 {
        guard lastSeq > 0 else { return .max }
        let read: Result<JSONValue, any Error>
        do {
            read = .success(try await client.call(method: "bus.read", params: .object(["pattern": .string(Topic.notifyPosted), "after": .number(Double(lastSeq - 1)), "limit": .number(1)])))
        } catch {
            read = .failure(error)
        }
        return NotificationInbox.resumePoint(lastSeq: lastSeq, read: read)
    }

    func openSystemSettings() {
        guard let url = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension?id=\(Bundle.main.bundleIdentifier ?? "")") else { return }
        NSWorkspace.shared.open(url)
    }

    private func checkOpenWorkspaces() {
        check(workspaces())
    }

    private func checkOpenWorkspaces(of computer: String?) {
        check(workspaces().filter { WorkspaceKey($0).computer == computer })
    }

    private func check(_ open: Set<String>) {
        let previous = checks
        checks = Task { [weak self] in
            await previous?.value
            for workspace in open.sorted() {
                await self?.checkAgents(workspace, session: nil)
            }
        }
    }

    private func askAtFirstSession(_ sessions: [AgentSession]) async {
        guard !TestMode.current, !asked, !sessions.isEmpty else { return }
        let center = UNUserNotificationCenter.current()
        guard SystemNotifications.asks(await Self.status(center), sessions: sessions.count, asked: asked) else { return }
        asked = true
        let granted = (try? await center.requestAuthorization(options: [.alert, .sound])) ?? false
        systemOff = !granted
    }

    private func checkAgents(_ workspace: String, session: String?) async {
        guard let all = await sessions(workspace) else { return }
        agents[workspace] = AgentTally(all)
        await askAtFirstSession(all)
        withdraw(hub.handleResolved(workspace: workspace, session: session, sessions: all))
        let sessions = all.filter { session == nil || $0.id == session }
        let current = focus(), computer = WorkspaceKey(workspace).computer
        // The core names its own workspace in a session: the windows know it by its key.
        for alert in notifiers[computer, default: AgentNotifier()].pending(sessions, shown: { current.shows(workspace: WorkspaceKey.mark($0.workspace, of: computer), session: $0.id) }) where notifiers[computer]?.isPosted(alert) != true {
            let note = HubNotification(alert).on(computer)
            guard accept(note, policy: sessions.first { $0.id == alert.session }?.notifyEffective ?? .all) else { continue }
            notifiers[computer, default: AgentNotifier()].markPosted(alert)
            await deliver(note)
        }
    }

    private func post(_ note: HubNotification, quiet: Bool) async {
        guard accept(note, policy: await policy(note)) else { return }
        await deliver(note, quiet: quiet)
    }

    private func policy(_ note: HubNotification) async -> NotificationPolicy {
        guard note.isAgentSession, let session = note.session,
              case .success(let listed) = await run(note.workspace, CommandInvocation(id: AgentCommand.sessions, args: .object(["session": .string(session)]))) else { return .all }
        return NotificationPolicy(session: session, in: listed)
    }

    private func accept(_ note: HubNotification, policy: NotificationPolicy) -> Bool {
        let banner = hub.receive(note, focus: focus(), policy: policy)
        changed()
        return banner
    }

    private func deliver(_ note: HubNotification, quiet: Bool = false) async {
        guard !TestMode.current else { return }
        let center = UNUserNotificationCenter.current()
        let status = await Self.status(center)
        switch SystemNotifications.step(status, asked: asked) {
        case .off:
            systemOff = true
            return
        case .hold:
            return
        case .deliver:
            systemOff = false
        }
        let content = UNMutableNotificationContent()
        content.title = note.headline(workspaceName: workspaceName(note.workspace))
        content.subtitle = note.subtitle
        content.body = note.message
        content.sound = quiet ? nil : .default
        content.threadIdentifier = note.session ?? note.workspace
        if let icon = Self.icon(note.kind) { content.attachments = [icon] }
        var info = [Self.workspaceKey: note.workspace]
        info[Self.sessionKey] = note.session
        info[Self.ownerKey] = note.owner
        info[Self.openSectionKey] = note.open?.section
        info[Self.openPageKey] = note.open?.page
        info[Self.addressKey] = note.address
        content.userInfo = info
        try? await center.add(UNNotificationRequest(identifier: note.id, content: content, trigger: nil))
    }

    private static let iconKinds: Set<NotificationKind> = [.permission, .question]
    private static let iconSide: CGFloat = 96

    private static func icon(_ kind: NotificationKind) -> UNNotificationAttachment? {
        guard iconKinds.contains(kind),
              let symbol = NSImage(systemSymbolName: kind.symbol + ".fill", accessibilityDescription: kind.label)?
                .withSymbolConfiguration(NSImage.SymbolConfiguration(pointSize: iconSide * 0.6, weight: .semibold).applying(.init(paletteColors: [.systemOrange])))
        else { return nil }
        let side = NSSize(width: iconSide, height: iconSide)
        let image = NSImage(size: side, flipped: false) { rect in
            let size = symbol.size
            symbol.draw(in: NSRect(x: rect.midX - size.width / 2, y: rect.midY - size.height / 2, width: size.width, height: size.height))
            return true
        }
        guard let tiff = image.tiffRepresentation, let png = NSBitmapImageRep(data: tiff)?.representation(using: .png, properties: [:]) else { return nil }
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("clubmate-\(kind.rawValue)-\(UUID().uuidString).png")
        guard (try? png.write(to: url)) != nil else { return nil }
        return try? UNNotificationAttachment(identifier: kind.rawValue, url: url)
    }

    private func refreshSystemState() {
        Task {
            switch await Self.status(UNUserNotificationCenter.current()) {
            case .allowed: systemOff = false
            case .denied: systemOff = true
            case .notDetermined: systemOff = asked
            }
        }
    }

    private static func status(_ center: UNUserNotificationCenter) async -> SystemNotifications.Status {
        switch await center.notificationSettings().authorizationStatus {
        case .notDetermined: .notDetermined
        case .denied: .denied
        default: .allowed
        }
    }

    private func changed() {
        sendReads()
        updateBadge()
        saving?.cancel()
        generation += 1
        let inbox = hub.inbox
        let generation = generation
        let writer = writer
        saving = Task {
            guard (try? await Task.sleep(for: Self.saveDelay)) != nil else { return }
            await Task.detached { writer.save(inbox, generation: generation) }.value
        }
    }

    func flush() {
        saving?.cancel()
        generation += 1
        writer.save(hub.inbox, generation: generation)
    }

    private func updateBadge() {
        let count = hub.count()
        NSApp.dockTile.badgeLabel = count > 0 ? "\(count)" : nil
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        let info = response.notification.request.content.userInfo
        guard let workspace = info[Self.workspaceKey] as? String else { return }
        let session = info[Self.sessionKey] as? String
        let owner = info[Self.ownerKey] as? String
        let open = (info[Self.openSectionKey] as? String).flatMap { section in (info[Self.openPageKey] as? String).map { NotifyOpen(section: section, page: $0) } }
        let address = info[Self.addressKey] as? String
        let id = response.notification.request.identifier
        await handle(id)
        let answer = await clicked(id)
        await reveal(workspace, session, owner, answer ?? open, address)
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .sound]
    }
}
