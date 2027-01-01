import AppKit
import Observation

import ClubmateKit

/// A screenshot that the user took while Clubmate was in front.
@MainActor
@Observable
final class ScreenshotOffer {
    struct Shot: Equatable {
        let file: URL
        let workspace: String
        let folder: String
        /// The name of the workspace, with its computer when that is not this Mac.
        let place: String
    }

    private(set) var shot: Shot?
    @ObservationIgnored var came: ((URL) -> Void)?

    @ObservationIgnored private var folder: ScreenshotFolder?
    @ObservationIgnored private var leaving: (any NSObjectProtocol)?
    @ObservationIgnored private var left: Date?
    @ObservationIgnored private var expiry: Task<Void, Never>?

    /// macOS writes the file only when its thumbnail in the corner goes away, about 5 seconds later.
    private static let thumbnail: TimeInterval = 10
    private static let stays = Duration.seconds(20)

    /// The watch starts only for a user who has a checkout: a look into the Desktop folder can make macOS ask for access.
    func watch(_ on: Bool) {
        guard on != (folder != nil), !TestMode.current else { return }
        guard on else { return stop() }
        folder = ScreenshotFolder(Self.place) { [weak self] file in
            Task { @MainActor in self?.arrived(file) }
        }
        leaving = NotificationCenter.default.addObserver(forName: NSApplication.didResignActiveNotification, object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.left = .now }
        }
    }

    func offer(_ shot: Shot) {
        self.shot = shot
        expiry?.cancel()
        expiry = Task { [weak self] in
            guard (try? await Task.sleep(for: Self.stays)) != nil else { return }
            self?.shot = nil
        }
    }

    func dismiss() {
        expiry?.cancel()
        shot = nil
    }

    private func stop() {
        folder?.stop()
        folder = nil
        leaving.map(NotificationCenter.default.removeObserver)
        leaving = nil
        dismiss()
    }

    private func arrived(_ file: URL) {
        guard ComposerPaste.isImage(file), NSApp.isActive || left.map({ -$0.timeIntervalSinceNow < Self.thumbnail }) == true else { return }
        came?(file)
    }

    private static var place: URL {
        let chosen = UserDefaults(suiteName: "com.apple.screencapture")?.string(forKey: "location")
        return chosen.map { URL(filePath: ($0 as NSString).expandingTildeInPath, directoryHint: .isDirectory) } ?? .desktopDirectory
    }

    /// A picture for the test instance, which never looks at the real screenshots.
    static func fixture() -> URL? {
        let file = FileManager.default.temporaryDirectory.appending(path: "Screenshot fixture.png")
        guard let tiff = NSApp.applicationIconImage.tiffRepresentation, let png = NSBitmapImageRep(data: tiff)?.representation(using: .png, properties: [:]),
              (try? png.write(to: file)) != nil else { return nil }
        return file
    }
}
