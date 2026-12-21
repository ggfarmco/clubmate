import Foundation

public enum DockModel {
    public static let slot: Double = 28
    public static let padding: Double = 12
    public static let moreAndNew: Double = 2 * slot
    public static let switcher: Double = 76
    public static let compactSwitcher: Double = 40
    public static let fewestSlots = 2
    public static let switcherFixed: Double = 37
    public static let folders: Double = 28
    public static let fewestWidth: Double = 272
    public static let nameCells = 10
    public static let cellWidth: Double = 6.6

    public static let defaultOrder = [AgentsSection.id, FactorySection.id, "editor-nvim", TerminalsSection.id, "backlog"]

    public static func plugins(_ sections: [SectionInfo]) -> [SectionInfo] {
        let shown = sections.filter(\.sidebar)
        return order(shown.map(\.id)).compactMap { id in shown.first { $0.id == id } }
    }

    static func order(_ ids: [String]) -> [String] {
        defaultOrder.filter(ids.contains) + ids.filter { !defaultOrder.contains($0) }
    }

    public static func width(sidebar: Double?, gap: Double) -> Double {
        max(fewestWidth, SidebarWidth.of(sidebar) + 2 * gap)
    }

    public static func keys(_ plugins: [String]) -> [String: String] {
        Dictionary(uniqueKeysWithValues: plugins.prefix(9).enumerated().map { ($1, "⌘\($0 + 1)") })
    }

    public static func most(width: Double) -> Int {
        let full = fit(width, switcher: switcher)
        return full >= 3 ? full : fit(width, switcher: compactSwitcher)
    }

    public static func room(width: Double, slots: Int, more: Bool, fixed: Double = switcherFixed) -> Double {
        width - padding - 2 - slot * Double(slots + (more ? 1 : 0)) - fixed
    }

    public static func slots(width: Double, name: Double = 0, fixed: Double = switcherFixed, available: Int = .max, hidden: Bool = false) -> Int {
        let most = min(most(width: width), available)
        let least = min(fewestSlots, most)
        guard most > least else { return most }
        let counts = Array((least...most).reversed())
        let room = { (k: Int) in Self.room(width: width, slots: k, more: hidden || k < available, fixed: fixed) }
        if let whole = counts.first(where: { room($0) >= name }) { return whole }
        return counts.first { room($0) >= Double(nameCells) * cellWidth } ?? least
    }

    public static func cut(_ name: String, fits: (String) -> Bool) -> String {
        if fits(name) { return name }
        let chars = Array(name)
        let separator = chars.lastIndex { "-_. ".contains($0) }
        for cells in stride(from: chars.count - 1, through: 1, by: -1) {
            let label = cut(chars, cells: cells, separator: separator)
            if fits(label) { return label }
        }
        return "…"
    }

    private static func cut(_ chars: [Character], cells: Int, separator: Int?) -> String {
        guard cells >= nameCells else { return String(chars.prefix(cells - 1)) + "…" }
        let word = separator.map { chars.count - $0 } ?? .max
        let tail = Double(word) <= Double(cells) * 2 / 3 ? word : (cells - 1) / 2
        return String(chars.prefix(cells - 1 - tail)) + "…" + String(chars.suffix(tail))
    }

    public static func sequence(_ dock: DockState) -> [String] {
        dock.order.filter { !dock.more.contains($0) } + dock.order.filter { dock.more.contains($0) }
    }

    public static func visible(order: [String], more: Set<String>, width: Double, name: Double = 0, fixed: Double = switcherFixed) -> [String] {
        let docked = order.filter { !more.contains($0) }
        let hidden = order.contains(where: more.contains)
        return Array(docked.prefix(slots(width: width, name: name, fixed: fixed, available: docked.count, hidden: hidden)))
    }

    public static func overflow(order: [String], more: Set<String>, width: Double, name: Double = 0, fixed: Double = switcherFixed) -> [String] {
        let shown = Set(visible(order: order, more: more, width: width, name: name, fixed: fixed))
        return sequence(DockState(order: order, more: more)).filter { !shown.contains($0) }
    }

    public static func plugin(at index: Int, dock: DockState) -> String? {
        let plugins = sequence(dock)
        return plugins.indices.contains(index - 1) ? plugins[index - 1] : nil
    }

    public static func moveToMore(_ id: String, in dock: DockState) -> DockState {
        guard dock.order.contains(id) else { return dock }
        let more = dock.more.union([id])
        return DockState(order: dock.order.filter { !more.contains($0) } + dock.order.filter { more.contains($0) && $0 != id } + [id], more: more)
    }

    public static func showInDock(_ id: String, in dock: DockState, width: Double, name: Double = 0, fixed: Double = switcherFixed) -> DockState {
        guard dock.order.contains(id) else { return dock }
        let more = dock.more.subtracting([id])
        var shown = dock.order.filter { !more.contains($0) && $0 != id }
        shown.insert(id, at: min(max(slots(width: width, name: name, fixed: fixed) - 1, 0), shown.count))
        return DockState(order: shown + dock.order.filter { more.contains($0) }, more: more)
    }

    public static func reset() -> DockState {
        DockState()
    }

    private static func fit(_ width: Double, switcher: Double) -> Int {
        max(0, Int(((width - padding - moreAndNew - switcher) / slot).rounded(.down)))
    }
}
