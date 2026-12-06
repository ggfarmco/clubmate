import Foundation

public enum SplitLayout {
    public static let minWidth = 320.0
    public static let mainMin = 320.0
    public static let surfaceSlot = "shell.split"

    public static func slot(of content: SplitContent) -> String {
        switch content {
        case .session: AgentsSection.splitSlot
        case .aside, .tour, .askPage: AgentsSection.asideSlot
        case .page(let plugin): "\(plugin).main"
        case .terminal, .nvim: surfaceSlot
        }
    }

    public static func fullWidth(_ content: SplitContent, area: Double) -> Bool {
        switch content {
        case .tour: false
        case .askPage: AskDocAside.stacked(main: area)
        default: area > 0 && area < minWidth + mainMin
        }
    }

    public static func width(_ content: SplitContent, area: Double, saved: Double?) -> Double {
        if case .askPage = content { return AskDocAside.width(main: area, dragged: saved) }
        let fallback: Double = if case .tour = content { minWidth + 40 } else { area / 2 }
        return min(max(saved ?? fallback, minWidth), limit(content, area: area))
    }

    public static func limit(_ content: SplitContent, area: Double) -> Double {
        if case .askPage = content { return AskDocAside.limit(main: area) }
        return max(minWidth, area - mainMin)
    }
}
