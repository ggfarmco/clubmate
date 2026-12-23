import Foundation

@MainActor
public protocol LaunchLoad: AnyObject {
    var ready: Bool { get }
    func cancel()
    func handOver()
}

@MainActor
public protocol LaunchStage: AnyObject {
    func waiting(since start: ContinuousClock.Instant?) -> [NeedsYouItem]?
    var stays: String? { get }
    var front: String? { get }
    var beside: Bool { get }
    func refresh()
    func load(_ item: NeedsYouItem) -> (any LaunchLoad)?
    func open(_ item: NeedsYouItem)
    func openInbox()
    func note(_ line: String, for item: NeedsYouItem?)
}

@MainActor
public final class LaunchWatch {
    private struct Run {
        let start: ContinuousClock.Instant
        let away: Duration?
        var listed: Duration?
        var load: (item: NeedsYouItem, page: any LaunchLoad)?
        var timer: Task<Void, Never>?
    }

    public private(set) var shown: ShownOnce
    private weak var stage: (any LaunchStage)?
    private let defaults: UserDefaults?
    private var run: Run?
    private var leftAt: ContinuousClock.Instant?
    private var started = false
    private var linked: String?

    public init(stage: any LaunchStage, defaults: UserDefaults? = nil) {
        self.stage = stage
        self.defaults = defaults
        shown = defaults.map(ShownOnce.restore) ?? ShownOnce()
    }

    public var runs: Bool { run != nil }

    public func left() {
        stop("the app went away")
        leftAt = ContinuousClock.now
        linked = nil
    }

    public func opened(_ why: String) {
        if run != nil {
            stop(why)
        } else if !started || leftAt != nil {
            linked = why
        }
    }

    public func entered() {
        guard run == nil else { return }
        let start = ContinuousClock.now
        let away: Duration? = started ? leftAt.map { start - $0 } : nil
        guard !started || leftAt != nil else { return }
        started = true
        leftAt = nil
        defer { linked = nil }
        guard linked == nil else { return }
        if let away, away < LaunchRule.away { return }
        run = Run(start: start, away: away)
        run?.timer = Task { [weak self] in
            guard (try? await Task.sleep(for: LaunchRule.deadline)) != nil, !Task.isCancelled else { return }
            self?.expire()
        }
        if away != nil { stage?.refresh() }
        update()
    }

    public func stop(_ why: String) {
        guard run != nil else { return }
        finish(.stay(why), item: nil)
    }

    public func leftUnanswered(_ key: String) {
        shown.add(key)
        if let defaults { shown.save(to: defaults) }
    }

    public func update() {
        guard let run, let stage else { return }
        let (state, items) = state(run)
        guard state.listed != nil else {
            if let why = state.stays { stop(why) }
            return
        }
        switch LaunchRule.decide(state) {
        case .stay(let why) where items.isEmpty && state.stays == nil:
            if state.listed.map({ $0 > LaunchRule.deadline }) == true { return finish(.stay(why), item: nil) }
            drop()
        case .stay(let why):
            finish(.stay(why), item: items.first)
        case .inbox:
            finish(.inbox, item: items.first)
        case .item:
            guard let item = items.first else { return }
            if run.load?.item.key != item.key {
                drop()
                guard let page = stage.load(item) else { return finish(.inbox, item: item) }
                self.run?.load = (item, page)
            }
            if self.run?.load?.page.ready == true { finish(.item(item.id), item: item) }
        }
    }

    private func expire() {
        guard let run else { return }
        let (state, items) = state(run)
        switch LaunchRule.decide(state) {
        case .stay(let why): finish(.stay(why), item: nil)
        case .item where run.load?.page.ready == true: finish(.item(items[0].id), item: items[0])
        case .inbox, .item: finish(.inbox, item: items.first)
        }
    }

    private func state(_ run: Run) -> (LaunchState, [NeedsYouItem]) {
        let list = stage?.waiting(since: run.away == nil ? nil : run.start)
        if list != nil, run.listed == nil { self.run?.listed = ContinuousClock.now - run.start }
        let listed = self.run?.listed
        let items = list ?? []
        let things = items.map { LaunchState.Thing(id: $0.id, key: $0.key, opens: $0.session.settings == nil) }
        return (LaunchState(away: run.away, stays: stage?.stays, listed: listed, waiting: things, shown: Set(shown.keys), last: stage?.front, beside: stage?.beside == true), items)
    }

    private func drop() {
        run?.load?.page.cancel()
        run?.load = nil
    }

    private func finish(_ opening: Opening, item: NeedsYouItem?) {
        guard let run, let stage else { return }
        self.run = nil
        run.timer?.cancel()
        let took = ContinuousClock.now - run.start
        switch opening {
        case .item:
            if let load = run.load {
                stage.open(load.item)
                load.page.handOver()
            }
        case .inbox:
            run.load?.page.cancel()
            stage.openInbox()
        case .stay:
            run.load?.page.cancel()
        }
        let words = switch opening {
        case .item: "item page=\(Self.milliseconds(took))"
        case .inbox: "inbox"
        case .stay(let why): "nothing why=\(why)"
        }
        stage.note("launch list=\(run.listed.map { String(Self.milliseconds($0)) } ?? "-") opened=\(words)", for: item)
    }

    private static func milliseconds(_ duration: Duration) -> Int {
        Int(duration.components.seconds * 1000 + duration.components.attoseconds / 1_000_000_000_000_000)
    }
}
