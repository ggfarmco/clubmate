import AppKit
import os
import SwiftUI

import ClubmateKit

@MainActor
@Observable
final class TranscriptRowShared {
    var environment = EnvironmentValues()
    var asideQuote: AsideQuote?
    var personQuote: SDUINode?
    var offerFromPrompt: String?
    var away: String?
    @ObservationIgnored var reveal: TranscriptReveal?
    @ObservationIgnored var pick: @MainActor (String) -> Void = { _ in }
    @ObservationIgnored var follows: @MainActor (SDUINode?) -> Bool = { _ in true }
    @ObservationIgnored var readingRow: (String?) -> Void = { _ in }
    @ObservationIgnored var edge: @MainActor (Bool) -> Void = { _ in }
    @ObservationIgnored weak var list: TranscriptListView?
}

@MainActor
enum TranscriptCounters {
    static var built = 0
    static var bodies = 0
    static var corrected = 0
    static var costs: [String: (count: Int, seconds: Double)] = [:]

    static var profile: String {
        costs.sorted { $0.key < $1.key }.map { "\($0.key)=\($0.value.count)x\(String(format: "%.2f", $0.value.seconds * 1000 / Double($0.value.count)))" }.joined(separator: " ")
    }
}

enum TranscriptMetrics {
    static func spacing(_ theme: Theme) -> CGFloat {
        theme.gutter + theme.spacing.s
    }

    static func kind(_ item: TranscriptItem) -> String {
        switch item {
        case .node(let child):
            child.node.type == "message" ? "message." + (child.node.string("role") ?? "") : child.node.type
        case .action, .member: "action"
        case .actions: "actions"
        }
    }

    static func insets(_ item: TranscriptItem, _ theme: Theme) -> EdgeInsets {
        let half = spacing(theme) / 2
        let line = theme.spacing.xs / 2
        switch item {
        case .node(let child) where child.node.flushRow:
            let node = child.node
            let blocks = node.type == "shots" || node.children.contains { $0.bool("labelled") == true && $0.children.last?.type == "stack" }
            return EdgeInsets(top: blocks ? theme.spacing.xl : node.type == "stack" ? theme.spacing.l : theme.spacing.m, leading: 0, bottom: node.type == "stack" ? theme.spacing.l : theme.spacing.m, trailing: 0)
        case .actions(_, _, true): return EdgeInsets(top: half, leading: 0, bottom: theme.spacing.s - line, trailing: 0)
        case .member(_, _, let last): return EdgeInsets(top: line, leading: theme.indent, bottom: last ? half : line, trailing: 0)
        case .node(let child) where child.node.type == QuietChat.working: return EdgeInsets(top: half + theme.spacing.s, leading: 0, bottom: half, trailing: 0)
        case .node(let child): return EdgeInsets(top: half + step(child.node, theme), leading: 0, bottom: half, trailing: 0)
        default: return EdgeInsets(top: half, leading: 0, bottom: half, trailing: 0)
        }
    }

    /// Two messages of the agent in a row stand one line of text apart.
    static func step(_ node: SDUINode, _ theme: Theme) -> CGFloat {
        node.bool(QuietChat.step) == true ? max(0, (theme.uiSize * 1.4).rounded() - spacing(theme)) : 0
    }

    @MainActor static func plain(_ item: TranscriptItem) -> Bool {
        switch item {
        case .action(let child), .member(let child, _, _):
            return !ToolExpansion.shared.state.isExpanded(card: child.id)
        case .actions:
            return true
        case .node(let child):
            guard child.node.type == "message", child.node.messageRole == .thought else { return true }
            return !MessageExpansion.shared.thought(child.id, open: child.node.bool("open") == true)
        }
    }
}

struct TranscriptRowRoot: View {
    let item: TranscriptItem
    let shared: TranscriptRowShared

