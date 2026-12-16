import Foundation
import XCTest

import ClubmateProtocol

@testable import CompanionKit

final class VoiceModeScreenTests: XCTestCase {
    private func screen(_ json: String, status: VoiceMode.Status = .on, muted: Bool = false, partial: String = "", failure: String? = nil) throws -> VoiceModeScreen {
        let conversation = try JSONDecoder().decode(VoiceConversation.self, from: Data(json.utf8))
        return VoiceModeScreen(status: status, conversation: conversation, muted: muted, partial: partial, failure: failure)
    }

    func testEachStateNamesOneFaceAndTheControlItNeeds() throws {
        let cases: [(String, VoiceMode.Status, Bool, String, VoiceModeScreen.Face, VoiceModeScreen.Action?)] = [
            (#"{"phase":"loading"}"#, .on, false, "", .loading, nil),
            (#"{"phase":"listening","mic":true}"#, .on, false, "", .listening, nil),
            (#"{"phase":"listening","mic":true}"#, .on, false, "закоммить", .hearing, nil),
            (#"{"phase":"listening","mic":true,"working":true}"#, .on, false, "", .working, nil),
            (#"{"phase":"sending","mic":true,"sendAt":"2026-12-16T10:00:01.500Z"}"#, .on, false, "", .undo, nil),
            (#"{"phase":"sending"}"#, .on, false, "", .sending, nil),
            (#"{"phase":"waiting","working":true,"mic":true}"#, .on, false, "", .working, nil),
            (#"{"phase":"speaking","speech":{"id":"s","text":"x"}}"#, .on, false, "", .speaking, nil),
            (#"{"phase":"speaking","hold":true,"barge":true,"speech":{"id":"s","text":"x"}}"#, .on, false, "", .interrupted, nil),
            (#"{"phase":"listening","mic":false}"#, .on, true, "", .muted, .unmute),
            (#"{"phase":"asleep","asleepWhy":"silence"}"#, .on, false, "", .asleep, .wake),
            (#"{"phase":"asleep","asleepWhy":"call"}"#, .on, false, "", .call, .wake),
            (#"{"phase":"listening","mic":true}"#, .linkLost, false, "", .lost, nil),
            (#"{"phase":"listening","error":"speech engine failed"}"#, .on, false, "", .error, nil),
        ]
        for (json, status, muted, partial, face, action) in cases {
            let screen = try screen(json, status: status, muted: muted, partial: partial)
            XCTAssertEqual(screen.face, face, json)
            XCTAssertEqual(screen.action, action, json)
        }
        XCTAssertEqual(Set(cases.map(\.4)), Set(VoiceModeScreen.Face.allCases))
    }

    func testTheFirstRunCardShowsOnceAndTheCancelQuestionReplacesTheLine() throws {
        let first = try screen(#"{"phase":"listening","mic":true,"firstRun":true}"#)
        XCTAssertTrue(first.firstRunCard)
        let seen = VoiceModeScreen(status: .on, conversation: try JSONDecoder().decode(VoiceConversation.self, from: Data(#"{"phase":"listening","firstRun":true}"#.utf8)), muted: false, firstRunSeen: true)
        XCTAssertFalse(seen.firstRunCard)
        XCTAssertEqual(try screen(#"{"phase":"listening","mic":true,"confirm":"cancel"}"#).line, "Stop the agent? Say «да» / yes")
    }
}
