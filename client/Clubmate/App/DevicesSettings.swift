import SwiftUI

import ClubmateKit

struct DevicesSettings: View {
    let model: RemoteDevicesModel
    let client: CoreClient?
    let active: Bool
    let mac: ThisMacIdentity
    let select: (SettingsPage) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        SettingsPageBody {
            SettingsGroup {
                ThisMacPointerRow(mac: mac) { select(.thisMac) }
            }
            switch model.phase {
            case .loading:
                ProgressView().controlSize(.small)
            case .unavailable(let detail):
                unavailable(detail)
            case .ready:
                status
                if let status = model.status, status.enabled, let tunnel = status.tunnel {
                    RelaySection(relay: status.relay, tunnel: tunnel, busy: model.busy) { on in
                        Task { await model.setTunnel(on) }
                    } rotate: {
                        Task { await model.rotateRelayKey() }
                    }
                }
                devices
            }
            if let error = model.error {
                SettingsCaption(error, tone: theme.dangerInk)
                    .textSelection(.enabled)
            }
        }
        .task(id: DevicesKey(client: client.map(ObjectIdentifier.init), active: active)) { await follow() }
        .sheet(isPresented: pairing) { PairDeviceSheet(model: model, presenter: RemoteDevicesModel.settingsPresenter) }
    }

    private func follow() async {
        guard active else { return }
        await model.load()
    }

    private func unavailable(_ detail: String) -> some View {
        SettingsGroup(title: "Companion devices") {
            SettingsRow(title: "Companion service", detail: detail) {
                Text("Unavailable")
                    .foregroundStyle(theme.warningInk)
                Button("Retry") { Task { await model.load() } }
                    .buttonStyle(SettingsButtonStyle())
            }
        }
    }

    @ViewBuilder private var status: some View {
        SettingsGroup(title: "Companion devices") {
            SettingsRow(title: "Allow companion devices", detail: model.pairHint) {
                SettingsSwitch(title: "Allow companion devices", isOn: enabled)
                    .disabled(model.busy || model.status == nil)
            }
            if let status = model.status {
                let line = statusLine(status)
                SettingsRow(title: "Status") {
                    HStack(spacing: theme.spacing.s) {
                        Circle().fill(line.dot).frame(width: 7, height: 7)
                        Text(line.text)
                            .foregroundStyle(line.ink)
                            .lineLimit(2)
                            .truncationMode(.label)
                            .help(line.text)
                            .textSelection(.enabled)
                    }
                }
            }
            if let notice = model.notice {
                SettingsCaption(notice, tone: theme.successInk)
                    .lineLimit(1)
            }
            SettingsRow(title: "Pair a device", detail: "Shows a code to scan with Clubmate on your iPhone or iPad.") {
                Button("Pair Device…") { Task { await model.pair() } }
                    .buttonStyle(SettingsButtonStyle())
                    .disabled(model.busy)
            }
        }
    }

    @ViewBuilder private var devices: some View {
        SettingsGroup(title: "Devices") {
            if model.devices.isEmpty {
                SettingsRow(title: "Paired", detail: "Pair Device… shows a code to scan with Clubmate on your iPhone or iPad. Works over Tailscale, or through the relay without it.") {
                    Text("No devices paired yet").foregroundStyle(theme.text2)
                }
            }
            ForEach(model.devices) { device in
                DeviceRow(device: device, busy: model.busy) { Task { await model.revoke(device) } }
            }
        }
    }

    private var enabled: Binding<Bool> {
        Binding { model.status?.enabled ?? false } set: { value in Task { await model.setEnabled(value) } }
    }

    private var pairing: Binding<Bool> {
        Binding { model.presents(in: RemoteDevicesModel.settingsPresenter) } set: { if !$0 { Task { await model.done(in: RemoteDevicesModel.settingsPresenter) } } }
    }

    private func statusLine(_ status: RemoteStatus) -> (text: String, dot: Color, ink: Color) {
        guard let tailnet = status.tailnet else { return (status.summary, color(status.state), theme.text2) }
        switch tailnet.severity {
        case .ok: return (tailnet.detail, theme.successInk, theme.text2)
        case .note: return (tailnet.detail, theme.faint, theme.muted)
        case .warn: return (tailnet.detail, theme.warningInk, theme.text2)
        case .error: return (tailnet.detail, theme.dangerInk, theme.text2)
        }
    }

    private func color(_ state: RemoteStatus.State) -> Color {
        switch state {
        case .listening: theme.successInk
        case .starting: theme.warningInk
        case .failed: theme.dangerInk
        case .off: theme.faint
        }
    }
}