    var body: some View {
        let theme = shared.environment.theme
        let insets = TranscriptMetrics.insets(item, theme)
        ChatSheet(theme) {
            TranscriptItemView(item: item).equatable()
                .overlay(alignment: .leading) {
                    if TranscriptBar.shared.block == item.id { BlockBar(id: item.id) }
                }
                .simultaneousGesture(TapGesture().onEnded { shared.pick(item.id) })
                .padding(.leading, insets.leading)
                .background {
                    if TranscriptJump.shared.lit == item.id {
                        RoundedRectangle(cornerRadius: theme.radius.m)
                            .fill(theme.selected)
                            .padding(.horizontal, -theme.spacing.m)
                            .padding(.vertical, -theme.spacing.s)
                            .testNode("transcript.jumped", role: "bar", label: item.id)
                    }
                }
                .overlay(alignment: .leading) {
                    if case let .member(_, group, _) = item, TranscriptBar.shared.block == group { BlockBar(id: group) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
        }
            .padding(.top, insets.top)
            .padding(.bottom, insets.bottom)
            .frame(maxWidth: .infinity, alignment: .leading)
            .fixedSize(horizontal: false, vertical: true)
            .onGeometryChange(for: CGSize.self) { $0.size } action: { [shared, id = item.id] size in
                shared.list?.resized(id, to: size)
            }
            .environment(\.inTranscript, true)
            .environment(\.transcriptReveal, shared.reveal)
            .environment(\.asideQuote, shared.asideQuote)
            .environment(\.personQuote, shared.personQuote)
            .environment(\.offerFromPrompt, shared.offerFromPrompt)
            .modifier(TranscriptRowPane(outer: shared.environment))
            .modifier(TranscriptRowChrome(outer: shared.environment))
    }
}

private struct TranscriptRowPane: ViewModifier {
    let outer: EnvironmentValues

    func body(content: Content) -> some View {
        content
            .environment(\.theme, outer.theme)
            .environment(\.font, outer.font)
            .environment(\.openURL, outer.openURL)
            .environment(\.sduiDispatch, outer.sduiDispatch)
            .environment(\.chatScreen, outer.chatScreen)
            .environment(\.sduiGutter, outer.sduiGutter)
            .environment(\.sduiParent, outer.sduiParent)
            .environment(\.sduiClientAction, outer.sduiClientAction)
            .environment(\.sduiMenuClientAction, outer.sduiMenuClientAction)
            .environment(\.sduiPopover, outer.sduiPopover)
            .environment(\.composerDrafts, outer.composerDrafts)
            .environment(\.composerFocusSlot, outer.composerFocusSlot)
    }
}

private struct TranscriptRowChrome: ViewModifier {
    let outer: EnvironmentValues

    func body(content: Content) -> some View {
        content
            .environment(\.focusRouter, outer.focusRouter)
            .environment(\.paneFocus, outer.paneFocus)
            .environment(\.paneFocusOwner, outer.paneFocusOwner)
            .environment(\.agentsFocus, outer.agentsFocus)
            .environment(\.treeHold, outer.treeHold)
            .environment(\.railKeys, outer.railKeys)
            .environment(\.filePicker, outer.filePicker)
            .environment(\.surfaceDeck, outer.surfaceDeck)
            .environment(\.voice, outer.voice)
            .environment(\.chatColumnShown, outer.chatColumnShown)
            .environment(\.barNote, outer.barNote)
    }
}

final class TranscriptCell: NSView {
    private var controller: NSHostingController<TranscriptRowRoot>?

    init(identifier: NSUserInterfaceItemIdentifier) {
        super.init(frame: .zero)
        self.identifier = identifier
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) is not used")
    }

    func set(_ item: TranscriptItem, shared: TranscriptRowShared) {
        let root = TranscriptRowRoot(item: item, shared: shared)
        if let controller {
            controller.rootView = root
            return
        }
        let controller = NSHostingController(rootView: root)
        controller.sizingOptions = []
        controller.safeAreaRegions = []
        controller.view.frame = bounds
        controller.view.autoresizingMask = [.width, .height]
        addSubview(controller.view)
        self.controller = controller
    }

    func fit(_ width: CGFloat) -> CGFloat {
        guard let controller else { return 0 }
        return ceil(controller.sizeThatFits(in: CGSize(width: width, height: 100_000)).height)
    }
}

final class TranscriptTable: NSTableView {
    weak var owner: TranscriptListView?

    override var acceptsFirstResponder: Bool { false }

