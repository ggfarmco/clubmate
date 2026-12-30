import AppKit
import Observation
import SwiftUI

import ClubmateKit

struct SettingsFocus: Equatable {
    var row: String
    var control: String?
}

@MainActor
final class SettingsControlBox {
    var run: (() -> Void)?
    var adjust: ((Int) -> Void)?
}

struct SettingsControlRef: Equatable {
    let row: String
    let name: String
    let safe: Bool
    let box: SettingsControlBox

    static func == (lhs: SettingsControlRef, rhs: SettingsControlRef) -> Bool {
        lhs.row == rhs.row && lhs.name == rhs.name && lhs.safe == rhs.safe && lhs.box === rhs.box
    }
}

struct SettingsPageRows: Equatable {
    var rows: [String] = []
    var controls: [SettingsControlRef] = []
}

struct SettingsPageRowsKey: PreferenceKey {
    static let defaultValue = SettingsPageRows()

    static func reduce(value: inout SettingsPageRows, nextValue: () -> SettingsPageRows) {
        let next = nextValue()
        value.rows += next.rows
        value.controls += next.controls
    }
}

enum WorkspaceSettingsLevel: Equatable {
    case overview
    case folders
    case people
    case list(WorkspacePage)
    case object(WorkspacePage)

    init(_ place: WorkspaceSettingsPlace) {
        self = switch (place.page, place.row) {
        case (nil, WorkspaceSettingsPlace.folders): .folders
        case (nil, WorkspaceSettingsPlace.people): .people
        case (nil, _): .overview
        case (.processes, _): .object(.processes)
        case (let page?, nil): .list(page)
        case (let page?, _): .object(page)
        }
    }

    var page: WorkspacePage? {
        switch self {
        case .overview, .folders, .people: nil
        case .list(let page), .object(let page): page
        }
    }

    var slot: String? {
        switch self {
        case .overview, .folders: nil
        case .people: ScreenSlot.people
        case .list(let page): "\(page.section).sidebar"
        case .object(let page): "\(page.section).main"
        }
    }

    var back: WorkspaceSettingsLevel? {
        switch self {
        case .overview: nil
        case .folders, .people, .list, .object(.processes): .overview
        case .object(let page): .list(page)
        }
    }
}

@MainActor
@Observable
final class SettingsNavigator {
    private(set) var page: SettingsPage
    private(set) var focus: SettingsFocus? {
        didSet { offerReturn() }
    }
    private(set) var returnRuns = false
    private(set) var landing: String?
    private(set) var reveal: String?
    private(set) var open: Set<String> = []
    private(set) var cursor = 0
    private(set) var finds = 0
    private(set) var arrivals = 0
    private(set) var shortcutsQuery: String?
    private(set) var workspace: String?
    private(set) var level = WorkspaceSettingsLevel.overview
    private(set) var row: String?
    private(set) var wanted: String?
    var sidebarHidden = TestMode.defaults.bool(forKey: SettingsNavigator.sidebarKey) {
        didSet { TestMode.defaults.set(sidebarHidden, forKey: Self.sidebarKey) }
    }
    var insidePlugin = false
    var addedFonts: [String] = []
    var query = "" {
        didSet { if query != oldValue { cursor = 0 } }
    }

    @ObservationIgnored var hits: [SettingsHit] = []
    @ObservationIgnored var topics = SettingsPage.topics
    @ObservationIgnored var fieldFocused = false
    @ObservationIgnored let router = FocusRouter()
    @ObservationIgnored private var lastQuery = ""
    @ObservationIgnored private var shown = SettingsPageRows()
    @ObservationIgnored private var requested = false
    @ObservationIgnored var finding = false
    @ObservationIgnored weak var screens: WorkspaceScreens?
    @ObservationIgnored private var actedAt: ContinuousClock.Instant?

    private static let sidebarKey = "settingsSidebarHidden"
    private static let actWindow = Duration.seconds(5)

    static let sidebarSlot = "settings.sidebar"

    init(_ request: SettingsRequest) {
        page = request.page
        landing = request.anchor
        router.main = Self.sidebarSlot
    }

    var showsPluginPage: Bool { drawnSlot != nil && (page == .workspace || shown.controls.isEmpty) }

    var drawnSlot: String? {
        if page == .workspace { return level.slot }
        return page.drawnByPlugin ? page.plugins.first.map(SettingsPage.slot(plugin:)) : nil
    }

    var searching: Bool { !SettingsSearch.words(query).isEmpty }

    static func fold(_ page: SettingsPage, _ title: String) -> String {
        "\(page.rawValue)/\(title)"
    }

