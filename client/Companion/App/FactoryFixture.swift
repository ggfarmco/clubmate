import Foundation

import CompanionKit

enum FactoryFixture {
    static let entry = "fc_00000000000000c1"
    static let asking = "agt_00000000000000c2"
    static let working = "agt_00000000000000c3"
    static let board = "board:fb_1"
    static var on: Bool {
        FixtureFlags.bool(forKey: "factory")
    }

    static let section = JSONValue.object(["id": .string(FactoryPluginInfo.id), "title": .string("Factory"), "icon": .string("building.2"), "order": .number(36), "scope": .string("workspace"), "autoNew": .bool(false), "plugin": .string(FactoryPluginInfo.id)])

    static func owns(_ id: String?) -> Bool {
        id == entry || id == asking
    }

    /// The page of the sample card under `-factorySimple`: a question of an agent and how many answers the computer got.
    static func question(_ route: String, _ params: JSONValue?) -> JSONValue? {
        guard FixtureFlags.bool(forKey: "factorySimple"), route == "factory.card", params?["card"]?.stringValue == entry else { return nil }
        func node(_ type: String, _ id: String, _ props: [String: JSONValue], _ children: [JSONValue] = []) -> JSONValue {
            .object(["type": .string(type), "id": .string(id), "props": .object(props), "children": .array(children)])
        }
        let options = [("one", "One shared package"), ("list", "Share only the list")].map { JSONValue.object(["value": .string($0.0), "label": .string($0.1)]) }
        let ask = node("ask", answer, ["action": .string("answerSend"), "needsAny": .array([.string(answer + "/f/0")])], [
            node("text", answer + "/title", ["text": .string("Shared code"), "style": .string("strong")]),
            node("choice", answer + "/f/0", ["style": .string("radio"), "options": .array(options)]),
            node("stack", answer + "/buttons", ["direction": .string("horizontal")], [node("button", answer + "/send", ["label": .string("Send"), "variant": .string("primary")])]),
        ])
        let tree = node("scroll", "$", [:], [node("stack", "page", ["direction": .string("vertical")], [ask, node("text", "sent", ["text": .string(sent(0))])])])
        return .object(["tree": tree, "meta": .object(["title": .string("#12 Add a login")])])
    }

    /// Each question has its own id: the app keeps what was picked under it.
    static let answer = "answer/" + UUID().uuidString

    /// The question leaves the page with the first answer. The line counts each one that came.
    static func answered(_ count: Int, sub: String) -> ChannelNotification {
        let line = JSONValue.object(["op": .string("set"), "id": .string("sent"), "props": .object(["text": .string(sent(count))])])
        let gone = JSONValue.object(["op": .string("remove"), "id": .string(answer)])
        return ChannelNotification(method: "ui.frame", params: .object(["sub": .string(sub), "epoch": .string("fixture"), "base": .number(Double(count)), "rev": .number(Double(count + 1)), "ops": .array(count == 1 ? [line, gone] : [line])]))
    }

    private static func sent(_ count: Int) -> String { "Answers sent: \(count)" }

    static func sessions(_ template: [String: JSONValue], stamp: (TimeInterval) -> JSONValue) -> [[String: JSONValue]] {
        func record(_ id: String, _ title: String, status: String, group: String, ago: TimeInterval, _ extra: [String: JSONValue]) -> [String: JSONValue] {
            var fields = template
            for key in ["pending", "pendingSummary", "question", "parentSession", "needsYou", "needsYouSince", "activity", "turnStartedAt", "inboxKey", "rowWord", "rowLine", "rowTone", "landing", "openCount"] { fields[key] = nil }
            fields["id"] = .string(id)
            fields["title"] = .string(title)
            fields["status"] = .string(status)
            fields["group"] = .string(group)
            fields["asks"] = .bool(false)
            fields["worktree"] = .string("/Users/me/src/clubmate/.worktrees/feat/login")
            fields["createdAt"] = stamp(ago + 1_800)
            fields["updatedAt"] = stamp(ago)
            return fields.merging(extra) { $1 }
        }
        let since = stamp(600)
        let cardField = JSONValue.object(["board": .string("fb_1"), "boardTitle": .string("Product"), "id": .string(entry), "number": .number(12), "title": .string("Add a login"), "role": .string("Developer"), "step": .string("develop"), "stepTitle": .string("Develop")])
        return [
            record(entry, "#12 Add a login", status: "waiting", group: "needsYou", ago: 600, [
                "kind": .string("card"), "home": .string(FactoryPluginInfo.id), "label": .string("Product"), "needsYou": .bool(true), "needsYouSince": since,
                "pendingSummary": .object(["kind": .string("question"), "text": .string("Answer on the Mac · Waits for your approval"), "at": since]),
                "inboxKey": .string("0 " + (since.stringValue ?? "") + " " + entry), "card": cardField, "worktree": .string(""),
            ]),
            record(asking, "Develop: Add a login", status: "waiting", group: "needsYou", ago: 300, [
                "rowUnder": .string(entry), "nestUnder": .string(entry), "rowWord": .string(AgentSession.asksWord), "rowLine": .string(AgentSession.asksWord),
                "card": cardField, "needsYou": .bool(true), "needsYouSince": stamp(300),
                "pendingSummary": .object(["kind": .string("question"), "text": .string("Which login provider?"), "at": stamp(300)]),
            ]),
            record(working, "Review: Add a login", status: "running", group: "running", ago: 20, [
                "turnStartedAt": stamp(200), "card": cardField,
            ]),
        ]
    }
}

/// The answers that came to the sample card, and the screen that shows it.
actor FactoryAnswers {
    private var count = 0
    private var sub = ""

    func opened(_ sub: String) { self.sub = sub }

    func next() -> ChannelNotification {
        count += 1
        return FactoryFixture.answered(count, sub: sub)
    }
}
