import Foundation

import CompanionKit

enum WikiFixture {
    static let chat = WikiPluginInfo.id + ".chat"

    static var on: Bool {
        FixtureFlags.bool(forKey: "wiki")
    }

    static let section = JSONValue.object(["id": .string(WikiPluginInfo.id), "title": .string("Wiki"), "icon": .string("book"), "order": .number(40), "scope": .string("workspace"), "autoNew": .bool(false), "plugin": .string(WikiPluginInfo.id)])

    static func gone(_ id: String?) -> Bool {
        id != nil && FixtureFlags.string(forKey: "wikiGone") == id
    }

    static func locate(_ path: String) -> JSONValue {
        guard let page = FixtureBook.wikiPage(at: path) else { return .object([:]) }
        return .object(["id": .string(page.id), "path": .string(path), "title": .string(page.title)])
    }

    private static func node(_ type: String, _ id: String? = nil, _ props: [String: JSONValue] = [:], _ children: [JSONValue] = []) -> JSONValue {
        var fields: [String: JSONValue] = ["type": .string(type)]
        if let id { fields["id"] = .string(id) }
        if !props.isEmpty { fields["props"] = .object(props) }
        if !children.isEmpty { fields["children"] = .array(children) }
        return .object(fields)
    }

    static var chatPicker: JSONValue {
        func row(_ id: String, _ label: String, _ caption: String, icon: String = "checkmark.circle", tone: String? = nil, badge: String? = nil) -> JSONValue {
            var fields: [String: JSONValue] = ["id": .string(id), "label": .string(label), "caption": .string(caption), "icon": .string(icon)]
            if let tone { fields["tone"] = .string(tone) }
            if let badge { fields["badge"] = .string(badge) }
            return .object(fields)
        }
        let items = JSONValue.array([
            .object(["id": .string("suggested"), "label": .string("Suggested"), "section": .bool(true)]),
            row("agt_chat_1", "Rate-limit notifications", "last used here · 1 h", icon: "play.circle", tone: "accent"),
            .object(["id": .string("open-in"), "label": .string("Open in shop"), "detail": .string("3"), "section": .bool(true)]),
            row("agt_chat_2", "Wiki: document review flow", "docs/wiki · 12 min", icon: "exclamationmark.circle", tone: "warning", badge: "needs you"),
            row("agt_chat_3", "Fix flaky land gate test", "main · 25 min"),
            row("agt_chat_4", "Port cron to the detail pattern", "docs/design-brief · 2 h"),
        ])
        let list = node("list", "chat/sessions", ["action": .string("chatPick"), "focus": .string("agt_chat_1"), "items": items, "filter": .object(["placeholder": .string("Filter sessions"), "minRows": .number(10)])])
        let add = node("button", "chat/new", ["label": .string("New session"), "icon": .string("plus"), "variant": .string("secondary"), "action": .string("chatNew"), "hint": .string("n"), "keyCap": .bool(true), "fill": .bool(true)])
        let note = node("text", nil, ["text": .string("Closed sessions stay in Agents"), "style": .string("muted")])
        let foot = node("stack", nil, ["direction": .string("vertical"), "gap": .number(6), "inset": .string("foot")], [add, note])
        let header = node("stack", nil, ["direction": .string("horizontal"), "gap": .number(8), "inset": .string("bar"), "notes": .bool(true)], [
            node("text", nil, ["text": .string("Chat"), "style": .string("strong")]),
            node("text", nil, ["text": .string("· pick a session"), "style": .string("muted"), "lines": .number(1)]),
            node("spacer"),
            hide,
        ])
        return node("keys", "chat/picker", ["keys": .array([.string("n")]), "action": .string("chatNew"), "hints": .string("↩ open · ↑↓ j k move · N new · / filter")], [node("stack", nil, ["direction": .string("vertical")], [header, list, node("divider"), foot])])
    }

    private static var hide: JSONValue {
        node("button", "chat/hide", ["label": .string("Hide chat"), "icon": .string("sidebar.right"), "variant": .string("ghost"), "iconOnly": .bool(true), "hint": .string("cmd+b"), "clientAction": .string("hideChat")])
    }

    static func chatSession() -> JSONValue {
        let back = node("button", "chat/back", ["label": .string("All sessions"), "icon": .string("chevron.left"), "variant": .string("ghost"), "action": .string("chatBack"), "shortcut": .string("cmd+["), "iconOnly": .bool(true), "keyCap": .bool(true)])
        let title = node("text", nil, ["text": .string("Rate-limit notifications"), "style": .string("strong"), "lines": .number(1)])
        let head = node("stack", nil, ["direction": .string("horizontal"), "gap": .number(8), "inset": .string("bar")], [back, node("divider"), node("icon", nil, ["name": .string("circle.fill")]), title, node("spacer"), hide])
        let message = node("message", "agt_chat_1/msg/agent/1", ["role": .string("agent"), "text": .string("I can add a paragraph under Send about a closed opener.")])
        let transcript = node("transcript", "agt_chat_1", [:], [message])
        let composer = node("composer", "agt_chat_1/composer", ["attachments": .array([]), "context": .string("Context")])
        return node("stack", nil, ["direction": .string("vertical")], [head, transcript, composer])
    }
}
