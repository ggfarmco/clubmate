import Foundation

import ClubmateProtocol

public struct LegacyEntry: Codable, Sendable, Equatable, Identifiable {
    public enum Kind: String, Codable, Sendable {
        case action, draft
        /// Text of a page that has newer text now. It was not left by an older app.
        case older
    }

    public var id: String
    public var computer: String
    public var workspace: String
    public var kind: Kind
    public var title: String
    public var text: String?
    public var command: String?
    public var args: JSONValue?
    public var at: Date?
    public var sent = false
    public var message: String?
    /// The Mac has a newer value than the one that this edit was made over.
    public var changed: Bool?
}

public struct LegacyImport: Sendable {
    static let draftsMark = "legacyDrafts"
    private static let draftKey = "captureDraft."

    private let storage: Storage

    public init(storage: Storage) {
        self.storage = storage
    }

    /// `items` are those of the old queue that `moves` names. An entry that is there already is not added twice.
    public func run(_ items: [JSONValue], drafts defaults: UserDefaults?) async throws {
        if let defaults { try await storage.importLegacy(Self.drafts(in: defaults), once: Self.draftsMark) }
        if !items.isEmpty { try await storage.importLegacy(items.compactMap(LegacyRules.entry), once: nil) }
    }

    /// An item of the old queue for a screen that has the other queue now.
    public static func moves(_ item: JSONValue) -> Bool { LegacyRules.moves(item) }

    /// An item of a forgotten computer. What was made since `paired` belongs to a new pairing.
    public static func isGone(_ item: JSONValue, _ computer: String, since paired: Date?) -> Bool { LegacyRules.isGone(item, computer, since: paired) }

    private static func drafts(in defaults: UserDefaults) -> [LegacyEntry] {
        defaults.dictionaryRepresentation().keys.filter { $0.hasPrefix(draftKey) }.sorted().compactMap { key in
            let place = key.dropFirst(draftKey.count).split(separator: "|", maxSplits: 1).map(String.init)
            guard place.count == 2, let data = defaults.data(forKey: key), let draft = try? JSONDecoder().decode(CaptureDraft.self, from: data) else { return nil }
            guard !draft.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
            return LegacyEntry(id: key, computer: place[0], workspace: place[1], kind: .draft, title: LegacyWords.draft, text: draft.text)
        }
    }
}

enum LegacyRules {
    private static let capture = "capture/"
    private static let task = "task/"
    private static let noAnswer = "Check it on the Mac"

    static func isGone(_ item: JSONValue, _ computer: String, since paired: Date?) -> Bool {
        guard item["computer"]?.stringValue == computer else { return false }
        guard let paired, let at = item["at"]?.stringValue.flatMap(Date.parseRFC3339) else { return true }
        return at < paired
    }

    static func moves(_ item: JSONValue) -> Bool {
        guard item["id"]?.stringValue != nil, item["computer"]?.stringValue != nil, item["kind"]?.stringValue == "command", let command = item["name"]?.stringValue else { return false }
        let target = item["place"]?.stringValue ?? ""
        if target.hasPrefix(capture) { return false }
        if command == BacklogCommand.detachCard { return target.hasPrefix(task) }
        return command.hasPrefix("backlog.") || command.hasPrefix("docs.")
    }

    static func entry(_ item: JSONValue) -> LegacyEntry? {
        guard moves(item), let id = item["id"]?.stringValue, let computer = item["computer"]?.stringValue, let command = item["name"]?.stringValue else { return nil }
        var args = item["args"] ?? .object([:])
        if case .object(var fields) = args, let seen = item["seen"] {
            fields["seen"] = seen
            args = .object(fields)
        }
        let failure = item["failure"]?.stringValue
        return LegacyEntry(
            id: id, computer: computer, workspace: item["workspace"]?.stringValue ?? "", kind: .action,
            title: command == BacklogCommand.add ? LegacyWords.add : item["title"]?.stringValue ?? command,
            text: item["text"]?.stringValue, command: command, args: args,
            at: item["at"]?.stringValue.flatMap(Date.parseRFC3339),
            sent: failure == noAnswer || failure == nil && item["attempted"]?.boolValue == true, message: failure
        )
    }
}

public enum LegacyWords {
    private static let title = "Before the update"
    private static let mixed = "Saved drafts and actions"
    private static let older = "Older draft"
    public static let note = "Nothing here sends automatically. Unsent items stay in More."
    public static func send(_ entry: LegacyEntry) -> String { entry.changed == true ? OutboxWords.sendAgain : "Send" }

    /// What to ask before an edit goes over a newer value.
    public static func question(beforeSending entry: LegacyEntry, computer: String) -> OutboxQuestion? {
        entry.changed == true ? OutboxWords.replaces(computer) : nil
    }

    static let add = "Add a task"
    static let draft = "New task draft"

    public static func title(_ entries: [LegacyEntry]) -> String {
        entries.contains { $0.kind == .older } ? mixed : title
    }

    static func page(_ ref: ScreenRef, _ page: ScreenTree?) -> String {
        page?.meta?["title"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } ?? ref.route.prefix { $0 != "." }.capitalized
    }

    public static func heading(_ entry: LegacyEntry, sending: Bool = false) -> String {
        if entry.kind == .older { return older }
        return entry.sent && !sending ? entry.title + " may have run" : entry.title
    }

    public static func line(_ entry: LegacyEntry, computer: String, sending: Bool = false) -> String {
        if entry.kind == .older { return "Not sent · \(entry.title)" }
        if sending { return "\(computer) · sending" }
        if entry.sent { return "Check it on \(computer) before trying again." }
        if entry.changed == true { return "Changed on \(computer)" }
        return entry.message.map { "Not sent · \($0)" } ?? "Not sent"
    }

    /// The picked values of an old edit, which its title does not name.
    public static func change(_ entry: LegacyEntry) -> String? {
        guard entry.command == BacklogCommand.update else { return nil }
        let parts = ["priority", "status"].compactMap { field in
            entry.args?[field]?.stringValue.map { "\(field.capitalized) → \($0.replacing("_", with: " ").capitalized)" }
        }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    public static func question(_ entry: LegacyEntry) -> OutboxQuestion {
        OutboxQuestion(title: entry.text == nil ? "Delete “\(entry.title)”?" : "Delete your text?", cancel: "Cancel", confirm: "Delete")
    }
}
