import Foundation
import Testing

@testable import ClubmateShared

private let calendar: Calendar = {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(identifier: "UTC")!
    calendar.locale = Locale(identifier: "en_GB")
    return calendar
}()

/// Wednesday, 14:00.
private let now = Date(timeIntervalSince1970: 1_798_639_200)

private func report(_ json: String) throws -> UsageReport { try JSONDecoder().decode(UsageReport.self, from: Data(json.utf8)) }

private func source(_ name: String, _ json: String, online: Bool = true, guest: Bool = false) throws -> UsageSource {
    UsageSource(id: name, name: name, report: try report(json), online: online, guest: guest)
}

/// Studio has the new answer, Air the one from before: the same Claude account, seen earlier. The id of its quota is the one that the agents plugin makes.
private let studio = """
{"quotas":[{"id":"dd5ac1f0","provider":"codex","accountId":"c","email":"lee@work.example","windows":[{"minutes":10080,"label":"7d","used":84,"resetsAt":"2026-12-31T12:00:00Z","level":"warning"},{"minutes":90,"label":"90m","resetsAt":"2026-12-30T13:00:00Z"}],"seenAt":"2026-12-30T13:58:00.123456789Z","state":"ok"},
{"id":"0568683daede7a37","provider":"claude","accountId":"k","email":"lee@studio.example","windows":[{"minutes":300,"label":"5h","used":42,"resetsAt":"2026-12-30T16:00:00Z"}],"seenAt":"2026-12-30T13:58:00Z","state":"ok","byTurn":true}],
"worst":{"quota":"dd5ac1f0","provider":"codex","minutes":10080,"label":"7d","used":84,"level":"warning"},"accounts":{}}
"""

@Test func theLimitsOfTwoMacs() throws {
    let air = "{\"account\":\"acc\",\"accountEmail\":\"lee@studio.example\",\"windows\":{\"five_hour\":{\"used\":30,\"resetsAt\":1798646400,\"status\":\"allowed\"}},\"updatedAt\":1798638000}"
    let board = UsageBoard([try source("Studio", studio), try source("Air", air)])
    #expect(board.groups.map { $0.entries.map(\.title) } == [["Codex", "Claude"], []])
    #expect(board.groups[0].entries[1].computers == ["Studio", "Air"])
    #expect(board.groups[0].entries.flatMap { $0.rows(now: now, calendar: calendar).map { $0.label + " " + $0.sentence } } == [
        "7d 84% used · resets Thu at 12:00", "90m — · Reset passed · Awaiting update", "5h 42% used · resets at 16:00",
    ])
    #expect(board.line(now: now)?.sentence(now: now, calendar: calendar) == "Codex · 7d 84% · resets 12:00")
    #expect(board.line(now: now.addingTimeInterval(86_400)) == nil)
    #expect(UsageBoard([try source("Studio", studio, online: false)]).line(now: now) == nil)
    #expect(UsageBoard([try source("Studio", studio, guest: true)]).groups[0].entries.isEmpty)
    #expect(try JSONDecoder().decode(UsageReport.self, from: JSONEncoder().encode(board.groups[0].source.report)).quotas.count == 2)
}