    override func validateProposedFirstResponder(_ responder: NSResponder, for event: NSEvent?) -> Bool {
        true
    }

    override func layout() {
        super.layout()
        owner?.flush()
    }

    override func prepareContent(in rect: NSRect) {
        super.prepareContent(in: visibleRect)
    }
}

@MainActor
final class TranscriptListView: NSView, NSTableViewDataSource, NSTableViewDelegate {
    enum Place {
        case top
        case center
        case nearest
    }

    private struct Target {
        let id: String
        let place: Place
        var offset: CGFloat = 0
    }

    private struct Anchor {
        let id: String
        let top: CGFloat
    }

    private enum WheelGesture {
        case row
        case list
        case undecided(NSScrollView, [NSEvent])

        var waits: Bool {
            if case .undecided = self { true } else { false }
        }
    }

    private let scroll = NSScrollView()
    private let table = TranscriptTable()
    private var store: TranscriptLayout?
    private var shared: TranscriptRowShared?
    private var rows: [TranscriptRow] = []
    private var kept = 0
    private var echoHeights: [String: CGFloat] = [:]
    private var width: CGFloat = 0
    private var pad: CGFloat = 0
    private var slack: CGFloat = 24
    private var center = false
    private var top = false
    private var pinned = true {
        didSet { if pinned { arrive() } }
    }
    private var moving = false
    private var flushing = false
    private var stale: [String: Bool] = [:]
    private var told: [String: CGFloat] = [:]
    private var target: Target?
    private var probe: TestProbeNSView?
    private var wheel: Any?
    private var gesture = WheelGesture.row

    private static let column = NSUserInterfaceItemIdentifier("row")

