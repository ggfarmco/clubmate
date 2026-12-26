@MainActor
public protocol RoutedSections: AnyObject {
    func view(_ slot: String) -> SlotView?
    func hasView(_ slot: String) -> Bool
    func screensChanged()
    func send(_ event: UIEvent)
    func chat(_ view: SlotView) -> SlotView
    func chat(_ event: UIEvent) -> UIEvent?
    func chatSent()
}

public enum RoutedSlots {
    public static let backlog = "backlog"
    public static let wiki = "wiki"
    public static let sections: Set<String> = [backlog, wiki, TerminalsSection.id, CodeSection.id]
    static let chat = ChatColumn.slot(for: wiki)
    public static let sidebar = ".sidebar"
    public static let main = ".main"
    public static let status = CodeSection.id + ".status"

    public static func seat(_ slot: String) -> String? {
        if slot == status { return CodeSection.id + main }
        guard let dot = slot.firstIndex(of: ".") else { return nil }
        let section = String(slot[..<dot]), rest = slot[dot...]
        guard sections.contains(section) else { return nil }
        if rest == sidebar { return slot }
        guard section == backlog || section == wiki, rest == main || rest.hasPrefix(".view/") else { return nil }
        return section + main
    }

    static let kept = sections.map { $0 + sidebar } + [backlog + main, wiki + main]
}
