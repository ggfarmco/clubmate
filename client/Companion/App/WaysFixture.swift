import Foundation

import CompanionKit

enum WaysFixture {
    static let fresh = 2117
    static let talked = 2118
    static let agreed = 2119
    static let placed = 2120
    static let talk = "agt_00000000000000e1"
    static let done = "agt_00000000000000e2"

    static var on: Bool {
        FixtureFlags.bool(forKey: "ways")
    }

    static var noBoards: Bool {
        FixtureFlags.bool(forKey: "waysNoBoards")
    }

    static let commands = [BacklogCommand.discuss, BacklogCommand.workHere, BacklogCommand.keep, BacklogCommand.send, BacklogCommand.returnToBacklog]

    static func owns(_ task: [String: JSONValue]) -> Bool {
        (task["id"]?.numberValue ?? 0) >= Double(fresh)
    }

    static func tasks(stamp: (TimeInterval) -> JSONValue) -> [[String: JSONValue]] {
        let long = FixtureFlags.bool(forKey: "waysLong")
        return [
            (fresh, "Phone: an empty \"Claude is asking\" card hides the open items card when the last message reads like a question", "todo", JSONValue.null),
            (talked, "Show the last sync time in the header", "todo", mark("discuss", needsYou: true)),
            (agreed, "Show open items before a guessed question", "todo", mark("discuss", needsYou: false)),
            (placed, "Agent secrets: agents use tokens and keys by name, no value in transcripts, every use audited", "in_progress", mark("board", needsYou: long)),
        ].map { id, title, status, place in
            var task: [String: JSONValue] = [
                "id": .number(Double(id)), "title": .string(title), "status": .string(status), "priority": .string(id == fresh ? "high" : "normal"),
                "description": .string("Seen by the user on the iPhone, 21 Dec 2026 16:38.\n\nWhat happened: the session had one open item. A later turn ended with prose, and the phone showed an empty card."),
                "tags": .array(["agents", "open-items", "phone", "bug"].map(JSONValue.string)), "createdBy": .string("user"), "createdAt": stamp(7_200), "updatedAt": stamp(600),
            ]
            if place != .null { task["place"] = place }
            if id == placed { task["claimedBy"] = .string(long ? "Релизы для мобильного приложения и проверка совместимости · card #9" : "Борда · card #3") }
            return task
        }
    }

    static func sessions(_ template: [String: JSONValue], stamp: (TimeInterval) -> JSONValue) -> [[String: JSONValue]] {
        [(talk, talked, "Show the last sync time in the header"), (done, agreed, "Show open items before a guessed question")].map { id, task, title in
            session(template, id: id, task: task, title: title, updated: id == done ? stamp(60) : nil, stamp: stamp)
        }
    }

    static func session(_ template: [String: JSONValue], id: String, task: Int, title: String, updated: JSONValue?, stamp: (TimeInterval) -> JSONValue) -> [String: JSONValue] {
        var fields = template
        for key in ["pending", "pendingSummary", "question", "parentSession", "activity", "turnStartedAt", "inboxKey", "rowWord", "rowLine", "rowTone", "landing", "openCount", "configOptions"] { fields[key] = nil }
        var discussion: [String: JSONValue] = ["task": .number(Double(task)), "title": .string(title)]
        if let updated {
            discussion["updated"] = updated
            discussion["ways"] = .array([workHere(id), send, keep].compactMap { $0 })
        }
        return fields.merging([
            "id": .string(id), "title": .string(title), "status": .string("idle"), "group": .string("needsYou"), "asks": .bool(true), "needsYou": .bool(true), "needsYouSince": stamp(60),
            "createdAt": stamp(1_800), "updatedAt": stamp(60), "modeLabel": .string("Discussion only"), "discussion": .object(discussion),
        ]) { $1 }
    }

    static func transcripts(_ entry: (String, String, String) -> JSONValue) -> [String: [String: JSONValue]] {
        [
            talk: ["entries": .array([entry("user", "1", "Discuss the task."), entry("agent", "2", "I read the task. Which of the two cases do you want first?")])],
            done: ["entries": .array([entry("user", "1", "With an open item and a guessed question, show the open item. A real question still comes first."), entry("agent", "2", "I added the agreement above your original text in #\(agreed). What is next?")])],
        ]
    }

