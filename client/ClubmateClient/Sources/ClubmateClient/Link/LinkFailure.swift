import ClubmateProtocol
import Foundation

public enum LinkFailure: Error, Equatable, Sendable {
    case noAnswer(Int?)
    case refused(Int)
    case tailscaleOff
    case certificate, unknownKey, dns, offline, slow, missingProof
    case noAddress
    case localNetworkDenied
    case relayDown
    case notAtRelay
    case revoked
    case relayRevoked
    /// The keys of this device, with no word of the computer about its access.
    case keyMissing
    case keyUnreadable
    case unrecognised
    /// The token was refused while this device waits for the end of its own new pairing: that is no revoke.
    case replaced
    case wrongKey
    case keyLocked
    case appTooOld
    case computerTooOld
    case coreStopped
    /// The core of this Mac.
    case coreSilent
    /// The core of the other computer: its remote plugin answers for it.
    case farCoreSilent
    case coreTooOld
    case appReplaced
    case silent(Int)
    case closed
    case other(String)

    public struct Words: Sendable, Equatable {
        public let title: String
        public let reason: String
        public let detail: String
        public let hint: String?
        let skip: String
    }

    var fallsOver: Bool {
        switch self {
        case .unknownKey, .certificate, .missingProof, .keyLocked, .unrecognised, .keyMissing, .keyUnreadable, .revoked, .replaced, .wrongKey, .appTooOld, .computerTooOld: false
        default: true
        }
    }

    var weight: Int {
        switch self {
        case .noAddress: 0
        case .relayRevoked: 1
        case .tailscaleOff: 2
        case .notAtRelay: 4
        case .relayDown: 5
        case .refused: 6
        case .localNetworkDenied, .keyLocked: 7
        case .keyMissing, .keyUnreadable, .unrecognised: 8
        default: 3
        }
    }

    public func words(computer: String, device: LinkDevice) -> Words {
        let pair = device == .mac ? "Connect this Mac to \(computer) again with a new invitation." : "Pair this device with \(computer) again."
        let silence = "\(computer) isn't answering"
        let unanswered = "Clubmate didn't answer"
        return switch self {
        case .certificate:
            Words(title: "HTTPS certificate error", reason: "Certificate not trusted", detail: "The HTTPS certificate could not be verified.", hint: ConnectionWords.certificate, skip: "certificate not trusted")
        case .unknownKey:
            Words(title: "Unknown computer key", reason: "Computer key missing", detail: "No verified key for \(computer).", hint: ConnectionWords.unknownKey, skip: "unknown computer key")
        case .missingProof:
            Words(title: "Pairing lost", reason: "Pairing lost", detail: "This device cannot prove the previous pairing.", hint: ConnectionWords.missingProof, skip: "pairing lost")
        case .offline:
            Words(title: "No network", reason: "Offline", detail: "This device has no network connection.", hint: "Connect to a network and try again.", skip: "offline")
        case .dns:
            Words(title: "DNS failed", reason: "Address not found", detail: "No usable address for \(computer).", hint: "Check the server name and DNS settings.", skip: "address not found")
        case .slow:
            Words(title: "Slow connection", reason: "Slow connection", detail: "Updates are delayed.", hint: "Check the network and proxy.", skip: "slow connection")
        case .noAnswer(let seconds):
            Words(title: "No answer", reason: silence, detail: seconds.map { "No answer in \($0) s." } ?? "No answer.", hint: "Wake \(computer) and check that Clubmate is running.", skip: unanswered)
        case .refused(let port):
            Words(title: "No answer", reason: silence, detail: "Refused port \(port).", hint: "Start Clubmate on \(computer) and check that connections are allowed there. If the port was changed, pair again.", skip: unanswered)
        case .tailscaleOff:
            Words(title: "Tailscale is off", reason: "Tailscale is off", detail: "Tailscale is off.", hint: "Turn on Tailscale on this \(device.product).", skip: "Tailscale is off")
        case .noAddress:
            Words(title: "No address", reason: "No address of \(computer) is saved", detail: "No Tailscale address of \(computer) is saved.", hint: pair, skip: "no address answered")
        case .localNetworkDenied:
            Words(title: "Blocked by Local Network access", reason: "Blocked by Local Network access", detail: "Blocked by Local Network access.", hint: "Turn on Local Network for Clubmate in Settings › Privacy & Security › Local Network.", skip: unanswered)
        case .relayDown:
            Words(title: "No answer from the relay", reason: "The relay isn't answering", detail: "The relay didn't answer.", hint: "Check the internet connection of this \(device.product). The relay may be down: try again in a minute, or connect over Tailscale.", skip: "the relay didn't answer")
        case .notAtRelay:
            Words(title: "Not at the relay", reason: "\(computer) isn't at the relay", detail: "\(computer) is not connected to the relay.", hint: "Wake \(computer) and check that Clubmate runs there with the relay on.", skip: "\(computer) isn't at the relay")
        case .revoked:
            Words(title: "Access revoked", reason: "Access revoked", detail: "Access revoked.", hint: pair, skip: "access revoked")
        case .relayRevoked:
            Words(title: "Relay access revoked", reason: "Relay access revoked", detail: "Relay access revoked.", hint: pair, skip: "access revoked")
        case .keyMissing:
            Words(title: "No access key", reason: "No access key on this \(device.product)", detail: "This \(device.product) has no access key for \(computer).", hint: pair, skip: "no access key")
        case .keyUnreadable:
            Words(title: "Access key not readable", reason: "This \(device.product) can't read its access key", detail: "This \(device.product) can't read its access key now.", hint: "Unlock this \(device.product) and open Clubmate again. If it stays like this, pair again.", skip: "the access key is not readable")
        case .unrecognised:
            Words(title: "Device not recognised", reason: "\(computer) doesn't recognise this \(device.product)", detail: "\(computer) doesn't recognise the key of this \(device.product).", hint: pair, skip: "the device is not recognised")
        case .replaced:
            Words(title: "Pairing not finished", reason: "The new pairing with \(computer) didn't finish", detail: "The new pairing with \(computer) didn't finish on this \(device.product).", hint: pair, skip: "the pairing did not finish")
        case .wrongKey:
            Words(title: "Another key", reason: "\(computer) has another key", detail: "\(computer) didn't prove the key it had when you paired.", hint: pair, skip: "the key is not proved")
        case .keyLocked:
            Words(title: "Key not readable", reason: "\(computer) can't read its key", detail: "\(computer) can't read its key now.", hint: "Unlock \(computer), then run the check again.", skip: unanswered)
        case .appTooOld:
            Words(title: "Update this app", reason: "Update Clubmate on this \(device.product)", detail: "This app is too old to connect to \(computer).", hint: "Update Clubmate on this \(device.product).", skip: "the versions don't match")
        case .computerTooOld:
            Words(title: "Update \(computer)", reason: "Update Clubmate on \(computer)", detail: "\(computer) uses an older version.", hint: "Update Clubmate on \(computer).", skip: "the versions don't match")
        case .coreStopped:
            Words(title: "No answer", reason: "The core stopped", detail: "The core stopped.", hint: "Use Retry to start it again.", skip: unanswered)
        case .coreTooOld:
            Words(title: "Restart Clubmate", reason: "An older Clubmate is running", detail: "An older Clubmate is running on this Mac.", hint: "Use Retry to restart it.", skip: "the versions don't match")
        case .appReplaced:
            Words(title: "Open Clubmate again", reason: "Clubmate was updated", detail: "Clubmate was updated.", hint: "Quit it and open it again.", skip: "the versions don't match")
        case .coreSilent:
            Words(title: "No answer", reason: "Clubmate isn't answering", detail: "Clubmate isn't answering.", hint: "Use Retry to restart it.", skip: unanswered)
        case .farCoreSilent:
            Words(title: "Clubmate isn't answering there", reason: "Clubmate on \(computer) isn't answering", detail: "\(computer) answered, but the core of Clubmate there didn't.", hint: "On \(computer) run “clubmate server stop”, then “clubmate server start”.", skip: unanswered)
        case .silent(let seconds):
            Words(title: "No updates", reason: silence, detail: "Connected, but no updates arrived in \(seconds) s.", hint: "Clubmate on \(computer) may be stuck, or a VPN or proxy interrupts the connection. Restart Clubmate there, then check the VPN and the proxy.", skip: unanswered)
        case .closed:
            Words(title: "Connection closed", reason: "\(computer) closed the connection", detail: "The connection was closed.", hint: "Run the check again. If it stays like this, check that Clubmate is running on \(computer).", skip: unanswered)
        case .other(let why):
            Words(title: "Failed", reason: why, detail: why, hint: "Check that Clubmate is running and up to date on \(computer).", skip: unanswered)
        }
    }

