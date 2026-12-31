import Foundation
import ClubmateProtocol

/// The host reads this from its current, verified bundle, never from the
/// workspace.list response. Return nil while trust is unavailable.
public enum QueueTrust: Sendable, Equatable {
    case local
    case remote(hostKey: Data, device: String, machineGeneration: String, deviceGeneration: String,
                replacementPending: Bool, record: TrustRecord? = nil)

    /// Read the live store on each check. Only a verified binding can carry
    /// continuity across an authenticated rotation of the transport key.
    @MainActor
    public static func verified(_ computer: String, device: String, in store: ComputerStore) -> Self? {
        guard let row = store.trust(for: computer), let key = row.currentKey,
              let machine = row.machineGeneration, (try? store.verify(computer, key: key)) != nil else { return nil }
        return .remote(hostKey: key, device: device, machineGeneration: machine, deviceGeneration: row.generation,
                       replacementPending: false, record: row)
    }
}

protocol QueueChannel: CoreChannel {
    var hostKey: Data? { get }
}

extension CoreLine: QueueChannel {}

@MainActor
final class Admission {
    struct Row: Decodable {
        let id: String
        let hidden: Bool?
    }

    let id = UUID()
    let computer: String
    let trust: @MainActor () -> QueueTrust?
    let initial: QueueTrust?
    var workspaces: Set<String>?
    var refresh: (() -> Void)?

    init(_ computer: String, trust: @escaping @MainActor () -> QueueTrust?) {
        self.computer = computer
        self.trust = trust
        initial = trust()
    }

    func check(_ line: ClientLine, workspace: WorkspaceRef? = nil) throws -> WorkspaceAdmission {
        let sign = line.signedIn, subject = sign.subject, rights = Set(subject.rights)
        guard line.isUp, line.access === self, !computer.isEmpty, computer == sign.computer.id else {
            throw AdmissionProblem.pending
        }
        guard let initial, trust() == initial else {
            line.invalidateAdmission()
            throw AdmissionProblem.pending
        }
        guard subject.isPerson, subject.kind == "app", subject.session?.isEmpty != false,
              !subject.device.isEmpty else { throw AdmissionProblem.denied }
        let key: Data
        switch initial {
        case .local:
            guard subject.local, subject.isOwner, subject.device == computer, (line.channel as? any QueueChannel)?.hostKey == nil else { throw AdmissionProblem.denied }
            key = Data()
        case let .remote(expected, device, machine, generation, pending, record):
            guard !pending else { throw AdmissionProblem.pending }
            guard !subject.local, subject.device == device, !machine.isEmpty, !generation.isEmpty,
                  let proof = sign.admission, proof.machineGeneration == machine,
                  proof.deviceGeneration == generation else { throw AdmissionProblem.denied }
            if let record {
                guard record.computer == computer, record.currentKey == expected, record.machineGeneration == machine,
                      record.generation == generation, record.operation == UUID(uuidString: proof.operation) else {
                    throw AdmissionProblem.replaced
                }
            }
            guard !expected.isEmpty, (line.channel as? any QueueChannel)?.hostKey == expected else {
                throw AdmissionProblem.unknownKey
            }
            key = expected
        }
        let ref = workspace ?? WorkspaceRef(computer: computer, workspace: "")
        if let workspace {
            guard let workspaces else { throw AdmissionProblem.pending }
            // The computer-wide Inbox uses the empty workspace on the wire.
            guard workspace.computer == computer, workspace.workspace.isEmpty || workspaces.contains(workspace.workspace)
            else { throw AdmissionProblem.denied }
        }
        return WorkspaceAdmission(workspace: ref, line: id, machineGeneration: sign.admission?.machineGeneration ?? "",
                                  deviceGeneration: sign.admission?.deviceGeneration ?? "", rights: rights,
                                  hostKey: key, replacementPending: false)
    }
}

extension ClientSubject {
    private static let owner = "owner"

    /// The owner, or a guest with the rights that the computer weighs at each place. Nobody else has the right of the owner.
    var isPerson: Bool { !person.isEmpty && rights.contains(Self.owner) == (person == Self.owner) }
    public var isOwner: Bool { person == Self.owner && isPerson }
}

extension ClientLine {
    public func admission(for workspace: WorkspaceRef) throws -> WorkspaceAdmission {
        guard let access else { throw AdmissionProblem.pending }
        return try access.check(self, workspace: workspace)
    }

    /// An answer that came on this line counts also while the workspaces are read again: the act itself can change them (a connected folder).
    func keeps(_ workspace: WorkspaceRef) -> Bool {
        do {
            _ = try admission(for: workspace)
            return isUp
        } catch {
            return isUp && error as? AdmissionProblem == .pending
        }
    }

    public func invalidateAdmission() {
        access = nil
    }
}
