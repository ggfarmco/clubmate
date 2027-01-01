import Foundation
import Observation

import ClubmateClient
import ClubmateKit

/// A computer that this Mac uses, as Connections shows it.
struct UsedComputer: Identifiable, Equatable {
    enum Tone { case good, quiet, bad }

    let id: String
    let name: String
    var access = "All workspaces · Owner"
    var presence = ""
    var tone = Tone.quiet
    /// Why the line does not come back by itself, and what to do.
    var trouble: String?
    var needsInvitation = false
}

/// What Connections does with the other computers. The preview has its own.
@MainActor
struct ConnectionsSource {
    var policy = HostPolicy.tailnet
    var own: () -> String?
    /// Asks to join by the invitation of a person.
    var joining: Joining?
    var paired: () -> [Computer]
    var used: () -> [UsedComputer]
    /// The computers whose saved pairing cannot be read.
    var damaged: () -> Set<String> = { [] }
    var connect: (PairingLink, _ selected: String?) async throws -> Void
    var disconnect: (UsedComputer) async -> Void
}

/// One invitation on its way from the clipboard to a connection. The link is a secret: it stays in memory only.
@MainActor
@Observable
final class Connecting {
    var text = "" {
        didSet { if text != oldValue { read() } }
    }
    private(set) var isOpen = false
    private(set) var busy = false
    private(set) var review: PairingReview?
    /// What the invitation of a person gives.
    private(set) var offer: JoinOffer?
    private(set) var trouble: InvitationFailure?
    private(set) var notice: String?
    /// The row that the user picked: only it may take the place of a pairing that cannot be read.
    private(set) var selected: UsedComputer?
    let source: ConnectionsSource
    @ObservationIgnored private var task: Task<Void, Never>?

    init(source: ConnectionsSource) {
        self.source = source
    }

    func open(_ link: String = "", for computer: UsedComputer? = nil) {
        guard !busy else { return }
        clear()
        selected = computer
        isOpen = true
        text = link
    }

    func paste(_ link: String?) {
        guard !busy else { return }
        text = ""
        text = link?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    }

    func close() {
        task?.cancel()
        busy = false
        clear()
    }

    private func clear() {
        isOpen = false
        selected = nil
        notice = nil
        text = ""
        review = nil
        offer = nil
        trouble = nil
    }

    private func read() {
        review = nil
        offer = nil
        trouble = nil
        guard !text.isEmpty else { return }
        do {
            let link = try PairingLink.parse(text, policy: source.policy)
            guard link.computerID != source.own() else {
                trouble = InvitationFailure(title: "This invitation is from this Mac", detail: link.kind == .person ? "Send it to the person that you invite." : "Open it on your other device. To connect this Mac to another computer, make the invitation there.", next: .newInvitation)
                return
            }
            if let selected, selected.id != link.computerID {
                trouble = InvitationFailure(title: "This invitation is from another computer", detail: "You chose \(selected.name). This invitation is from \(link.computerName).", next: .newInvitation)
                return
            }
            guard link.kind == .own else { return look(link) }
            review = PairingReview(link: link, existing: source.paired())
        } catch {
            trouble = InvitationFailure(error, device: .mac)
        }
    }

    private var recovering: Bool { selected.map { source.damaged().contains($0.id) } ?? false }

    /// Asks the computer what the invitation gives. It spends nothing.
    private func look(_ link: PairingLink) {
        guard let joining = source.joining else { return }
        // The same link again: the list shows the request that waits.
        guard joining.wait(for: link) == nil else { return clear() }
        busy = true
        task = Task { [recovering] in
            do {
                let offer = try await joining.look(link, recovering: recovering)
                guard !Task.isCancelled else { return }
                self.offer = offer
            } catch {
                guard !Task.isCancelled else { return }
                trouble = failure(error, link, from: InvitationFailure.someone)
            }
            busy = false
        }
    }

    private func join(_ offer: JoinOffer) {
        guard let joining = source.joining else { return }
        busy = true
        trouble = nil
        task = Task { [recovering] in
            do {
                _ = try await joining.join(offer, recovering: recovering)
                guard !Task.isCancelled else { return }
                busy = false
                clear()
            } catch {
                guard !Task.isCancelled else { return }
                busy = false
                self.offer = nil
                trouble = failure(error, offer.link, from: offer.from)
            }
        }
    }

    private func failure(_ error: any Error, _ link: PairingLink, from: String?) -> InvitationFailure {
        InvitationFailure(error, computer: link.computerName, device: .mac, isDamaged: source.damaged().contains(link.computerID), from: from)
    }

    func connect() {
        guard !busy else { return }
        if let offer { return join(offer) }
        guard let link = review?.link else { return }
        busy = true
        trouble = nil
        task = Task { [selected, task] in
            // A cancelled try still has the store until it ends.
            await task?.value
            guard !Task.isCancelled else { return }
            do {
                try await source.connect(link, selected?.id)
                guard !Task.isCancelled else { return }
                busy = false
                clear()
                notice = "Added \(link.computerName)"
            } catch {
                guard !Task.isCancelled else { return }
                busy = false
                trouble = failure(error, link, from: nil)
            }
        }
    }

    func again() {
        guard review != nil else { return read() }
        trouble = nil
        connect()
    }
}

