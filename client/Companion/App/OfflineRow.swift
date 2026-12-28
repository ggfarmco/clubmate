import SwiftUI

import CompanionKit

struct OfflineRow: View {
    let connection: ComputerConnection
    @Environment(AppNavigation.self) private var navigation
    @Environment(ClientHost.self) private var host

    var body: some View {
        let status = connection.link
        if status.state != .online && (connection.showsBanner || connection.state == .online) {
            Section {
                HStack(spacing: 8) {
                    if let lost = Self.lost(status.state) {
                        Button {
                            navigation.showingAddComputer = true
                        } label: {
                            line(lost + " — pair again", icon: "lock.slash", ink: .dangerInk) {
                                Text("Pair again").foregroundStyle(.tint)
                            }
                        }
                    } else {
                        Button {
                            connection.reconnectNow()
                            host.retry(connection.computer.id)
                        } label: {
                            line(status.state == .connecting ? "Connecting…" : "Offline", icon: "wifi.slash", ink: .captionInk) {
                                if let detail = status.offlineDetail {
                                    Text(detail).foregroundStyle(Color.captionInk)
                                }
                            }
                            .foregroundStyle(status.state == .connecting ? Color.captionInk : Color.primary)
                        }
                        .disabled(status.state == .connecting)
                    }
                    Button {
                        navigation.connectionSheet = ConnectionSheet(computer: connection.computer.id)
                    } label: {
                        Image(systemName: "stethoscope")
                            .frame(width: 44, height: 44)
                            .contentShape(.rect)
                    }
                    .accessibilityLabel("Check connection")
                    .accessibilityIdentifier("status.connection." + connection.computer.id)
                }
                .buttonStyle(.borderless)
                .accessibilityElement(children: .contain)
                .accessibilityIdentifier("offline.row")
                .columnRow()
            }
        }
    }

    private static func lost(_ state: LinkStatus.State) -> String? {
        switch state {
        case .revoked(let relay): relay ? "Relay access revoked" : "Access revoked"
        case .unpaired: "Pairing lost"
        case .offline, .connecting, .online: nil
        }
    }

    private func line(_ title: String, icon: String, ink: Color, @ViewBuilder detail: () -> some View) -> some View {
        Label {
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                detail().font(.footnote)
            }
            .multilineTextAlignment(.leading)
        } icon: {
            Image(systemName: icon).foregroundStyle(ink)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(.rect)
    }
}