private struct RelaySection: View {
    let relay: RemoteRelay?
    let tunnel: RemoteTunnel
    let busy: Bool
    let setOn: (Bool) -> Void
    let rotate: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        SettingsGroup(title: "Relay") {
            SettingsToggle(
                title: "Connect through Clubmate relay",
                detail: "Phones reach this Mac through Clubmate’s relay when Tailscale can’t. End‑to‑end encrypted.",
                isOn: Binding { tunnel.on } set: { setOn($0) }
            )
            .disabled(busy)
            if let relay, relay.mode == "manual", !relay.host.isEmpty {
                SettingsRow(title: "Relay") {
                    Text(relay.host)
                        .foregroundStyle(theme.text2)
                        .lineLimit(1)
                        .truncationMode(.label)
                        .help(relay.url)
                        .textSelection(.enabled)
                }
            }
            if let line {
                SettingsRow(title: "Status") {
                    HStack(spacing: theme.spacing.s) {
                        Circle().fill(line.colour).frame(width: 7, height: 7)
                        Text(line.text)
                            .foregroundStyle(theme.text2)
                            .lineLimit(2)
                            .truncationMode(.label)
                            .help(line.text)
                            .textSelection(.enabled)
                    }
                }
            }
            if tunnel.on {
                SettingsRow(title: "Relay key") {
                    Button("Make a new relay key") { rotate() }
                        .buttonStyle(SettingsButtonStyle())
                        .disabled(busy)
                }
            }
        }
    }

    private var line: (text: String, colour: Color)? {
        if let relay, relay.state == "signing-up" || relay.state == "error", !relay.detail.isEmpty {
            return (relay.detail, relay.state == "error" ? theme.dangerInk : theme.warningInk)
        }
        guard !tunnel.detail.isEmpty else { return nil }
        return (tunnel.detail, colour(tunnel.state))
    }

    private func colour(_ state: String) -> Color {
        switch state {
        case "connected": theme.successInk
        case "connecting": theme.warningInk
        case "error": theme.dangerInk
        default: theme.faint
        }
    }
}

private struct DevicesKey: Equatable {
    let client: ObjectIdentifier?
    let active: Bool
}

private struct DeviceRow: View {
    let device: RemoteDevice
    let busy: Bool
    let revoke: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        HStack(alignment: .top, spacing: SettingsMetrics.labelGap) {
            Text(device.title)
                .foregroundStyle(theme.text2)
                .lineLimit(1)
                .truncationMode(.label)
                .help(device.title)
                .frame(width: SettingsMetrics.labelColumn, height: theme.control, alignment: .leading)
            VStack(alignment: .leading, spacing: SettingsMetrics.captionGap) {
                Button("Revoke…", action: revoke)
                    .buttonStyle(SettingsButtonStyle(kind: .danger))
                    .disabled(busy)
                TimelineView(.everyMinute) { context in
                    let detail = detail(context.date)
                    HStack(spacing: theme.spacing.s) {
                        Circle()
                            .fill(device.connected ? theme.successInk : theme.faint)
                            .frame(width: 7, height: 7)
                        Text(detail)
                            .lineLimit(1)
                            .truncationMode(.label)
                            .help(detail)
                    }
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                }
            }
        }
        .font(theme.ui)
    }

    private func detail(_ now: Date) -> String {
        let paired = "Paired \(device.pairedAt.formatted(date: .abbreviated, time: .omitted))"
        return [device.presence(now: now), device.model, paired].filter { !$0.isEmpty }.joined(separator: " · ")
    }
}