    override init(frame: NSRect) {
        super.init(frame: frame)
        let column = NSTableColumn(identifier: Self.column)
        column.resizingMask = .autoresizingMask
        table.addTableColumn(column)
        table.headerView = nil
        table.style = .plain
        table.backgroundColor = .clear
        table.intercellSpacing = .zero
        table.selectionHighlightStyle = .none
        table.gridStyleMask = []
        table.allowsColumnResizing = false
        table.columnAutoresizingStyle = .firstColumnOnlyAutoresizingStyle
        table.usesAutomaticRowHeights = false
        table.rowSizeStyle = .custom
        table.focusRingType = .none
        table.dataSource = self
        table.delegate = self
        table.owner = self
        scroll.documentView = table
        scroll.drawsBackground = false
        scroll.contentView.drawsBackground = false
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = false
        scroll.automaticallyAdjustsContentInsets = false
        scroll.autoresizingMask = [.width, .height]
        scroll.frame = bounds
        scroll.contentView.postsBoundsChangedNotifications = true
        addSubview(scroll)
        let center = NotificationCenter.default
        center.addObserver(self, selector: #selector(moved), name: NSView.boundsDidChangeNotification, object: scroll.contentView)
        center.addObserver(self, selector: #selector(dragged), name: NSScrollView.didLiveScrollNotification, object: scroll)
        center.addObserver(self, selector: #selector(dragged), name: NSScrollView.didEndLiveScrollNotification, object: scroll)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) is not used")
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard window != nil, wheel == nil else { return }
        wheel = LocalEvents.monitor(.scrollWheel) { [weak self] event in self?.carry(event) == true }
    }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        super.viewWillMove(toWindow: newWindow)
        guard newWindow == nil, let wheel else { return }
        NSEvent.removeMonitor(wheel)
        self.wheel = nil
        gesture = .row
    }

    private func carry(_ event: NSEvent) -> Bool {
        guard let window, event.window === window else { return false }
        let phased = !event.phase.isEmpty || !event.momentumPhase.isEmpty
        let sideways = abs(event.scrollingDeltaX) > abs(event.scrollingDeltaY)
        if !phased {
            gesture = .row
            guard !sideways, sidewaysScroll(at: event.locationInWindow, in: window) != nil else { return false }
            scroll.scrollWheel(with: event)
            return true
        }
        if event.phase.contains(.mayBegin) || (event.phase.contains(.began) && !gesture.waits) {
            gesture = sidewaysScroll(at: event.locationInWindow, in: window).map { .undecided($0, []) } ?? .row
        }
        switch gesture {
        case .row:
            return false
        case .list:
            scroll.scrollWheel(with: event)
            return true
        case .undecided(let inner, let held):
            if !event.phase.isDisjoint(with: [.ended, .cancelled]) {
                gesture = .row
                return true
            }
            guard event.scrollingDeltaX != 0 || event.scrollingDeltaY != 0 else {
                gesture = .undecided(inner, held + [event])
                return true
            }
            gesture = sideways ? .row : .list
            for event in held { (sideways ? inner : scroll).scrollWheel(with: event) }
            guard !sideways else { return false }
            scroll.scrollWheel(with: event)
            return true
        }
    }

    private func sidewaysScroll(at point: NSPoint, in window: NSWindow) -> NSScrollView? {
        guard bounds.contains(convert(point, from: nil)), let content = window.contentView else { return nil }
        var view = content.hitTest(content.superview?.convert(point, from: nil) ?? point)
        var found: NSScrollView?
        while let current = view, current !== scroll {
            if let inner = current as? NSScrollView {
                guard (inner.documentView?.frame.height ?? 0) <= inner.bounds.height + 1 else { return nil }
                found = found ?? inner
            }
            view = current.superview
        }
        return view == nil ? nil : found
    }

    var liveRows: Int {
        var count = 0
        table.enumerateAvailableRowViews { _, _ in count += 1 }
        return count
    }

    var rowCount: Int { rows.count }
    var following: Bool { pinned }
    var rowWidth: CGFloat { width }

    func shows(_ store: TranscriptLayout) -> Bool {
        self.store === store
    }

    func show(_ store: TranscriptLayout, shared: TranscriptRowShared, echoes: [TranscriptItem], theme: Theme, center: Bool, top: Bool) {
        self.center = center
        self.top = top
        slack = theme.rowHeight
        shared.list = self
        let pad = TranscriptMetrics.spacing(theme) / 2
        let echoRows = echoes.map { TranscriptRow(id: $0.id, item: $0, rev: 0, prepared: TranscriptPrepared(guess: theme.rowHeight * 2), width: 0) }
        guard store === self.store, shared === self.shared else {
            clear()
            self.store = store
            self.shared = shared
            self.pad = pad
            watch(store.id)
            store.watch(self) { [weak self] in self?.apply($0) }
            rows = store.rows + echoRows
            kept = store.rows.count
            if width > 0 { store.resize(width) }
            let saved = store.position
            quietly { table.reloadData() }
            if let position = saved, !position.pinned, let row = position.row {
                pinned = false
                target = Target(id: row, place: .top, offset: position.offset)
            } else {
                pinned = !top
            }
            hold(nil)
            return
        }
        if pad != self.pad {
            self.pad = pad
            hold(anchor())
        }
        guard echoRows.map(\.id) != rows[kept...].map(\.id) else { return }
        let grew = echoRows.count > rows.count - kept
        let anchor = anchor()
        quietly {
            table.beginUpdates()
            table.removeRows(at: IndexSet(integersIn: kept..<rows.count), withAnimation: [])
            rows = Array(rows[..<kept]) + echoRows
            table.insertRows(at: IndexSet(integersIn: kept..<rows.count), withAnimation: [])
            table.endUpdates()
        }
        echoHeights = echoHeights.filter { id, _ in echoRows.contains { $0.id == id } }
        if grew {
            pinned = true
            target = nil
        }
        hold(anchor)
    }

    private func watch(_ id: String) {
        guard TestMode.current else { return }
        let probe = probe ?? TestHarness.shared.probe(id, role: "transcript", label: "", filling: self)
        probe.nodeID = id + ".rows"
        probe.live = { [weak self] in
            guard let self else { return "" }
            return "rows \(self.rows.count) live \(self.liveRows) built \(TranscriptCounters.built) bodies \(TranscriptCounters.bodies) corrected \(TranscriptCounters.corrected) pinned \(self.pinned) cost \(TranscriptCounters.profile)"
        }
        self.probe = probe
    }

    func clear() {
        store?.unwatch(self)
        if shared?.list === self { shared?.list = nil }
        store = nil
        shared = nil
        rows = []
        kept = 0
        stale = [:]
        told = [:]
        echoHeights = [:]
        target = nil
        pinned = true
        table.reloadData()
    }

    @discardableResult
    func reveal(_ id: String, _ place: Place) -> Bool {
        guard index(of: id) != nil else { return false }
        pinned = false
        target = Target(id: id, place: place)
        hold(nil)
        save()
        table.needsLayout = true
        return true
    }

    func row(of id: String) -> String? {
        index(of: id).map { rows[$0].id }
    }

    private func arrive() {
        guard let shared, let store, shared.away == store.id else { return }
        DispatchQueue.main.async { [weak self] in
            if self?.pinned == true, self?.shared === shared, shared.away == store.id { shared.away = nil }
        }
    }

    func bottom() {
        pinned = true
        target = nil
        store?.position = TranscriptPosition(pinned: true)
        shared?.readingRow(nil)
        shared?.edge(false)
        hold(nil)
    }

    func page(_ delta: Int) {
        target = nil
        move(to: scroll.contentView.bounds.minY + CGFloat(delta) * viewport * 0.9)
        pinned = follows
        save()
        requestRows()
    }

    func resized(_ id: String, to size: CGSize) {
        guard width > 0, abs(size.width - width) < 0.5, let index = rows.firstIndex(where: { $0.id == id }) else { return }
        record(rows[index], at: index, height: ceil(size.height))
    }

    func flush() {
        guard !flushing else { return }
        guard !stale.isEmpty else {
            // The first table layout may finish before the screen rows arrive.
            guard let target, viewport > 0, width > 0, index(of: target.id) != nil else { return }
            self.target = nil
            pinned = follows
            save()
            return
        }
        flushing = true
        defer { flushing = false }
        let anchor = anchor()
        let indexes = IndexSet(rows.indices.filter { stale[rows[$0].id] != nil })
        stale = [:]
        TranscriptCounters.corrected += indexes.count
        quietly { table.noteHeightOfRows(withIndexesChanged: indexes) }
        hold(anchor)
    }

    override func layout() {
        super.layout()
        let now = scroll.contentSize.width
        guard now > 0, now != width else { return hold(nil) }
        let anchor = anchor()
        width = now
        store?.resize(now)
        quietly { table.noteHeightOfRows(withIndexesChanged: IndexSet(integersIn: 0..<rows.count)) }
        table.enumerateAvailableRowViews { view, index in
            guard rows.indices.contains(index), let cell = view.view(atColumn: 0) as? TranscriptCell else { return }
            record(rows[index], at: index, height: cell.fit(now))
        }
        hold(anchor)
    }

    func numberOfRows(in tableView: NSTableView) -> Int {
        rows.count
    }

    func tableView(_ tableView: NSTableView, heightOfRow row: Int) -> CGFloat {
        guard rows.indices.contains(row) else { return 1 }
        let value = height(rows[row], at: row).value
        told[rows[row].id] = value
        return max(1, value)
    }

    func tableView(_ tableView: NSTableView, shouldSelectRow row: Int) -> Bool {
        false
    }

    func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row index: Int) -> NSView? {
        guard rows.indices.contains(index), let shared else { return nil }
        let state = TranscriptSignposts.signposter.beginInterval("row.configure")
        defer { TranscriptSignposts.signposter.endInterval("row.configure", state) }
        let row = rows[index]
        let kind = TranscriptMetrics.kind(row.item)
        let identifier = NSUserInterfaceItemIdentifier(kind)
        let began = TestMode.current ? ProcessInfo.processInfo.systemUptime : 0
        let cell = tableView.makeView(withIdentifier: identifier, owner: nil) as? TranscriptCell ?? TranscriptCell(identifier: identifier)
        cell.set(row.item, shared: shared)
        TranscriptCounters.built += 1
        if width > 0 { record(row, at: index, height: cell.fit(width)) }
        if TestMode.current {
            let cost = TranscriptCounters.costs[kind] ?? (0, 0)
            TranscriptCounters.costs[kind] = (cost.count + 1, cost.seconds + ProcessInfo.processInfo.systemUptime - began)
        }
        return cell
    }

    private func apply(_ changes: TranscriptChanges) {
        guard let store, let shared else { return }
        if !shared.follows(store.previous) { pinned = false }
        let anchor = anchor(in: changes.removed.isEmpty ? nil : Set(store.rows.map(\.id)))
        let echoes = rows[kept...]
        let before = rows.count
        rows = store.rows + echoes
        kept = store.rows.count
        guard before - changes.removed.count + changes.inserted.count == rows.count else {
            stale = [:]
            table.reloadData()
            return hold(anchor)
        }
        quietly {
            table.beginUpdates()
            if !changes.removed.isEmpty { table.removeRows(at: IndexSet(changes.removed), withAnimation: []) }
            if !changes.inserted.isEmpty { table.insertRows(at: IndexSet(changes.inserted), withAnimation: []) }
            table.endUpdates()
            var heights = IndexSet(changes.updated)
            for index in changes.updated where rows.indices.contains(index) {
                guard let cell = table.view(atColumn: 0, row: index, makeIfNecessary: false) as? TranscriptCell else { continue }
                cell.set(rows[index].item, shared: shared)
                if width > 0 { record(rows[index], at: index, height: cell.fit(width)) }
            }
            if changes.resized { heights = IndexSet(integersIn: 0..<rows.count) }
            if !heights.isEmpty { table.noteHeightOfRows(withIndexesChanged: heights) }
            for index in heights where rows.indices.contains(index) {
                stale[rows[index].id] = nil
            }
        }
        hold(anchor)
    }

    private func height(_ row: TranscriptRow, at index: Int) -> TranscriptHeight {
        if index >= kept { return TranscriptHeight(value: echoHeights[row.id] ?? row.prepared.guess ?? TranscriptLayout.estimate, exact: echoHeights[row.id] != nil) }
        return store?.height(of: row, width: width) ?? TranscriptHeight(value: TranscriptLayout.estimate, exact: false)
    }

    private func record(_ row: TranscriptRow, at index: Int, height fitted: CGFloat) {
        let was = height(row, at: index)
        if index >= kept {
            echoHeights[row.id] = fitted
        } else {
            store?.measure(row, width: width, height: fitted, plain: TranscriptMetrics.plain(row.item))
        }
        guard abs((told[row.id] ?? was.value) - fitted) > 0.01 else { return }
        if stale[row.id] == nil { stale[row.id] = was.exact }
        table.needsLayout = true
    }

    /// The first row on the screen, which keeps its place. `left` are the rows after a change: the next one that is left holds the place of a row that goes, else the one before.
    private func anchor(in left: Set<String>? = nil) -> Anchor? {
        guard !pinned, target == nil, !rows.isEmpty else { return nil }
        let visible = table.visibleRect
        let range = table.rows(in: visible)
        guard range.length > 0, range.location < rows.count else { return nil }
        let last = min(NSMaxRange(range), rows.count)
        if let left, !left.contains(rows[range.location].id) {
            guard let index = rows.indices[range.location...].first(where: { left.contains(rows[$0].id) }) ?? rows.indices[..<range.location].last(where: { left.contains(rows[$0].id) }) else { return nil }
            let top = table.rect(ofRow: index).minY - visible.minY
            return Anchor(id: rows[index].id, top: top < 0 || top > viewport ? 0 : top)
        }
        let index = (range.location..<last).first { left?.contains(rows[$0].id) != false && stale[rows[$0].id] != false && (stale[rows[$0].id] == true || height(rows[$0], at: $0).exact) } ?? range.location
        return Anchor(id: rows[index].id, top: table.rect(ofRow: index).minY - visible.minY)
    }

    private func hold(_ anchor: Anchor?) {
        inset()
        if let target { return go(target) }
        if pinned { return move(to: .greatestFiniteMagnitude) }
        guard let anchor, let index = rows.firstIndex(where: { $0.id == anchor.id }) else { return }
        move(to: table.rect(ofRow: index).minY - anchor.top)
    }

    private func index(of id: String) -> Int? {
        rows.firstIndex { $0.id == id } ?? rows.firstIndex { $0.item.contains(id) }
    }

    private func go(_ target: Target) {
        guard let index = index(of: target.id) else {
            if rows.isEmpty { return }
            self.target = nil
            pinned = !top
            if pinned { move(to: .greatestFiniteMagnitude) }
            return
        }
        let rect = table.rect(ofRow: index)
        let top = scroll.contentView.bounds.minY
        switch target.place {
        case .top:
            move(to: rect.minY + target.offset)
        case .center:
            move(to: rect.midY - viewport / 2)
        case .nearest:
            if rect.minY < top || rect.height > viewport {
                move(to: rect.minY)
            } else if rect.maxY > top + viewport {
                move(to: rect.maxY - viewport)
            }
        }
    }

    private var viewport: CGFloat {
        scroll.contentView.bounds.height
    }

    private var content: CGFloat {
        rows.isEmpty ? 0 : table.rect(ofRow: rows.count - 1).maxY
    }

    private var atBottom: Bool {
        scroll.contentView.bounds.maxY >= content + scroll.contentInsets.bottom - slack
    }

    private var follows: Bool { atBottom && !top }

    /// Nothing to scroll: the rows above do not come by themselves.
    var short: Bool { width > 0 && viewport > 0 && content < viewport }

    private func inset() {
        let free = max(0, viewport - content - pad * 2)
        let above = top ? 0 : center ? free / 2 : free
        let below = free - above
        let insets = scroll.contentInsets
        guard abs(insets.top - pad - above) > 0.01 || abs(insets.bottom - pad - below) > 0.01 else { return }
        moving = true
        scroll.contentInsets = NSEdgeInsets(top: pad + above, left: 0, bottom: pad + below, right: 0)
        moving = false
    }

    private func move(to wanted: CGFloat) {
        let floor = -scroll.contentInsets.top
        let ceiling = max(floor, content + scroll.contentInsets.bottom - viewport)
        let y = min(max(wanted, floor), ceiling)
        if table.frame.height < content { table.tile() }
        guard abs(scroll.contentView.bounds.minY - y) > 0.01 else { return }
        moving = true
        scroll.contentView.scroll(to: NSPoint(x: 0, y: y))
        scroll.reflectScrolledClipView(scroll.contentView)
        moving = false
        save()
    }

    private func save() {
        guard let store, !rows.isEmpty else { return }
        if pinned {
            store.position = TranscriptPosition(pinned: true)
            shared?.readingRow(nil)
            return
        }
        let top = scroll.contentView.bounds.minY
        let index = table.row(at: NSPoint(x: 1, y: max(top, 0)))
        guard rows.indices.contains(index), index < kept else { return }
        shared?.readingRow(rows[index].id)
        store.position = TranscriptPosition(row: rows[index].id, offset: top - table.rect(ofRow: index).minY, pinned: false)
    }

    @objc private func moved() {
        guard !moving, !flushing, target == nil else { return }
        save()
    }

    @objc private func dragged() {
        guard !moving else { return }
        target = nil
        pinned = follows
        save()
        requestRows()
    }

    private func requestRows() {
        let visible = scroll.contentView.bounds
        if visible.minY < viewport / 2 { shared?.edge(true) }
        else if content - visible.maxY < viewport / 2 { shared?.edge(false) }
    }

    private func quietly(_ change: () -> Void) {
        NSAnimationContext.runAnimationGroup { context in
            context.duration = 0
            context.allowsImplicitAnimation = false
            change()
        }
    }
}

@MainActor
final class TranscriptHost {
    private(set) lazy var list = TranscriptListView(frame: .zero)
    private(set) var made = false

