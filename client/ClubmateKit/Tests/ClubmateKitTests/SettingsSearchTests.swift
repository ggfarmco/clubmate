import Foundation
import XCTest

import ClubmateKit
import ClubmateProtocol

final class SettingsSearchTests: XCTestCase {
    private static let agents = #"""
    {"type":"stack","props":{"direction":"vertical"},"children":[
      {"type":"stack","props":{"direction":"vertical","section":"main"},"children":[
        {"type":"stack","props":{"direction":"horizontal"},"children":[{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","props":{"text":"When a task is done"}},{"type":"text","props":{"text":"Clubmate asks before it commits.","style":"muted"}}]},{"type":"select","id":"finish","props":{"value":"ask","segmented":true,"options":[{"value":"ask","label":"Ask"},{"value":"merge","label":"Merge to main"}]}}]},
        {"type":"stack","props":{"direction":"horizontal"},"children":[{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","props":{"text":"Close finished sessions after"}}]},{"type":"select","id":"close-after","props":{"value":"1h","options":[{"value":"1h","label":"1 hour"}]}}]}]},
      {"type":"stack","id":"limits","props":{"direction":"vertical","section":"group","title":"Resource limits","summary":"Off"},"children":[
        {"type":"stack","id":"slots-kind/sim","props":{"direction":"horizontal"},"children":[{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","props":{"text":"Simulators"}}]},{"type":"spacer"}]},
        {"type":"button","id":"slots-add","props":{"label":"Add kind…"}},
        {"type":"button","id":"self-reset","props":{"label":"Reset","variant":"danger","confirm":"Empty it?"}}]},
      {"type":"sheet","id":"slots-sheet","props":{"cancel":"slots-cancel"},"children":[{"type":"text","props":{"text":"x"}}]}]}
    """#

    private static let awake = #"""
    {"type":"stack","props":{"direction":"vertical"},"children":[
      {"type":"stack","props":{"direction":"horizontal"},"children":[{"type":"icon","props":{"name":"clubmate.gourd.fill"}},{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","props":{"text":"Awake"}},{"type":"text","props":{"text":"Kept awake by you."}}]}]},
      {"type":"stack","props":{"direction":"vertical","section":"main"},"children":[
        {"type":"stack","props":{"direction":"horizontal"},"children":[{"type":"radio","id":"choice-hours","props":{"label":"For","value":"hours"}},{"type":"select","id":"hours","props":{"value":"2","options":[{"value":"2","label":"2 hours"}]}}]},
        {"type":"radio","id":"choice-agents","props":{"label":"While agents work","value":"agents"},"children":[{"type":"text","props":{"text":"An agent keeps the Mac awake."}},{"type":"stack","props":{"direction":"horizontal"},"children":[{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","props":{"text":"On battery too"}}]},{"type":"toggle","id":"battery","props":{"value":false}}]}]}]},
      {"type":"stack","props":{"direction":"horizontal"},"children":[{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","props":{"text":"Keep awake with the lid closed"}}]},{"type":"toggle","id":"lid","props":{"value":true}}]}]}
    """#

    private static let metrics = #"""
    {"type":"stack","props":{"direction":"vertical"},"children":[
      {"type":"stack","props":{"direction":"vertical","section":"main"},"children":[
        {"type":"stack","props":{"direction":"horizontal","keywords":"telemetry analytics tracking usage diagnostics"},"children":[{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","props":{"text":"Send speed data"}}]},{"type":"toggle","id":"share","props":{"value":false}}]}]},
      {"type":"stack","props":{"direction":"horizontal"},"children":[{"type":"stack","props":{"direction":"vertical"},"children":[{"type":"text","props":{"text":"Speed report"}}]},{"type":"button","id":"open-report","props":{"label":"Open","openPage":{"workspace":"ws_1","section":"wiki","page":"app/speed.md"}}}]}]}
    """#

    private func tree(_ text: String) throws -> SDUINode {
        try JSONDecoder().decode(SDUINode.self, from: Data(text.utf8))
    }

    private func entries() throws -> [SettingsSearchEntry] {
        let plugins = try JSONDecoder().decode([PluginStatus].self, from: Data(#"[{"id":"remote","state":"running","pid":1,"restarts":0,"lastError":"","manifest":{"name":"Remote","version":"1","contributes":{"sections":[],"commands":[]}}},{"id":"secrets","state":"running","pid":1,"restarts":0,"lastError":"","manifest":{"name":"Secrets","version":"1","contributes":{"sections":[],"commands":[]}}},{"id":"docs","state":"disabled","pid":0,"restarts":0,"lastError":"","manifest":{"name":"Docs","version":"1","contributes":{"sections":[],"commands":[]}}}]"#.utf8))
        return try [SettingsSearch.secrets] + SettingsSearch.entries(native: NativeSettingsState(hidden: [.fallbackFont]))
            + SettingsSearch.entries(tree: tree(Self.agents), plugin: "agents", page: .agents)
            + SettingsSearch.entries(tree: tree(Self.awake), plugin: "awake", page: .awake)
            + SettingsSearch.entries(tree: tree(Self.metrics), plugin: "metrics", page: .privacy)
            + SettingsSearch.entries(shortcuts: ShortcutCatalog.sections(plugins: []), keys: \.defaults)
            + SettingsSearch.entries(plugins: plugins)
    }

    func testATreeBecomesTheRowsThePageDraws() throws {
        let agents = SettingsTree.sections(try tree(Self.agents))
        XCTAssertEqual(agents.map(\.kind), [.main, .group])
        XCTAssertEqual(agents[1].rows.map(\.anchor), ["slots-kind/sim", "slots-add", "self-reset"])
        XCTAssertEqual(agents[1].rows.map(\.safe), [false, true, false])
        XCTAssertEqual(agents[1].sheet?.id, "slots-sheet", "the form stays with the group it edits")

        let awake = SettingsTree.sections(try tree(Self.awake))
        XCTAssertEqual(awake.map(\.kind), [.loose, .main, .loose])
        guard case .banner(let banner) = awake[0].items[0] else { return XCTFail("the Now block is a banner") }
        XCTAssertEqual(banner.title, "Awake")
        XCTAssertEqual(awake[1].rows.map(\.title), ["For", "While agents work", "On battery too"])
        XCTAssertEqual(awake[1].rows.map(\.indented), [false, false, true])
        XCTAssertEqual(awake[1].rows[0].controls.map(\.id), ["hours"])
    }

    func testOpenOfTheReportNamesItsPage() throws {
        let rows = SettingsTree.sections(try tree(Self.metrics)).flatMap(\.rows)
        XCTAssertNil(PageTarget(rows[0].controls[0].props["openPage"]))
        let target = try XCTUnwrap(PageTarget(rows[1].controls[0].props["openPage"]))
        XCTAssertEqual(target.workspace, "ws_1")
        XCTAssertEqual(target.open, NotifyOpen(section: "wiki", page: "app/speed.md"))
    }

    func testAQueryFindsTheRowAPersonMeans() throws {
        let entries = try entries()
        let first = [
            "pair": "native/pairDevice", "remote": "native/pairDevice", "close finished sessions": "agents.settings/close-after",
            "FONT": "native/interfaceFont", "battery": "awake.settings/battery", "lid": "awake.settings/lid",
            "merge": "agents.settings/finish", "palette command": "shortcuts/app.palette",
            "docs": "plugins/docs", "secret": "page/secrets", "keychain": "page/secrets",
            "telemetry": "metrics.settings/share", "analytics": "metrics.settings/share",
        ]
        for (query, anchor) in first {
            let hits = SettingsSearch.results(query, in: entries).flatMap(\.hits)
            XCTAssertEqual(hits.first?.entry.anchor, anchor, query)
        }
        let microphone = SettingsSearchEntry(page: .voice, anchor: "voice.settings/microphone", title: "Microphone")
        XCTAssertEqual(SettingsSearch.results("phone", in: [microphone] + entries).first?.page, .phone, "a page is meant before a part of a word")
        XCTAssertEqual(SettingsSearch.results("mic", in: [microphone] + entries).first?.page, .voice)
        XCTAssertEqual(SettingsSearch.results("merge main", in: entries).first?.hits.first?.option, "Merge to main", "the result says which choice matched")
        XCTAssertEqual(SettingsSearch.results("remote", in: entries).first?.title, "iPhone and iPad · formerly Remote")
        XCTAssertEqual(SettingsSearch.results("remote", in: entries).last?.hits.map(\.entry.safe), [false], "a plugin switch comes last and is never run by a second return")
        XCTAssertEqual(SettingsSearch.results("dark mode", in: entries), [])
        XCTAssertFalse(entries.contains { $0.anchor == NativeSetting.fallbackFont.anchor }, "a row the page hides is not found")
    }

    func testShortcutResultsAreCut() throws {
        let group = try XCTUnwrap(SettingsSearch.results("next", in: entries()).first { $0.page == .shortcuts })
        XCTAssertEqual(group.hits.count, SettingsSearch.shortcutLimit)
        XCTAssertGreaterThan(group.more, 0)
    }
}
