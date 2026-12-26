#if DEBUG
import Foundation

import ClubmateClient
import CompanionKit

/// `-queueFixture YES`: one queued entry in each state, and an old `queue.json` with a draft, once for each install.
@MainActor
enum QueueFixture {
    private static let seeded = "queueFixtureSeeded"
    private static let mac = FixtureMac.studio.id
    private static let workspace = FixtureMac.studio.workspaces[0].id

    private static var isDue: Bool { UserDefaults.standard.bool(forKey: "queueFixture") && !UserDefaults.standard.bool(forKey: seeded) }

    static func seed(_ queueFile: URL) {
        guard isDue else { return }
        do {
            try JSONSerialization.data(withJSONObject: ["items": old(), "notes": []]).write(to: queueFile)
        } catch {
            NSLog("queue fixture: %@", String(describing: error))
        }
    }

    static func seed(_ storage: Storage) async {
        guard isDue else { return }
        let defaults = UserDefaults.standard
        var change = StorageChange()
        change.queued = entries()
        do {
            try await storage.apply(change)
        } catch {
            return NSLog("queue fixture: %@", String(describing: error))
        }
        var draft = CaptureDraft()
        draft.text = "Ask the bank for a second retry window, and write down what they answer."
        CaptureDraftStore(defaults: defaults, workspace: "\(mac)|\(workspace)").save(draft)
        defaults.set(true, forKey: seeded)
    }

    private static func entries() -> [ClubmateClient.QueuedAction] {
        let names: [String: String] = ["low": "Low", "medium": "Medium", "high": "High"]
        let priority = ActionChange(field: "priority", label: "priority", base: .string("low"), mine: .string("high"), theirs: .string("medium"), names: names)
        let text = ActionChange(field: "body", label: "description", base: .string(""), mine: .string("Retry a declined card twice, then ask the buyer."), theirs: .string("Retry once."))
        func entry(_ id: Int, _ title: String, _ state: ClubmateClient.QueuedAction.State, minutes: Double, answer: ScreenActed? = nil, text: String? = nil, changes: [ActionChange] = []) -> ClubmateClient.QueuedAction {
            let act = ScreenAct(workspace: workspace, route: "backlog.task", params: ["id": "\(id)"], node: "form", action: "save", requestId: "queue-fixture-\(id)")
            return ClubmateClient.QueuedAction(act: act, computer: mac, object: "task/\(id)", title: title, at: Date(timeIntervalSinceNow: -minutes * 60), state: state, answer: answer, text: text, changes: changes)
        }
        var retrying = entry(43, "Close #43", .retrying, minutes: 4)
        (retrying.tries, retrying.nextTry) = (3, Date(timeIntervalSinceNow: 120))
        var priorityOnly = priority
        priorityOnly.theirs = nil
        return [
            entry(41, "Edit #41", .waiting, minutes: 12, changes: [priorityOnly]),
            entry(42, "Add a task", .waiting, minutes: 9, text: "Check the refund flow on a slow network"),
            retrying,
            entry(44, "Edit #44", .changed, minutes: 30, changes: [priority]),
            entry(45, "Edit #45", .changed, minutes: 32, changes: [text]),
            entry(46, "Add a task", .refused, minutes: 40, answer: ScreenActed(ok: false, code: "refused", message: "The title is longer than 200 characters."), text: "A long title that the Mac refused"),
            entry(47, "Close #47", .mayHaveRun, minutes: 50),
            entry(48, "Edit #48", .tooOld, minutes: 55, changes: [priorityOnly]),
            entry(49, "Close #49", .asks, minutes: 3 * 1440),
        ]
    }

    private static func old() -> [[String: Any]] {
        func item(_ id: String, _ command: String, _ title: String, _ target: String, _ args: [String: Any], _ more: [String: Any] = [:]) -> [String: Any] {
            [
                "id": id, "computer": mac, "workspace": workspace, "session": "", "kind": "command", "title": title, "name": command, "args": args, "place": target,
                "answers": [], "choices": [], "at": Date.now.ISO8601Format(), "attempted": false, "noted": false, "tries": 0,
            ].merging(more) { $1 }
        }
        return [
            item("old-add", "backlog.add", "Add “Retry declined cards”", "task/new", ["title": "Retry declined cards"], ["text": "Retry declined cards"]),
            item("old-edit", "backlog.update", "Edit #52", "task/52", ["id": 52, "priority": "high"], ["attempted": true]),
            item("old-detach", "factory.detach", "Detach #53", "task/53", ["task": 53]),
            item("old-capture", "backlog.add", "Add “From Capture”", "capture/1", ["title": "From Capture"], ["text": "From Capture"]),
            item("old-agents", "agents.rename", "Rename session", "session/agt_0000000000000004", ["session": "agt_0000000000000004", "title": "Renamed offline"]),
        ]
    }
}
#endif
