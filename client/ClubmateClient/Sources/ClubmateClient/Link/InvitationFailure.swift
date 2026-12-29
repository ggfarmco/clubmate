import ClubmateProtocol
import Foundation

/// What an invitation gives. The Mac and the phone say it with the same words.
public enum InvitationWords {
    public static let device = "My own device"
    public static let access = "Owner · all workspaces"
    public static let limits = "One use · 5 min · No call needed"

    static let sharedBoardsGone = "Shared boards are gone"
    static let askForWorkspace = "Ask for an invitation to the workspace."

    public static func check(_ from: String) -> String { "\(from) will check your code on a call before you join." }
    public static func waiting(_ from: String) -> String { "Waiting for \(from)" }
    public static func aloud(_ from: String) -> String {
        "Read all 12 characters to \(from) on a call. Someone else may have seen the invitation in chat."
    }
    public static func cancels(_ from: String) -> String {
        "This device stops waiting, and the invitation is used up. To join later, ask \(from) for a new one."
    }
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
        case .personExpired: .personExpired(Self.someone)
        case .sharedBoard:
            Self(title: InvitationWords.sharedBoardsGone, detail: InvitationWords.askForWorkspace, next: .newInvitation)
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
    /// `from` is the person who invited, for the invitation of a person.
    public init(_ error: any Error, computer: String, device: LinkDevice, isDamaged: Bool = false, from: String? = nil) {
        self = switch error {
        case let refusal as JoinRefusal: Self(refusal, computer, device, from ?? Self.someone)
        case PairingLink.Problem.personExpired: .personExpired(from ?? Self.someone)
        case LinkFailure.computerTooOld where from != nil:
            Self(title: "\(computer) needs an update", detail: "Ask \(from ?? Self.someone) to update Clubmate on \(computer).", next: .again)
        case LinkFailure.wrongKey where from != nil:
            Self(title: "Another computer answered", detail: "The computer at this address has another key than the invitation. Ask \(from ?? Self.someone) for a new one.", next: .newInvitation)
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

    public static let someone = "the person who invited you"

    private init(_ refusal: JoinRefusal, _ computer: String, _ device: LinkDevice, _ from: String) {
        let ask = "Ask \(from) for a new one."
        self = switch refusal.code {
        case "used": Self(title: "Invitation already used", detail: "This invitation works once. \(ask)", next: .newInvitation)
        case "expired": .personExpired(from)
        case "revoked": Self(title: "Invitation revoked", detail: "\(from.prefix(1).uppercased() + from.dropFirst()) took it back. \(ask)", next: .newInvitation)
        case "bad-code": Self(title: "This invitation is damaged", detail: "Copy it again. If it stays like this, ask \(from) for a new one.", next: .newInvitation)
        case "device": Self(title: "This \(device.product) can’t use this invitation", detail: refusal.message, next: .newInvitation)
        case JoinRefusal.refused: Self(title: "Request refused", detail: "\(computer) didn’t let this \(device.product) in. If that is a mistake, ask \(from) for a new invitation.", next: .newInvitation)
        case JoinRefusal.unanswered: Self(title: "Nobody answered in 24 h", detail: "Your request is too old. Ask \(from) for a new invitation.", next: .newInvitation)
        case "gone": Self(title: "Request not found", detail: "\(computer) has no request from this \(device.product). Ask \(from) for a new invitation.", next: .newInvitation)
        case JoinRefusal.otherKey.code:
            Self(title: "\(computer) has another key", detail: "This \(device.product) knows \(computer) with a different key. Ask \(from) why the key changed. To go on, disconnect \(computer) and open the invitation again.", next: .newInvitation)
        default: Self(title: "\(computer) refused this invitation", detail: refusal.message.isEmpty ? ask : refusal.message, next: .newInvitation)
        }
    }

    private static func personExpired(_ from: String) -> Self {
        Self(title: "Invitation expired", detail: "Invitations last 24 h. Ask \(from) for a new one.", next: .newInvitation)
    }

    private static let expired = Self(title: "Invitation expired", detail: "Invitations for your own device last 5 minutes. Make a new one on the other computer.", next: .newInvitation)
}
