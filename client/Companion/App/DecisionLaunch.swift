import Observation
import SwiftUI
import UIKit
import UIKit.UIGestureRecognizerSubclass

import ClubmateProtocol
import CompanionKit
import ClubmateClient

@MainActor
@Observable
final class DecisionLaunch: LaunchStage {
    private struct Spot: Equatable {
        let workspace: WorkspaceKey?
        let tab: CompanionTab
        let path: [StackEntry]
    }

    private struct Look: Sendable {
        let waiting: [NeedsYouItem]
        let path: [StackEntry]
        let place: WorkspaceKey?
        let answered: Bool
        let free: Bool
    }

    @ObservationIgnored private let model: CompanionModel
    @ObservationIgnored private let navigation: AppNavigation
    @ObservationIgnored private let busy: @MainActor () -> String?
    @ObservationIgnored private var watch: LaunchWatch?
    @ObservationIgnored private var start: Spot?
    @ObservationIgnored private var looking: Task<Void, Never>?
    @ObservationIgnored private var following: Task<Void, Never>?
    @ObservationIgnored private var tracked: [String: NeedsYouItem] = [:]
    @ObservationIgnored weak var window: UIWindow?
    private var checkingDraft = false
    private var page: (any LaunchLoad)?
    private var decided: NeedsYouItem?
    private var answersBefore = 0
    /// What stands under the page of a question to a person: the computer closes that page after the answer.
    @ObservationIgnored private var below: [StackEntry]?
    /// The workspace whose decision page came here by itself after an answer.
    private var passing: WorkspaceKey?
    @ObservationIgnored private var top: (entry: StackEntry, since: Date)?

    private let host: ClientHost

    init(host: ClientHost, model: CompanionModel, navigation: AppNavigation, busy: @escaping @MainActor () -> String?) {
        self.host = host
        self.model = model
        self.navigation = navigation
        self.busy = busy
        guard Self.enabled else { return }
        watch = LaunchWatch(stage: self, defaults: Self.stores ? .standard : nil)
        navigation.linked = { [weak self] in self?.watch?.opened($0) }
    }

    private static var enabled: Bool {
        #if DEBUG
        let defaults = UserDefaults.standard
        return defaults.string(forKey: "fixtures") == nil && defaults.string(forKey: "open") == nil || defaults.bool(forKey: "launchDecides")
        #else
        true
        #endif
    }

    private static var stores: Bool {
        #if DEBUG
        UserDefaults.standard.string(forKey: "fixtures") == nil || UserDefaults.standard.bool(forKey: "restoreStacks")
        #else
        true
        #endif
    }

    private var spot: Spot {
        Spot(workspace: navigation.workspaceKey, tab: navigation.tab, path: navigation.path)
    }

    func entered() {
        guard let watch else { return }
        follow()
        start = spot
        // The list can arrive before SwiftUI mounts the restored fields.
        let page = LaunchRule.restoredPage(navigation.path.last, in: navigation.workspaceKey)
        checkingDraft = page != nil
        watch.entered()
        guard watch.runs else { return }
        looking?.cancel()
        looking = Task { [weak self] in
            if let page {
                let unsent = await self?.host.hasDraftText(page)
                guard !Task.isCancelled else { return }
                if unsent == true { self?.watch?.stop("unsent text") }
                self?.checkingDraft = false
                self?.watch?.update()
            }
            let changes = Observations { [weak self] in self?.look }
            for await look in changes {
                guard look != nil, let watch = self?.watch, watch.runs, !Task.isCancelled else { return }
                watch.update()
            }
        }
    }

    func left() {
        looking?.cancel()
        watch?.left()
    }

    func opened(_ why: String) {
        watch?.opened(why)
    }

    func touched() {
        watch?.stop("you touched the screen")
    }

    private var look: [Bool]? {
        [waiting(since: nil)?.isEmpty == true, page?.ready == true, stays != nil]
    }

    func waiting(since start: ContinuousClock.Instant?) -> [NeedsYouItem]? {
        guard !checkingDraft else { return nil }
        let listed = Set(model.computers.compactMap { model.connection($0.id) }.filter { connection in
            connection.state == .online && connection.listedAt.map { at in start.map { at >= $0 } ?? true } == true
        }.map(\.computer.id))
        return listed.isEmpty ? nil : model.needsYou().filter { listed.contains($0.computer) }
    }

