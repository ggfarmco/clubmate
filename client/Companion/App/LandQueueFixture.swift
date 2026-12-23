import Foundation

import CompanionKit

enum LandQueueFixture {
    static var directory: URL? {
        FixtureFlags.string(forKey: "landQueueFixture").map { URL(filePath: $0) }
    }

    static var page: JSONValue? {
        read("page.json")
    }

    static func transcript(_ session: String) -> JSONValue? {
        read("transcript-\(session).json")
    }

    static func image(_ path: String) -> Data? {
        directory.flatMap { try? Data(contentsOf: $0.appending(path: "images").appending(path: URL(filePath: path).lastPathComponent)) }
    }

    private static func read(_ name: String) -> JSONValue? {
        guard let url = directory?.appending(path: name), let data = try? Data(contentsOf: url) else { return nil }
        return try? JSONDecoder().decode(JSONValue.self, from: data)
    }
}
