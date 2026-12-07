import Foundation
import XCTest

import ClubmateKit

@MainActor
final class ShortcutOverridesTests: XCTestCase {
    private let palette = ShortcutEntry(id: "app.palette", action: "Command Palette", defaults: ["cmd+k"], place: "everywhere", scope: .everywhere)
    private let chat = ShortcutEntry(id: "app.toggle-chat", action: "Toggle Chat", defaults: ["cmd+b"], place: "chat sections", scope: .everywhere)
    private let pause = ShortcutEntry(id: "plugin:cron:p", action: "Pause", defaults: ["p"], place: "cron", scope: .context("cron"))
    private let edit = ShortcutEntry(id: "plugin:cron:e", action: "Edit", defaults: ["e"], place: "cron", scope: .context("cron"))
    private let gate = ShortcutEntry(id: "plugin:agents:e", action: "Edit the gate", defaults: ["e"], place: "agents", scope: .context("agents"))
    private let fullDiff = ShortcutEntry(id: "transcript.full-diff", action: "Full diff", defaults: ["cmd+d"], place: "agent transcript", scope: .context("transcript"), lock: .standard)

    private func store() throws -> (ShortcutOverrides, UserDefaults) {
        let name = "ShortcutOverridesTests-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        addTeardownBlock { defaults.removePersistentDomain(forName: name) }
        return (ShortcutOverrides(defaults: defaults), defaults)
    }

    func testChangesPersistAndReset() throws {
        let (overrides, defaults) = try store()
        overrides.set("cmd+shift+k", at: 0, for: palette)
        overrides.set("cmd+opt+k", at: 1, for: palette)
        overrides.set(nil, at: 0, for: pause)
        overrides.set("x", at: 0, for: gate)
        let saved = ShortcutOverrides(defaults: defaults)
        XCTAssertEqual(saved.keys(palette), ["cmd+shift+k", "cmd+opt+k"])
        XCTAssertEqual(saved.keys(pause), [])
        XCTAssertEqual(saved.pluginKeys(plugin: "cron", key: "p"), [])
        XCTAssertEqual(saved.pluginKeys(plugin: "cron", key: "e"), ["e"])
        XCTAssertEqual(saved.pluginKeys(plugin: "agents", key: "e"), ["e"])

        saved.reset(palette)
        XCTAssertEqual(saved.keys(palette), ["cmd+k"])
        XCTAssertTrue(saved.isChanged(pause))
        saved.resetAll()
        XCTAssertEqual(ShortcutOverrides(defaults: defaults).changed, [:])
    }

    func testRefusedKeys() throws {
        let (overrides, _) = try store()
        let cases: [(String, ShortcutEntry, String)] = [
            ("cmd+q", palette, "⌘Q quits Clubmate (macOS). Press another key."),
            ("down", pause, "↓ moves the selection in every pane. Press another key."),
            ("shift+x", palette, "A key that works everywhere needs ⌘ or ⌃. Press another key."),
            ("cmd+d", palette, "⌘D is Full diff (agent transcript), a fixed key. Press another key."),
        ]
        for (key, entry, message) in cases {
            XCTAssertEqual(overrides.check(key, at: 0, for: entry, in: [entry, fullDiff]), .refused(message), key)
        }
        XCTAssertEqual(overrides.check("f5", at: 0, for: palette, in: [palette]), .ok)
        XCTAssertEqual(overrides.check("x", at: 0, for: pause, in: [pause]), .ok)
    }

    func testConflictByScopeAndReplace() throws {
        let (overrides, _) = try store()
        let entries = [palette, chat, pause, edit, gate]
        XCTAssertEqual(overrides.check("cmd+b", at: 0, for: palette, in: entries), .conflict(chat))
        XCTAssertEqual(overrides.check("cmd+b", at: 0, for: pause, in: entries), .conflict(chat))
        XCTAssertEqual(overrides.check("e", at: 0, for: pause, in: entries), .conflict(edit))
        XCTAssertEqual(overrides.check("p", at: 0, for: gate, in: entries), .ok)

        overrides.replace("cmd+b", at: 0, for: palette, taking: chat)
        XCTAssertEqual(overrides.keys(palette), ["cmd+b"])
        XCTAssertEqual(overrides.keys(chat), [])
        XCTAssertEqual(overrides.using("cmd+b", in: entries).map(\.id), [palette.id])

        overrides.reset(chat, taking: [palette])
        XCTAssertEqual(overrides.keys(chat), ["cmd+b"])
        XCTAssertEqual(overrides.keys(palette), [])
    }

