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

    static var startsSent: Bool {
        FixtureFlags.bool(forKey: "askDocSent")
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

    static func sessions(_ template: [String: JSONValue], stamp: (TimeInterval) -> JSONValue, sent: Bool) -> [[String: JSONValue]] {
        func record(_ id: String, _ title: String, ago: TimeInterval, _ extra: [String: JSONValue]) -> [String: JSONValue] {
            var fields = template
            for key in ["pending", "pendingSummary", "question", "parentSession", "needsYou", "needsYouSince", "activity", "turnStartedAt", "active", "askDocs", "askDocLine"] { fields[key] = nil }
            fields["id"] = .string(id)
            fields["title"] = .string(title)
            fields["status"] = .string("waiting")
            fields["createdAt"] = stamp(ago + 1_800)
            fields["updatedAt"] = stamp(ago)
            return fields.merging(extra) { $1 }
        }
        let asking: [String: JSONValue] = sent ? ["status": .string("running"), "group": .string("running")] : [
            "needsYou": .bool(true), "group": .string("needsYou"), "pending": .array([.string(request)]), "askDocs": .array([.string(request)]), "askDocLine": .string("5 questions"),
            "pendingSummary": .object(["kind": .string("askDoc"), "lead": .string("Asks:"), "text": .string("5 questions · PR #212"), "subject": .string("5 questions"), "onMac": .bool(true), "at": stamp(240)]),
        ]
        let other: [String: JSONValue] = [
            "needsYou": .bool(true), "group": .string("needsYou"), "pending": .array([.string("elicitation-d2")]),
            "pendingSummary": .object(["kind": .string("question"), "text": .string("Per user or device?"), "at": stamp(600)]),
        ]
        let anchor: JSONValue = .object(["askDoc": .string(request), "askQ": .string("backport"), "option": .string("0.8 LTS"), "question": .string("Which lines get #212?")])
        let side: [String: JSONValue] = ["status": .string("done"), "parentSession": .string(session), "canAside": .bool(false), "aside": .object(["anchor": anchor])]
        return [record(session, "Morning review", ago: 240, asking), record(next, "Rate-limit notices", ago: 600, other), record(aside, "Aside · 0.8 LTS", ago: 120, side)]
    }

    static func transcripts(sent: Bool, entry: (String, String, String) -> JSONValue) -> [String: [String: JSONValue]] {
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
        var askDoc: [String: JSONValue] = ["request": .string(request)]
        askDoc[sent ? "record" : "card"] = sent ? record : card
        guard case .object(var asked) = entry("askdoc", request, "") else { return [:] }
        asked["askDoc"] = .object(askDoc)
        var transcript: [String: JSONValue] = [
            "entries": .array([
                entry("user", "u1", "Review PR #212 and ask me what you need."),
                entry("agent", "a1", "I read #212 and its tests. I put five decisions in one doc, with the diagram and the failure counts."),
                .object(asked),
            ]),
        ]
        if !sent {
            transcript["askBar"] = .object(["request": .string(request), "title": .string("5 questions · PR #212 · Retry on 429 with backoff and jitter"), "line": .string("3 of 5 answered · 3 comments"), "open": .string("Open"), "key": .string("⌥Q")])
            transcript["composerRole"] = .object(["chip": .string("Note for the doc"), "line": .string("Types the note for the doc · Send is in the doc"), "request": .string(request)])
        }
        let asideTranscript: [String: JSONValue] = [
            "entries": .array([
                entry("user", "au1", "Does 0.8 have the same sync client?"),
                entry("agent", "aa1", "0.8 has the older sync client: no RetryPolicy, and do() is inlined in Pull(). A backport is a new PR of about 40 lines, not a cherry-pick of #212."),
            ]),
            "asidePanel": .object(["question": .number(4), "option": .number(2), "header": .string("Backport"), "text": .string("Which lines get #212?"), "label": .string("0.8 LTS"), "description": .string("For users who stay on 0.8"), "answer": .bool(true), "multi": .bool(true)]),
        ]
        return [session: transcript, aside: asideTranscript]
    }

    private static func row(_ number: Int, _ header: String, prefix: String? = nil, text: String, note: String? = nil) -> JSONValue {
        var fields: [String: JSONValue] = ["number": .number(Double(number)), "header": .string(header), "text": .string(text)]
        if let prefix { fields["prefix"] = .string(prefix) }
        if let note { fields["note"] = .string(note) }
        return .object(fields)
    }

    static func state(sent: Bool) -> JSONValue {
        guard sent, case .object(var state) = waitingState else { return waitingState }
        state["state"] = .string("answered")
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

    static func read(sent: Bool) -> JSONValue {
        .object(["title": .string(title), "path": .string(path), "html": .string(body), "rev": .number(12), "state": state(sent: sent)])
    }
}
