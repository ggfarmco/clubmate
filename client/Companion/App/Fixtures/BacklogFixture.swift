import Foundation

import CompanionKit

/// Backlog of the demo Mac: `backlog.json` is the answer of a real core, and `ways` has the screens that `-ways YES` puts in their place: four tasks in a discussion, agreed and on a board.
enum BacklogFixture {
    static let talked = 13
    static let agreed = 14
    static let talk = "agt_00000000000000e1"
    static let done = "agt_00000000000000e2"

    static let on = FixtureFlags.bool(forKey: "ways")
    private static let book = FixtureBook.load(Bundle.main.url(forResource: "backlog", withExtension: "json"))

    static let routes = book["routes"]?.arrayValue ?? []
    /// Home has no tasks.
    static let home = book["home"]
    static let screens = {
        let ways = on ? book["ways"]?.arrayValue ?? [] : []
        return (book["screens"]?.arrayValue ?? []).filter { screen in !ways.contains { $0["route"] == screen["route"] && $0["params"] == screen["params"] } } + ways
    }()

    static let tasks: [[String: JSONValue]] = screens.compactMap { screen in
        guard screen["route"] == .string(ScreenRoute.backlogTask), let id = screen["params"]?["id"]?.stringValue.flatMap(Double.init) else { return nil }
        return ["id": .number(id), "title": screen["body"]?["meta"]?["title"] ?? .string("")]
    }

    static func sessions(_ template: [String: JSONValue], stamp: (TimeInterval) -> JSONValue) -> [[String: JSONValue]] {
        [(talk, talked, "Show the last sync time in the header"), (done, agreed, "Show open items before a guessed question")].map { id, task, title in
            var fields = template
            for key in ["pending", "pendingSummary", "question", "parentSession", "activity", "turnStartedAt", "inboxKey", "rowWord", "rowLine", "rowTone", "landing", "openCount", "configOptions"] { fields[key] = nil }
            var discussion: [String: JSONValue] = ["task": .number(Double(task)), "title": .string(title)]
            if id == done {
                discussion["updated"] = stamp(60)
                discussion["ways"] = .array([.object(["id": .string("work-here"), "label": .string("Start work here"), "icon": .string("play.fill"), "session": .string(id)])])
            }
            return fields.merging([
                "id": .string(id), "title": .string(title), "status": .string("idle"), "group": .string("needsYou"), "asks": .bool(true), "needsYou": .bool(true), "needsYouSince": stamp(60),
                "createdAt": stamp(1_800), "updatedAt": stamp(60), "modeLabel": .string("Discussion only"), "discussion": .object(discussion),
            ]) { $1 }
        }
    }

    static func transcripts(_ entry: (String, String, String) -> JSONValue) -> [String: [String: JSONValue]] {
        [
            talk: ["entries": .array([entry("user", "1", "Discuss the task."), entry("agent", "2", "I read the task. Which of the two cases do you want first?")])],
            done: ["entries": .array([entry("user", "1", "With an open item and a guessed question, show the open item. A real question still comes first."), entry("agent", "2", "I added the agreement above your original text in #\(agreed). What is next?")])],
        ]
    }
}
