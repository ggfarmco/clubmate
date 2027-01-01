import Foundation
import Observation

import ClubmateProtocol

public enum SidebarSide: String, Sendable, CaseIterable {
    case left
    case right
}

public enum OldNeovim {
    public static let id = "editor-nvim"
}

public enum ReviewSheet {
    public static let slot = "terminals.review"
    public static let sendKey = "cmd+return"
    public static let narrowBelow: Double = 900

    public static func layout(width: Double) -> String {
        width > 0 && width < narrowBelow ? "inline" : "split"
    }
}

public enum SectionSidebar {
    public static func shows(_ section: String, declared: Bool?) -> Bool {
        declared ?? true
    }

    public static func shows(_ section: String, in sections: [SectionInfo]) -> Bool {
        shows(section, declared: sections.first { $0.id == section }?.sidebar)
    }
}

public enum SidebarWidth {
    public static let standard: Double = 256
    public static let range: ClosedRange<Double> = 200...320

    public static func of(_ saved: Double?) -> Double {
        min(max(saved ?? standard, range.lowerBound), range.upperBound)
    }
}

public enum SidebarDrawer {
    public static let narrowBelow: Double = 1000
    static let groupPrefix = "wt:"
    static let opens: Set<String> = ["new", "newInSelect", "newInStart", "newInCreate"]

    public static func narrow(width: Double) -> Bool {
        width > 0 && width < narrowBelow
    }

    public static func closes(_ event: UIEvent) -> Bool {
        if opens.contains(event.action) { return event.modifiers?.contains("opt") != true }
        if event.action == "newWith", event.value == .null { return true }
        if event.action == "newInKey", event.value.objectValue?["key"]?.stringValue == "cmd+return" { return true }
        guard event.action == "select", let target = event.value.stringValue else { return false }
        return !target.hasPrefix(groupPrefix)
    }
}

public enum FactorySection {
    public static let id = "factory"
    public static let readingMin: Double = 560
    public static let readingMax: Double = 720
    public static let asideMin: Double = 212
    private static let readingInset: Double = 48

    public static func asideWidth(main: Double, gap: Double, saved: Double?) -> Double? {
        guard main - gap - readingMin >= asideMin else { return nil }
        let spare = main - gap - readingMax - readingInset
        return min(max(saved ?? ChatColumn.defaultWidth, ChatColumn.minWidth), max(asideMin, spare))
    }

    public static func sideWidth(main: Double, gap: Double, saved: Double?) -> Double? {
        let room = main - gap - readingMin
        return room < ChatColumn.defaultWidth ? nil : ChatColumn.width(saved: saved, limit: room)
    }

    public static let sidebarSlot = "factory.sidebar"
    /// The list of pages names the board for a new card on a page that has none.
    public static let newCardNode = "new/pointer"

    /// The form of a new card, for the board on screen.
    public static func newCard(on activity: String?) -> String {
        "factory:page/idea" + (activity.flatMap(PageAddress.route(of:))?.params["board"].map { ":" + $0 } ?? "")
    }
}

public enum CardVisit {
    static let page = "page/" + CardEntry.page
    private static let session = "session="

    public static func without(_ id: String) -> String {
        guard id.contains(page), let mark = id.firstIndex(of: "?") else { return id }
        let left = id[id.index(after: mark)...].split(separator: "&").filter { !$0.hasPrefix(session) }
        return id[..<mark] + (left.isEmpty ? "" : "?" + left.joined(separator: "&"))
    }

    public static func shown(in id: String) -> Bool { without(id) != id }
}

public enum ChatColumn {
    public static let suffix = ".chat"
    public static let minWidth: Double = 320
    public static let defaultWidth: Double = 392

    public static func key(_ section: String, shown: String?) -> String {
        section == TerminalsSection.id ? shown ?? section : section
    }

    static func kept(_ hidden: [String: Bool], from old: [TerminalInstance], to list: [TerminalInstance]) -> [String: Bool] {
        let now = Dictionary(list.map { ($0.id, $0) }) { _, last in last }
        return old.reduce(into: hidden) { hidden, terminal in
            let key = ActivityID.terminal(terminal.id)
            guard let next = now[terminal.id] else { return hidden[key] = nil }
            if terminal.isEditor, !next.isEditor, hidden[key] == nil { hidden[key] = false }
        }
    }

