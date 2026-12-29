import ClubmateProtocol
import Foundation

/// What an invitation gives. The Mac and the phone say it with the same words.
public enum InvitationWords {
    public static let device = "My own device"
    public static let access = "Owner · all workspaces"
    public static let limits = "One use · 5 min · No call needed"
}

/// Why an invitation gave no connection, and what helps. Each client has its own button for `next`.
public struct InvitationFailure: Equatable, Sendable {
    public enum Next: Equatable, Sendable {
        case newInvitation
        case update
        /// The computer did not get the invitation, so the same one can go again.
        case again
    }

    public let title: String
    public let detail: String
    public let next: Next

    public init(title: String, detail: String, next: Next) { (self.title, self.detail, self.next) = (title, detail, next) }

    /// The text is no invitation that this device can open.
    public init(_ problem: PairingLink.Problem, device: LinkDevice) {
        let copy = device == .mac ? "copy" : "scan or copy"
        self = switch problem {
        case .expired: .expired
        case .unsupportedVersion(let version) where Int(version).map({ $0 < OwnerInvitation.currentVersion }) == true:
            Self(title: "The other computer needs an update", detail: "It made an older kind of invitation. Update Clubmate there, then make a new one.", next: .newInvitation)
        case .unsupportedVersion:
            Self(title: "Update Clubmate on this \(device.product)", detail: "This app is too old to open this invitation.", next: .update)
        case .notAPairingLink:
            Self(title: "This isn’t a Clubmate invitation", detail: "On the other computer choose Invite my device… and \(copy) the invitation.", next: .newInvitation)
        case .noTailnetHost:
            Self(title: "This \(device.product) can’t reach that computer", detail: "The invitation has no Tailscale or HTTPS address. Turn on Tailscale on the other computer, then make a new invitation.", next: .newInvitation)
        case .missing, .badPort, .badRelay, .badKey:
            Self(title: "This invitation is damaged", detail: "\(copy.prefix(1).uppercased() + copy.dropFirst()) it again, or make a new one on the other computer.", next: .newInvitation)
        }
    }

    /// `isDamaged`: this device has a pairing with the computer that it cannot read, and the user did not choose it.
    public init(_ error: any Error, computer: String, device: LinkDevice, isDamaged: Bool = false) {
        self = switch error {
        case let problem as PairingLink.Problem: Self(problem, device: device)
        case AdmissionProblem.used:
            Self(title: "Invitation already used", detail: "This invitation works once. Make a new one on \(computer).", next: .newInvitation)
        case AdmissionProblem.expired: .expired
        case AdmissionProblem.retry:
            Self(title: "Too many tries", detail: "\(computer) takes no invitation now. Wait up to an hour, then try again.", next: .again)
        case AdmissionProblem.pending:
            Self(title: "\(computer) didn’t confirm the connection", detail: "It may have accepted this \(device.product). Make a new invitation on \(computer) to finish. Until then your drafts stay here and nothing is sent.", next: .newInvitation)
        case AdmissionProblem.unknownKey where isDamaged:
            Self(title: "Choose the saved computer first", detail: "The saved connection with \(computer) is damaged. Choose it in the list, then open the invitation again.", next: .newInvitation)
        case AdmissionProblem.unknownKey:
            Self(title: "This invitation is from another computer", detail: "It is from \(computer). Make one on the computer that you chose.", next: .newInvitation)
        case is AdmissionProblem:
            Self(title: "\(computer) refused this invitation", detail: "Make a new invitation on \(computer).", next: .newInvitation)
        case is CocoaError:
            Self(title: "This \(device.product) can’t save the connection", detail: "Check the free space, then try again.", next: .again)
        case is LinkFailure, is RemoteError, is TunnelError, is URLError:
            Self(LinkFailure.from(error), computer, device)
        default:
            Self(title: "Couldn’t connect", detail: error.localizedDescription, next: .again)
        }
    }

    private init(_ failure: LinkFailure, _ computer: String, _ device: LinkDevice) {
        switch failure {
        case .appTooOld:
            self.init(title: "Update Clubmate on this \(device.product)", detail: "This app is too old to connect to \(computer).", next: .update)
        case .computerTooOld:
            self.init(title: "\(computer) needs an update", detail: "Update Clubmate on \(computer).", next: .again)
        case .wrongKey:
            self.init(title: "Another computer answered", detail: "The computer at this address has another key than the invitation. Make a new invitation on \(computer).", next: .newInvitation)
        default:
            let words = failure.words(computer: computer, device: device)
            self.init(title: words.title, detail: [words.detail, words.hint].compactMap(\.self).joined(separator: " "), next: .again)
        }
    }

    private static let expired = Self(title: "Invitation expired", detail: "Invitations for your own device last 5 minutes. Make a new one on the other computer.", next: .newInvitation)
}
