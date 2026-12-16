import Foundation
import XCTest

import ClubmateProtocol

import ClubmateKit

final class VoiceFaceTests: XCTestCase {
    private func face(_ json: String, hearing: Bool = false, failure: String? = nil) throws -> VoiceFace {
        let conversation = try JSONDecoder().decode(VoiceConversation.self, from: Data(json.utf8))
        return VoiceFace(conversation, hearing: hearing, failure: failure)
    }

    func testEachFieldCombinationNamesOneFace() throws {
        let cases: [(String, Bool, String?, VoiceFace)] = [
            (#"{"phase":"off"}"#, false, nil, .off),
            (#"{"phase":"loading"}"#, false, nil, .loading),
            (#"{"phase":"asleep","asleepWhy":"silence"}"#, false, nil, .asleep),
            (#"{"phase":"listening","mic":true}"#, false, nil, .listening),
            (#"{"phase":"waiting","mic":true}"#, false, nil, .listening),
            (#"{"phase":"listening","mic":true}"#, true, nil, .hearing),
            (#"{"phase":"sending","mic":true,"sendAt":"2026-12-15T10:00:01.500Z"}"#, false, nil, .undo),
            (#"{"phase":"sending"}"#, false, nil, .sending),
            (#"{"phase":"waiting","working":true,"mic":true}"#, false, nil, .working),
            (#"{"phase":"listening","working":true,"mic":true}"#, false, nil, .working),
            (#"{"phase":"speaking","speech":{"id":"s","text":"x"}}"#, false, nil, .speaking),
            (#"{"phase":"speaking","hold":true,"barge":true,"speech":{"id":"s","text":"x"}}"#, false, nil, .interrupted),
            (#"{"phase":"listening","paused":true}"#, false, nil, .paused),
            (#"{"phase":"listening","mic":false,"muted":true,"owner":"phone"}"#, false, nil, .onPhone),
            (#"{"phase":"listening","muted":true}"#, false, nil, .muted),
            (#"{"phase":"listening","error":"speech engine failed"}"#, false, nil, .error),
            (#"{"phase":"listening"}"#, false, "Microphone access is off", .error),
        ]
        for (json, hearing, failure, expected) in cases {
            XCTAssertEqual(try face(json, hearing: hearing, failure: failure), expected, json)
        }
        XCTAssertEqual(Set(cases.map(\.3)), Set(VoiceFace.allCases))
    }

    func testColourTellsWhoseTurnItIs() {
        XCTAssertEqual([VoiceFace.listening, .hearing, .undo].map(\.tone), [.mine, .mine, .mine])
        XCTAssertEqual([VoiceFace.speaking, .interrupted].map(\.tone), [.voice, .voice])
        XCTAssertEqual([VoiceFace.asleep, .paused, .off].map(\.tone), [.closed, .closed, .closed])
        XCTAssertEqual(VoiceFace.error.tone, .broken)
    }
}