    func show(_ request: SettingsRequest) {
        leaveSearch()
        if page != request.page { shown = SettingsPageRows() }
        page = request.page
        if let place = request.workspace {
            workspace = place.workspace
            requested = true
        }
        if page == .workspace { enter(request.workspace.map(WorkspaceSettingsLevel.init) ?? .overview, wanted: request.workspace?.page == nil ? nil : request.workspace?.row) }
        focus = nil
        landing = request.anchor
        reveal = nil
        arrivals += 1
        if let group = NativeSetting.allCases.first(where: { $0.anchor == request.anchor })?.group {
            open.insert(Self.fold(request.page, group))
        }
        register(shown)
    }

    func opened(in active: String?) {
        if !requested || workspace == nil { workspace = active }
    }

    func closed() {
        requested = false
    }

    private(set) var gateOrigin: (workspace: String, row: String?)?

    func openGateGraph(row: String?) {
        guard let workspace else { return }
        let origin = (workspace, self.row)
        enter(.object(.graphs), row: row)
        gateOrigin = origin
    }

    func enter(_ level: WorkspaceSettingsLevel, row: String? = nil, wanted: String? = nil) {
        gateOrigin = nil
        if self.level != level { shown = SettingsPageRows() }
        self.level = level
        self.row = row
        self.wanted = wanted
        focus = nil
        insidePlugin = false
    }

    func found(_ row: String?) {
        wanted = nil
        guard let page = level.page else { return }
        enter(row == nil ? .list(page) : .object(page), row: row)
    }

    @discardableResult
    func back() -> Bool {
        guard page == .workspace, let back = level.back else { return false }
        if screens?.back() == true { return true }
        if let origin = gateOrigin, origin.workspace == workspace {
            enter(.object(.gates), row: origin.row)
        } else {
            enter(back)
        }
        leavePlugin()
        return true
    }

    func acted() {
        actedAt = .now
    }

    var actedNow: Bool { actedAt.map { ContinuousClock.now - $0 < Self.actWindow } ?? false }

    func show(_ page: SettingsPage) {
        show(SettingsRequest(page))
    }

    func show(_ setting: NativeSetting) {
        show(SettingsRequest(setting.page, anchor: setting.anchor))
    }

    func show(group: String, on page: SettingsPage) {
        let fold = Self.fold(page, group)
        open.insert(fold)
        show(SettingsRequest(page, anchor: "fold/" + fold))
    }

    func land(_ entry: SettingsSearchEntry) {
        if let place = entry.workspace { return show(SettingsRequest(workspace: place)) }
        if entry.anchor == entry.page.pageAnchor { return show(entry.page) }
        if let group = entry.group { open.insert(Self.fold(entry.page, group)) }
        show(SettingsRequest(entry.page, anchor: entry.anchor))
    }

    func landed() {
        landing = nil
    }

    func showShortcuts(matching text: String) {
        show(.shortcuts)
        shortcutsQuery = text
    }

    func tookShortcutsQuery() {
        shortcutsQuery = nil
    }

    func toggle(_ fold: String) {
        if open.remove(fold) == nil { open.insert(fold) }
    }

    func find() {
        if query.isEmpty { query = lastQuery }
        finding = sidebarHidden
        sidebarHidden = false
        finds += 1
    }

    func toggleSidebar() {
        if !sidebarHidden { leaveSearch() }
        sidebarHidden.toggle()
    }

    func leaveSearch() {
        guard !query.isEmpty else { return }
        lastQuery = query
        query = ""
    }

    func moveCursor(_ step: Int) {
        guard !hits.isEmpty else { return }
        cursor = min(max(cursor + step, 0), hits.count - 1)
    }

    func openHit() {
        guard hits.indices.contains(cursor) else { return }
        land(hits[cursor].entry)
    }

    func register(_ rows: SettingsPageRows) {
        shown = rows
        if let landing, rows.rows.contains(landing) {
            focus = SettingsFocus(row: landing)
            self.landing = nil
            reveal = landing
        } else if let focus, !rows.rows.contains(focus.row) {
            self.focus = nil
        }
        offerReturn()
    }

    func scroll(to anchor: String) {
        reveal = anchor
    }

    func revealed() {
        reveal = nil
    }

    func blur() {
        focus = nil
    }

    func fieldTook(row: String, control: String) {
        fieldFocused = true
        focus = SettingsFocus(row: row, control: control)
    }

    func enterPlugin(otherwise next: @escaping @MainActor () -> Void) {
        guard let slot = drawnSlot else { return }
        blur()
        router.request(slot)
        Task {
            try? await Task.sleep(for: .milliseconds(50))
            if router.take(slot) { next() }
        }
    }

    func leavePlugin() {
        router.request(Self.sidebarSlot)
    }

    func stepPage(_ step: Int) {
        let order = [SettingsPage.thisMac] + (workspace == nil ? [] : [.workspace]) + topics + [.plugins]
        guard let index = order.firstIndex(of: page), order.indices.contains(index + step) else { return }
        show(order[index + step])
    }

    func stepRow(_ step: Int) {
        guard let focus, let index = shown.rows.firstIndex(of: focus.row), shown.rows.indices.contains(index + step) else { return }
        move(to: SettingsFocus(row: shown.rows[index + step]))
    }

