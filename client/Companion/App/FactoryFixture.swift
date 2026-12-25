import Foundation

import CompanionKit

enum FactoryFixture {
    static let entry = "fc_00000000000000c1"
    static let asking = "agt_00000000000000c2"
    static let working = "agt_00000000000000c3"
    static let sidebar = FactoryPluginInfo.id + ".sidebar"
    static let main = FactoryPluginInfo.id + ".main"
    static let board = "board:fb_1"
    static let card = "card:" + entry
    static let journal = "journal:fb_1"
    static let needs = "needs"
    static let team = "team:fb_1"
    static let workflow = "howto:fb_1"
    static let role = team + "?role=dev"
    static let part = card + ".9"

    static var on: Bool {
        FixtureFlags.bool(forKey: "factory")
    }

    static var drift: Bool {
        FixtureFlags.bool(forKey: "factoryDrift")
    }

    static let section = JSONValue.object(["id": .string(FactoryPluginInfo.id), "title": .string("Factory"), "icon": .string("building.2"), "order": .number(36), "scope": .string("workspace"), "autoNew": .bool(false), "plugin": .string(FactoryPluginInfo.id)])

    private static var workflowTree: JSONValue? {
        guard let path = FixtureFlags.string(forKey: "factoryWorkflow"), let data = try? Data(contentsOf: URL(filePath: path)) else { return nil }
        return try? JSONDecoder().decode(JSONValue.self, from: data)["tree"]
    }

    static let simple: [String: JSONValue] = {
        guard FixtureFlags.bool(forKey: "factorySimple"), let folder = FixtureFlags.string(forKey: "fixtures"), let data = try? Data(contentsOf: URL(filePath: folder).appending(path: "factory-simple.json")) else { return [:] }
        return (try? JSONDecoder().decode([String: JSONValue].self, from: data)) ?? [:]
    }()

    static func answered(_ count: Int) -> JSONValue? {
        guard let tree = simple["answered"], let data = try? JSONEncoder().encode(tree) else { return nil }
        let text = String(decoding: data, as: UTF8.self).replacing("{n}", with: String(count))
        return try? JSONDecoder().decode(JSONValue.self, from: Data(text.utf8))
    }

    static func owns(_ id: String?) -> Bool {
        id == entry || id == asking
    }

    static func page(_ id: String?) -> String? {
        guard let id, simple[id] != nil || [board, card, journal, needs, team, workflow, role, part].contains(id) else { return nil }
        return id
    }

    private static func node(_ type: String, _ id: String? = nil, _ props: [String: JSONValue] = [:], _ children: [JSONValue] = []) -> JSONValue {
        var fields: [String: JSONValue] = ["type": .string(type)]
        if let id { fields["id"] = .string(id) }
        if !props.isEmpty { fields["props"] = .object(props) }
        if !children.isEmpty { fields["children"] = .array(children) }
        return .object(fields)
    }

    static func sidebarTree(selected: String) -> JSONValue {
        func item(_ id: String, _ label: String) -> JSONValue {
            .object(["id": .string(id), "label": .string(label), "activity": .string("factory:page/" + id)])
        }
        return node("tree", "pages", ["selected": .string(selected), "items": .array([item(needs, "Needs you"), item(board, "Product board"), item(journal, "Journal")])])
    }

    static func opens(_ params: JSONValue) -> JSONValue? {
        guard params["slot"]?.stringValue == main else { return nil }
        let value = params["value"]?.stringValue ?? ""
        switch params["action"]?.stringValue {
        case "view": return open(value, replace: true)
        case "teamRow" where value == "fill:dev": return open(role, replace: false)
        case "apply": return open(team, replace: true)
        case "partOpen" where value == "p9": return open(part, replace: false)
        case "stepOpen": return .object(["open": .object(["session": .string(working)])])
        default: return nil
        }
    }

    private static func open(_ page: String, replace: Bool) -> JSONValue {
        .object(["open": .object(["page": .string(page), "replace": .bool(replace)])])
    }

    private static func views(_ page: String) -> JSONValue {
        let items = [(board, "Board"), (team, "Team"), (workflow, "Workflow")].map { JSONValue.object(["id": .string($0.0), "label": .string($0.1)]) }
        return node("tabs", "views", ["segmented": .bool(true), "action": .string("view"), "selected": .string(page), "items": .array(items)])
    }

    private static func cell(_ id: String, _ label: String, detail: String? = nil, caption: String? = nil, icon: String, _ grid: [String: JSONValue]) -> JSONValue {
        var fields: [String: JSONValue] = ["id": .string(id), "label": .string(label), "icon": .string(icon), "grid": .object(["column": .number(0), "label": .string(label)].merging(grid) { $1 })]
        if let detail { fields["detail"] = .string(detail) }
        if let caption { fields["caption"] = .string(caption) }
        return .object(fields)
    }

