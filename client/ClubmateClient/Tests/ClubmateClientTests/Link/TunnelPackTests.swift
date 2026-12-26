import CryptoKit
import Foundation
import XCTest

@testable import ClubmateClient

final class TunnelPackTests: XCTestCase {
    func testUnpacksGoPacks() throws {
        for p in try TunnelVectors.load().packs {
            let m = TunnelMessage(type: try XCTUnwrap(TunnelType(rawValue: p.type)), flags: p.flags, msg: 1, plain: Data(hex: p.plain))
            let (head, body) = try TunnelPack.unpack(m, dict: p.dict)
            XCTAssertEqual(head.map { String(decoding: $0, as: UTF8.self) } ?? "", p.head, p.name)
            XCTAssertEqual(body.hex, p.body, p.name)
        }
    }

}
