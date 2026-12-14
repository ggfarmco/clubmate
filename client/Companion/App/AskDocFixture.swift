import Foundation

import CompanionKit

enum AskDocFixture {
    static let session = "agt_00000000000000d1"
    static let next = "agt_00000000000000d2"
    static let aside = "agt_aside1"
    static let request = "ask-3"
    static let title = "PR #212 · Retry on 429"
    static let path = "/Users/me/src/clubmate/.clubmate/ask/pr-212.html"

    static var on: Bool {
        FixtureFlags.bool(forKey: "askDoc")
    }

    static let copy = "ask-4"
    static let hold = 5.0

    enum Stage: String {
        case waiting
        case held
        case sent
        case sentNone
        case answered
        case rejected
        case change
    }

    struct Flow {
        var stage: Stage
        var holdUntil = Date.now
        var notice = 0
        var gen = 0

        init(stage: Stage = AskDocFixture.startStage) {
            self.stage = stage
            if stage == .held { holdUntil = .now.addingTimeInterval(AskDocFixture.hold * 60) }
        }

        var sent: Bool { stage != .waiting && stage != .rejected }

        mutating func apply(_ op: String) -> Bool {
            let before = stage
            switch (op, stage) {
            case ("send", .waiting), ("send", .change):
                stage = .held
                holdUntil = .now.addingTimeInterval(AskDocFixture.hold)
            case ("undo", .held):
                stage = .waiting
                notice += 1
            case ("sendNow", .held): stage = .sent
            case ("reject", .waiting): stage = .rejected
            case ("reopen", .rejected): stage = .waiting
            case ("sentSeen", .sent), ("sentSeen", .sentNone), ("cancelChange", .change): stage = .answered
            case ("change", .sent), ("change", .sentNone), ("change", .answered): stage = .change
            default: break
            }
            if stage != before { gen += 1 }
            return stage != before
        }
    }

    static var startStage: Stage {
        FixtureFlags.string(forKey: "askDocStage").flatMap(Stage.init(rawValue:)) ?? (FixtureFlags.bool(forKey: "askDocSent") ? .sent : .waiting)
    }

    static var draftText: String? {
        FixtureFlags.string(forKey: "askDocDraft")
    }

    private static func stampString(_ date: Date) -> JSONValue {
        .string(Date.ISO8601FormatStyle(includingFractionalSeconds: true).format(date))
    }

    private static func actions(_ list: [(String, String, String?)]) -> JSONValue {
        .array(list.map { op, label, key in
            var fields: [String: JSONValue] = ["op": .string(op), "label": .string(label)]
            if let key { fields["key"] = .string(key) }
            return .object(fields)
        })
    }

    static func resource(_ name: String, _ ext: String) -> Data {
        Bundle.main.url(forResource: name, withExtension: ext).flatMap { try? Data(contentsOf: $0) } ?? Data()
    }

    static var body: String {
        String(decoding: resource("askdoc-body", "html"), as: UTF8.self)
    }

    static var waitingState: JSONValue {
        (try? JSONDecoder().decode(JSONValue.self, from: resource("askdoc-state", "json"))) ?? .object([:])
    }