    var stays: String? {
        if let why = busy() { return why }
        if !navigation.holds.isEmpty { return "unsent text" }
        if window?.rootViewController?.presentedViewController != nil { return "a sheet is open" }
        if navigation.path.last?.destination == .decide { return "the decisions are on screen" }
        if let start, start.workspace != nil, start != spot { return "you moved" }
        return nil
    }

    var front: String? {
        guard let top = navigation.path.last, let place = top.workspace ?? navigation.workspaceKey else { return nil }
        return model.needsYou().first { $0.place == place && $0.destination.isSamePage(as: top.destination) }?.id
    }

    var beside: Bool { navigation.besideList(navigation.listTab) }

    func refresh() {
        for computer in host.computers.values {
            guard let screens = computer.screens(for: CompanionKit.ScreenRoute.inbox, in: nil) else { continue }
            screens.client.retry(ScreenRef(workspace: screens.ref, route: CompanionKit.ScreenRoute.inbox))
        }
    }

    func load(_ item: NeedsYouItem) -> (any LaunchLoad)? {
        let place = item.destination.place
        guard let screens = host.computers[item.computer]?.screens(for: place.route, in: item.workspace.id) else { return nil }
        page = EntryLoad(screens, ScreenRef(workspace: screens.ref, route: place.route, params: place.params))
        return page
    }

    private func shows(_ section: String, in place: WorkspaceKey) -> Bool {
        navigation.path.contains { entry in
            guard case .section(section, _) = entry.destination else { return false }
            return entry.workspace ?? navigation.workspaceKey == place
        }
    }

    func open(_ item: NeedsYouItem) {
        page = nil
        fade()
        model.hold.begin(item.thing)
        withTransaction(\.disablesAnimations, true) { navigation.openWaiting(item) }
        model.read(item)
    }

    func openInbox() {
        page = nil
        guard !navigation.isTop(.inbox), navigation.computer != nil else { return }
        fade()
        withTransaction(\.disablesAnimations, true) { navigation.openInbox() }
    }

    func note(_ line: String, for item: NeedsYouItem?) {
        let computer = item?.computer ?? navigation.computer ?? model.computers.first?.id
        computer.flatMap { model.connection($0) }?.note(.state, line)
    }

    private func fade() {
        guard let window, let picture = window.snapshotView(afterScreenUpdates: false) else { return }
        picture.isUserInteractionEnabled = false
        window.addSubview(picture)
        UIView.animate(withDuration: AnswerHold.fade / .seconds(1), delay: 0, options: .curveEaseOut) { picture.alpha = 0 } completion: { _ in picture.removeFromSuperview() }
    }

    private func follow() {
        guard following == nil else { return }
        following = Task { [weak self] in
            let changes = Observations { [weak self] in self?.lookAround }
            for await look in changes {
                guard let look else { return }
                self?.moved(look)
            }
        }
    }

    private var lookAround: Look {
        let answered = decided.map { answers($0) > answersBefore } ?? false
        let online = passing.map { model.connection($0.computer)?.state == .online } ?? false
        return Look(waiting: model.needsYou(), path: navigation.path, place: navigation.workspaceKey, answered: answered, free: online && navigation.holds.isEmpty)
    }

    private func answers(_ item: NeedsYouItem) -> Int {
        model.connection(item.computer)?.answerCounts[item.key] ?? 0
    }

