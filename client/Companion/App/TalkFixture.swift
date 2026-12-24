import Foundation

import CompanionKit

enum TalkFixture {
    static let chat = "agt_00000000000000f1"
    static let entry = "fc_00000000000000f2"
    private static let request = "fr_00000000000000f3"

    static var stage: String? { FixtureFlags.string(forKey: "talkFixture") }

    private static func object(_ pairs: [String: String]) -> JSONValue { .object(pairs.mapValues(JSONValue.string)) }

    static func sessions(_ template: [String: JSONValue], stamp: (TimeInterval) -> JSONValue) -> [[String: JSONValue]] {
        guard let stage else { return [] }
        var fields = template
        for key in ["pending", "pendingSummary", "question", "parentSession", "needsYou", "needsYouSince", "activity", "turnStartedAt", "inboxKey", "rowWord", "rowLine", "rowTone", "landing", "openCount", "configOptions"] { fields[key] = nil }
        let merge = stage == "pr"
        let card = JSONValue.object(["board": .string("fb_1"), "boardTitle": .string("Shop"), "id": .string(entry), "number": .number(12), "title": .string("Guest checkout"), "step": .string(merge ? "merge" : "review"), "stepTitle": .string(merge ? "Merge" : "Design review")])
        let words = stage == "before" ? "Claude needs a reply" : "Note ready"
        let since = stamp(720)
        let row = fields.merging([
            "id": .string(entry), "title": .string("#12 Guest checkout without an account"), "status": .string("waiting"), "group": .string("needsYou"), "worktree": .string(""),
            "kind": .string("card"), "home": .string(FactoryPluginInfo.id), "label": .string("Shop"), "needsYou": .bool(true), "needsYouSince": since,
            "pendingSummary": .object(["kind": .string("question"), "text": .string(words), "at": since]), "card": card,
            "inboxKey": .string("0 " + (since.stringValue ?? "") + " " + entry),
            "talk": .object(["session": .string(chat), "state": .string(stage == "before" ? "asks" : "ready"), "since": since]),
        ]) { $1 }
        let session = fields.merging([
            "id": .string(chat), "title": .string("#12 Discussion"), "status": .string(stage == "over" ? "closed" : "idle"), "group": .string(stage == "over" ? "closed" : "done"), "asks": .bool(false),
            "createdAt": stamp(1_800), "updatedAt": stamp(60), "modeLabel": .string("Discussion only"), "rowUnder": .string(entry), "nestUnder": .string(entry), "cardDiscussion": talk(stage, card: card),
        ]) { $1 }
        return stage == "over" ? [session.merging(["rowUnder": .null, "nestUnder": .null]) { $1 }] : [row, session]
    }

    private static func talk(_ stage: String, card: JSONValue) -> JSONValue {
        var out: [String: JSONValue] = ["card": card, "request": .string(request)]
        if stage == "over" {
            out["over"] = .string("You sent #12 back to Designer at 14:58")
            return .object(out)
        }
        out["wait"] = .string("#12 waits at Design review · Timer paused")
        out["places"] = .array([object(["id": "design", "title": "Designer", "route": "Design review → you decide"]), object(["id": "plan", "title": "Architect", "worker": "Archie", "route": "Architecture review → Design review → you decide", "rounds": "2 of 3 rounds used"])])
        out["earlier"] = .array([object(["id": "analyst", "title": "Analyst", "route": "Starts from the beginning"])])
        let end = object(["id": "end", "label": "End discussion"])
        out["ways"] = .array([end])
        guard stage != "before" else { return .object(out) }
        let long = "Keep the phone field, but make it optional. Say next to the field why it is there: the courier calls when the address is not clear.\n\nWithout a phone, ask for a comment on the address: entrance, code, landmark. The field shows only when the phone is empty.\n\nCheck the email at once, not after the form is sent. Write the error under the field.\n\nAfter the payment offer an account with one button and no second email."
        let merge = stage == "pr"
        out["rev"] = .number(1)
        out["note"] = .string(stage == "long" ? long : merge ? "The discount shows in the cart and in the order. We fix the email separately." : "Keep the phone field, but make it optional. Say next to it why it is there: the courier calls when the address is not clear.")
        out["next"] = .string(merge ? "approve" : "design")
        let approve = object(["id": "approve", "label": merge ? "Approve and open PR" : "Approve #12"]), back = object(["id": "return", "label": "Send back"])
        out["ways"] = .array(merge ? [approve, back, end] : [back, approve, end])
        if merge {
            out["lines"] = .array([object(["text": "Merge settings changed: approving no longer lands the card. Nothing was sent.", "tone": "warning"]), object(["text": "Approving pushes factory/12-card to acme/shop and opens a pull request into main."])])
        }
        return .object(out)
    }

    static func transcripts(_ entry: (String, String, String) -> JSONValue) -> [String: [String: JSONValue]] {
        [chat: ["entries": .array([entry("user", "1", "I am not sure about the phone. The courier needs it, but guests leave because of it."), entry("agent", "2", "I read the card, the thread and the mockup. We can make the field optional and say why it is there. Is that close?"), entry("user", "3", "Yes. Keep the other screens as they are.")])]]
    }

    static func decide(_ args: JSONValue, _ sessions: inout [[String: JSONValue]]) {
        sessions.removeAll { $0["id"]?.stringValue == entry }
        guard let at = sessions.firstIndex(where: { $0["id"]?.stringValue == chat }), let card = sessions[at]["cardDiscussion"]?["card"] else { return }
        let word = ["approve": "You approved #12", "return": "You sent #12 back"][args["way"]?.stringValue ?? ""] ?? "The discussion is over"
        sessions[at].merge(["status": .string("closed"), "group": .string("closed"), "rowUnder": .null, "nestUnder": .null, "cardDiscussion": .object(["card": card, "request": .string(request), "over": .string(word)])]) { $1 }
    }
}
