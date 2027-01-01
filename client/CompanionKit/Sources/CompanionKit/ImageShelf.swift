import Foundation
import Observation

import ClubmateClient
import ClubmateProtocol

@MainActor
@Observable
final class ImageShelf {
    private(set) var images: [String: TranscriptImage] = [:]
    @ObservationIgnored private var order: [String] = []
    @ObservationIgnored private var shown: Set<String> = []

    func show(_ key: String, _ visible: Bool) {
        if visible { shown.insert(key) } else { shown.remove(key) }
    }

    func wants(_ key: String) -> Bool {
        switch images[key] {
        case .loading, .loaded: false
        case .missing, .unread, nil: true
        }
    }

    func load(_ key: String, full: String?, fetch: () async throws -> JSONValue) async {
        images[key] = .loading
        do {
            let reply = try await fetch()
            guard images[key] == .loading else { return }
            guard let data = reply["data"]?.stringValue.flatMap({ Data(base64Encoded: $0) }) else {
                images[key] = .missing
                return
            }
            images[key] = .loaded(data)
            keep(key)
            if let full, reply["scaled"]?.boolValue != true, images[full] != .loading {
                images[full] = .loaded(data)
                keep(full)
            }
        } catch {
            guard images[key] == .loading else { return }
            images[key] = Self.absence(after: error)
        }
    }

    /// Only the plugin that reads the file can say that it is not there. Any other error leaves the question open.
    static func absence(after error: any Error) -> TranscriptImage {
        switch error as? RemoteError {
        case .server(code: "gone", _)?, .server(code: pluginError, _)?: .missing
        default: .unread
        }
    }

    private static let pluginError = "-32013"

    func release(_ session: String) {
        shown = shown.filter { !$0.hasPrefix(session + "|") }
    }

    func drop(_ session: String) {
        let prefix = session + "|"
        images = images.filter { !$0.key.hasPrefix(prefix) }
        order.removeAll { $0.hasPrefix(prefix) }
    }

    private func keep(_ key: String) {
        order.removeAll { $0 == key }
        order.append(key)
        var bytes = order.reduce(0) { total, key in
            guard case .loaded(let data) = images[key] else { return total }
            return total + data.count
        }
        while order.count > SessionMedia.imageLimit || bytes > SessionMedia.imageBytes, let index = order.dropLast().firstIndex(where: { !shown.contains($0) }) {
            let oldest = order.remove(at: index)
            if case .loaded(let data) = images[oldest] { bytes -= data.count }
            images[oldest] = nil
        }
    }
}
