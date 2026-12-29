import XCTest
@testable import ClubmateKit

final class RemoteMediaTests: XCTestCase {
    /// Another computer names a file by a path that this Mac has too.
    func testPictureOfAnotherComputerNeverComesFromThisDisk() throws {
        let file = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString + ".png")
        try Data([1]).write(to: file)
        defer { try? FileManager.default.removeItem(at: file) }
        let here = PictureAddress(path: file.path, item: "m1", page: nil)
        let there = PictureAddress(path: file.path, item: "m1", page: "b")
        XCTAssertNil(here.blob)
        XCTAssertEqual(there.blob, "blob:" + file.path)
        let keys = [here, there, PictureAddress(path: file.path, item: "m1", page: "c"), PictureAddress(path: file.path, item: "m2", page: "b")].map(\.key)
        XCTAssertEqual(Set(keys).count, keys.count)
    }
}
