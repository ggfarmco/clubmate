import Foundation
import XCTest

@testable import ClubmateKit

final class PaletteRankTests: XCTestCase {
    private struct Fixture: Decodable {
        struct Thing: Decodable {
            let id: String
            let kind: String
            let title: String
            let number: Int?
            let state: String?
            let at: Int64
            let ended: Bool?
            let parked: Bool?
            let service: Bool?
        }

        struct Row: Decodable, Equatable {
            let id: String
            let start: Int?
        }

        struct Case: Decodable {
            let query: String
            let recents: [String]?
            let rows: [Row]
        }

        let commands: [String]
        let things: [Thing]
        let cases: [Case]
    }

    static func sources(_ path: String) -> URL {
        URL(fileURLWithPath: #filePath).deletingLastPathComponent().appending(path: path)
    }

    func testOrderAndMatchesAreThoseOfTheApprovedRules() throws {
        let fixture = try JSONDecoder().decode(Fixture.self, from: Data(contentsOf: Self.sources("Fixtures/palette-rank.json")))
        let commands = fixture.commands.map { PaletteCommand(PaletteEntry(id: "x:" + $0, title: $0, detail: "")) }
        let things = try fixture.things.map { row in
            PaletteThing(id: row.id, kind: try XCTUnwrap(PaletteKind(rawValue: row.kind)), number: row.number, title: row.title, state: row.state ?? "", at: row.at, ended: row.ended ?? false, parked: row.parked ?? false, service: row.service ?? false)
        }
        for item in fixture.cases {
            let recents = Dictionary(uniqueKeysWithValues: (item.recents ?? []).enumerated().map { ($1, $0) })
            let hits = PaletteRank.pick(things, commands: commands, query: PaletteText(item.query).units, recents: recents)
            XCTAssertEqual(hits.map { Fixture.Row(id: $0.id, start: $0.start) }, item.rows, item.query)
        }
    }

    func testALetterThatGrowsInLowercaseKeepsThePlaceOfTheMatch() {
        let title = PaletteText("İzmir plan")
        XCTAssertEqual(title.units.count, title.drawn.utf16.count)
        XCTAssertEqual(PaletteRank.at(title.units, PaletteText("plan").units)?.start, 6)
    }

    func testEveryTextThatFoundACommandStillFindsIt() throws {
        let entries = CommandPalette.entries(
            commands: [
                try command(id: "awake.on", title: "Keep Mac awake until turned off"), try command(id: "editor-nvim.import-config", title: "Import ~/.config/nvim…"),
                try command(id: "factory.away", title: "I'm away"), try command(id: DocsPicker.listCommand, title: "", hidden: true),
            ],
            sections: [], sidebar: true, chat: true,
            workspaces: [PaletteWorkspace(id: "a", name: "demo"), PaletteWorkspace(id: "b", name: "Ёлка"), PaletteWorkspace(id: "h", name: "Home", home: true)], active: "a",
            folders: [PaletteFolder(path: "/w/shop", repo: true)], running: PaletteRunning(terminals: [.init(id: "t", name: "zsh")])
        )
        XCTAssertGreaterThan(entries.count, 15)
        let commands = entries.map(PaletteCommand.init)
        for entry in entries {
            let title = Array(entry.title)
            let initials = String(entry.title.split(separator: " ").compactMap(\.first))
            for text in title.indices.map({ String(title[...$0]) }) + title.indices.map({ String(title[$0...]) }) + [initials] {
                let query = text.trimmingCharacters(in: .whitespaces)
                let before = Set(FuzzyRank.rank(entries, query: query, text: \.title).map(\.id))
                let now = Set(PaletteRank.commands(commands, PaletteText(query).units).map(\.id))
                XCTAssertTrue(before.isSubset(of: now), "\(query): \(before.subtracting(now))")
            }
        }
    }

    func testAgoReadsAsInTheSidebar() throws {
        struct Case: Decodable {
            let seconds: Double
            let text: String
        }
        let cases = try JSONDecoder().decode([Case].self, from: Data(contentsOf: Self.sources("../../../../plugins/agents/testdata/ago.json")))
        let utc = try XCTUnwrap(TimeZone(identifier: "UTC"))
        let now = try XCTUnwrap(ISO8601DateFormatter().date(from: "2026-03-05T12:00:00Z"))
        for item in cases {
            XCTAssertEqual(PaletteSide.ago(now.addingTimeInterval(-item.seconds), now: now, zone: utc), item.text)
        }
    }

    private func command(id: String, title: String, hidden: Bool = false) throws -> Command {
        try JSONDecoder().decode(Command.self, from: JSONSerialization.data(withJSONObject: ["id": id, "title": title, "plugin": String(id.prefix { $0 != "." }), "hidden": hidden]))
    }
}
