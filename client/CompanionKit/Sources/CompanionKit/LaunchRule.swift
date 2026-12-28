import Foundation

public struct LaunchState: Sendable, Equatable {
    public struct Thing: Sendable, Equatable {
        public let id: String
        public let key: String
        public let opens: Bool

        public init(id: String, key: String, opens: Bool = true) {
            self.id = id
            self.key = key
            self.opens = opens
        }
    }

    public var away: Duration?
    public var stays: String?
    public var listed: Duration?
    public var waiting: [Thing] = []
    public var shown: Set<String> = []
    public var last: String?
    public var beside: Bool

    public init(away: Duration? = nil, stays: String? = nil, listed: Duration? = nil, waiting: [Thing] = [], shown: Set<String> = [], last: String? = nil, beside: Bool = false) {
        self.away = away
        self.stays = stays
        self.listed = listed
        self.waiting = waiting
        self.shown = shown
        self.last = last
        self.beside = beside
    }
}

public enum Opening: Sendable, Equatable {
    case stay(String)
    case item(String)
    case inbox
}

public enum LaunchRule {
    public static let away: Duration = .seconds(30 * 60)
    public static let deadline: Duration = .seconds(1)

    /// Only the page that would be covered can prevent automatic navigation.
    public static func restoredPage(_ entry: StackEntry?, in workspace: WorkspaceKey?) -> ScreenRef? {
        guard let entry, let key = entry.workspace ?? workspace else { return nil }
        let place = entry.destination.place
        return ScreenRef(workspace: WorkspaceRef(computer: key.computer, workspace: key.workspace), route: place.route, params: place.params)
    }

    public static func hasInput(_ draft: JSONValue?) -> Bool {
        draft?["fields"]?.objectValue?.contains { key, value in
            // The new-session picker stores its configuration separately from the message.
            !key.hasSuffix("/draftStart") && UIForm.holds(value)
        } == true
    }

    public static func decide(_ state: LaunchState) -> Opening {
        if let away = state.away, away < Self.away { return .stay("away less than 30 min") }
        if let why = state.stays { return .stay(why) }
        guard let listed = state.listed else { return .stay("no Mac answered") }
        guard listed <= Self.deadline else { return .stay("the list came late") }
        guard let first = state.waiting.first else { return .stay("nothing waits") }
        let alone = state.waiting.count == 1
        guard first.opens, alone || state.beside else { return .inbox }
        if alone, state.last == first.id { return .stay("it is already on screen") }
        return !state.beside && state.shown.contains(first.key) ? .inbox : .item(first.id)
    }
}

public struct ShownOnce: Sendable, Equatable {
    public static let defaultsKey = "launch.shown"
    public static let capacity = 200

    public private(set) var keys: [String]

    public init(keys: [String] = []) {
        self.keys = keys
    }

    public mutating func add(_ key: String) {
        keys.removeAll { $0 == key }
        keys.append(key)
        if keys.count > Self.capacity { keys.removeFirst(keys.count - Self.capacity) }
    }

    public func save(to defaults: UserDefaults) {
        defaults.set(keys, forKey: Self.defaultsKey)
    }

    public static func restore(from defaults: UserDefaults) -> ShownOnce {
        ShownOnce(keys: defaults.stringArray(forKey: defaultsKey) ?? [])
    }
}
