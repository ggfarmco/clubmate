import Foundation

/// Where the picture of a page is. The path of a page of another computer names a file there, also when this Mac has one with the same path.
public struct PictureAddress: Hashable, Sendable {
    public let path: String
    /// The message or the row that shows the picture, on another computer. Nil: the file is on this Mac.
    private let place: String?

    /// `page` is the page on another computer, nil on this Mac.
    public init(path: String, item: String, page: String?) {
        self.path = path
        place = page.map { $0 + "|" + item }
    }

    /// The name that `ui.blob` takes. Nil: read the file from the disk.
    public var blob: String? { place == nil ? nil : "blob:" + path }

    /// A file of this Mac is read again after a change. A picture of another computer stays with its message: a later message with the same path has its own.
    public var key: String {
        if let place { return place + "|" + path }
        let modified = (try? FileManager.default.attributesOfItem(atPath: path)[.modificationDate] as? Date)?.timeIntervalSince1970 ?? 0
        return "\(path)|\(modified)"
    }
}