    func testDefaultPairsNeverConflictAndRangesAreLocked() throws {
        let (overrides, _) = try store()
        let new = ShortcutEntry(id: "app.new", action: "New", defaults: ["cmd+n"], place: "everywhere", scope: .everywhere)
        let cronNew = ShortcutEntry(id: "plugin:cron:cmd+n", action: "Ask an agent", defaults: ["cmd+n"], place: "cron", scope: .context("cron"))
        overrides.set("cmd+shift+j", at: 0, for: new)
        XCTAssertEqual(overrides.check("cmd+n", at: 0, for: new, in: [new, cronNew]), .ok)
        XCTAssertEqual(overrides.check("cmd+n", at: 0, for: palette, in: [palette, cronNew]), .conflict(cronNew))

        let entries = ShortcutCatalog.sections(plugins: []).flatMap(\.entries)
        XCTAssertEqual(overrides.check("cmd+3", at: 0, for: palette, in: entries), .refused("⌘3 is \(AppShortcuts.goToTab.action) (everywhere), a fixed key. Press another key."))
        XCTAssertEqual(overrides.using("ctrl+cmd+4", in: entries).map(\.id), [AppShortcuts.jumpSession.id])
        XCTAssertEqual(overrides.using("cmd+opt+2", in: entries).map(\.id), [AppShortcuts.dockSlot.id])
    }

    func testCatalogLocksMacOSAndStandardKeys() throws {
        let plugins = try JSONDecoder().decode([PluginStatus].self, from: Data(#"""
            [{"id": "cron", "state": "running", "pid": 1, "restarts": 0, "lastError": "",
              "manifest": {"name": "Cron", "version": "0.1.0", "contributes": {"sections": [], "commands": [],
                "shortcuts": [{"keys": "p", "action": "Pause"}, {"keys": "j", "action": "Next"}]}}},
             {"id": "agents", "state": "running", "pid": 2, "restarts": 0, "lastError": "",
              "manifest": {"name": "Agents", "version": "0.1.0", "contributes": {"sections": [], "commands": [],
                "shortcuts": [{"keys": "cmd+i", "action": "Context"}]}}}]
            """#.utf8))
        let sections = ShortcutCatalog.sections(plugins: plugins)
        let entries = Dictionary(sections.flatMap(\.entries).map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        XCTAssertEqual(sections.map(\.id), ["app", "plugin.agents", "plugin.cron", "standard"])
        XCTAssertEqual(entries["plugin:agents:cmd+i"]?.lock, .app)
        XCTAssertNil(entries["plugin:cron:p"]?.lock)
        XCTAssertEqual(entries["plugin:cron:j"]?.lock, .standard)
        XCTAssertEqual(entries["app.close"]?.lock, .macOS)
        for item in ShortcutCatalog.menu {
            for key in item.shortcut.keys {
                XCTAssertNil(ShortcutCatalog.lock(of: key), "\(item.shortcut.id) \(key)")
            }
        }
    }

    func testRecordedKeyNamesAndGhosttyBinds() {
        XCTAssertEqual(KeyCombo.name(keyCode: 40, command: true, control: false, option: false, shift: true), "shift+cmd+k")
        XCTAssertEqual(KeyCombo("f5")?.label, "F5")
        let text = """
            keybind = super+ctrl+s=toggle_split_zoom
            keybind = global:alt+arrow_up=goto_split:top
            keybind = super+==increase_font_size:1
            keybind = ctrl+a>n=new_window
            """
        XCTAssertEqual(GhosttyKeybinds.labels(in: text), ["⌃⌘S", "⌥↑", "⌘="])
    }
}
