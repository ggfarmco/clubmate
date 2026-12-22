import Foundation

import ClubmateProtocol

public struct PermissionOption: Decodable, Sendable, Equatable, Identifiable {
    public let optionId: String
    public let name: String
    public let kind: PermissionKind

    public var id: String { optionId }

    public static func ordered(_ options: [PermissionOption]) -> [PermissionOption] {
        let rank: [PermissionKind] = [.allowOnce, .allowAlways, .rejectOnce, .rejectAlways]
        return options.enumerated().sorted { a, b in
            let ra = rank.firstIndex(of: a.element.kind) ?? rank.count, rb = rank.firstIndex(of: b.element.kind) ?? rank.count
            return ra == rb ? a.offset < b.offset : ra < rb
        }.map(\.element)
    }
}

public struct PermissionOutcome: Decodable, Sendable, Equatable {
    public let outcome: PermissionOutcomeKind
    public let optionId: String?
}

public struct PermissionCardContent: Decodable, Sendable, Equatable {
    public struct Option: Decodable, Sendable, Equatable, Identifiable {
        public let id: String
        public let label: String
        public let kind: PermissionKind
        public var shortcut: String?
        public var menu = false
        public var rule: String?
        public var scope: String?
        public var workspace: String?
        public var confirmTitle: String?
        public var confirmText: String?

        public init(id: String, label: String, kind: PermissionKind, menu: Bool = false) {
            self.id = id
            self.label = label
            self.kind = kind
            self.menu = menu
        }

        enum CodingKeys: String, CodingKey {
            case id, label, kind, shortcut, menu, rule, scope, workspace, confirmTitle, confirmText
        }

        public init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            id = try c.decode(String.self, forKey: .id)
            label = try c.decodeIfPresent(String.self, forKey: .label) ?? id
            kind = try c.decodeIfPresent(PermissionKind.self, forKey: .kind) ?? .other
            shortcut = try c.decodeIfPresent(String.self, forKey: .shortcut)
            menu = try c.decodeIfPresent(Bool.self, forKey: .menu) ?? false
            rule = try c.decodeIfPresent(String.self, forKey: .rule).flatMap { $0.isEmpty ? nil : $0 }
            scope = try c.decodeIfPresent(String.self, forKey: .scope).flatMap { $0.isEmpty ? nil : $0 }
            workspace = try c.decodeIfPresent(String.self, forKey: .workspace).flatMap { $0.isEmpty ? nil : $0 }
            confirmTitle = try c.decodeIfPresent(String.self, forKey: .confirmTitle).flatMap { $0.isEmpty ? nil : $0 }
            confirmText = try c.decodeIfPresent(String.self, forKey: .confirmText).flatMap { $0.isEmpty ? nil : $0 }
        }
    }

    public let title: String
    public let command: String?
    public let caption: String?
    public let options: [Option]
    public let note: String?

    enum CodingKeys: String, CodingKey {
        case title, command, caption, options, note
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        command = try c.decodeIfPresent(String.self, forKey: .command).flatMap { $0.isEmpty ? nil : $0 }
        caption = try c.decodeIfPresent(String.self, forKey: .caption).flatMap { $0.isEmpty ? nil : $0 }
        options = try c.decodeIfPresent([Option].self, forKey: .options) ?? []
        note = try c.decodeIfPresent(String.self, forKey: .note).flatMap { $0.isEmpty ? nil : $0 }
    }

    public var buttons: [Option] {
        options.filter { !$0.menu }
    }

    public var menu: [Option] {
        options.filter(\.menu)
    }
}

public struct PermissionRequest: Sendable, Equatable {
    public let id: String
    public let toolCall: ToolCall
    public let options: [PermissionOption]
    public let outcome: PermissionOutcome?
    public let answeredAt: Date?
    public var card: PermissionCardContent?

    public var answer: String? {
        guard let outcome else { return nil }
        if outcome.outcome == .cancelled { return "Cancelled" }
        return options.first { $0.optionId == outcome.optionId }?.name ?? outcome.optionId
    }
}

public struct Notice: Sendable, Equatable {
    public struct AFK: Decodable, Sendable, Equatable {
        public let detail: String
        public var remove: String?
    }

    public let title: String
    public let description: String
    public var path: String?
    public var afk: AFK?
}
