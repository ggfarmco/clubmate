/// The pages of the sections as the window draws them: each slot is a seat for a live screen.
@MainActor
public protocol RoutedSections: AnyObject {
    func view(_ slot: String) -> SlotView?
    func hasView(_ slot: String) -> Bool
    func facts(_ slot: String) -> SlotFacts
    /// The page that a section opens with when the user picked none.
    func first(of section: String) -> String?
    /// Whether this address is a form that lies over a page.
    func isForm(_ activity: String) -> Bool
    /// Opens the form of this address over the page in front.
    func present(_ activity: String)
    /// Whether the page in front has a screen for this column.
    func offers(_ slot: String) -> Bool
    var columnSession: String? { get }
    func beside(_ session: String, of activity: String)
    /// The core has made the session whose page the user already looks at.
    func made(_ session: String)
    func screensChanged()
    func remember(_ state: ShellState)
    func send(_ event: UIEvent)
    func chat(_ event: UIEvent) -> UIEvent?
}

public struct SlotFacts: Equatable, Sendable {
    public var surface: String?
    public var field: String?
    public var composer = false
    public var tabs: SDUINode?

    public init(_ tree: SDUINode? = nil) {
        guard let tree else { return }
        surface = tree.surfaceSessionID
        field = tree.firstTextFieldID
        composer = tree.hasComposer
        tabs = tree.firstTabs
    }
}

public enum RoutedSlots {
    public static let backlog = "backlog"
    public static let wiki = "wiki"
    public static let sections = [AgentsSection.id, FactorySection.id, backlog, wiki, TerminalsSection.id, CodeSection.id]
    static let chat = ChatColumn.slot(for: wiki)
    public static let sidebar = ".sidebar"
    public static let main = ".main"
    public static let view = ".view/"
    public static let status = CodeSection.id + ".status"

    /// The seat that draws a slot: one for all pages of a section.
    public static func seat(_ slot: String) -> String {
        slot.range(of: view).map { slot[..<$0.lowerBound] + main } ?? slot
    }

    static let kept = sections.flatMap { [$0 + sidebar, $0 + main] }
}
