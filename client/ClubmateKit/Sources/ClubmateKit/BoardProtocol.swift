import Foundation

public struct BoardRenderRequest: Decodable, Sendable {
    public let workspaceId: String
    public let path: String
    public let root: String
    public let width: Int
    public let height: Int?
    public let maxBytes: Int

    public init(workspaceId: String, path: String, root: String, width: Int, height: Int? = nil, maxBytes: Int) {
        self.workspaceId = workspaceId
        self.path = path
        self.root = root
        self.width = width
        self.height = height
        self.maxBytes = maxBytes
    }
}

public struct BoardRenderReply: Encodable, Sendable {
    public let png: Data
    public let width: Int
    public let height: Int
    public let broken: Int

    public init(png: Data, width: Int, height: Int, broken: Int = 0) {
        self.png = png
        self.width = width
        self.height = height
        self.broken = broken
    }
}

public struct BoardRenderError: Error, Sendable {
    public let message: String

    public init(message: String) {
        self.message = message
    }
}
