import CoreGraphics
import Foundation
import ImageIO
import XCTest

@testable import ClubmateDocument

@MainActor
final class BoardRendererTests: XCTestCase {
    private let board = """
    <!doctype html><html><body style="margin:0;background:#fff">
    <div style="height:100px;background:#ff0000"></div>
    <script>setTimeout(() => {
      const d = document.createElement('div');
      d.style.cssText = 'height:100px;background:#0000ff';
      const i = new Image(); i.style.display = 'none'; i.src = 'missing.png'; document.body.appendChild(i);
      document.body.appendChild(d);
    }, 80)</script></body></html>
    """

    private func file(_ html: String) throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let url = dir.appending(path: "board.html")
        try html.write(to: url, atomically: true, encoding: .utf8)
        addTeardownBlock { try? FileManager.default.removeItem(at: dir) }
        return url
    }

    private func decode(_ image: BoardImage) throws -> CGImage {
        let source = try XCTUnwrap(CGImageSourceCreateWithData(image.png as CFData, nil))
        return try XCTUnwrap(CGImageSourceCreateImageAtIndex(source, 0, nil))
    }

    func testDrawsWhatScriptsAddAndCapsTheWidth() async throws {
        let url = try file(board)
        let narrow = try await BoardRenderer().render(file: url, root: url.deletingLastPathComponent(), width: 600, height: nil, maxBytes: 2 << 20)
        let wide = try await BoardRenderer().render(file: url, root: url.deletingLastPathComponent(), width: 4000, height: nil, maxBytes: 2 << 20)
        let image = try decode(narrow)
        XCTAssertEqual(narrow.broken, 1)
        XCTAssertEqual(Double(image.height) / Double(image.width), 200.0 / 600.0, accuracy: 0.01)
        XCTAssertLessThanOrEqual(image.width, 2520 * 2)
        let top = try Self.pixel(image, x: 10, y: 10)
        let bottom = try Self.pixel(image, x: 10, y: image.height - 10)
        XCTAssertEqual(top, [255, 0, 0])
        XCTAssertEqual(bottom, [0, 0, 255])
        XCTAssertLessThanOrEqual(wide.width, 2520 * 2)
        XCTAssertEqual(Double(wide.height) / Double(wide.width), 200.0 / 4000.0, accuracy: 0.01)
    }

    func testRefusesAPageThatIsTooTallOrTooLargeAsAPicture() async throws {
        let tall = try file("<body style='margin:0'><div style='height:9000px'></div></body>")
        let renderer = BoardRenderer()
        do {
            _ = try await renderer.render(file: tall, root: tall.deletingLastPathComponent(), width: 400, height: nil, maxBytes: 2 << 20)
            XCTFail("expected error")
        } catch {
            XCTAssertTrue("\(error)".contains("set height"), "\(error)")
        }
        let cut = try await renderer.render(file: tall, root: tall.deletingLastPathComponent(), width: 400, height: 300, maxBytes: 2 << 20)
        XCTAssertEqual(Double(cut.height) / Double(cut.width), 300.0 / 400.0, accuracy: 0.01)
        let noisy = try file("<body style='margin:0'><div style='height:600px;background:repeating-linear-gradient(37deg,#f00,#00f 3px,#0f0 5px,#fff 8px)'></div></body>")
        do {
            _ = try await renderer.render(file: noisy, root: noisy.deletingLastPathComponent(), width: 1200, height: nil, maxBytes: 2000)
            XCTFail("expected error")
        } catch {
            XCTAssertTrue("\(error)".contains("over"), "\(error)")
        }
    }

    func testGivesUpAfterItsOwnLimits() async throws {
        let url = try file(board)
        let root = url.deletingLastPathComponent()
        let renderer = BoardRenderer(drawLimit: .milliseconds(1))
        do {
            _ = try await renderer.render(file: url, root: root, width: 600, height: nil, maxBytes: 2 << 20)
            XCTFail("expected error")
        } catch {
            XCTAssertTrue("\(error)".contains("took longer"), "\(error)")
        }
        let queued = BoardRenderer(totalLimit: .milliseconds(1))
        do {
            _ = try await queued.render(file: url, root: root, width: 600, height: nil, maxBytes: 2 << 20)
            XCTFail("expected error")
        } catch {
            XCTAssertTrue("\(error)".contains("waited"), "\(error)")
        }
    }

    private static func pixel(_ image: CGImage, x: Int, y: Int) throws -> [UInt8] {
        var data = [UInt8](repeating: 0, count: image.width * image.height * 4)
        let context = try XCTUnwrap(CGContext(data: &data, width: image.width, height: image.height, bitsPerComponent: 8, bytesPerRow: image.width * 4, space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        context.draw(image, in: CGRect(x: 0, y: 0, width: image.width, height: image.height))
        let at = (y * image.width + x) * 4
        return Array(data[at..<at + 3])
    }

    func testAPageHasNoWebRTC() async throws {
        let url = try file("""
        <body style="margin:0"><div id="d" style="height:100px;background:#0000ff"></div>
        <script>const f = document.createElement("iframe"); document.body.appendChild(f);
        if (window.RTCPeerConnection || window.webkitRTCPeerConnection || f.contentWindow.RTCPeerConnection || f.contentWindow.webkitRTCPeerConnection) d.style.background = "#ff0000";
        f.remove()</script></body>
        """)
        let image = try decode(try await BoardRenderer().render(file: url, root: url.deletingLastPathComponent(), width: 400, height: nil, maxBytes: 1 << 20))
        XCTAssertEqual(try Self.pixel(image, x: 10, y: 10), [0, 0, 255])
    }

    func testRefusesALinkThatPointsOutOfItsFolder() async throws {
        let outside = try file(board)
        let root = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
        let link = root.appending(path: "board.html")
        try FileManager.default.createSymbolicLink(at: link, withDestinationURL: outside)

        do {
            _ = try await BoardRenderer().render(file: link, root: root, width: 400, height: nil, maxBytes: 1 << 20)
            XCTFail("a link out of its folder was drawn")
        } catch let error as BoardError {
            XCTAssertEqual(error.description, "the board is not inside its folder")
        }
    }
}