    private func moved(_ look: Look) {
        if let place = passing {
            let flow = look.path.last { Self.isFlow($0.destination) && ($0.workspace ?? look.place) == place }
            if flow == nil {
                passing = nil
            } else if look.free, look.path.last == flow, flow?.destination.place.params["item"] == nil, !look.waiting.contains(where: { $0.place == place && $0.row?.ownPage != true }) {
                passing = nil
                return next(in: place)
            }
        }
        if look.answered, let item = decided {
            decided = nil
            tracked[item.key] = nil
            if look.path.last?.destination.isSamePage(as: item.destination) == true { return next(in: item.place) }
            if look.path == below { return next(in: item.place, closed: true) }
        }
        let shown = look.path.compactMap { entry in
            look.waiting.first { $0.destination.isSamePage(as: entry.destination) && $0.place == entry.workspace ?? look.place }
        }
        let keys = Set(shown.map(\.key))
        let waiting = Set(look.waiting.map(\.key))
        for key in tracked.keys where !keys.contains(key) && waiting.contains(key) {
            watch?.leftUnanswered(key)
        }
        tracked = Dictionary(shown.map { ($0.key, $0) }, uniquingKeysWith: { first, _ in first })
        if let last = look.path.last, let (entry, since) = top, (entry.workspace ?? look.place) == (last.workspace ?? look.place), entry.destination.isSamePage(as: last.destination) {
            top = (last, since)
        } else {
            top = look.path.last.map { ($0, .now) }
        }
        let asked = shown.last { look.path.last?.destination.isSamePage(as: $0.destination) == true && Self.movesOn(look.path, from: $0, since: top?.since) }
        if let asked {
            if decided?.key != asked.key {
                answersBefore = answers(asked)
                decided = asked
                below = if case .screen(QuestionEntry.route, _) = asked.destination { look.path.dropLast() } else { nil }
            }
        } else if let item = decided, look.path.last?.destination.isSamePage(as: item.destination) != true {
            decided = nil
        }
    }

    /// The decisions of a workspace one by one, also with a form or with requests put off. A page over them keeps them.
    private static func isFlow(_ destination: Destination) -> Bool {
        let place = destination.place
        return place.route == ScreenRoute.decide && place.params["session"] == nil && place.params["card"] == nil
    }

    private static func movesOn(_ path: [StackEntry], from item: NeedsYouItem, since: Date?) -> Bool {
        guard let top = path.last else { return false }
        guard let since, item.at <= since else { return false }
        return top.origin?.kind == .notification || path.dropLast().last?.destination == .inbox
    }

    /// `closed`: the computer closed the answered page, so the next one goes over the page from before.
    private func next(in place: WorkspaceKey, closed: Bool = false) {
        let left = model.needsYou().filter { $0.place == place }
        let flows = left.contains { $0.row?.ownPage != true } && navigation.canDecide(model, in: place)
        if let to = flows ? .decide : left.first(where: { $0.row?.ownPage == true })?.destination {
            if closed { navigation.push(to, in: place) } else { navigation.replaceTop(to, in: place) }
            if flows { passing = place }
        } else if !closed {
            navigation.pop()
        }
    }
}

struct TouchWatch: UIViewRepresentable {
    let launch: DecisionLaunch?

    func makeUIView(context: Context) -> Probe {
        let probe = Probe()
        probe.isUserInteractionEnabled = false
        probe.launch = launch
        return probe
    }

    func updateUIView(_ probe: Probe, context: Context) {}

    final class Probe: UIView {
        weak var launch: DecisionLaunch?
        private lazy var touch = AnyTouch { [weak self] in self?.launch?.touched() }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            touch.view?.removeGestureRecognizer(touch)
            launch?.window = window
            window?.addGestureRecognizer(touch)
        }
    }

    final class AnyTouch: UIGestureRecognizer {
        private let began: () -> Void

        init(_ began: @escaping () -> Void) {
            self.began = began
            super.init(target: nil, action: nil)
            cancelsTouchesInView = false
            delaysTouchesEnded = false
        }

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIKit.UIEvent) {
            began()
            state = .failed
        }
    }
}

struct ScreenHold: ViewModifier {
    let active: Bool
    @State private var id = UUID()
    @Environment(AppNavigation.self) private var navigation: AppNavigation?

    func body(content: Content) -> some View {
        content
            .onChange(of: active, initial: true) { _, active in navigation?.hold(id, active) }
            .onAppear { navigation?.hold(id, active) }
            .onDisappear { navigation?.hold(id, false) }
    }
}

extension View {
    func holdsScreen(when active: Bool) -> some View {
        modifier(ScreenHold(active: active))
    }
}

extension CompanionModel {
    func read(_ item: NeedsYouItem) {
        for note in inbox.items where note.computerID == item.computer && note.session == item.session.id && inbox.isUnread(note) { inbox.markRead(note) }
    }
}

@MainActor
private final class EntryLoad: LaunchLoad {
    let screens: WorkspaceScreens
    let page: ScreenModel
    var ready: Bool { page.status == .live && page.tree != nil }
    init(_ screens: WorkspaceScreens, _ ref: ScreenRef) {
        self.screens = screens
        page = screens.client.open(ref)
    }
    func cancel() { screens.client.close(page.ref) }
    func handOver() { Task { await Task.yield(); cancel() } }
}