    static func top(_ task: [String: JSONValue], start: JSONValue) -> JSONValue {
        let id = Int(task["id"]?.numberValue ?? 0)
        let place = task["place"]?["word"]?.stringValue
        var out: [String: JSONValue] = [:]
        var actions: [JSONValue?]
        switch place {
        case "board":
            let asks = task["place"]?["needsYou"]?.boolValue == true
            out["state"] = .object(["place": task["claimedBy"] ?? .null, "text": .string(asks ? "Designer · waits for your approval" : "Developer · working"), "tone": .string(asks ? "warning" : "")])
            actions = [
                way("open-card", "Open card", icon: boardIcon, ["primary": .bool(true), "card": .string(FactoryFixture.entry)]),
                way("return", "Return to backlog…", icon: "rectangle.portrait.and.arrow.right", ["confirm": confirm("Return #\(id) to Todo?", "This stops the agent and closes card #3 on Борда. The task stays open.", "What is written so far stays on the branch factory/3-card.", "Stop and return")]),
            ]
        case "discuss":
            let updated = id == agreed
            out["state"] = .object(["place": .string("Discussion"), "text": .string(updated ? "Claude · task updated 18:20" : "Claude · asks you"), "tone": .string(updated ? "" : "warning")])
            let session = task["talk"]?.stringValue ?? (updated ? done : talk)
            let open = way("open-discussion", "Open discussion", icon: "bubble.left", ["primary": .bool(true), "session": .string(session)])
            actions = updated ? [open, workHere(session), send, keep] : [open, way("end-discussion", "End discussion…", icon: "xmark", ["confirm": confirm("End the discussion of #\(id)?", "The description is unchanged. The task stays in Todo.", "The chat stays in Agents, under Closed.", "End discussion", danger: false)])]
        default:
            actions = [
                way("start", "Start agent", icon: "play.fill", ["primary": .bool(true)]),
                way("discuss", "Discuss first…", icon: "bubble.left", ["brief": .string("No file changes until you agree.")]),
                send,
            ]
            if case .object(var form) = start {
                form["modes"] = nil
                form["prompt"] = nil
                form["owns"] = .string("The agent reads the task and asks you. It changes no files until you agree.")
                out["discuss"] = .object(form)
            }
        }
        out["actions"] = .array(actions.compactMap { $0 })
        var finish: [String: JSONValue] = [:]
        if place == "board" { finish["confirm"] = confirm("Mark #\(id) done?", "This stops the agent and closes card #3 on Борда.", "", "Stop and mark done") }
        out["more"] = .array([way("done", "Done", icon: "checkmark", finish), way("wont-do", "Won't do", icon: "nosign", ["confirm": .object(["title": .string("Won't do #\(id)?"), "message": .string(place == nil ? "" : "This ends the discussion."), "button": .string("Close"), "reason": .bool(true)])])])
        return .object(out)
    }

    private static let boardIcon = "rectangle.split.3x1"
    private static let keep = way("keep", "Keep in backlog", icon: "xmark", [:])

    private static func workHere(_ session: String) -> JSONValue {
        way("work-here", "Start work here", icon: "play.fill", ["session": .string(session)])
    }

    private static var send: JSONValue? {
        guard !noBoards else { return nil }
        let boards = [("fb_1", "Борда", "Analyst"), ("fb_2", "Релизы", "Release notes")].map { id, title, step in
            JSONValue.object(["id": .string(id), "title": .string(title), "firstStep": .string(step)])
        }
        return way("send", "Send to board…", icon: boardIcon, ["send": .object(["boards": .array(boards), "includes": .string("Description, 5 links"), "text": .string("The board takes over the task. You can return it to the backlog.")])])
    }

    private static func way(_ id: String, _ label: String, icon: String, _ more: [String: JSONValue]) -> JSONValue {
        .object(["id": .string(id), "label": .string(label), "icon": .string(icon)].merging(more) { $1 })
    }

    private static func confirm(_ title: String, _ message: String, _ detail: String, _ button: String, danger: Bool = true) -> JSONValue {
        .object(["title": .string(title), "message": .string(message), "detail": .string(detail), "button": .string(button), "danger": .bool(danger)])
    }

    private static func mark(_ word: String, needsYou: Bool) -> JSONValue {
        .object(["word": .string(word), "needsYou": .bool(needsYou)])
    }

    static func change(_ command: String, _ task: inout [String: JSONValue]) {
        switch command {
        case BacklogCommand.discuss:
            task["place"] = mark("discuss", needsYou: true)
            task["talk"] = .string(talk)
        case BacklogCommand.send:
            task["place"] = mark("board", needsYou: false)
            task["status"] = .string("in_progress")
            task["claimedBy"] = .string("Борда · card #3")
        case BacklogCommand.returnToBacklog:
            task["place"] = nil
            task["status"] = .string("todo")
            task["claimedBy"] = nil
        case BacklogCommand.keep, BacklogCommand.workHere:
            task["place"] = nil
        default:
            break
        }
    }
}
