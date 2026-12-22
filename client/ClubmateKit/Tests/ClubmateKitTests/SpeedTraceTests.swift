import Foundation
import XCTest

@testable import ClubmateKit

@MainActor
final class SpeedTraceTests: XCTestCase {
    private var trace = SpeedTrace()
    private var state = SpeedTrace.Content.waiting

    private func open(_ open: SpeedOpen = .sessionSwitch, at time: TimeInterval) {
        trace.input(at: time, kind: .key(typing: false))
        trace.begin(open) { self.state }
    }

    private func names(_ time: TimeInterval) -> [String] {
        trace.passEnded(at: time).map(\.action).filter { $0 != "input" }
    }

    func testAKeptViewGivesOneSample() {
        state = .ready
        open(at: 10)
        XCTAssertEqual(trace.passEnded(at: 10.5), [.time("input", 500), .time("session.switch.kept", 500)])
        XCTAssertEqual(trace.passEnded(at: 11), [])
    }

    func testContentCountsFromItsInputWithOtherInputsBetween() {
        open(at: 10)
        XCTAssertEqual(names(10.5), ["session.switch.local"])
        for time in [11.0, 12, 13] {
            trace.input(at: time, kind: .key(typing: true))
            XCTAssertEqual(names(time + 0.5), ["type"])
        }
        state = .ready
        XCTAssertEqual(trace.passEnded(at: 15), [.time("session.switch.content", 5000)])
    }

    func testAnOpenWithNoContentEndsAtItsFrame() {
        state = .bare
        open(.palette, at: 10)
        XCTAssertEqual(names(10.5), ["palette.open.local"])
        XCTAssertFalse(trace.isOpen)
    }

    func testLeavingCountsFromTwoSeconds() {
        for (leaves, want) in [(12.0, ["session.switch.left"]), (11.875, [])] {
            state = .waiting
            open(at: 10)
            _ = trace.passEnded(at: 10.5)
            state = .gone
            XCTAssertEqual(names(leaves), want)
        }
    }

    func testANewOpenEndsTheOneBefore() {
        open(at: 10)
        _ = trace.passEnded(at: 10.5)
        open(.screen("wiki"), at: 13)
        XCTAssertEqual(names(13.5), ["session.switch.left", "screen.wiki.local"])
    }

    func testAWorkspaceSwitchWinsOverTheScreenOfItsPass() {
        open(.workspace, at: 10)
        trace.begin(.screen("wiki")) { .ready }
        XCTAssertEqual(names(10.5), ["workspace.switch.local"])
    }

    func testContentAfterAMinuteIsATimeout() {
        open(at: 10)
        _ = trace.passEnded(at: 10.5)
        state = .ready
        XCTAssertEqual(names(70), ["session.switch.timeout"])
        XCTAssertEqual(names(71), [])
    }

    func testNothingCountsWithNoInput() {
        trace.begin(.sessionSwitch) { .ready }
        XCTAssertNil(trace.hand())
        XCTAssertEqual(trace.passEnded(at: 1), [])
    }

    func testAHandedInputCountsFromItsOwnTime() throws {
        trace.input(at: 10, kind: .key(typing: false))
        let token = try XCTUnwrap(trace.hand())
        for time in [10.5, 11, 12] { _ = trace.passEnded(at: time) }
        trace.begin(.sessionJump, from: token) { .ready }
        XCTAssertEqual(trace.passEnded(at: 13), [.time("session.jump.kept", 3000)])
        trace.begin(.sessionJump, from: token) { .ready }
        XCTAssertEqual(trace.passEnded(at: 70), [])
    }

    func testAClickIsOneInputWithItsLongerPass() {
        trace.input(at: 10, kind: .down)
        XCTAssertEqual(trace.passEnded(at: 10.25), [])
        trace.input(at: 11, kind: .up)
        XCTAssertEqual(trace.passEnded(at: 11.125), [.time("input", 250)])
        trace.input(at: 12, kind: .down)
        XCTAssertEqual(trace.passEnded(at: 12.5), [])
        trace.input(at: 13, kind: .key(typing: false))
        XCTAssertEqual(trace.passEnded(at: 13.125), [.time("input", 500), .time("input", 125)])
    }

    func testAHangStartsAtAQuarterSecondAfterTheStart() {
        trace.woke(at: 1)
        XCTAssertEqual(trace.passEnded(at: 2), [])
        trace.countsHangs = true
        trace.woke(at: 10)
        XCTAssertEqual(trace.passEnded(at: 10.249), [])
        trace.woke(at: 11)
        XCTAssertEqual(trace.passEnded(at: 11.25), [.time("hang", 250)])
    }
}