    func place(in container: NSView) {
        made = true
        guard list.superview !== container else { return }
        list.frame = container.bounds
        list.autoresizingMask = [.width, .height]
        container.addSubview(list)
    }

    func leave(_ container: NSView) {
        guard made, list.superview === container else { return }
        list.clear()
        list.removeFromSuperview()
    }
}

extension EnvironmentValues {
    @Entry var transcriptHost: TranscriptHost?
}

struct TranscriptList: NSViewRepresentable, Equatable {
    let host: TranscriptHost
    let store: TranscriptLayout
    let shared: TranscriptRowShared
    let echoes: [TranscriptItem]
    let center: Bool
    let top: Bool

    nonisolated static func == (lhs: TranscriptList, rhs: TranscriptList) -> Bool {
        lhs.host === rhs.host && lhs.store === rhs.store && lhs.shared === rhs.shared && lhs.echoes == rhs.echoes && lhs.center == rhs.center && lhs.top == rhs.top
    }

    final class Coordinator {
        var host: TranscriptHost?
    }

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    func makeNSView(context: Context) -> NSView {
        NSView()
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: NSView, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 0, height: proposal.height ?? 0)
    }

    func updateNSView(_ view: NSView, context: Context) {
        context.coordinator.host = host
        shared.environment = context.environment
        host.place(in: view)
        host.list.show(store, shared: shared, echoes: echoes, theme: context.environment.theme, center: center, top: top)
    }

