import Foundation

import ClubmateProtocol

public struct SettingsText: Equatable, Sendable {
    public let text: String
    public let tone: String?

    public init(_ text: String, tone: String? = nil) {
        self.text = text
        self.tone = tone
    }
}

public struct SettingsTreeRow: Equatable, Sendable {
    public let anchor: String?
    public let title: String
    public let caption: [SettingsText]
    public let extra: [SDUINode]
    public let radio: SDUINode?
    public let controls: [SDUINode]
    public let indented: Bool
    public let keywords: String

    public var safe: Bool {
        guard let first = radio ?? controls.first else { return false }
        return first.string("variant") != "danger" && first.confirmation() == nil
    }
}

public struct SettingsBanner: Equatable, Sendable {
    public let icon: String
    public let title: String
    public let caption: [SettingsText]
    public let extra: [SDUINode]
}

public enum SettingsItem: Equatable, Sendable {
    case row(SettingsTreeRow)
    case banner(SettingsBanner)
    case other(SDUINode)
}

public struct SettingsSection: Equatable, Sendable {
    public enum Kind: Equatable, Sendable {
        case main
        case group
        case loose
    }

    public let kind: Kind
    public let id: String
    public let title: String
    public let summary: String
    public let items: [SettingsItem]
    public var sheet: SDUINode?

    public var rows: [SettingsTreeRow] {
        items.compactMap { if case .row(let row) = $0 { row } else { nil } }
    }
}

public enum SettingsTree {
    public static func sections(_ tree: SDUINode) -> [SettingsSection] {
        guard tree.type == "stack", tree.string("direction") != "horizontal" else {
            return [SettingsSection(kind: .loose, id: "", title: "", summary: "", items: items(tree))]
        }
        var out: [SettingsSection] = []
        var loose: [SettingsItem] = []
        func flush() {
            guard !loose.isEmpty else { return }
            out.append(SettingsSection(kind: .loose, id: "", title: "", summary: "", items: loose))
            loose = []
        }
        for child in tree.children {
            if let kind = kind(child) {
                flush()
                out.append(SettingsSection(kind: kind, id: child.id ?? "", title: child.string("title") ?? "", summary: child.string("summary") ?? "", items: child.children.flatMap { items($0) }))
            } else if child.type == "sheet", let last = out.indices.last, loose.isEmpty {
                out[last].sheet = child
            } else {
                loose += items(child)
            }
        }
        flush()
        return out
    }

    private static func kind(_ node: SDUINode) -> SettingsSection.Kind? {
        guard node.type == "stack" else { return nil }
        switch node.string("section") {
        case "main": return .main
        case "group": return .group
        default: return nil
        }
    }

    private static func items(_ node: SDUINode, indented: Bool = false) -> [SettingsItem] {
        if node.type == "radio" { return radio(node, controls: [], in: node, indented: indented) }
        if node.type == "button" {
            return [.row(row(node, title: "", caption: [], extra: [], controls: [node], indented: indented))]
        }
        guard node.type == "stack" else { return [.other(node)] }
        guard node.string("direction") == "horizontal" else {
            return node.children.flatMap { items($0, indented: indented) }
        }
        guard let first = node.children.first else { return [] }
        let rest = Array(node.children.dropFirst())
        if first.type == "radio" {
            return radio(first, controls: rest.filter { $0.type != "spacer" }, in: node, indented: indented)
        }
        guard rest.count == 1, let last = rest.first else { return [.other(node)] }
        if first.type == "icon", let icon = first.string("name"), let texts = label(last) {
            return [.banner(SettingsBanner(icon: icon, title: texts.title, caption: texts.caption, extra: texts.extra))]
        }
        guard let texts = label(first) else { return [.other(node)] }
        return [.row(row(node, title: texts.title, caption: texts.caption, extra: texts.extra, controls: last.type == "spacer" ? [] : [last], indented: indented))]
    }

    private static func radio(_ radio: SDUINode, controls: [SDUINode], in node: SDUINode, indented: Bool) -> [SettingsItem] {
        let texts = radio.children.filter { $0.type == "text" }
        let head = row(node, title: radio.string("label") ?? "", caption: texts.map(text), extra: [], radio: radio, controls: controls, indented: indented)
        return [.row(head)] + radio.children.filter { $0.type != "text" }.flatMap { items($0, indented: true) }
    }

    private static func row(_ node: SDUINode, title: String, caption: [SettingsText], extra: [SDUINode], radio: SDUINode? = nil, controls: [SDUINode], indented: Bool) -> SettingsTreeRow {
        SettingsTreeRow(anchor: node.id ?? radio?.id ?? controls.first?.id, title: title, caption: caption, extra: extra, radio: radio, controls: controls, indented: indented, keywords: node.string("keywords") ?? "")
    }

    private static func label(_ node: SDUINode) -> (title: String, caption: [SettingsText], extra: [SDUINode])? {
        guard node.type == "stack", node.string("direction") != "horizontal", let first = node.children.first, first.type == "text",
              let title = first.string("text") else { return nil }
        let rest = node.children.dropFirst()
        return (title, rest.filter { $0.type == "text" }.map(text), rest.filter { $0.type != "text" })
    }

    private static func text(_ node: SDUINode) -> SettingsText {
        SettingsText(node.string("text") ?? "", tone: node.string("tone"))
    }
}