    private static func page(_ title: String, _ children: [JSONValue]) -> JSONValue {
        node("stack", nil, ["direction": .string("vertical")], [node("header", "header", ["title": .string(title)])] + children)
    }

    static func partTree(queued: Bool = false) -> JSONValue {
        let state = queued ? [node("text", nil, ["text": .string("Queued")])] : [
            node("text", nil, ["text": .string("Stuck at 14:40")]),
            node("button", "again", ["label": .string("Try again"), "action": .string("tryAgain"), "variant": .string("primary")]),
        ]
        return page("#16.9 Search in the journal", state)
    }

    static func mainTree(_ page: String, worker: String = "Dev-1") -> JSONValue {
        if let tree = simple[page] { return tree }
        switch page {
        case team:
            let working = JSONValue.object(["text": .string("Working on #12"), "detail": .string("Add a login"), "icon": .string("play.circle"), "tone": .string("accent")])
            let rows: [JSONValue] = [
                .object(["id": .string("columns"), "label": .string("Board roles"), "section": .bool(true), "cells": .array([.object(["text": .string("Assigned to")]), .object(["text": .string("Current cards")])]), "grid": .object(["column": .number(0), "label": .string("Board role")])]),
                cell("fill:dev", "Developer", detail: "Change assignment", icon: "pencil", ["change": .string("Change")]),
                cell("rolerow:dev:1", worker, detail: "Assigned to Developer · Agent", caption: "Working on #12 · Add a login", icon: "person.crop.circle", ["column": .number(1), "detail": .string("Agent · 15 memory notes"), "now": .array([working])]),
            ]
            return Self.page("Product board", [views(team), node("scroll", nil, [:], [node("list", "roles", ["action": .string("teamRow"), "items": .array(rows)])])])
        case role:
            let rows = [("agent:fa_1", "Dev-1", "square"), ("agent:fa_2", "Dev-2", "checkmark.square.fill")].map { cell($0.0, $0.1, icon: $0.2, ["wide": .bool(true)]) }
            return Self.page("Developer", [
                node("scroll", nil, [:], [node("list", "agents", ["action": .string("choose"), "items": .array(rows)])]),
                node("button", "apply", ["label": .string("Apply changes"), "action": .string("apply"), "variant": .string("primary"), "fill": .bool(true)]),
            ])
        case workflow:
            if let tree = workflowTree { return tree }
            return Self.page("Product board", [views(workflow), node("text", nil, ["text": .string("Workflow page")])])
        case board:
            let cardRow = JSONValue.object(["id": .string(entry), "number": .number(12), "title": .string("Add a login"), "state": .string("Architect · waits for you"), "tone": .string("warning"), "activity": .string("factory:page/" + card)])
            let column = node("boardColumn", "needsYou", ["title": .string("Needs you"), "kind": .string("needsYou"), "count": .number(1), "cards": .array([cardRow])])
            return node("stack", nil, ["direction": .string("vertical")], [node("header", "header", ["title": .string("Product board")]), views(board), node("board", "board", [:], [column] + (drawn("gallery-board")?["children"]?.arrayValue ?? []).filter { ["inProgress", "blocked"].contains($0["props"]?["kind"]?.stringValue) })])
        case card:
            return node("stack", nil, ["direction": .string("vertical")], [node("header", "header", ["title": .string("#12 Add a login")]), node("text", nil, ["text": .string("Card page")])] + ["gallery-parts", "gallery-timebar", "gallery-spend", "gallery-route-times"].compactMap(drawn))
        case part:
            return partTree()
        case journal:
            let lines = (1...30).map { JSONValue.object(["id": .string("line\($0)"), "label": .string("Dev-1 · moved it"), "lead": .string("12:\($0 + 10)"), "icon": .string("arrow.right")]) }
            let body = node("scroll", nil, [:], [node("stack", nil, ["direction": .string("vertical")], [drawn("gallery-paths")].compactMap(\.self) + [node("list", "lines", ["items": .array(lines)])])])
            return node("stack", nil, ["direction": .string("vertical")], [node("header", "header", ["title": .string("Journal")]), body])
        default:
            return node("stack", nil, ["direction": .string("vertical")], [node("header", "header", ["title": .string("Needs you")]), node("text", nil, ["text": .string("Needs you page")])])
        }
    }

    private static func drawn(_ id: String) -> JSONValue? {
        guard let url = Bundle.main.url(forResource: "GalleryFixture", withExtension: "json"), let text = try? String(contentsOf: url, encoding: .utf8) else { return nil }
        let linked = text.replacing(/page\/card:card\d/, with: "page/" + card)
        guard let tree = try? JSONDecoder().decode(JSONValue.self, from: Data(linked.utf8)) else { return nil }
        return find(id, in: tree)
    }

    private static func find(_ id: String, in tree: JSONValue) -> JSONValue? {
        if tree["id"]?.stringValue == id { return tree }
        return tree["children"]?.arrayValue?.lazy.compactMap { find(id, in: $0) }.first
    }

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