extension HostRegistry {
    var connections: ConnectionsSource {
        ConnectionsSource(
            policy: policy,
            own: { [local] in local.computer },
            joining: joining,
            paired: { [store] in store.computers },
            used: { [weak self] in self?.used ?? [] },
            damaged: { [store] in store.damagedIDs },
            connect: { [weak self] in try await self?.connect($0, selected: $1) },
            disconnect: { [weak self] in await self?.disconnect($0) }
        )
    }

    private var used: [UsedComputer] {
        remotes.map(row) + store.damagedIDs.filter { id in !remotes.contains { $0.remote == id } }.sorted().map {
            UsedComputer(id: $0, name: "Unknown computer", presence: "Not readable", tone: .bad, trouble: "This Mac can’t read this connection. Open a new invitation from that computer, or disconnect it.", needsInvitation: true)
        }
    }

    private func row(_ host: ClientHost) -> UsedComputer {
        let connection = host.connection, id = host.remote ?? ""
        var row = UsedComputer(id: id, name: host.name)
        switch host.isGuest {
        case nil: row.access = "Access not known yet"
        case true?: row.access = host.workspaces.isEmpty ? "No workspaces now" : host.workspaces.map(\.name).sorted().joined(separator: " · ")
        default: break
        }
        if store.attempt(for: id) != nil {
            row.presence = "Not finished"
            row.tone = .bad
            row.trouble = "\(host.name) didn’t confirm the last invitation. Open a new one to finish."
            row.needsInvitation = true
            return row
        }
        switch connection.status.state {
        case .online: (row.presence, row.tone) = ("Connected", .good)
        case .connecting: row.presence = "Connecting"
        case .offline: row.presence = connection.status.lastSeen.map { "Last seen \(LinkStatus.clock($0))" } ?? "Not connected"
        case .revoked: (row.presence, row.tone, row.needsInvitation) = ("Access revoked", .bad, true)
        case .unpaired: (row.presence, row.tone, row.needsInvitation) = ("Connection lost", .bad, true)
        }
        if row.tone != .good, let words = connection.words {
            row.trouble = Self.sentences(words.reason == row.presence ? nil : words.reason, words.hint)
        }
        return row
    }

    /// A reason can say the same as the hint, and a name can end with a full stop.
    private static func sentences(_ reason: String?, _ hint: String?) -> String {
        let ended = reason.map { $0.hasSuffix(".") ? $0 : $0 + "." }
        return (ended == hint ? [hint] : [ended, hint]).compactMap(\.self).joined(separator: " ")
    }

    /// The old line stops before the new pairing, so nothing goes out with a token that is about to end.
    private func connect(_ link: PairingLink, selected: String?) async throws {
        guard store.isRead || store.read() else { throw CocoaError(.fileReadUnknown) }
        await shelf.open()
        let id = link.computerID
        let old = remotes.first { $0.remote == id }
        let damaged = store.damagedIDs.contains(id) ? selected : nil
        old?.connection.stop()
        do {
            // The user agreed to this link. The computer can still have this Mac in its list after a Disconnect here, so it always learns that this one takes the place.
            _ = try await link.pair(in: store, identity: identity, device: .mac, replace: true, recovering: damaged, superseding: store.attempt(for: id)?.operation, policy: policy)
            replace(id)
        } catch {
            let open = store.attempt(for: id) != nil
            sync()
            if let old, remotes.contains(where: { $0 === old }) { old.connection.start() }
            // The invitation went out and no answer came: only a new one tells how it ended.
            throw open ? AdmissionProblem.pending : error
        }
    }

    private func disconnect(_ computer: UsedComputer) async {
        let id = computer.id, host = remotes.first { $0.remote == id }
        await shelf.open()
        guard let storage = shelf.storage, let outbox = shelf.outbox, let count = try? await storage.unsent(of: id).count else {
            return AppAlert.inform("Can’t disconnect \(computer.name)", detail: OutboxWords.notForgotten)
        }
        let names = host?.workspaces.map(\.name).sorted() ?? []
        let detail = [
            names.isEmpty ? "Its workspaces will disappear from this Mac and stay on \(computer.name)." : "\(names.formatted(.list(type: .and))) will disappear from this Mac. \(names.count == 1 ? "It stays" : names.count == 2 ? "Both stay" : "They stay") on \(computer.name).",
            "Your other devices stay connected.", OutboxWords.forgetting(count),
        ].compactMap(\.self).joined(separator: " ")
        guard await Confirmation.ask("Disconnect this Mac from \(computer.name)?", detail: detail, action: "Disconnect", destructive: true) else { return }
        guard remotes.first(where: { $0.remote == id }) === host else { return }
        host?.connection.stop()
        do {
            try await outbox.forget(id)
            try store.remove(id)
        } catch {
            clientLog.error("cannot disconnect a computer: \(error)")
            // A key that did not go away is tried again by the store. The pairing itself is what counts.
            guard !store.computers.contains(where: { $0.id == id }), !store.damagedIDs.contains(id) else {
                // The text of this pairing was given up already: a new line keeps what is typed from now on.
                replace(id)
                return AppAlert.inform("Can’t disconnect \(computer.name)", detail: "This Mac could not save the change, so the connection stays. Check the free space, then try again.")
            }
        }
        sync()
        DocumentReviewDrafts.shared.forget(computer: id)
        // A screen that closes gives its text to the disk once more.
        try? await outbox.forget(id)
        ReviewShelf.forget(computer: id)
    }
}
