import Foundation

/// A command that waits for the word of the owner (`ui.confirm`). What it says, how hidden marks are written out and how much is too much
/// to show are the same on the Mac and the phone. Each has its own layout.
public struct ConfirmRequest: Decodable, Sendable, Equatable {
    static let textLimit = 200
    static let bodyLimit = 64 << 10
    static let fieldLimit = 10

    public let title: String
    public let workspaceName: String
    public let command: String
    public let args: JSONValue
    public let body: String?
    public let plugin: Bool?
    public let timeoutMs: Int?
    public let session: ConfirmSession?
    public let from: ConfirmSession?
    public let id: String?
    /// The computer that asks. Nil for this Mac. It never comes from the wire.
    public var computer: String?

    private enum CodingKeys: String, CodingKey {
        case title, workspaceName, command, args, body, plugin, timeoutMs, session, from, id
    }

    public init(title: String, workspaceName: String, command: String, args: JSONValue, body: String? = nil, plugin: Bool? = nil, timeoutMs: Int? = nil, session: ConfirmSession? = nil, from: ConfirmSession? = nil, id: String? = nil) {
        self.title = title
        self.workspaceName = workspaceName
        self.command = command
        self.args = args
        self.body = body
        self.plugin = plugin
        self.timeoutMs = timeoutMs
        self.session = session
        self.from = from
        self.id = id
    }

    public var question: String {
        let title = Self.capped(title)
        if plugin == true { return "\(title)?" }
        return "Allow agent to \(title.prefix(1).lowercased() + title.dropFirst())?"
    }

    /// Each argument in full.
    public var arguments: [(name: String, value: String)] {
        values.map { (Self.clean($0.name), Self.clean($0.value)) }
    }

    public var displayBody: String? {
        body.map { Self.clean($0, lines: true) }
    }

    /// False when something would be cut: then nobody is asked.
    public var fitsDisplay: Bool {
        (body?.unicodeScalars.count ?? 0) <= Self.bodyLimit && values.count <= Self.fieldLimit && values.allSatisfy { $0.value.count <= Self.textLimit }
    }

    public static func capped(_ text: String) -> String {
        let out = clean(text)
        return out.count > textLimit ? String(out.prefix(textLimit)) + "…" : out
    }

    /// Marks that hide or turn text are written out.
    public static func clean(_ text: String, lines: Bool = false) -> String {
        var out = ""
        for scalar in text.unicodeScalars {
            switch scalar {
            case "\n" where lines, "\t" where lines: out.unicodeScalars.append(scalar)
            case "\n": out += "\\n"
            case "\r": out += "\\r"
            case "\t": out += "\\t"
            case _ where [.control, .format, .lineSeparator, .paragraphSeparator].contains(scalar.properties.generalCategory):
                out += "\\u{\(String(scalar.value, radix: 16))}"
            default:
                out.unicodeScalars.append(scalar)
            }
        }
        return out
    }

    private var values: [(name: String, value: String)] {
        switch args {
        case .null: []
        case .object(let fields): fields.sorted { $0.key < $1.key }.map { ($0.key, Self.text($0.value)) }
        default: [("Args (not an object)", Self.text(args))]
        }
    }

    private static func text(_ value: JSONValue) -> String {
        if let text = value.stringValue { return text }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return (try? encoder.encode(value)).map { String(decoding: $0, as: UTF8.self) } ?? ""
    }
}

public struct ConfirmSession: Decodable, Sendable, Equatable {
    public let id: String
    public let title: String
    public let workspaceName: String

    public init(id: String, title: String, workspaceName: String) {
        self.id = id
        self.title = title
        self.workspaceName = workspaceName
    }
}
