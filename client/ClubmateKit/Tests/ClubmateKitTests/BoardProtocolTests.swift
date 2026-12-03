import Foundation
import XCTest

@testable import ClubmateKit

final class BoardProtocolTests: XCTestCase {
    func testDecodesTheCoreRequestAndEncodesThePNGAsBase64() throws {
        let json = #"{"workspaceId":"ws_1","path":"/r/board.html","root":"/r","width":1260,"maxBytes":2097152}"#
        let request = try JSONDecoder().decode(BoardRenderRequest.self, from: Data(json.utf8))
        XCTAssertEqual(request.path, "/r/board.html")
        XCTAssertEqual(request.width, 1260)
        XCTAssertNil(request.height)
        let reply = try JSONEncoder().encode(BoardRenderReply(png: Data("\u{89}PNG".utf8), width: 2520, height: 1400))
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: reply) as? [String: Any])
        XCTAssertEqual(object["png"] as? String, Data("\u{89}PNG".utf8).base64EncodedString())
        XCTAssertEqual(object["height"] as? Int, 1400)
    }
}