    static func sessions(_ template: [String: JSONValue], stamp: (TimeInterval) -> JSONValue, flow: Flow) -> [[String: JSONValue]] {
        func record(_ id: String, _ title: String, ago: TimeInterval, _ extra: [String: JSONValue]) -> [String: JSONValue] {
            var fields = template
            for key in ["pending", "pendingSummary", "question", "parentSession", "needsYou", "needsYouSince", "activity", "turnStartedAt", "active", "askDocs", "askDocLine", "askHoldUntil", "askHoldWord", "askHeaderWord"] { fields[key] = nil }
            fields["id"] = .string(id)
            fields["title"] = .string(title)
            fields["status"] = .string("waiting")
            fields["createdAt"] = stamp(ago + 1_800)
            fields["updatedAt"] = stamp(ago)
            return fields.merging(extra) { $1 }
        }
        let waitingDoc = flow.stage == .change ? copy : request
        var asking: [String: JSONValue] = [
            "needsYou": .bool(true), "group": .string("needsYou"), "pending": .array([.string(waitingDoc)]), "askDocs": .array([.string(waitingDoc)]), "askDocLine": .string("5 questions"),
            "pendingSummary": .object(["kind": .string("askDoc"), "lead": .string("Asks:"), "text": .string("5 questions · PR #212"), "subject": .string("5 questions"), "onMac": .bool(true), "at": stamp(240)]),
        ]
        switch flow.stage {
        case .held:
            asking = ["status": .string("done"), "group": .string("running"), "askHoldUntil": stampString(flow.holdUntil), "askHoldWord": .string("sending %d s"), "askHeaderWord": .string("Sending in %d s")]
        case .sent, .sentNone, .answered:
            asking = ["status": .string("running"), "group": .string("running")]
        case .rejected:
            asking["status"] = .string("done")
            asking["askDocLine"] = .string("write why")
            asking["askHeaderWord"] = .string("Write why")
            asking["pendingSummary"] = .object(["kind": .string("askDoc"), "lead": .string("Not this approach:"), "text": .string("write why"), "subject": .string("write why"), "onMac": .bool(true), "at": stamp(240)])
        case .waiting, .change:
            break
        }
        let other: [String: JSONValue] = [
            "needsYou": .bool(true), "group": .string("needsYou"), "pending": .array([.string("elicitation-d2")]),
            "pendingSummary": .object(["kind": .string("question"), "text": .string("Per user or device?"), "at": stamp(600)]),
        ]
        let anchor: JSONValue = .object(["askDoc": .string(request), "askQ": .string("backport"), "option": .string("0.8 LTS"), "question": .string("Which lines get #212?")])
        let side: [String: JSONValue] = ["status": .string("done"), "parentSession": .string(session), "canAside": .bool(false), "aside": .object(["anchor": anchor])]
        return [record(session, "Morning review", ago: 240, asking), record(next, "Rate-limit notices", ago: 600, other), record(aside, "Aside · 0.8 LTS", ago: 120, side)]
    }

