import Foundation
import ClubmateProtocol

public struct LocalReferences: Codable, Sendable, Equatable {
    public var pending: String?
    public var retired: [String]

    public init(pending: String? = nil, retired: [String] = []) {
        self.pending = pending
        self.retired = retired
    }
}

public struct WorkspaceAdmission: Sendable, Equatable {
    public let workspace: WorkspaceRef
    public let line: UUID
    public let machineGeneration: String
    public let deviceGeneration: String
    public let rights: Set<String>
    public let hostKey: Data
    public let replacementPending: Bool
}

public enum ConnectionWords {
    public static let verify = "Verify this computer"
    public static let recovery = "Unsent text from previous connections"
    public static let readOnly = "You can copy this text. It cannot be sent."
    /// For a pairing of an older Clubmate that has not connected since: the computer answers nobody until its owner acts there.
    public static func updated(_ computer: String) -> String {
        "Was \(computer) updated? Open Settings › Connections there. It says how to connect this device again."
    }
    public static let missingProof = "Keep your drafts and pair again with a new private link."
    public static let invitation = "The first device to use this link or a copy gets owner access. The link expires in five minutes."
    public static let certificate = "Check the HTTPS certificate and the server address."
    public static let unknownKey = "Check the key on the original computer."
}
