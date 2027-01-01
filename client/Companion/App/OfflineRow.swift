import SwiftUI

import CompanionKit

extension ComputerConnection {
    /// The list is a copy from before: the row Offline stands over it. Until the app has tried for `bannerGrace`, no screen says so.
    var isCut: Bool { link.state.isClosed || link.state != .online && (showsBanner || state == .online) }
}

extension View {
    /// The rows of the last list, while its computer does not answer. They still open.
    func dimmed(_ connection: ComputerConnection?) -> some View {
        opacity(connection?.isCut == true ? 0.55 : 1)
    }
}

struct OfflineRow: View {
    let connection: ComputerConnection
    @Environment(AppNavigation.self) private var navigation
    @Environment(ClientHost.self) private var host
    @Environment(CompanionModel.self) private var model
    /// The last failure. During the next try its words keep the height of the row, so the list below does not move at each try.
    @State private var failed: LinkStatus?

    var body: some View {
        let status = connection.link
        if connection.isCut {
            Section {
                HStack(spacing: 8) {
                    if let lost = Self.lost(status.state) {
                        Button {
                            navigation.showingAddComputer = true
                        } label: {
                            line(lost + " — pair again", icon: "lock.slash", ink: .dangerInk) {
                                if model.proof(of: connection.computer.id) != nil {
                                    Text(ConnectionWords.updated(connection.computer.name)).foregroundStyle(Color.captionInk)
                                }
                                Text("Pair again").foregroundStyle(.tint)
                            }
                        }
                    } else {
                        Button {
                            connection.reconnectNow()
                            host.retry(connection.computer.id)
                        } label: {
                            ZStack(alignment: .leading) {
                                if status.state == .connecting, let failed { words(failed).hidden() }
                                words(status)
                            }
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
                .onChange(of: status, initial: true) { _, status in
                    if case .offline = status.state { failed = status }
                }
            }
        }
    }

    private func words(_ status: LinkStatus) -> some View {
        HStack(spacing: 8) {
            line(Self.title(status), icon: "wifi.slash", ink: .captionInk) {
                if case .offline(let reason) = status.state {
                    if let reason { Text(reason).foregroundStyle(Color.captionInk) }
                    if model.proof(of: connection.computer.id) != nil {
                        Text(ConnectionWords.updated(connection.computer.name)).foregroundStyle(Color.captionInk)
                    }
                }
            }
            .foregroundStyle(status.state == .connecting ? Color.captionInk : Color.primary)
            if status.state != .connecting { Text("Retry").foregroundStyle(.tint) }
        }
    }

    private static func title(_ status: LinkStatus) -> String {
        if status.state == .connecting { return "Connecting to \(status.computer)" }
        return "No connection to \(status.computer)" + (status.lastSeen.map { " since " + LinkStatus.clock($0) } ?? "")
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