    public static func hides(_ section: String, tree: SDUINode?) -> Bool {
        guard section == FactorySection.id, let tree else { return false }
        return tree.type == "empty" && tree.string("text")?.isEmpty != false
    }

    public static func slot(for section: String) -> String {
        section + suffix
    }

    public static func section(ofSlot slot: String) -> String? {
        slot.hasSuffix(suffix) ? String(slot.dropLast(suffix.count)) : nil
    }

    public static func width(saved: Double?, limit: Double) -> Double {
        min(max(saved ?? defaultWidth, minWidth), max(minWidth, limit))
    }
}

@MainActor
public final class ChatHint {
    public static let section = "wiki"
    public static let text = "⌘B opens chat here now. The page tree moved to ⌃⌘S."
    public static let dismiss = "Got it"
    public static let maxShows = 3

    private let defaults: UserDefaults

    public init(defaults: UserDefaults = TestMode.defaults) {
        self.defaults = defaults
    }

    public func show() -> Bool {
        guard !defaults.bool(forKey: Key.done) else { return false }
        let shows = defaults.integer(forKey: Key.shows) + 1
        defaults.set(shows, forKey: Key.shows)
        if shows >= Self.maxShows { finish() }
        return true
    }

    public func finish() {
        defaults.set(true, forKey: Key.done)
    }

    private enum Key {
        static let shows = "chatHintShows"
        static let done = "chatHintDone"
    }
}

public enum FontFamily {
    public static let terminal = ""
    public static let system = ".system"
    public static let systemMonospaced = ".systemMonospaced"
}

@MainActor
@Observable
public final class AppSettings {
    public var sidebarSide: SidebarSide {
        didSet { defaults.set(sidebarSide.rawValue, forKey: Key.sidebarSide) }
    }
    public var interfaceFontSize: Double {
        didSet { defaults.set(interfaceFontSize, forKey: Key.interfaceFontSize) }
    }
    public var interfaceFontFamily: String {
        didSet { save(interfaceFontFamily.isEmpty ? nil : interfaceFontFamily, Key.interfaceFontFamily) }
    }
    public var interfaceFallbackFamily: String {
        didSet { save(interfaceFallbackFamily.isEmpty ? nil : interfaceFallbackFamily, Key.interfaceFallbackFamily) }
    }
    public var ghosttyImportOffered: Bool {
        didSet { defaults.set(ghosttyImportOffered, forKey: Key.ghosttyImportOffered) }
    }
    public private(set) var paneFontSizes: [String: Double] {
        didSet { save(paneFontSizes.isEmpty ? nil : paneFontSizes, Key.paneFontSizes) }
    }
    public private(set) var paneFontFamilies: [String: String] {
        didSet { save(paneFontFamilies.isEmpty ? nil : paneFontFamilies, Key.paneFontFamilies) }
    }
    public private(set) var paneFallbackFamilies: [String: String] {
        didSet { save(paneFallbackFamilies.isEmpty ? nil : paneFallbackFamilies, Key.paneFallbackFamilies) }
    }
    public var recentsClearedAt: Date? {
        didSet { save(recentsClearedAt, Key.recentsClearedAt) }
    }
    public var sectionOrder: [String]? {
        didSet { save(sectionOrder, Key.sectionOrder) }
    }
    public var spellingWords: [String] {
        didSet { save(spellingWords.isEmpty ? nil : spellingWords, Key.spellingWords) }
    }

    @ObservationIgnored private let defaults: UserDefaults