    static func dismantleNSView(_ view: NSView, coordinator: Coordinator) {
        coordinator.host?.leave(view)
    }
}

struct TranscriptRowPreparer: TranscriptPreparing {
    let theme: Theme
    let key: String

    init(theme: Theme) {
        self.theme = theme
        key = [theme.fontFamily ?? "", theme.interfaceFamily, theme.fallbackFamily, "\(theme.uiSize)", "\(theme.typeStep)", theme.foregroundHex, theme.backgroundHex].joined(separator: "\u{1}")
    }

    func prepare(_ item: TranscriptItem, width: CGFloat) -> TranscriptPrepared {
        let line = theme.uiSize * 1.4
        let pad = TranscriptMetrics.spacing(theme)
        switch item {
        case .action(let child):
            return TranscriptPrepared(shape: "action." + child.node.toolStatus.rawValue + (child.node.toolStatusWord ?? ""), guess: line + pad)
        case .member(let child, _, let last):
            let insets = TranscriptMetrics.insets(item, theme)
            return TranscriptPrepared(shape: "member." + child.node.toolStatus.rawValue + (child.node.toolStatusWord ?? "") + (last ? ".last" : ""), guess: line + insets.top + insets.bottom)
        case .actions(_, _, let open):
            let insets = TranscriptMetrics.insets(item, theme)
            return TranscriptPrepared(shape: open ? "actions.open" : "actions", guess: line + insets.top + insets.bottom)
        case .node(let child):
            let node = child.node
            guard node.type == "message" else {
                if node.type == QuietChat.working { return TranscriptPrepared(shape: QuietChat.working, guess: line + pad + theme.spacing.s) }
                return TranscriptPrepared(shape: node.type == "button" ? "button" : nil, guess: node.type == "text" || node.type == "button" ? line + pad : line * 6)
            }
            if node.messageRole == .thought, node.bool("open") != true { return TranscriptPrepared(shape: "thought", guess: line + pad) }
            let text = node.string("text") ?? ""
            let sections = ProseStore.sections(text)
            if node.messageRole == .agent, let height = answer(node, sections, width: ChatSheet.width(pane: width, theme: theme)) { return TranscriptPrepared(height: height + pad + TranscriptMetrics.step(node, theme)) }
            let columns = max(20, min(ChatSheet.width(pane: width, theme: theme), theme.readingColumn) / (theme.uiSize * 0.55))
            let lines = text.split(separator: "\n", omittingEmptySubsequences: false).reduce(0) { $0 + 1 + CGFloat($1.count) / columns }
            return TranscriptPrepared(guess: min(lines, 400) * line + pad)
        }
    }

    private func answer(_ node: SDUINode, _ sections: [MarkdownSection], width: CGFloat) -> CGFloat? {
        guard width > 0, !sections.isEmpty, node.handoffTo == nil, node.docCards.isEmpty, node.images.isEmpty else { return nil }
        let links = ProseLinks(docs: node.docLinks, images: node.imageLinks, tasks: node.taskLinks, cards: node.cardLinks, code: node.codeLinks)
        var height = theme.spacing.l * CGFloat(sections.count - 1)
        for section in sections {
            guard case .prose(let blocks) = section, !blocks.contains(where: \.isTable) else { return nil }
            height += ProseStore.measure(ProseStore.content(blocks, muted: false, reading: .column, links: links, theme: theme), width: width).height
        }
        return height
    }
}

private extension MarkdownBlock {
    var isTable: Bool {
        if case .table = self { return true }
        return false
    }
}
