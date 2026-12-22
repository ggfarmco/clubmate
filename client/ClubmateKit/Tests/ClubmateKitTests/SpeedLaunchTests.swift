import Foundation
import XCTest

@testable import ClubmateKit

@MainActor
final class SpeedLaunchTests: XCTestCase {
    private let zero = Date()
    private var state = SpeedTrace.Content.waiting

    private func pass(_ launch: inout SpeedLaunch, _ seconds: TimeInterval, window: Bool = true) -> [SpeedSample] {
        launch.passEnded(at: zero.addingTimeInterval(seconds)) { window }
    }

    func testAStartCountsFromTheProcessWhenItsKindIsKnown() {
        var launch = SpeedLaunch(zero: zero)
        launch.shows { self.state }
        XCTAssertEqual(pass(&launch, 0.25, window: false), [])
        XCTAssertEqual(pass(&launch, 0.5), [])
        state = .ready
        XCTAssertEqual(pass(&launch, 1), [])
        launch.connected(.cold)
        XCTAssertEqual(pass(&launch, 3), [.time("start.window.cold", 500), .time("start.content.cold", 1000)])
        XCTAssertEqual(pass(&launch, 4), [])
        XCTAssertTrue(launch.isDone)
    }

    func testAFailedConnectGivesNoStart() {
        var launch = SpeedLaunch(zero: zero)
        launch.connected(nil)
        launch.connected(.cold)
        XCTAssertEqual(pass(&launch, 1), [])
    }

    func testContentTheUserOpenedOrNoContentIsNotAStart() {
        for end in [{ $0.showsNothing() }, { $0.userActed() }] as [(inout SpeedLaunch) -> Void] {
            var launch = SpeedLaunch(zero: zero)
            launch.connected(.warm)
            end(&launch)
            launch.shows { .ready }
            XCTAssertEqual(pass(&launch, 1), [.time("start.window.warm", 1000)])
        }
    }
}
