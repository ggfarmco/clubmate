import Foundation

import ClubmateProtocol

public struct SDUIAttachment: Sendable, Equatable, Identifiable {
    public let key: String?
    public let kind: String
    public let path: String
    public let startLine: Int?
    public let endLine: Int?
    public let context: Bool
    public let removable: Bool

    public var id: String { key ?? "\(kind):\(path):\(startLine ?? 0)-\(endLine ?? 0)" }

    public var icon: String {
        switch kind {
        case "review": "arrow.triangle.branch"
        case "page": "doc.text"
        case "file": "doc"
        default: "paperclip"
        }
    }

    public var label: String {
        if kind == "review" || kind == "page" { return path }
        if kind == "file" { return (path as NSString).lastPathComponent }
        if kind == "image" { return path.isEmpty || path == "image" ? "Image" : "Image · \(path)" }
        guard kind == "selection", let startLine else { return "@ \(path)" }
        guard let endLine, endLine != startLine else { return "\(path) · line \(startLine)" }
        return "\(path) · lines \(startLine)–\(endLine)"
    }

    public var tooltip: String {
        kind == "file" || kind == "selection" ? path : label
    }

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let kind = fields["kind"]?.stringValue, let path = fields["path"]?.stringValue else { return nil }
        key = fields["id"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 }
        self.kind = kind
        self.path = path
        startLine = fields["startLine"]?.numberValue.map(Int.init)
        endLine = fields["endLine"]?.numberValue.map(Int.init)
        context = fields["context"]?.boolValue ?? false
        removable = fields["removable"]?.boolValue ?? false
    }
}

public struct SDUIPlanEntry: Sendable, Equatable {
    public let content: String
    public let status: PlanStatus

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let content = fields["content"]?.stringValue else { return nil }
        self.content = content
        status = PlanStatus(fields["status"]?.stringValue)
    }
}

public struct SDUIGateGroup: Sendable, Equatable {
    public let title: String
    public let findings: [String]
    public let deferred: [String]

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let title = fields["title"]?.stringValue else { return nil }
        self.title = title
        findings = fields["findings"]?.arrayValue?.compactMap(\.stringValue) ?? []
        deferred = fields["deferred"]?.arrayValue?.compactMap(\.stringValue) ?? []
    }
}

public struct SDUIGateMessage: Sendable, Equatable {
    public let groups: [SDUIGateGroup]
    public let tail: String?
    public let captionTitles: Bool

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let groups = fields["groups"]?.arrayValue?.compactMap(SDUIGateGroup.init), !groups.isEmpty else { return nil }
        self.groups = groups
        tail = fields["tail"]?.stringValue
        captionTitles = fields["titleTone"]?.stringValue == "caption"
    }
}

public struct SDUIToolBody: Sendable, Hashable {
    public enum Format: String, Sendable {
        case diff
        case text
        case terminal
    }

    public let format: Format
    public let text: String

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let text = fields["text"]?.stringValue else { return nil }
        format = fields["format"]?.stringValue.flatMap(Format.init) ?? .text
        self.text = text
    }

    @MainActor private static var memo: [SDUIToolBody: [DiffLine]] = [:]
    private static let memoLimit = 64

    @MainActor public var lines: [DiffLine] {
        if let cached = Self.memo[self] { return cached }
        let lines = format == .diff ? DiffLine.parse(text) : DiffLine.parse(text).map { DiffLine(text: $0.text, kind: .context) }
        if Self.memo.count >= Self.memoLimit { Self.memo.removeAll() }
        Self.memo[self] = lines
        return lines
    }

    @MainActor private static var filesMemo: [SDUIToolBody: [DiffFile]] = [:]

    @MainActor public var files: [DiffFile] {
        if let cached = Self.filesMemo[self] { return cached }
        let files = DiffFile.parse(text)
        if Self.filesMemo.count >= Self.memoLimit { Self.filesMemo.removeAll() }
        Self.filesMemo[self] = files
        return files
    }
}

public struct SDUICardAction: Sendable, Equatable, Identifiable {
    public let action: String
    public let label: String
    public let icon: String?
    public let value: JSONValue

    public var id: String { action }

    init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let action = fields["action"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        self.action = action
        self.label = label
        icon = fields["icon"]?.stringValue
        value = fields["value"] ?? .null
    }
}

public struct SDUIPermissionOption: Sendable, Equatable, Identifiable {
    public let id: String
    public let label: String
    public let kind: PermissionKind
    public let shortcut: KeyCombo?
    public let short: String?
    public let tone: String?
    public let menu: Bool
    public let rule: String?
    public let scope: String?
    public let workspace: String?

    public var confirms: Bool { kind == .allowAlways }