    static func transcripts(flow: Flow, entry: (String, String, String) -> JSONValue) -> [String: [String: JSONValue]] {
        let card: JSONValue = .object([
            "head": .string("Claude is asking in a doc"), "title": .string(title), "line": .string("5 questions · 1 note · 2 figures · 3 comments"),
            "bars": .array(["answered", "answered", "answered", "open", "open"].map(JSONValue.string)), "count": .string("3 of 5"), "open": .string("Open the doc"), "key": .string("⌥Q"),
        ])
        let record: JSONValue = .object([
            "state": .string("answered"), "head": .string("✓ Answered · PR #212 · 5 of 5 · 3 comments"),
            "rows": .array([
                row(1, "Approve", text: "Approve and merge"), row(2, "Backoff cap", prefix: "Other:", text: "“Cap at 30 s, but keep the jitter”"),
                row(3, "Changelog", text: "Fixed"), row(4, "Backport", text: "0.9.4, 0.8 LTS", note: "these two, but 0.8 needs its own PR"),
                row(5, "Release note", text: "“Sync retries on 429 with backoff, capped at 30 s.”"),
            ]),
            "comments": .string("3 comments: on sync/client.go:40, on Figure 2, reply to Claude's note"),
            "docNote": .string("Note for the doc: “Merge only after mira-o confirms the 30 s cap on the PR.”"),
            "prompt": .string("[Clubmate] Answers to \"PR #212 · Retry on 429\" (ask-3):\n- approve: Approve and merge\n- backoff: Other: \"Cap at 30 s, but keep the jitter\"\n- changelog: Fixed\n- backport: 0.9.4, 0.8 LTS\n  note: \"these two, but 0.8 needs its own PR\"\n- release-note: \"Sync retries on 429 with backoff, capped at 30 s.\""),
            "promptLink": .string("What Claude got"), "open": .string("Open the doc"), "key": .string("⌥Q"),
        ])
        guard case .object(var answered) = record else { return [:] }
        var askDoc: [String: JSONValue] = ["request": .string(request)]
        var transcript: [String: JSONValue] = [:]
        let nextWaiting: JSONValue = .object(["session": .string(next), "label": .string("Next waiting: Rate-limit notices · 1 question"), "key": .string("⌥N")])
        switch flow.stage {
        case .waiting:
            askDoc["card"] = card
            transcript["askBar"] = .object(["request": .string(request), "title": .string("5 questions · PR #212 · Retry on 429 with backoff and jitter"), "line": .string("3 of 5 answered · 3 comments"), "open": .string("Open"), "key": .string("⌥Q")])
            if flow.notice > 0 {
                transcript["askNotice"] = .object(["id": .string("undo-\(flow.notice)"), "text": .string("Send undone · nothing went to Claude")])
                if let draftText { transcript["askDraft"] = .object(["request": .string(request), "text": .string(draftText), "id": .string("undo-\(flow.notice)")]) }
            }
        case .held:
            answered["state"] = .string("held")
            answered["head"] = .string("Sending in 5 s… · \(title) · 5 of 5 · 3 comments · 2 notes")
            answered["holdUntil"] = stampString(flow.holdUntil)
            answered["holdMs"] = .number(hold * 1000)
            answered["holdLine"] = .string("Sending in %d s…")
            answered["actions"] = actions([("undo", "Undo", "⌘Z")])
            answered["prompt"] = nil
            askDoc["record"] = .object(answered)
            transcript["askDock"] = .object([
                "kind": .string("held"), "request": .string(request), "title": .string("Sending your answers in %d s"), "short": .string("Sending in %d s"), "line": .string("5 answers · 3 comments · 2 notes"), "holdUntil": stampString(flow.holdUntil), "holdMs": .number(hold * 1000),
                "next": .object(["session": .string(next), "label": .string("Next waiting →"), "key": .string("⌥N")]),
                "actions": actions([("undo", "Undo", "⌘Z"), ("sendNow", "Send now", nil)]),
            ])
            transcript["askComposer"] = .object(["request": .string(request), "send": .string("Queue"), "caption": .string("Queued after your answers · Undo keeps it here, unsent")])
        case .sent, .sentNone, .answered:
            answered["actions"] = actions([("change", "Change answers", nil)])
            askDoc["record"] = .object(answered)
            if flow.stage != .answered {
                var dock: [String: JSONValue] = ["kind": .string("sent"), "request": .string(request), "title": .string("Sent · Claude has your answers"), "close": .bool(true)]
                if flow.stage == .sent, case .object(var next) = nextWaiting {
                    next["line"] = .string("Next: Rate-limit notices")
                    dock["next"] = .object(next)
                }
                transcript["askDock"] = .object(dock)
            }
        case .rejected:
            askDoc["record"] = .object(["state": .string("rejected"), "head": .string("Not this approach · PR #212 · waiting for your reason · nothing sent"), "open": .string("Open the doc"), "key": .string("⌥Q"), "actions": actions([("reopen", "Reopen doc", nil)])])
            transcript["askDock"] = .object(["kind": .string("reason"), "request": .string(request), "title": .string("Doc closed · Claude waits for your reason"), "actions": actions([("reopen", "Reopen doc", nil)])])
            transcript["askComposer"] = .object(["request": .string(request), "chip": .string("Why not this approach · goes to Claude"), "send": .string("Send to Claude"), "caption": .string("Sends with a line that you rejected the doc · × on the chip reopens it")])
        case .change:
            answered["head"] = .string("✓ Answered · PR #212 · 5 of 5 · 3 comments · changing")
            askDoc["record"] = .object(answered)
            transcript["askBar"] = .object(["request": .string(copy), "title": .string("Changing answers · PR #212 · Retry on 429"), "line": .string("1 change"), "open": .string("Open"), "key": .string("⌥Q")])
        }
        guard case .object(var asked) = entry("askdoc", request, "") else { return [:] }
        asked["askDoc"] = .object(askDoc)
        var entries = [
            entry("user", "u1", "Review PR #212 and ask me what you need."),
            entry("agent", "a1", "I read #212 and its tests. I put five decisions in one doc, with the diagram and the failure counts."),
            JSONValue.object(asked),
        ]
        if flow.stage == .change, case .object(var copied) = entry("askdoc", copy, ""), case .object(var copyCard) = card {
            copyCard["head"] = .string("Changing your answers")
            copyCard["count"] = .string("1 change")
            copied["askDoc"] = .object(["request": .string(copy), "card": .object(copyCard)])
            entries.append(.object(copied))
        }
        transcript["entries"] = .array(entries)
        let asideTranscript: [String: JSONValue] = [
            "entries": .array([
                entry("user", "au1", "Does 0.8 have the same sync client?"),
                entry("agent", "aa1", "0.8 has the older sync client: no RetryPolicy, and do() is inlined in Pull(). A backport is a new PR of about 40 lines, not a cherry-pick of #212."),
            ]),
            "asidePanel": .object(["question": .number(4), "option": .number(2), "header": .string("Backport"), "text": .string("Which lines get #212?"), "label": .string("0.8 LTS"), "description": .string("For users who stay on 0.8"), "answer": .bool(true), "multi": .bool(true), "targets": .array([.object(["value": .string("answer"), "label": .string("Answer question 4")]), .object(["value": .string("docNote"), "label": .string("Draft in the doc's note")])]), "sendLine": .string("Saved in the doc at once; Claude gets it with your answers.")]),
        ]
        return [session: transcript, aside: asideTranscript]
    }

