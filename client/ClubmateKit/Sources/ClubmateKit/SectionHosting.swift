public struct SectionTarget: Equatable, Sendable {
    public let section: String
    public let tab: String?
    public let slot: String

    public init(section: String, tab: String?, slot: String) {
        self.section = section
        self.tab = tab
        self.slot = slot
    }
}

public enum SectionHosting {
    public static func rail(_ sections: [SectionInfo]) -> [SectionInfo] {
        sections.filter { $0.rail && host(of: $0, in: sections) == nil }
    }

    public static func railKeys(_ sections: [SectionInfo]) -> [String: String] {
        Dictionary(uniqueKeysWithValues: rail(sections).prefix(9).enumerated().map { ($1.id, "⌘\($0 + 1)") })
    }

    public static func hosted(_ sections: [SectionInfo]) -> [SectionInfo] {
        sections.filter { host(of: $0, in: sections) != nil }
    }

    public static func resolve(_ id: String, slot: String, in sections: [SectionInfo]) -> SectionTarget? {
        guard let section = sections.first(where: { $0.id == id }) else { return nil }
        guard let host = host(of: section, in: sections) else { return SectionTarget(section: id, tab: nil, slot: slot) }
        let suffix = slot.hasPrefix("\(id).") ? String(slot.dropFirst(id.count + 1)) : ""
        if section.slots.contains(suffix) { return SectionTarget(section: host, tab: slot, slot: "\(host).sidebar") }
        let mapped = suffix == "sidebar" || suffix == "main" ? "\(host).\(suffix)" : slot
        return SectionTarget(section: host, tab: "\(id).sidebar", slot: mapped)
    }

    public static func section(ofSlot slot: String, in ids: [String]) -> String? {
        let known = ids.filter { slot.hasPrefix("\($0).") }.max { $0.count < $1.count }
        guard let section = known ?? slot.split(separator: ".", maxSplits: 1).first.map(String.init), !section.isEmpty else { return nil }
        return section
    }

    private static func host(of section: SectionInfo, in sections: [SectionInfo]) -> String? {
        guard let host = section.host, host != section.id, sections.contains(where: { $0.id == host && $0.host == nil }) else { return nil }
        return host
    }
}

extension SDUINode {
    public var hasTextField: Bool {
        type == "textField" || children.contains { $0.hasTextField }
    }

    public var firstTextFieldID: String? {
        if type == "textField" { return id }
        return children.lazy.compactMap(\.firstTextFieldID).first
    }

    public var hasComposer: Bool {
        type == "composer" || type != "transcript" && children.contains { $0.hasComposer }
    }

    public var firstTabs: SDUINode? {
        type == "tabs" ? self : children.lazy.compactMap(\.firstTabs).first
    }

    public var hasPageDocument: Bool {
        type == "document" && string("size") != "fit" || children.contains { $0.hasPageDocument }
    }

    public var hasAskDocument: Bool {
        isAskDocument || children.contains { $0.isAskDocument }
    }

    private var isAskDocument: Bool {
        type == "document" && string("kind") == "ask"
    }

    public var leadingHeader: SDUINode? {
        type == "header" ? self : children.first?.leadingHeader
    }

    public var firstHeader: SDUINode? {
        type == "header" ? self : children.lazy.compactMap(\.firstHeader).first
    }
}
