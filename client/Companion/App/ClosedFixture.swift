import Foundation

import ClubmateProtocol

struct ClosedFixture {
    static var on: Bool { FixtureFlags.bool(forKey: "closedFixture") }

    typealias Fields = [String: JSONValue]
    typealias Make = (_ id: String, _ title: String, _ hours: Double) -> Fields

    private struct Group {
        let key: String
        let kind: String
        let label: String
        var rows: [(key: String, label: String, graph: Bool, entries: [[Fields]])]

        var count: Int { rows.reduce(0) { $0 + $1.entries.reduce(0) { $0 + $1.count } } }
    }

    private let groups: [Group]

    private static let own = "closed:"
    private static let older = "older:"
    private static let work = ["Fix the flaky checkout test", "Rename cart events", "Split the payments module", "Audit stock reservation logs", "Retry the charge step on 502", "Move coupons to their own table", "Draft the refund flow", "Clean up feature flags"]
    private static let steps = ["Analyst", "Architect: design", "2nd Architect: challenge the design", "Developer: code", "Developer: code", "Retro"]

    init(make: @escaping Make) {
        var serial = 0
        func session(_ title: String, hours: Double, row: String, label: String? = nil, time: String? = nil, extra: Fields = [:]) -> Fields {
            serial += 1
            var fields = make(String(format: "agt_0000000000c1%04x", serial), title, hours)
            for key in ["inboxKey", "inboxTarget", "inboxWords", "rowWord", "rowLine", "rowTone", "openCount", "listOpen"] { fields[key] = nil }
            fields["closedRow"] = .string(row)
            fields["closedLabel"] = .string(label ?? title)
            if let time { fields["closedTime"] = .string(time) }
            return fields.merging(extra) { $1 }
        }
        let mine = { (row: String, count: Int, from: Double) in
            (0..<count).map { index in
                let twin = index % 8 == 1
                return [session(Self.work[index % 8] + (twin || index < 8 ? "" : " (\(index / 8 + 1))"), hours: from + Double(index) * 2, row: row, time: twin ? (from > 24 ? "Dec \(17 - index / 8)" : "1\(index / 8):05") : nil)]
            }
        }
        let cards = (0..<30).map { index in
            let number = 41 - index
            let key = "card:brd_shop/fc_\(number)"
            let count = index == 1 ? 6 : 1 + index % 4
            let entries = (0..<count).map { step in
                [session("#\(number) " + Self.steps[step], hours: Double(index * 20 + 10 - step), row: key, label: Self.steps[step], time: count == 6 && (step == 3 || step == 4) ? (step == 3 ? "11:20" : "16:45") : nil)]
            }
            return (key: key, label: "#\(number) " + Self.work[index % 8] + (index % 3 == 0 ? " without a change to the public API" : ""), graph: false, entries: entries)
        }
        let cleanup = (0..<37).map { (index: Int) -> [Fields] in
            let day: Int = 21 - (index - 5) / 6
            let hour: Int = 23 - (index + 1) % 6 * 4
            let label: String = String(format: "%02d:27", hour)
            return [session("Disk cleanup", hours: Double(index) * 4 + 1, row: "job:cron:Disk cleanup", label: index < 5 ? label : "Dec \(day) " + label)]
        }
        let nightly = (0..<4).map { index in
            ["Tidy", "Tests", "Ship"].map { node in
                session("Nightly: \(node)", hours: Double(index) * 24 + 8, row: "job:graph:Nightly", label: node, time: index == 0 ? "03:00" : "Dec \(22 - index) 03:00", extra: ["run": .object(["id": .string("run_closed\(index)"), "title": .string("Nightly")])])
            }
        }
        groups = [
            Group(key: Self.own, kind: "closed", label: "Closed", rows: [(Self.own, "", false, mine(Self.own, 21, 2))]),
            Group(key: Self.older, kind: "older", label: "Older", rows: [(Self.older, "", false, mine(Self.older, 46, 90))]),
            Group(key: "closed:board:brd_shop", kind: "board", label: "Closed · Shop board", rows: cards),
            Group(key: "closed:jobs", kind: "jobs", label: "Closed · graphs & cron", rows: [
                ("job:cron:Disk cleanup", "Disk cleanup", false, cleanup),
                ("job:graph:Nightly", "Nightly", true, nightly),
            ]),
        ]
    }

    var rows: [Fields] {
        groups.flatMap { $0.rows.flatMap { $0.entries.flatMap { $0 } } }
    }

    func sync(_ reply: Fields, open: [Fields]) -> JSONValue {
        let own = groups[0].rows[0].entries.flatMap { $0 }
        let wire = groups.map { group -> JSONValue in
            var fields: Fields = ["key": .string(group.key), "kind": .string(group.kind), "label": .string(group.label), "count": .number(Double(group.count))]
            if group.kind == "board" || group.kind == "jobs" {
                fields["rows"] = .array(group.rows.map { row in
                    .object(["key": .string(row.key), "label": .string(row.label), "graph": .bool(row.graph), "count": .number(Double(row.entries.reduce(0) { $0 + $1.count })), "changed": .string("fx")])
                })
            }
            return .object(fields)
        }
        return .object(reply.merging([
            "sessions": .array((open.filter { $0["status"] != .string("closed") } + own).map(JSONValue.object)),
            "closedGroups": .array(wire), "closedKeys": .array(groups.map { .string($0.key) }),
        ]) { $1 })
    }

    func page(_ args: JSONValue) -> JSONValue {
        let entries = groups.flatMap(\.rows).first { $0.key == args["row"]?.stringValue }?.entries ?? []
        let start = args["before"]?.stringValue.flatMap { Int($0) } ?? 0
        let end = min(start + Int(args["limit"]?.numberValue ?? 30), entries.count)
        var reply: Fields = ["sessions": .array(entries[min(start, end)..<end].flatMap { $0 }.map(JSONValue.object)), "count": .number(Double(entries.count))]
        if end < entries.count { reply["next"] = .string("\(end)") }
        return .object(reply)
    }
}