    public init(id: String, label: String, kind: PermissionKind, shortcut: String? = nil, short: String? = nil, tone: String? = nil, menu: Bool = false, rule: String? = nil, scope: String? = nil, workspace: String? = nil) {
        self.id = id
        self.label = label
        self.kind = kind
        self.shortcut = shortcut.flatMap(KeyCombo.init)
        self.short = short
        self.tone = tone
        self.menu = menu
        self.rule = rule
        self.scope = scope
        self.workspace = workspace
    }

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let id = fields["id"]?.stringValue, let label = fields["label"]?.stringValue else { return nil }
        let text = { (key: String) in fields[key]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
        self.init(id: id, label: label, kind: PermissionKind(fields["kind"]?.stringValue), shortcut: text("shortcut"), short: text("short"), tone: text("tone"), menu: fields["menu"]?.boolValue ?? false, rule: text("rule"), scope: text("scope"), workspace: text("workspace"))
    }
}

public struct SDUIPicker: Sendable, Equatable, Identifiable {
    public let id: String
    public let title: String?
    public let help: String?
    public let value: String
    public let options: [SDUIOption]
    public let toggle: Bool
    public let section: String?

    public var isOn: Bool {
        value == "true"
    }

    public var current: String {
        options.first { $0.value == value }?.label ?? value
    }

    public var label: String {
        guard let title else { return current }
        return "\(title): \(current)"
    }

    public static func sections(_ pickers: [SDUIPicker]) -> [SDUIPickerSection] {
        var out: [SDUIPickerSection] = []
        for picker in pickers {
            let title = picker.section ?? ""
            if let i = out.firstIndex(where: { $0.title == title }) {
                out[i].pickers.append(picker)
            } else {
                out.append(SDUIPickerSection(title: title, pickers: [picker]))
            }
        }
        return out
    }

    init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let id = fields["id"]?.stringValue, let value = fields["value"]?.stringValue else { return nil }
        self.id = id
        title = fields["title"]?.stringValue
        help = fields["help"]?.stringValue
        self.value = value
        options = fields["options"]?.arrayValue?.compactMap(SDUIOption.init) ?? []
        toggle = fields["toggle"]?.boolValue ?? false
        section = fields["section"]?.stringValue
    }
}

public struct SDUIPickerSection: Sendable, Equatable, Identifiable {
    public let title: String
    public var pickers: [SDUIPicker]

    public var id: String { title }
}

public struct ComposerChipPart: Sendable, Equatable {
    public let text: String
    public let nonDefault: Bool

    init?(_ json: JSONValue) {
        guard let fields = json.objectValue, let text = fields["text"]?.stringValue else { return nil }
        self.text = text
        nonDefault = fields["nonDefault"]?.boolValue ?? false
    }
}

extension SDUINode {
    public var toolKind: ToolKind {
        ToolKind(string("kind"))
    }

    public var toolStatus: ToolStatus {
        ToolStatus(string("status"))
    }

    public var messageRole: MessageRole {
        MessageRole(string("role"))
    }

    public var toolStatusWord: String? {
        string("statusWord")
    }

    public var toolStatusIcon: String? {
        string("statusIcon")
    }

    public var toolSlotWait: String? {
        string("slotWait")
    }

    public var toolSlotHeld: (title: String, session: String?, rest: String)? {
        guard let held = props["slotHeld"]?.objectValue, let title = held["title"]?.stringValue else { return nil }
        return (title, held["session"]?.stringValue, held["rest"]?.stringValue ?? "")
    }

    public var handoffTo: String? {
        props["handoff"]?.objectValue.map { $0["to"]?.stringValue ?? "" }
    }

    public var gateMessage: SDUIGateMessage? {
        props["gate"].flatMap(SDUIGateMessage.init)
    }

    public func attachments() -> [SDUIAttachment] {
        props["attachments"]?.arrayValue?.compactMap(SDUIAttachment.init) ?? []
    }

    public func planEntries() -> [SDUIPlanEntry] {
        props["entries"]?.arrayValue?.compactMap(SDUIPlanEntry.init) ?? []
    }

    public func toolBody() -> SDUIToolBody? {
        props["body"].flatMap(SDUIToolBody.init)
    }

    public func cardActions() -> [SDUICardAction] {
        props["actions"]?.arrayValue?.compactMap(SDUICardAction.init) ?? []
    }

    public func permissionOptions() -> [SDUIPermissionOption] {
        props["options"]?.arrayValue?.compactMap(SDUIPermissionOption.init) ?? []
    }

    public func composerCommands() -> [ComposerCommand] {
        props["commands"]?.arrayValue?.compactMap(ComposerCommand.init) ?? []
    }

    public func modes() -> [SDUIOption] {
        props["modes"]?.arrayValue?.compactMap(SDUIOption.init) ?? []
    }

    public func pickers() -> [SDUIPicker] {
        props["pickers"]?.arrayValue?.compactMap(SDUIPicker.init) ?? []
    }

    public func composerChip() -> [ComposerChipPart] {
        props["chip"]?.arrayValue?.compactMap(ComposerChipPart.init) ?? []
    }

    public func attachKinds() -> [String] {
        props["attach"]?.arrayValue?.compactMap(\.stringValue) ?? []
    }
}
