import Foundation

public struct SDUIMention: Sendable, Equatable, Identifiable {
    public let name: String
    public let handle: String
    public let about: String?
    public let isPerson: Bool

    public var id: String { (isPerson ? "person:" : "agent:") + handle }

    /// The words after the handle's own place in the row: an agent is known by its handle, a person by the name.
    public var title: String { isPerson ? name : "@" + handle }
    public var note: String? { isPerson ? "@" + handle : name.caseInsensitiveCompare(handle) == .orderedSame ? nil : name }
    public var spoken: String { [title, note, about].compactMap(\.self).joined(separator: ", ") }

    public init?(_ json: JSONValue) {
        guard let name = json["name"]?.stringValue, let handle = json["handle"]?.stringValue, !handle.isEmpty else { return nil }
        self.name = name
        self.handle = handle
        about = json["about"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        isPerson = json["kind"]?.stringValue == "person"
    }
}

/// The names that a text field offers for the word at the caret. Offsets count UTF-16 units, as the text systems do.
public struct MentionList: Equatable, Sendable {
    public struct Group: Equatable, Sendable, Identifiable {
        public let title: String
        public let rows: [SDUIMention]

        public var id: String { title }
    }

    public let groups: [Group]
    /// From the `@` to the caret.
    let range: Range<Int>
    private let query: String
    /// The part of the word after the caret.
    private let rest: String

    public var rows: [SDUIMention] { groups.flatMap(\.rows) }

    init?(_ mentions: [SDUIMention], text: String, caret: Int) {
        let head = text.prefix(utf16: caret)
        let typed = head.reversed().prefix(while: Self.isWord)
        let before = head.dropLast(typed.count)
        guard before.last == "@", Self.starts(after: before.dropLast().last) else { return nil }
        let query = String(typed.reversed())
        self.query = query
        groups = [("People", mentions.filter(\.isPerson)), ("Agents", mentions.filter { !$0.isPerson })].compactMap { title, all in
            let rows = Self.matches(query, in: all)
            return rows.isEmpty ? nil : Group(title: title, rows: rows)
        }
        guard !groups.isEmpty else { return nil }
        rest = String(text.dropFirst(head.count).prefix(while: Self.isWord))
        range = before.dropLast().utf16.count..<head.utf16.count
    }

    /// Puts the handle and one space in place of the typed part. A word after the caret stays, unless it is the rest of this handle.
    /// A space that follows is taken over, so the caret stands after it and the next letter does not join the handle.
    public func edit(_ mention: SDUIMention, in text: String) -> (range: Range<Int>, text: String) {
        let completes = !rest.isEmpty && mention.handle.range(of: query + rest, options: [.anchored, .caseInsensitive]) != nil
        let end = range.upperBound + (completes ? rest.utf16.count : 0)
        let spaced = text.dropFirst(text.prefix(utf16: end).count).first == " "
        return (range.lowerBound..<end + (spaced ? 1 : 0), "@" + mention.handle + " ")
    }

    private static func isWord(_ character: Character) -> Bool {
        character.isLetter || character.isNumber || character == "_" || character == "-"
    }

    private static func starts(after character: Character?) -> Bool {
        guard let character else { return true }
        return character.isWhitespace || "([{\"'«“‘".contains(character)
    }

    /// A handle that begins with the word goes before a name that does.
    private static func matches(_ query: String, in all: [SDUIMention]) -> [SDUIMention] {
        guard !query.isEmpty else { return all }
        func begins(_ text: some StringProtocol) -> Bool {
            text.range(of: query, options: [.anchored, .caseInsensitive, .diacriticInsensitive]) != nil
        }
        let byHandle = all.filter { begins($0.handle) }
        return byHandle + all.filter { row in !byHandle.contains(row) && (begins(row.name) || row.name.split(separator: " ").contains(where: begins)) }
    }
}

/// The list of one field while the user types in it.
public struct MentionPick: Equatable, Sendable {
    public private(set) var list: MentionList?
    public private(set) var cursor = 0
    private var closedAt: Int?

    public init() {}

    public var picked: SDUIMention? { list?.rows[cursor] }

    public mutating func typed(_ text: String, from old: String, in mentions: [SDUIMention]) {
        guard !mentions.isEmpty else { return }
        let next = MentionList(mentions, text: text, caret: Self.caret(from: old, to: text))
        if next?.range.lowerBound != closedAt { closedAt = nil }
        list = closedAt == nil ? next : nil
        cursor = 0
    }

    /// The caret left the word. The list opens again only when the user types.
    public mutating func moved(to caret: Int) {
        if let range = list?.range, caret <= range.lowerBound || caret > range.upperBound { list = nil }
    }

    public mutating func step(_ delta: Int) {
        guard let count = list?.rows.count else { return }
        cursor = (cursor + delta + count) % count
    }

    /// The list stays closed for this word.
    public mutating func close() {
        closedAt = list?.range.lowerBound
        list = nil
    }

    /// A return that the text system put into the field while the list was open.
    public static func isReturn(_ text: String, from old: String) -> Bool {
        guard text.utf16.count == old.utf16.count + 1 else { return false }
        return text.prefix(utf16: caret(from: old, to: text)).last == "\n"
    }

    /// Where the caret stands after an edit: at the end of what changed.
    static func caret(from old: String, to text: String) -> Int {
        let (old, new) = (Array(old.utf16), Array(text.utf16))
        let head = zip(old, new).prefix { $0 == $1 }.count
        let tail = zip(old.dropFirst(head).reversed(), new.dropFirst(head).reversed()).prefix { $0 == $1 }.count
        return new.count - tail
    }
}

private extension String {
    func prefix(utf16 count: Int) -> Substring {
        self[..<(Index(utf16Offset: min(max(count, 0), utf16.count), in: self).samePosition(in: self) ?? endIndex)]
    }
}

/// What a client gives to the form that asks a person.
public struct SDUIAskPerson: Sendable, Equatable {
    public static let route = "agents.ask-form"
    /// The client keeps this action for itself: it opens the form and sends nothing.
    public static let action = "askPerson"
    public static let label = "Ask a person…"
    public static let icon = "person"
    private static let maxQuote = 2000

    let session: String?
    let doc: String?

    init?(_ json: JSONValue?) {
        guard let fields = json?.objectValue else { return nil }
        session = fields["session"]?.stringValue
        doc = fields["doc"]?.stringValue
    }

    /// `value` is the value of the action: an object with `quote`, or anything else for no quote.
    public func params(_ value: JSONValue?) -> [String: String] {
        var params: [String: String] = [:]
        params["session"] = session
        params["doc"] = doc
        params["quote"] = value?["quote"]?.stringValue.flatMap(Self.quote)
        return params
    }

    public static func value(_ quote: String?) -> JSONValue {
        quote.flatMap(Self.quote).map { .object(["quote": .string($0)]) } ?? .null
    }

    private static func quote(_ text: String) -> String? {
        let text = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return nil }
        let scalars = text.unicodeScalars
        return scalars.count <= maxQuote ? text : String(String.UnicodeScalarView(scalars.prefix(maxQuote - 1))) + "…"
    }
}

extension SDUINode {
    public var mentions: [SDUIMention] { props["mentions"]?.arrayValue?.compactMap(SDUIMention.init) ?? [] }

    public var askPerson: SDUIAskPerson? { SDUIAskPerson(props["askPerson"]) }
}
