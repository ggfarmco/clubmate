import CryptoKit
import Foundation
import XCTest

@testable import ClubmateClient

final class TunnelCryptoTests: XCTestCase {
    func testHandshakeMatchesVectors() throws {
        let v = try TunnelVectors.load()
        let macPub = Data(hex: v.macStaticPub)
        XCTAssertEqual(try Tunnel.decodeKey(v.macKey), macPub)
        XCTAssertEqual(Tunnel.encodeKey(macPub), v.macKey)
        XCTAssertThrowsError(try Tunnel.decodeKey(Data(repeating: 0xfb, count: 32).base64EncodedString().replacingOccurrences(of: "=", with: "")))
        XCTAssertEqual(Tunnel.keyID(macPub), v.kid)
        XCTAssertEqual(try v.key(v.macStaticPriv).publicKey.rawRepresentation, macPub)

        XCTAssertEqual(Tunnel.ticketHash("cmk_vector"), v.ticketHash)
        let (hs, msg1) = try TunnelHandshake.initiate(macKey: macPub, ephemeral: v.key(v.deviceEphPriv), dicts: v.dicts, ticketHash: v.ticketHash)
        XCTAssertEqual(hs.ephemeral.publicKey.rawRepresentation.hex, v.deviceEphPub)
        XCTAssertEqual([hs.h0.hex, hs.h1.hex, hs.es.hex, hs.k1.hex], [v.h0, v.h1, v.es, v.k1])
        XCTAssertEqual(msg1.hex, v.msg1)

        let (mac, msg2) = try TunnelTestResponder.respond(channel: v.channel, msg1: msg1, statics: [Curve25519.KeyAgreement.PrivateKey(), v.key(v.macStaticPriv)], ephemeral: v.key(v.macEphPriv))
        XCTAssertEqual(msg2.hex, v.msg2)
        let dev = try hs.finish(channel: v.channel, msg2: Data(hex: v.msg2))
        XCTAssertEqual([dev.keys.ee.hex, dev.keys.h2.hex, dev.keys.k2.hex, dev.keys.kdm.hex, dev.keys.kmd.hex], [v.ee, v.h2, v.k2, v.kDM, v.kMD])
        XCTAssertEqual([dev.dict, mac.dict], [v.dict, v.dict])
        XCTAssertEqual([dev.keyID, mac.keyID], [v.kid, v.kid])
    }

    func testLineMatchesVectors() throws {
        let v = try TunnelVectors.load()
        XCTAssertEqual(LineAccess.socketChannel(Data(hex: v.msg1)), v.socketChannel)
        XCTAssertEqual(LineAccess.proof(token: v.hostKeyToken, nonce: Data(hex: v.hostKeyNonce), key: Data(hex: v.macStaticPub)).hex, v.hostKeyProof)
        let device = try Curve25519.Signing.PublicKey(rawRepresentation: Data(hex: v.streamKey))
        XCTAssertTrue(device.isValidSignature(Data(hex: v.streamSign), for: LineAccess.signed(Data(hex: v.h2), device: v.streamDevice)))
    }

    func testRecordsMatchVectors() throws {
        let v = try TunnelVectors.load()
        let (hs, _) = try TunnelHandshake.initiate(macKey: Data(hex: v.macStaticPub), ephemeral: v.key(v.deviceEphPriv), dicts: v.dicts, ticketHash: v.ticketHash)
        let dev = try hs.finish(channel: v.channel, msg2: Data(hex: v.msg2))
        let (mac, _) = try TunnelTestResponder.respond(channel: v.channel, msg1: Data(hex: v.msg1), statics: [v.key(v.macStaticPriv)], ephemeral: v.key(v.macEphPriv))
        for r in v.records {
            let (from, to) = r.dir == "dm" ? (dev, mac) : (mac, dev)
            let type = try XCTUnwrap(TunnelType(rawValue: r.type))
            let flags = r.flags & ~TunnelHeader.last
            let wire = r.dir == "dm" ? try from.sealRequest(flags: flags, plain: Data(hex: r.payload)).wire : try from.sealAnswer(type: type, flags: flags, re: XCTUnwrap(r.re), seq: XCTUnwrap(r.seq), plain: Data(hex: r.payload))
            XCTAssertEqual(wire.hex, r.wire, r.pack)
            XCTAssertEqual(try to.readMessages(Data(hex: r.wire)), [TunnelMessage(type: type, flags: flags, msg: r.msg, re: r.re ?? 0, seq: r.seq ?? 0, plain: Data(hex: r.payload))], r.pack)
            XCTAssertEqual(Data(hex: r.wire).readBE(UInt64.self, at: 4), r.counter)
        }
    }

}
