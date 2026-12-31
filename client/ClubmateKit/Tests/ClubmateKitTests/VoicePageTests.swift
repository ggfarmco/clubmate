import XCTest
@testable import ClubmateKit

@MainActor
final class VoicePageTests: XCTestCase {
    private final class Microphone: VoiceAudioSource {
        var permissionPrompts: Bool { false }
        func permission() async -> Bool { true }
        func select(_ microphone: String) {}
        func start(onChunk: @escaping @MainActor (Data) -> Void, onEnd: @escaping @MainActor (VoiceCaptureEnd) -> Void) throws {}
        func stop() async {}
    }

    func testEachTurnUsesThePageVisibleAtPress() async throws {
        var shown: PageRoute?
        var sent: [JSONValue] = []
        let voice = VoiceController(run: { invocation in
            if invocation.id == "voice.start", let pointer = invocation.args["pointer"] { sent.append(pointer) }
            return .failure(.notRunning)
        }, source: Microphone(), pointer: {
            .mac(section: shown?.route.components(separatedBy: ".").first ?? "", drawn: shown)
        })
        for (route, key, value) in [("wiki.page", "page", "README.md"), ("factory.card", "card", "fc_1"), ("agents.session", "session", "agt_1")] {
            shown = PageRoute(route, [key: value])
            voice.begin()
            shown = nil
            for _ in 0..<100 where voice.active { try await Task.sleep(for: .milliseconds(5)) }
            let pointer = try XCTUnwrap(sent.last)
            XCTAssertEqual(pointer["page"]?["route"], .string(route))
            XCTAssertEqual(pointer["page"]?["params"], .object([key: .string(value)]))
            XCTAssertNil(pointer["selection"])
        }
        XCTAssertEqual(sent.count, 3)
    }
}