    private static func row(_ number: Int, _ header: String, prefix: String? = nil, text: String, note: String? = nil) -> JSONValue {
        var fields: [String: JSONValue] = ["number": .number(Double(number)), "header": .string(header), "text": .string(text)]
        if let prefix { fields["prefix"] = .string(prefix) }
        if let note { fields["note"] = .string(note) }
        return .object(fields)
    }

    static func state(flow: Flow, request asked: String = request) -> JSONValue {
        guard case .object(var state) = waitingState else { return waitingState }
        state["rev"] = .number(Double(12 + flow.gen))
        if asked == copy {
            state["request"] = .string(copy)
            state["badge"] = .object(["text": .string("changing"), "tone": .string("accent")])
            state["change"] = .object(["badge": .string("changing"), "banner": .string("Changing your answers. Claude already has the first ones; only changes are sent."), "cancel": .string("Cancel"), "cancelKey": .string("⎋")])
            state["reject"] = nil
            state["menu"] = .array([])
            state["questions"] = .array((state["questions"]?.arrayValue ?? []).map { question in
                guard case .object(var fields) = question, fields["id"]?.stringValue == "backport" else { return question }
                fields["changed"] = .string("changed · was 0.9.4, 0.8 LTS")
                return .object(fields)
            })
            if case .object(var footer) = state["footer"] ?? .null {
                footer["count"] = .string("1 change")
                footer["comments"] = .string("Claude already has your first answers")
                footer["left"] = .string("Claude is mid-turn: sends after it")
                footer["short"] = .string("Sends after Claude's turn")
                for key in ["next", "leftUrgent", "moved", "skip"] { footer[key] = .null }
                if case .object(var send) = footer["send"] ?? .null {
                    send["label"] = .string("Send changes")
                    send["ready"] = .bool(true)
                    send["a11y"] = .string("Send changes")
                    footer["send"] = .object(send)
                }
                state["footer"] = .object(footer)
            }
            return .object(state)
        }
        switch flow.stage {
        case .waiting:
            state["reject"] = .object(["label": .string("Not this approach…"), "key": .string("⌥X")])
            let menu = state["menu"]?.arrayValue ?? []
            state["menu"] = .array([.object(["op": .string("reject"), "label": .string("Not this approach…")])] + menu.filter { $0["op"]?.stringValue != "dismiss" && $0["op"]?.stringValue != "reject" })
            return .object(state)
        case .rejected:
            state["state"] = .string("rejected")
            state["readOnly"] = .bool(true)
            return .object(state)
        default:
            break
        }
        state["state"] = .string(flow.stage == .held ? "held" : "answered")
        state["readOnly"] = .bool(true)
        state["badge"] = .object(["text": .string("answered"), "tone": .string("success")])
        state["meta"] = .string("Claude · asked 09:14 · answered 09:31 · 5 questions · 1 note · 2 figures")
        guard case .object(var footer) = state["footer"] ?? .null else { return .object(state) }
        footer["bars"] = .array(Array(repeating: .string("answered"), count: 5))
        footer["count"] = .string("5 of 5 answered")
        for key in ["next", "left", "leftUrgent", "moved"] { footer[key] = .null }
        footer["sent"] = .object([
            "line": .string("Sent · 5 answers · 3 comments · 2 notes"), "short": .string("Sent"), "nextLabel": .string("Next waiting:"),
            "next": .object(["label": .string("→ Rate-limit notices · 1 question"), "session": .string(next)]),
            "none": .string("Nothing else waits for you"), "back": .string("Back to the session"),
        ])
        state["footer"] = .object(footer)
        return .object(state)
    }

    static func read(flow: Flow, request asked: String) -> JSONValue {
        .object(["title": .string(title), "path": .string(path), "html": .string(body), "rev": .number(Double(12 + flow.gen)), "state": state(flow: flow, request: asked)])
    }
}
