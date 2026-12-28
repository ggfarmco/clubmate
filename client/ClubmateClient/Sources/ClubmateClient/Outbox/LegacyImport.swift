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
    public var reportFiles: [String]?
    public var at: Date?
    public var sent = false
    public var message: String?
}

public struct LegacyImport: Sendable {
    private static let draftKey = "captureDraft."

    private let storage: Storage

    public init(storage: Storage) {
        self.storage = storage
    }

    @MainActor public func run(_ items: [JSONValue], drafts defaults: UserDefaults?) async throws {
        // A thought may also have reached queue.json. Keep the action (including
        // its attempt status) first. Storage ignores duplicate IDs on retry.
        var entries = items.compactMap(LegacyRules.entry)
        var moved: [String: Data] = [:]
        if let defaults {
            for key in defaults.dictionaryRepresentation().keys.sorted() where key.hasPrefix(Self.draftKey) {
                let place = key.dropFirst(Self.draftKey.count).split(separator: "|", maxSplits: 1).map(String.init)
                guard place.count == 2, let data = defaults.data(forKey: key),
                      let draft = try? JSONDecoder().decode(CaptureDraft.self, from: data) else { continue }
                func append(_ id: String, _ text: String, _ kind: CaptureKind?, attempted: Bool = false) {
                    guard !text.isEmpty else { return }
                    entries.append(LegacyEntry(id: id, computer: place[0], workspace: place[1], kind: .draft,
                        title: "New " + (kind?.thing.lowercased() ?? "item") + " draft", text: text, sent: attempted))
                }
                append(key, draft.text, draft.picked)
                for thought in draft.queue { append(thought.id, thought.text, thought.kind, attempted: thought.attempted) }
                for held in draft.held { append(held.id, held.text, held.kind) }
                moved[key] = data
            }
        }
        if !entries.isEmpty { try await storage.importLegacy(entries, once: nil) }
        for (key, data) in moved where defaults?.data(forKey: key) == data { defaults?.removeObject(forKey: key) }
    }

    /// An item of the old queue for a screen that has the other queue now.
    public static func moves(_ item: JSONValue) -> Bool { LegacyRules.moves(item) }

    /// An item of a forgotten computer. What was made since `paired` belongs to a new pairing.
    public static func isGone(_ item: JSONValue, _ computer: String, since paired: Date?) -> Bool { LegacyRules.isGone(item, computer, since: paired) }

}

enum LegacyRules {
    private static let noAnswer = "Check it on the Mac"

    static func isGone(_ item: JSONValue, _ computer: String, since paired: Date?) -> Bool {
        guard item["computer"]?.stringValue == computer else { return false }
        guard let paired, let at = item["at"]?.stringValue.flatMap(Date.parseRFC3339) else { return true }
        return at < paired
    }

    static func moves(_ item: JSONValue) -> Bool {
        item["id"]?.stringValue?.isEmpty == false && item["computer"]?.stringValue != nil && item["kind"]?.stringValue != nil
    }

    static func entry(_ item: JSONValue) -> LegacyEntry? {
        guard moves(item), let id = item["id"]?.stringValue, let computer = item["computer"]?.stringValue,
              let kind = item["kind"]?.stringValue else { return nil }
        let command = item["name"]?.stringValue
        var args = item["args"] ?? item
        if case .object(var fields) = args, let seen = item["seen"] {
            fields["seen"] = seen
            args = .object(fields)
        }
        let failure = item["failure"]?.stringValue
        let payload = item["answers"]?.arrayValue?.isEmpty == false ? item["answers"] : item["choices"]
        var lines = payload?.arrayValue?.compactMap { row -> String? in
            guard let path = row["path"]?.stringValue else { return nil }
            return [row["action"]?.stringValue?.capitalized, path].compactMap { $0 }.joined(separator: " · ")
        } ?? []
        if let caption = item["text"]?.stringValue ?? args["text"]?.stringValue ?? args["prompt"]?.stringValue, !caption.isEmpty {
            lines.insert(caption, at: 0)
        }
        if let decision = args["decision"]?.stringValue, !decision.isEmpty {
            lines.append([args["id"]?.stringValue, args["node"]?.stringValue, decision].compactMap { $0 }.joined(separator: " · "))
        }
        for field in ["option", "mode", "policy", "value"] {
            if let value = args[field]?.stringValue, !value.isEmpty { lines.append(value) }
        }
        let written = Set(lines.flatMap { $0.components(separatedBy: "\n") })
        for answer in args["answers"]?.arrayValue ?? [] {
            let options = answer["options"]?.arrayValue?.compactMap(\.stringValue) ?? []
            let values = ["option", "other", "value"].compactMap { answer[$0]?.stringValue }
            for value in options + values where !written.contains(value) {
                lines.append(value)
            }
        }
        return LegacyEntry(
            id: id, computer: computer, workspace: item["workspace"]?.stringValue ?? "", kind: .action,
            title: command == BacklogCommand.add ? LegacyWords.add : item["title"]?.stringValue ?? command ?? kind,
            text: lines.isEmpty ? args["title"]?.stringValue : lines.joined(separator: "\n"), command: command, args: args,
            reportFiles: kind == "report" ? item["reportFiles"]?.arrayValue?.compactMap(\.stringValue) : nil,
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

    static let add = "Add a task"

    public static func title(_ entries: [LegacyEntry]) -> String {
        entries.contains { $0.kind == .older } ? mixed : title
    }

    static func page(_ ref: ScreenRef, _ page: ScreenTree?) -> String {
        page?.meta?["title"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } ?? ref.route.prefix { $0 != "." }.capitalized
    }

    public static func heading(_ entry: LegacyEntry) -> String {
        if entry.kind == .older { return older }
        return entry.sent ? entry.title + " may have run" : entry.title
    }

    public static func line(_ entry: LegacyEntry, computer: String) -> String {
        if entry.kind == .older { return "Not sent · \(entry.title)" }
        if entry.sent { return "Check it on \(computer) before trying again." }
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
        if entry.reportFiles?.isEmpty == false {
            return OutboxQuestion(title: "Delete this report and its attachments?", cancel: "Cancel", confirm: "Delete")
        }
        return OutboxQuestion(title: entry.text == nil ? "Delete “\(entry.title)”?" : "Delete your text?", cancel: "Cancel", confirm: "Delete")
    }
}
