import Foundation

/// Tells about each new screenshot in a folder. All the work is on its own queue: the first look can wait for the user to allow access.
final class ScreenshotFolder: @unchecked Sendable {
    private let folder: URL
    private let found: @Sendable (URL) -> Void
    private let queue = DispatchQueue(label: "com.clubmate.screenshots", qos: .utility)
    private var known: Set<String> = []
    private var source: (any DispatchSourceFileSystemObject)?
    private var stopped = false

    private static let mark = "com.apple.metadata:kMDItemIsScreenCapture"

    init(_ folder: URL, found: @escaping @Sendable (URL) -> Void) {
        self.folder = folder
        self.found = found
        queue.async { self.start() }
    }

    func stop() {
        queue.async {
            self.stopped = true
            self.source?.cancel()
            self.source = nil
        }
    }

    private func start() {
        let file = open(folder.path, O_EVTONLY)
        guard file >= 0 else { return }
        guard !stopped else { close(file); return }
        known = names() ?? []
        let source = DispatchSource.makeFileSystemObjectSource(fileDescriptor: file, eventMask: .write, queue: queue)
        source.setEventHandler { [weak self] in self?.look() }
        source.setCancelHandler { close(file) }
        self.source = source
        source.resume()
    }

    private func look() {
        guard let now = names() else { return }
        for name in now.subtracting(known) where !name.hasPrefix(".") {
            let file = folder.appending(path: name)
            // An old screenshot that moves into the folder is not new.
            guard getxattr(file.path, Self.mark, nil, 0, 0, 0) > 0,
                  let made = try? file.resourceValues(forKeys: [.creationDateKey]).creationDate, -made.timeIntervalSinceNow < 60 else { continue }
            found(file)
        }
        known = now
    }

    private func names() -> Set<String>? {
        (try? FileManager.default.contentsOfDirectory(atPath: folder.path)).map(Set.init)
    }
}
