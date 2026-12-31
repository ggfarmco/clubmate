import Foundation
import ClubmateProtocol

/// A queue belongs to one machine at a time. Before changing this record,
/// permanently close the previous machine's actions in the durable queue.
/// A crash between those writes leaves the old origin and closed actions.
struct QueueOrigin: Codable, Equatable {
    let hostKey: Data
    let machine: String
    let device: String
    let generation: String
    let bundle: String?
    let signer: Data?

    init(_ proof: WorkspaceAdmission, client: ClientSignedIn, trust: QueueTrust?) {
        hostKey = proof.hostKey
        machine = proof.machineGeneration
        generation = proof.deviceGeneration
        device = client.subject.device
        if case let .remote(_, _, _, _, _, record) = trust {
            bundle = record?.activeBundle
            signer = record?.signerKey
        } else {
            bundle = nil
            signer = nil
        }
    }

    func continues(_ previous: Self) -> Bool {
        if hostKey == previous.hostKey { return machine == previous.machine }
        // A rotation makes a new generation of the computer and a new key. ComputerStore.acceptSignIn
        // takes both only over the previous pin and keeps the bundle and signer. A fresh pairing replaces both.
        return bundle != nil && signer != nil && bundle == previous.bundle && signer == previous.signer
            && device == previous.device && generation == previous.generation
    }

    func sameJournal(as previous: Self) -> Bool {
        device == previous.device && generation == previous.generation && machine == previous.machine
    }
}

extension OutboxRules {
    static func unverified(_ action: QueuedAction) -> QueuedAction {
        var next = action
        next.state = action.tries > 0 || action.unanswered ? .mayHaveRun : .refused
        next.text = action.recoverableText
        next.answer = .refusal("unverified", ConnectionWords.readOnly)
        next.nextTry = nil
        return next
    }
}
