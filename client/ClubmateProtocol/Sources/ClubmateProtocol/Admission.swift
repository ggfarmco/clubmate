import Foundation

/// A private link for one device of the owner.
public enum OwnerInvitation {
    public static let currentVersion = 3
    public static let lifetime: TimeInterval = 300
}

public struct AdmissionProbe: Codable, Sendable, Equatable {
    public let path: String
    public let step: String
    public let reason: String
    /// The plugins that do not run. Nil when the core did not answer.
    public let plugins: [ClientPlugin]?
}

public enum AdmissionProblem: String, Error, Sendable, Codable {
    public static let proofRequiredStatus = 428

    case pending, denied, proofRequired, retry, certificate, unknownKey, missingProof, expired, used, replaced
}

public struct LineAdmission: Codable, Sendable, Equatable {
    public let machineGeneration: String
    public let deviceGeneration: String
    public let operation: String
}
