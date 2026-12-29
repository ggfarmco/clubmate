import SwiftUI

import CompanionKit

/// What an invitation gives and what it changes on this device. Nothing is sent before "Connect".
struct InvitationSections: View {
    let review: PairingReview
    @Environment(CompanionModel.self) private var model

    var body: some View {
        let link = review.link
        Section {
            LabeledContent("For", value: InvitationWords.device)
            LabeledContent("Computer", value: link.computerName)
                .accessibilityIdentifier("pair.computer")
            LabeledContent("Access", value: InvitationWords.access)
        } footer: {
            Text(InvitationWords.limits)
        }
        if review.replacesExisting {
            Section {
                Label("This \(ClientHost.device.product) is already paired with \(review.existing?.name ?? link.computerName). Connecting replaces its access.", systemImage: "arrow.triangle.2.circlepath")
                    .accessibilityIdentifier("pair.replaces")
                if review.changesKey {
                    Label("The key of the computer changed. Continue only if you made this invitation on \(link.computerName) yourself.", systemImage: "exclamationmark.triangle.fill")
                        .foregroundStyle(Color.warningInk)
                        .accessibilityIdentifier("pair.keyChanged")
                }
            }
        }
        if let relay = link.relay {
            Section {
                address(relay.url.host() ?? relay.url.absoluteString, mark: review.changesRelay ? "New" : nil)
                    .accessibilityIdentifier("pair.relay")
            } header: {
                Text("Clubmate relay")
            } footer: {
                Text(link.hosts.isEmpty ? "The invitation has no other address, so the \(ClientHost.device.name) connects through the relay. The relay can't read the data." : "Used when no other address answers. The relay can't read the data.")
            }
        }
        if !link.hosts.isEmpty || !review.removedHosts.isEmpty {
            Section {
                ForEach(link.hosts, id: \.self) { address($0, mark: review.addedHosts.contains($0) ? "New" : nil) }
                ForEach(review.removedHosts, id: \.self) { address($0, mark: "Removed", isGone: true) }
                if let previous = review.previousPort {
                    LabeledContent("Port", value: "\(previous) → \(link.port)").foregroundStyle(Color.warningInk)
                }
            } header: {
                Text("Addresses")
            }
        }
    }

    private func address(_ host: String, mark: String?, isGone: Bool = false) -> some View {
        HStack {
            Text(verbatim: host)
                .font(.mono(.callout))
                .strikethrough(isGone)
                .lineLimit(2)
            Spacer(minLength: 8)
            if let mark {
                Text(mark)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(isGone ? Color.captionInk : Color.warningInk)
            }
        }
        .foregroundStyle(isGone ? Color.captionInk : Color.primary)
        .accessibilityElement(children: .combine)
    }
}

/// What the invitation of a person gives. Nothing is asked before "Request access".
struct JoinSections: View {
    let offer: JoinOffer

    var body: some View {
        Section {
            VStack(alignment: .leading, spacing: 4) {
                Text(offer.workspace).font(.title2.weight(.semibold))
                Text("\(offer.computer) · \(offer.access)").foregroundStyle(Color.captionInk)
            }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("join.offer")
        } header: {
            Text("From \(offer.from)")
        }
        Section {
            ForEach(offer.parts) { part in
                VStack(alignment: .leading, spacing: 2) {
                    Text(part.title).font(.headline)
                    Text("You can \(part.can).").font(.subheadline).foregroundStyle(Color.captionInk)
                }
                .accessibilityElement(children: .combine)
            }
        } footer: {
            Text(InvitationWords.check(offer.from))
        }
    }
}

/// A request to join, in the list of those that wait.
struct WaitRow: View {
    let wait: JoinWait

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(wait.workspace).lineLimit(1)
                Text(wait.failure?.title ?? InvitationWords.waiting(wait.from))
                    .font(.subheadline)
                    .foregroundStyle(wait.failure == nil ? Color.captionInk : Color.dangerInk)
                    .lineLimit(1)
            }
            Spacer(minLength: 8)
            RowChevron()
        }
        .frame(minHeight: 44)
        .contentShape(.rect)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("join.wait." + wait.computerID)
    }
}

/// The page of one request: its code, or why it is over.
struct WaitSections: View {
    let wait: JoinWait
    let done: () -> Void
    @Environment(CompanionModel.self) private var model
    @State private var asks = false
    @State private var problem: String?

    var body: some View {
        Section {
            LabeledContent("Workspace", value: wait.workspace)
            LabeledContent("Computer", value: wait.computer)
            LabeledContent("Access", value: wait.access)
        }
        if let failure = wait.failure {
            Section {
                VStack(alignment: .leading, spacing: 4) {
                    Text(failure.title).font(.headline)
                    Text(failure.detail).foregroundStyle(Color.captionInk)
                }
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("join.failure")
                Button("Paste another invitation") { cancel() }
            }
        } else {
            Section {
                if wait.code.isEmpty {
                    Text("This \(ClientHost.device.product) can't read its key now, so it has no code to show. Unlock it, then open Clubmate again.")
                        .foregroundStyle(Color.warningInk)
                } else {
                    Text(wait.code.replacingOccurrences(of: "-", with: " "))
                        .font(.system(.title, design: .monospaced).weight(.semibold))
                        .lineLimit(1)
                        .minimumScaleFactor(0.5)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 8)
                        .accessibilityLabel(wait.code.filter { $0 != "-" }.map(String.init).joined(separator: " "))
                        .accessibilityIdentifier("join.code")
                }
            } header: {
                Text("Your code")
            } footer: {
                VStack(alignment: .leading, spacing: 8) {
                    Text(InvitationWords.aloud(wait.from))
                    if let trouble = wait.trouble {
                        Text("\(trouble). Your request stands.").foregroundStyle(Color.warningInk).accessibilityIdentifier("join.trouble")
                    } else {
                        Text("Only \(wait.from) can approve your request.")
                    }
                }
            }
            Section {
                Button("Cancel request…", role: .destructive) { asks = true }
                    .accessibilityIdentifier("join.cancel")
                    .confirmationDialog("Cancel your request to join \(wait.workspace)?", isPresented: $asks, titleVisibility: .visible) {
                        Button("Cancel request", role: .destructive, action: cancel)
                        Button("Keep waiting", role: .cancel) {}
                    } message: {
                        Text(InvitationWords.cancels(wait.from))
                    }
            } footer: {
                if let problem { Text(problem).foregroundStyle(Color.dangerInk) }
            }
        }
    }

    private func cancel() {
        do {
            try model.joining.cancel(wait.id)
            done()
        } catch {
            problem = "This \(ClientHost.device.product) could not save the change. Check the free space, then try again."
        }
    }
}
