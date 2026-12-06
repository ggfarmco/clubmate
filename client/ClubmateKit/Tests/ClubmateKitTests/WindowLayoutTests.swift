import Foundation
import XCTest

import ClubmateKit

@MainActor
final class WindowLayoutTests: XCTestCase {
    private func makeDefaults() throws -> UserDefaults {
        let name = "WindowLayoutTests-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        addTeardownBlock { defaults.removePersistentDomain(forName: name) }
        return defaults
    }

    func testLayoutMigratesOpenWorkspaces() throws {
        let defaults = try makeDefaults()
        defaults.set(["a", "b"], forKey: "openProjects")
        let layout = WindowLayout(defaults: defaults)
        XCTAssertEqual(layout.windows.count, 1)
        XCTAssertEqual(layout.windows[0].workspaces, ["a", "b"])
        XCTAssertEqual(layout.windows[0].active, "b")
        XCTAssertNil(defaults.object(forKey: "openProjects"))
        XCTAssertEqual(WindowLayout(defaults: defaults).windows, layout.windows)
    }

    func testLayoutLiftsChatStateOutOfDefaults() throws {
        let defaults = try makeDefaults()
        defaults.set(Data(#"[{"id":"w1","workspaces":["a","b"],"active":"a","chatShown":true,"chatWidth":420},{"id":"w2","workspaces":["c"]}]"#.utf8), forKey: "windowLayout")
        let layout = WindowLayout(defaults: defaults)
        XCTAssertEqual(layout.window("w1")?.workspaces, ["a", "b"])
        XCTAssertEqual(layout.legacyChat, ["a": LegacyChat(shown: true, width: 420), "b": LegacyChat(shown: true, width: 420)])
        let saved = try XCTUnwrap(defaults.data(forKey: "windowLayout"))
        XCTAssertFalse(String(decoding: saved, as: UTF8.self).contains("chat"))
        XCTAssertEqual(WindowLayout(defaults: defaults).legacyChat, [:])
    }

    func testOpenTargetsKeyWindowOrExisting() throws {
        let layout = WindowLayout(defaults: try makeDefaults())
        let w1 = layout.newWindow()
        let w2 = layout.newWindow()
        layout.open("a", preferring: w1)
        XCTAssertEqual(layout.open("a", preferring: w2), w1)
        XCTAssertEqual(layout.window(w1)?.active, "a")
        XCTAssertEqual(layout.open("c", preferring: w2), w2)
        XCTAssertEqual(layout.window(w2)?.workspaces, ["c"])
    }

    func testClaimReusesFirstUnshownWindow() throws {
        let layout = WindowLayout(defaults: try makeDefaults())
        let w1 = layout.newWindow()
        let w2 = layout.newWindow()
        XCTAssertEqual(layout.claim(excluding: [w1]), w2)
        let fresh = layout.claim(excluding: [w1, w2])
        XCTAssertEqual(layout.windows.map(\.id), [w1, w2, fresh])
    }

    func testActiveWorkspacePrefersKeyWindowThenFirstActive() throws {
        let layout = WindowLayout(defaults: try makeDefaults())
        XCTAssertNil(layout.activeWorkspace(preferring: nil))
        let empty = layout.newWindow()
        let w1 = layout.newWindow()
        let w2 = layout.newWindow()
        layout.open("a", preferring: w1)
        layout.open("b", preferring: w2)
        XCTAssertEqual(layout.activeWorkspace(preferring: w2), "b")
        XCTAssertEqual(layout.activeWorkspace(preferring: empty), "a")
        XCTAssertEqual(layout.activeWorkspace(preferring: nil), "a")
    }

    func testRemoveActivatesNeighbour() throws {
        let layout = WindowLayout(defaults: try makeDefaults())
        let w = layout.newWindow()
        for ws in ["a", "b", "c"] { layout.open(ws, preferring: w) }
        layout.activate("b", in: w)
        layout.close("b", in: w)
        XCTAssertEqual(layout.window(w)?.active, "c")
        layout.close("c", in: w)
        XCTAssertEqual(layout.window(w)?.active, "a")
        layout.close("a", in: w)
        XCTAssertNil(layout.window(w)?.active)
        XCTAssertEqual(layout.window(w)?.workspaces, [])
    }

    func testNextWraps() throws {
        let layout = WindowLayout(defaults: try makeDefaults())
        let w = layout.newWindow()
        layout.open("a", preferring: w)
        layout.open("b", preferring: w)
        layout.next(in: w)
        XCTAssertEqual(layout.window(w)?.active, "a")
        layout.previous(in: w)
        XCTAssertEqual(layout.window(w)?.active, "b")
    }

    func testLayoutSurvivesQuit() throws {
        let defaults = try makeDefaults()
        let layout = WindowLayout(defaults: defaults)
        let w = layout.newWindow()
        layout.open("a", preferring: w)
        layout.terminating()
        layout.closeWindow(w)
        XCTAssertEqual(WindowLayout(defaults: defaults).window(w)?.workspaces, ["a"])
    }

    func testDeckSurvivesWorkspaceSwitch() throws {
        let layout = WindowLayout(defaults: try makeDefaults())
        let w = layout.newWindow()
        layout.open("a", preferring: w)
        layout.open("b", preferring: w)
        layout.activate("b", in: w)
        XCTAssertFalse(SurfaceDeckPolicy.shouldCloseDeck(workspace: "a", layout: layout))
        layout.close("a", in: w)
        XCTAssertTrue(SurfaceDeckPolicy.shouldCloseDeck(workspace: "a", layout: layout))
        layout.closeWindow(w)
        XCTAssertTrue(SurfaceDeckPolicy.shouldCloseDeck(workspace: "b", layout: layout))
    }

    func testSessionCountsAsListeningOnlyWhileItsSocketAccepts() throws {
        let path = FileManager.default.temporaryDirectory.appending(path: "\(UUID().uuidString.prefix(8)).sock")
        defer { try? FileManager.default.removeItem(at: path) }
        XCTAssertFalse(SurfaceDeckPolicy.sessionListening(at: path))
        let fd = try listen(at: path.path(percentEncoded: false))
        XCTAssertTrue(SurfaceDeckPolicy.sessionListening(at: path))
        Darwin.close(fd)
        XCTAssertTrue(FileManager.default.fileExists(atPath: path.path(percentEncoded: false)))
        XCTAssertFalse(SurfaceDeckPolicy.sessionListening(at: path))
    }

    private func listen(at path: String) throws -> Int32 {
        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        withUnsafeMutableBytes(of: &addr.sun_path) { $0.copyBytes(from: Array(path.utf8)) }
        let fd = socket(AF_UNIX, SOCK_STREAM, 0)
        let bound = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.bind(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
        }
        guard fd >= 0, bound == 0, Darwin.listen(fd, 1) == 0 else { throw POSIXError(.EADDRINUSE) }
        return fd
    }

    func testTwoHostsShowTwoSurfaces() {
        let first = UUID()
        let second = UUID()
        let nvim = SurfaceClaim(host: first, session: "nvim", order: 1, onScreen: true)

        XCTAssertEqual(
            SurfaceDeckPolicy.placement([nvim, SurfaceClaim(host: second, session: "shell", order: 2, onScreen: true)]),
            ["nvim": first, "shell": second]
        )
        XCTAssertEqual(SurfaceDeckPolicy.placement([nvim, SurfaceClaim(host: second, session: "nvim", order: 2, onScreen: true)]), ["nvim": second])
        XCTAssertEqual(SurfaceDeckPolicy.placement([nvim, SurfaceClaim(host: second, session: "nvim", order: 2)]), ["nvim": first])
    }

    func testDeckRemountsOnlyAShownLiveSessionThatHeldUp() {
        XCTAssertTrue(SurfaceDeckPolicy.shouldRemount(shown: true, sessionAlive: true, mountedFor: 5))
        XCTAssertFalse(SurfaceDeckPolicy.shouldRemount(shown: true, sessionAlive: false, mountedFor: 5))
        XCTAssertFalse(SurfaceDeckPolicy.shouldRemount(shown: false, sessionAlive: true, mountedFor: 5))
        XCTAssertFalse(SurfaceDeckPolicy.shouldRemount(shown: true, sessionAlive: true, mountedFor: 0.3))
    }
}
