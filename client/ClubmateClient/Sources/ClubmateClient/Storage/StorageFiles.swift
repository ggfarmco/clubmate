import Foundation

import ClubmateProtocol

enum StorageFiles {
    private static let tails = ["", "-wal", "-shm"]

    static func parts(of file: URL) -> [URL] {
        tails.map { URL(filePath: file.path + $0) }
    }

    static func setAside(_ file: URL, now: Date) throws -> URL {
        let folder = file.deletingLastPathComponent()
        let name = file.deletingPathExtension().lastPathComponent
        let stamp = Int(now.timeIntervalSince1970)
        var target = folder.appending(path: "\(name)-\(stamp).db")
        var number = 2
        while parts(of: target).contains(where: { FileManager.default.fileExists(atPath: $0.path) }) {
            target = folder.appending(path: "\(name)-\(stamp)-\(number).db")
            number += 1
        }
        for (from, to) in zip(parts(of: file), parts(of: target)).reversed() where FileManager.default.fileExists(atPath: from.path) {
            try FileManager.default.moveItem(at: from, to: to)
        }
        return target
    }
}

enum StorageCoding {
    static func data<T: Encodable>(_ value: T) throws -> Data {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return try encoder.encode(value)
    }

    static func value<T: Decodable>(_ data: Data) throws -> T {
        try JSONDecoder().decode(T.self, from: data)
    }
}

extension ScreenRef {
    var key: String {
        let pairs = params.sorted { $0.key < $1.key }.flatMap { [$0.key, $0.value] }
        let data = try? StorageCoding.data([workspace.computer, workspace.workspace, route] + pairs)
        return String(decoding: data ?? Data(), as: UTF8.self)
    }
}
