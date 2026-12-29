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
