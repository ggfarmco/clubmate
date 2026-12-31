import Foundation

import ClubmateProtocol

/// What a window keeps of one workspace on this Mac: the page of each section, the widths, the folds and the recents.
public struct ShellState: Codable, Equatable, Sendable {
    public var screens: Screens?
    public var dock: DockState?
    public var recents: [RecentThing]?
    public var recentCommands: [String]?
    public var sidebarWidth: Double?
    public var hiddenSidebars: [String: Bool]?
    public var chatHidden: [String: Bool]?
    public var chatWidth: Double?
    public var factoryChatWidth: Double?
    public var asideWidth: Double?
    public var asidesHidden: [String]?
}

extension ShellState {
    /// The first start with a place of its own takes what the last start of the app left.
    init(_ record: LaunchRecord?) {
        screens = record?.screens
        dock = record?.dock
        sidebarWidth = record?.sidebarWidth
        hiddenSidebars = record?.hiddenSidebars
        chatHidden = record?.chatHidden
        chatWidth = record?.chatWidth
        factoryChatWidth = record?.factoryChatWidth
    }
}