struct PairDeviceSheet: View {
    static let appStore = URL(string: "https://apps.apple.com/app/clm-companion/id6840999124")!

    let model: RemoteDevicesModel
    let presenter: String

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.xl) {
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                Text("Pair an iPhone or iPad")
                    .font(theme.heading)
                    .foregroundStyle(theme.foreground)
                Text("Open Clubmate on your iPhone or iPad, tap Scan code and point it at this code.")
                    .font(theme.ui)
                    .foregroundStyle(theme.text2)
                    .fixedSize(horizontal: false, vertical: true)
                Button { NSWorkspace.shared.open(Self.appStore) } label: {
                    Text("No Clubmate on the phone yet? Get it on the App Store \(Image(systemName: "arrow.up.right"))")
                        .fixedSize(horizontal: false, vertical: true)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.accentInk)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(Self.appStore.absoluteString)
                .pointerStyle(.link)
            }
            if let pairing = model.pairing {
                TimelineView(.periodic(from: .now, by: 1)) { context in
                    let left = pairing.countdown(now: context.date)
                    HStack(alignment: .top, spacing: theme.spacing.xl) {
                        code.opacity(left == nil ? 0.15 : 1)
                        VStack(alignment: .leading, spacing: theme.spacing.l) {
                            if let route = model.status?.companion?.route {
                                field(route.label, route.detail)
                            }
                            if !pairing.computerName.isEmpty {
                                field("This Mac", pairing.computerName)
                            }
                            if let left {
                                field("Code", "Expires in \(left)")
                            } else {
                                VStack(alignment: .leading, spacing: theme.spacing.s) {
                                    Text("Code expired")
                                        .font(theme.ui)
                                        .foregroundStyle(theme.dangerInk)
                                    CardButton(label: "New code") { Task { await model.pair() } }
                                        .disabled(model.busy)
                                }
                            }
                        }
                        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)
                    }
                }
            } else if model.busy {
                ProgressView().controlSize(.small)
            }
            if let error = model.error {
                VStack(alignment: .leading, spacing: theme.spacing.xs) {
                    Text(error)
                        .foregroundStyle(theme.dangerInk)
                        .textSelection(.enabled)
                    if !model.pairHint.isEmpty {
                        Text(model.pairHint).foregroundStyle(theme.muted)
                    }
                }
                .font(theme.uiSmall)
                .fixedSize(horizontal: false, vertical: true)
            }
            HStack {
                Spacer()
                CardButton(label: "Done", shortcut: "⎋", tone: .primary, isDefault: true) { close() }
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(EdgeInsets(top: theme.spacing.xxl, leading: theme.spacing.xxl, bottom: theme.spacing.xl, trailing: theme.spacing.xxl))
        .frame(width: 520, alignment: .topLeading)
        .background(theme.surface3)
        .onExitCommand { close() }
        .onDisappear { close() }
    }

    private func close() {
        Task { await model.done(in: presenter) }
    }

    private func field(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(label)
                .font(theme.uiSmall)
                .foregroundStyle(theme.muted)
            Text(value)
                .font(theme.ui)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .truncationMode(.label)
                .help(value)
                .textSelection(.enabled)
        }
    }

    @ViewBuilder private var code: some View {
        Group {
            if let qr = model.qr {
                Image(decorative: qr, scale: 1)
                    .interpolation(.none)
                    .resizable()
            } else {
                Text("QR code unavailable")
                    .font(.caption)
                    .foregroundStyle(.black)
            }
        }
        .frame(width: 152, height: 152)
        .padding(8)
        .background(.white, in: RoundedRectangle(cornerRadius: theme.radius.l))
    }
}