    public init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        sidebarSide = defaults.string(forKey: Key.sidebarSide).flatMap(SidebarSide.init(rawValue:)) ?? .left
        interfaceFontSize = defaults.object(forKey: Key.interfaceFontSize) as? Double ?? 12
        interfaceFontFamily = defaults.string(forKey: Key.interfaceFontFamily) ?? FontFamily.terminal
        interfaceFallbackFamily = defaults.string(forKey: Key.interfaceFallbackFamily) ?? ""
        ghosttyImportOffered = defaults.bool(forKey: Key.ghosttyImportOffered)
        let sizes = defaults.dictionary(forKey: Key.paneFontSizes) as? [String: Double] ?? [:]
        paneFontSizes = Dictionary(sizes.map { (PaneFont.key(slot: $0.key, composer: false), $0.value) }, uniquingKeysWith: max)
        paneFontFamilies = defaults.dictionary(forKey: Key.paneFontFamilies) as? [String: String] ?? [:]
        paneFallbackFamilies = defaults.dictionary(forKey: Key.paneFallbackFamilies) as? [String: String] ?? [:]
        recentsClearedAt = defaults.object(forKey: Key.recentsClearedAt) as? Date
        sectionOrder = defaults.stringArray(forKey: Key.sectionOrder)
        spellingWords = defaults.stringArray(forKey: Key.spellingWords) ?? []
    }

    public static let interfaceFontRange: ClosedRange<Double> = 10...20
    public static let terminalFontRange: ClosedRange<Double> = 8...32

    public static func fontSteps(current: Double, delta: Double, range: ClosedRange<Double>) -> Double {
        min(max(current + delta, range.lowerBound), range.upperBound)
    }

    public func takeLegacyTerminalFontSize() -> Double? {
        defer { defaults.removeObject(forKey: Key.terminalFontSize) }
        return defaults.object(forKey: Key.terminalFontSize) as? Double
    }

    public func paneFontSize(_ pane: String) -> Double {
        paneFontSizes[pane] ?? interfaceFontSize
    }

    public func stepPaneFont(_ pane: String, by delta: Double) {
        paneFontSizes[pane] = Self.fontSteps(current: paneFontSize(pane), delta: delta, range: Self.interfaceFontRange)
    }

    public func setPaneFontSize(_ pane: String, _ size: Double) {
        paneFontSizes[pane] = min(max(size, Self.interfaceFontRange.lowerBound), Self.interfaceFontRange.upperBound)
    }

    public func resetPaneFont(_ pane: String) {
        paneFontSizes[pane] = nil
    }

    public var paneFontKeys: [String] {
        Set(paneFontSizes.keys).union(paneFontFamilies.keys).union(paneFallbackFamilies.keys).sorted()
    }

    public func clearPaneFont(_ pane: String) {
        paneFontSizes[pane] = nil
        paneFontFamilies[pane] = nil
        paneFallbackFamilies[pane] = nil
    }

    public func paneFontFamily(_ pane: String) -> String {
        paneFontFamilies[pane] ?? interfaceFontFamily
    }

    public func setPaneFontFamily(_ pane: String, _ family: String?) {
        paneFontFamilies[pane] = family
        if family == nil { paneFallbackFamilies[pane] = nil }
    }

    public func paneFallbackFamily(_ pane: String) -> String {
        paneFallbackFamilies[pane] ?? interfaceFallbackFamily
    }

    public func setPaneFallbackFamily(_ pane: String, _ family: String?) {
        paneFallbackFamilies[pane] = family
    }

    public var chatFontSize: Double {
        get { paneFontSize(PaneFont.chat) }
        set { setPaneFontSize(PaneFont.chat, newValue) }
    }

    public var paneFontOverrideCount: Int {
        paneFontKeys.count
    }

    public func learnSpelling(_ words: [String]) {
        let added = SpellingWords.parse(words.joined(separator: " ")).filter { !spellingWords.contains($0) }
        if !added.isEmpty { spellingWords += added }
    }

    public func resetPaneFonts() {
        paneFontSizes = [:]
        paneFontFamilies = [:]
        paneFallbackFamilies = [:]
    }

    private func save(_ value: Any?, _ key: String) {
        if let value { defaults.set(value, forKey: key) } else { defaults.removeObject(forKey: key) }
    }

    private enum Key {
        static let sidebarSide = "sidebarSide"
        static let interfaceFontSize = "interfaceFontSize"
        static let interfaceFontFamily = "interfaceFontFamily"
        static let interfaceFallbackFamily = "interfaceFallbackFamily"
        static let terminalFontSize = "terminalFontSize"
        static let ghosttyImportOffered = "ghosttyImportOffered"
        static let paneFontSizes = "paneFontSizes"
        static let paneFontFamilies = "paneFontFamilies"
        static let paneFallbackFamilies = "paneFallbackFamilies"
        static let recentsClearedAt = "recentsClearedAt"
        static let sectionOrder = "sectionOrder"
        static let spellingWords = "spellingWords"
    }
}