    /// The app and the core of this Mac come from one bundle, with no network between them.
    var onThisMac: LinkFailure {
        switch self {
        case .silent: .coreSilent
        case .computerTooOld: .coreTooOld
        case .appTooOld: .appReplaced
        default: self
        }
    }

    public static func from(_ error: any Error) -> LinkFailure {
        switch error {
        case let failure as LinkFailure:
            return failure
        case let remote as RemoteError:
            return switch remote {
            case .unauthorized: .revoked
            case .relayRevoked: .relayRevoked
            case .hostNotAllowed: .noAddress
            case .http(404): .computerTooOld
            case .http(500...504): .noAnswer(nil)
            case .unreachable(let why), .notSent(let why): .other(why)
            default: .other(remote.message)
            }
        case AdmissionProblem.unknownKey: return .unknownKey
        case AdmissionProblem.missingProof, AdmissionProblem.denied, AdmissionProblem.proofRequired: return .missingProof
        case AdmissionProblem.replaced: return .replaced
        case AdmissionProblem.certificate: return .certificate
        case TunnelError.handshake, TunnelError.open, TunnelError.bind:
            return .wrongKey
        case is TunnelError, is Gone, is CancellationError:
            return .closed
        case let url as URLError:
            switch url.code {
            case .serverCertificateHasBadDate, .serverCertificateUntrusted,
                 .serverCertificateHasUnknownRoot, .serverCertificateNotYetValid, .clientCertificateRejected,
                 .clientCertificateRequired: return .certificate
            // TLS ended before any certificate was judged: a port or a proxy that closes at once. Another path may work.
            case .secureConnectionFailed: return .other("No secure connection was made.")
            case .notConnectedToInternet: return .offline
            case .cannotFindHost, .dnsLookupFailed: return .dns
            case .timedOut: return .noAnswer(nil)
            default: break
            }
            let why = url.localizedDescription
            if why == TunnelTransport.macOffline { return .notAtRelay }
            if why == TunnelTransport.relayUnreachable { return .relayDown }
            return .other(why)
        default:
            return .other(ConnectionAttempt.describe(error))
        }
    }
}
