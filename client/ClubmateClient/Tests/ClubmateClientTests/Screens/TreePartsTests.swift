import Foundation
import XCTest

import ClubmateProtocol
@testable import ClubmateClient

/// Answers with the base or with the part that the params name, and remembers what is open.
private actor PartsChannel: QueueChannel {
    nonisolated let hostKey: Data? = Data([1])
    nonisolated let notifications = AsyncStream<ChannelNotification> { _ in }
    let all: [String: String]
    private var trees: [String: String]
    private var subs = 0
    private(set) var open: [String: String] = [:]
    private(set) var acts: [ScreenAct] = []

    init(_ trees: [String: String]) { (all, self.trees) = (trees, trees) }

    func call(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        switch method {
        case "workspace.list": return .array([.object(["id": .string("ws_1")])])
        case "ui.open":
            let key = params["params"]?["part"]?.stringValue ?? "", count = params["params"]?["count"]?.stringValue ?? ""
            guard let tree = trees[key + (count == "100" || count.isEmpty ? "" : "/" + count)] else { throw ChannelError.refused(code: 0, reason: "gone", message: "gone") }
            subs += 1
            open["s\(subs)"] = key
            let node = try JSONDecoder().decode(JSONValue.self, from: Data(#"{"id":"sessions","type":"tree","props":\#(tree)}"#.utf8))
            return .object(["sub": .string("s\(subs)"), "epoch": .string("e"), "rev": .number(1), "reset": .object(["tree": node])])
        case "ui.close":
            open[params["subscription"]?.stringValue ?? ""] = nil
            return .object([:])
        case "ui.act":
            acts.append(try params.decode(ScreenAct.self))
            return .object(["ok": .bool(true)])
        default: return .object([:])
        }
    }

    func close() async {}
}

@MainActor
final class TreePartsTests: XCTestCase {
    private let ref = ScreenRef(workspace: WorkspaceRef(computer: "mac", workspace: "ws_1"), route: "agents.list")

    /// A list in parts reads as one tree: a row shows once, a fold inside a part holds, a menu acts where it came from, and one computer sends at most 12 parts.
    func testPartsJoinOneTreeWithinTheBudget() async throws {
        let many = (1...13).map { #"{"id":"g\#($0)","label":"G","hasChildren":true,"part":"p\#($0)"}"# }.joined(separator: ",")
        let row = #"{"id":"live","label":"part","hasChildren":true,"part":"under:live","children":[{"id":"kid","label":"Kid"}]}"#
        let channel = PartsChannel([
            "": #"{"items":[{"id":"old","label":"Older","hasChildren":true,"part":"list:old","children":[{"id":"live","label":"base","hasChildren":true,"part":"under:live"}]},\#(many)],"phoneGroups":[{"key":"older","label":"Older","count":3,"part":"phone:older"}]}"#,
            "list:old": #"{"items":[{"id":"old","label":"x","hasChildren":true,"part":"list:old","left":1,"children":[{"id":"a","label":"A"},\#(row)]}],"historyMenus":[{"items":["a","live"],"menu":[{"action":"restore","label":"Restore"}]}]}"#,
            "list:old/200": #"{"items":[{"id":"old","label":"x","hasChildren":true,"part":"list:old","children":[{"id":"a","label":"A"},{"id":"live","label":"x","part":"under:live"},{"id":"b","label":"B"}]}]}"#,
            "under:live": #"{"items":[{"id":"old","label":"x","part":"list:old","children":[\#(row)]}]}"#,
            "phone:older": #"{"items":[],"phoneGroups":[{"key":"older","label":"x","count":9,"part":"phone:older","rows":["a","b"]}]}"#,
            "at:far": #"{"items":[{"id":"old","label":"x","part":"list:old","children":[{"id":"far","label":"Far"}]}]}"#,
        ].merging((1...13).map { ("p\($0)", #"{"items":[{"id":"g\#($0)","label":"G","part":"p\#($0)","children":[{"id":"k\#($0)","label":"K"}]}]}"#) }) { $1 })
        let folder = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let storage = try Storage(folder: folder, fold: ScreenFold.fold)
        let delivery = try await Outbox.open(storage)
        let client = ClientWorkspace(ref: ref.workspace, env: ScreenEnv(idiom: "desktop", width: "regular", input: "pointer"), caps: nil, storage: storage, queue: delivery) { _, _ in }
        let line = try queueClient("mac", channel)
        try await delivery.connect("mac", client: line) { queueTrust() }
        client.connect(line)
        let model = client.open(ref)
        func rows(_ id: String) -> [SDUITreeItem] {
            func find(_ items: [SDUITreeItem]) -> SDUITreeItem? { items.lazy.compactMap { $0.id == id ? $0 : find($0.children) }.first }
            return find(model.tree?.treeItems() ?? [])?.children ?? []
        }
        try await until("the base") { model.tree != nil }
        XCTAssertEqual(rows("old").map(\.id), ["live"])

        client.pick("far", on: ref, by: "window")
        try await until("the path") { rows("old").map(\.id) == ["live", "far"] }
        model.send(node: "sessions", action: "expand", value: .string("old"))
        try await until("the part") { rows("old").map(\.id) == ["a", "live", "far", "more:list:old"] }
        XCTAssertEqual(rows("old")[1].item.label, "base")
        model.send(node: "sessions", action: "expand", value: .string("live"))
        try await until("the fold in the part") { rows("old")[1].expanded && rows("live").map(\.id) == ["kid"] }
        model.send(node: "sessions", action: "restore", item: "a", value: .string("a"))
        try await untilAsync("the action") { await channel.acts.last?.params?["part"] == "list:old" }
        model.send(node: "sessions", action: "select", value: .string("more:list:old"))
        try await until("more rows") { rows("old").map(\.id) == ["a", "live", "b", "far"] }

        client.want([PartWish(key: "phone:older", row: "older")], on: ref, by: "phone") { _ in }
        try await until("the phone group") { model.tree?.props["phoneGroups"]?.arrayValue?.first?["rows"]?.arrayValue?.count == 2 }
        XCTAssertEqual(model.tree?.props["phoneGroups"]?.arrayValue?.first?["count"]?.numberValue, 3)

        for n in 1...13 {
            model.send(node: "sessions", action: "expand", value: .string("g\(n)"))
            try await until("group \(n)") { rows("g\(n)").map(\.id) == ["k\(n)"] }
        }
        let kept = ["", "at:far", "list:old"]
        try await untilAsync("twelve parts") { await channel.open.values.sorted() == (kept + (4...13).map { "p\($0)" }).sorted() }
        XCTAssertEqual(model.tree?.treeItems().first { $0.id == "g1" }?.expanded, false)

        client.disconnect()
        let next = PartsChannel(await channel.all)
        let again = try queueClient("mac", next)
        client.connect(again)
        try await untilAsync("the parts of the new line") { await next.open.count == 13 }
        model.send(node: "sessions", action: "expand", value: .string("g1"))
        try await untilAsync("one more for the oldest") { await Set(next.open.values) == Set(kept + ["p1"] + (5...13).map { "p\($0)" }) }
    }

    private func until(_ what: String, _ met: @escaping @MainActor () -> Bool) async throws {
        try await untilAsync(what) { met() }
    }

    private func untilAsync(_ what: String, _ met: @escaping @MainActor () async -> Bool) async throws {
        for _ in 0..<800 { if await met() { return } else { try await Task.sleep(for: .milliseconds(5)) } }
        XCTFail("not in time: \(what)")
        throw CancellationError()
    }
}
