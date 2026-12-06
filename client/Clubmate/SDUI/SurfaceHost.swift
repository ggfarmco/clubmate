import SwiftUI

struct SurfaceHost: View {
    let sessionID: String
    var slot: String?

    @Environment(\.surfaceDeck) private var deck
    @Environment(\.theme) private var theme

    var body: some View {
        if GhosttyApp.shared.app == nil {
            placeholder(GhosttyApp.shared.failure ?? "terminal unavailable")
        } else if let deck, !sessionID.isEmpty {
            SurfaceDeckRepresentable(deck: deck, sessionID: sessionID, slot: slot)
                .id(ObjectIdentifier(deck))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            placeholder("terminal \(sessionID)")
        }
    }

    private func placeholder(_ text: String) -> some View {
        Text(text)
            .font(theme.ui)
            .foregroundStyle(theme.muted)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(theme.background, ignoresSafeAreaEdges: [])
    }
}

private struct SurfaceDeckRepresentable: NSViewRepresentable {
    let deck: SurfaceDeck
    let sessionID: String
    let slot: String?

    final class Coordinator {
        let host = UUID()
        let deck: SurfaceDeck
        var sessionID: String

        init(deck: SurfaceDeck, sessionID: String) {
            self.deck = deck
            self.sessionID = sessionID
        }
    }

    func makeCoordinator() -> Coordinator {
        Coordinator(deck: deck, sessionID: sessionID)
    }

    func makeNSView(context: Context) -> SurfaceDeckView {
        deck.container(for: context.coordinator.host)
    }

    func updateNSView(_ view: SurfaceDeckView, context: Context) {
        deck.panes = context.environment.paneFocus
        context.coordinator.sessionID = sessionID
        deck.place(sessionID, in: context.coordinator.host, slot: slot ?? context.environment.sduiDispatch.slot)
    }

    static func dismantleNSView(_ view: SurfaceDeckView, coordinator: Coordinator) {
        coordinator.deck.remove(coordinator.sessionID, from: coordinator.host)
    }
}