    func stepControl(_ step: Int) {
        let controls = shown.controls
        guard !controls.isEmpty else { return }
        guard let focus else { return move(to: step > 0 ? controls[0] : controls[controls.count - 1]) }
        if focus.control != nil {
            guard let index = controls.firstIndex(where: { $0.row == focus.row && $0.name == focus.control }) else { return }
            guard controls.indices.contains(index + step) else {
                if page == .workspace, level == .folders { blur() }
                return
            }
            return move(to: controls[index + step])
        }
        let rows = shown.rows
        let at = rows.firstIndex(of: focus.row) ?? 0
        let place = { (ref: SettingsControlRef) in rows.firstIndex(of: ref.row) ?? 0 }
        guard let next = step > 0 ? controls.first(where: { place($0) >= at }) : controls.last(where: { place($0) < at }) else { return }
        move(to: next)
    }

    func stepIn(otherwise next: @escaping @MainActor () -> Void) {
        let last = shown.controls.last.map { SettingsFocus(row: $0.row, control: $0.name) }
        if last == nil || focus == last { enterPlugin(otherwise: next) } else { stepControl(1) }
    }

    func adjust(_ step: Int) -> Bool {
        guard let adjust = focused?.box.adjust else { return false }
        adjust(step)
        return true
    }

    func activate() {
        guard let focus else { return }
        if focus.control != nil { return focused?.box.run?() ?? () }
        guard let first = firstSafe(focus.row) else { return }
        self.focus?.control = first.name
        first.box.run?()
    }

    private func firstSafe(_ row: String) -> SettingsControlRef? {
        shown.controls.first { $0.row == row && $0.safe && $0.box.run != nil }
    }

    private func offerReturn() {
        let runs = focus.map { $0.control == nil && firstSafe($0.row) != nil } ?? false
        if runs != returnRuns { returnRuns = runs }
    }

    private var focused: SettingsControlRef? {
        guard let focus, let control = focus.control else { return nil }
        return shown.controls.first { $0.row == focus.row && $0.name == control }
    }

    private func move(to ref: SettingsControlRef) {
        move(to: SettingsFocus(row: ref.row, control: ref.name))
    }

    private func move(to focus: SettingsFocus) {
        self.focus = focus
        reveal = focus.row
    }
}

extension EnvironmentValues {
    @Entry var settingsRow = ""
}

private struct SettingsControl: ViewModifier {
    let name: String
    let safe: Bool
    let radius: CGFloat
    let run: (() -> Void)?
    let adjust: ((Int) -> Void)?

    @State private var box = SettingsControlBox()
    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.settingsRow) private var row
    @Environment(\.isEnabled) private var enabled
    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        let _ = fill()
        let focused = navigator.focus == SettingsFocus(row: row, control: name)
        content
            .overlay {
                if focused {
                    RoundedRectangle(cornerRadius: radius + ButtonNodeView.ringGap)
                        .stroke(theme.accent, lineWidth: theme.focusRing)
                        .padding(-ButtonNodeView.ringGap)
                }
            }
            .preference(key: SettingsPageRowsKey.self, value: SettingsPageRows(controls: enabled ? [SettingsControlRef(row: row, name: name, safe: safe, box: box)] : []))
            .testNode("settings.control.\(row).\(name)", role: "control", label: focused ? "focused" : "")
    }

    private func fill() {
        box.run = run
        box.adjust = adjust
    }
}

private struct SettingsRowAnchor: ViewModifier {
    let anchor: String
    let title: String

    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    func body(content: Content) -> some View {
        let focus = navigator.focus?.row == anchor ? navigator.focus : nil
        let landed = focus != nil && focus?.control == nil
        content
            .environment(\.settingsRow, anchor)
            .background(RoundedRectangle(cornerRadius: theme.radius.m).fill(focus == nil ? .clear : landed ? theme.selected : theme.selectedIdle))
            .overlay(alignment: .leading) {
                if landed {
                    RoundedRectangle(cornerRadius: 1).fill(theme.accent).frame(width: 2).padding(.vertical, theme.spacing.l)
                }
            }
            .transformPreference(SettingsPageRowsKey.self) { $0.rows.insert(anchor, at: 0) }
            .id(anchor)
            .testNode("settings.row.\(anchor)", role: "row", label: landed ? "\(title) · landed" : title)
    }
}

extension View {
    func settingsControl(_ name: String, safe: Bool = true, radius: CGFloat = 5, adjust: ((Int) -> Void)? = nil, run: (() -> Void)?) -> some View {
        modifier(SettingsControl(name: name, safe: safe, radius: radius, run: run, adjust: adjust))
    }

    func settingsRowAnchor(_ anchor: String, title: String) -> some View {
        modifier(SettingsRowAnchor(anchor: anchor, title: title))
    }
}
