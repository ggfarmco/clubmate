import AVFoundation
import XCTest

import ClubmateKit

final class VoiceCaptureRulesTests: XCTestCase {
    func testOnlyACaptureRightAfterEchoCancellationIsReopenedWhenItIsSilent() {
        XCTAssertNil(VoiceSilentStart.limit(sinceEcho: nil, builtIn: true))
        XCTAssertNil(VoiceSilentStart.limit(sinceEcho: .seconds(10), builtIn: false))
        XCTAssertEqual(VoiceSilentStart.limit(sinceEcho: .milliseconds(100), builtIn: true), .milliseconds(300))
        XCTAssertEqual(VoiceSilentStart.limit(sinceEcho: .milliseconds(100), builtIn: false), .seconds(3))
    }

    func testARestartKeepsTheSameMicrophoneAndEndsAfterThree() {
        var chosen = VoiceRestarts()
        XCTAssertEqual((0..<4).map { _ in chosen.next(chosen: true, connected: true, heard: true) }, [.reopen, .reopen, .reopen, .lost])
        XCTAssertEqual(chosen.next(chosen: true, connected: false, heard: false), .gone)

        var standard = VoiceRestarts()
        XCTAssertEqual(standard.next(chosen: false, connected: true, heard: false), .reopen)
        XCTAssertEqual(standard.next(chosen: false, connected: true, heard: true), .lost)
        XCTAssertEqual(standard.left, 2)
    }
}
