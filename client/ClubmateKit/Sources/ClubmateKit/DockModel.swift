import Foundation

public enum DockModel {
    public static let slot: Double = 28
    public static let padding: Double = 12
    public static let moreAndNew: Double = 2 * slot
    public static let switcher: Double = 76
    public static let compactSwitcher: Double = 40
    public static let switcherCap: Double = 150
    public static let fewestSlots = 3

    public static let defaultOrder = [AgentsSection.id, "editor-nvim", TerminalsSection.id, "backlog"]

    public static func plugins(_ sections: [SectionInfo]) -> [SectionInfo] {
        let shown = sections.filter(\.sidebar)
        let first = defaultOrder.compactMap { id in shown.first { $0.id == id } }
        return first + shown.filter { !defaultOrder.contains($0.id) }
    }

    public static func keys(_ plugins: [String]) -> [String: String] {
        Dictionary(uniqueKeysWithValues: plugins.prefix(9).enumerated().map { ($1, "⌘\($0 + 1)") })
    }

    public static func slots(width: Double, name: Double = 0) -> Int {
        let full = fit(width, switcher: switcher)
        guard full >= fewestSlots else { return fit(width, switcher: compactSwitcher) }
        let named = Int(((width - padding - slot - min(name, switcherCap)) / slot).rounded(.down))
        return max(min(full, named), fewestSlots)
    }

    public static func compact(width: Double) -> Bool {
        fit(width, switcher: switcher) < fewestSlots
    }

    public static func sequence(_ dock: DockState) -> [String] {
        dock.order.filter { !dock.more.contains($0) } + dock.order.filter { dock.more.contains($0) }
    }

    public static func visible(order: [String], more: Set<String>, width: Double, name: Double = 0) -> [String] {
        Array(order.filter { !more.contains($0) }.prefix(slots(width: width, name: name)))
    }

    public static func overflow(order: [String], more: Set<String>, width: Double, name: Double = 0) -> [String] {
        let shown = Set(visible(order: order, more: more, width: width, name: name))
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

    public static func showInDock(_ id: String, in dock: DockState, width: Double, name: Double = 0) -> DockState {
        guard dock.order.contains(id) else { return dock }
        let more = dock.more.subtracting([id])
        var shown = dock.order.filter { !more.contains($0) && $0 != id }
        shown.insert(id, at: min(max(slots(width: width, name: name) - 1, 0), shown.count))
        return DockState(order: shown + dock.order.filter { more.contains($0) }, more: more)
    }

    public static func reset() -> DockState {
        DockState()
    }

    private static func fit(_ width: Double, switcher: Double) -> Int {
        max(0, Int(((width - padding - moreAndNew - switcher) / slot).rounded(.down)))
    }
}
