import SwiftUI

import ClubmateKit

struct ConnectedDevicesSettings: View {
    let model: RemoteDevicesModel
    let plugins: SettingsPlugins

    @Environment(\.theme) private var theme
    @Environment(AppModel.self) private var app

    var body: some View {
        TopicPage(page: .phone, plugins: plugins) {
            if let message = model.error ?? model.notice {
                SettingsCaption(message, tone: model.error == nil ? theme.successInk : theme.dangerInk)
                    .padding(.horizontal, SettingsMetrics.inset)
            }
            SettingsLinks(links: [.setting("desktopcomputer", "Name and colour your devices see", .name)])
        }
        .onAppear {
            app.client.screens("")?.pairDevice = { [weak model] in
                Task { await model?.pair(in: RemoteDevicesModel.settingsPresenter) }
            }
        }
        .onDisappear { app.client.screens("")?.pairDevice = nil }
        .sheet(isPresented: pairing) { PairDeviceSheet(model: model, presenter: RemoteDevicesModel.settingsPresenter) }
    }

    private var pairing: Binding<Bool> {
        Binding { model.presents(in: RemoteDevicesModel.settingsPresenter) } set: { if !$0 { Task { await model.done(in: RemoteDevicesModel.settingsPresenter) } } }
    }
}

#if DEBUG
// Standalone DevicesPreview uses a simulated model without a core.
struct DevicesSettings: View {
    let model: RemoteDevicesModel
    let plugins: SettingsPlugins

    @Environment(\.theme) private var theme

    private var remote: PluginStatus? { plugins.list?.first { $0.id == ThisMacIdentity.plugin } }

    var body: some View {
        SettingsPageView(title: SettingsPage.phone.title) {
            if let remote, !plugins.isEnabled(remote) {
                SettingsSurface { PluginOffRow(plugin: remote, plugins: plugins) }
            } else if let remote, remote.state == "failed" || remote.state == "backoff" {
                PluginStoppedCard(plugin: remote, plugins: plugins)
                SettingsCaption("These settings come back once \(remote.name) is running.")
                    .padding(.horizontal, SettingsMetrics.inset)
            } else {
                content
            }
            SettingsLinks(links: [.setting("desktopcomputer", "Name and colour your devices see", .name)])
        }
        .sheet(isPresented: pairing) { PairDeviceSheet(model: model, presenter: RemoteDevicesModel.settingsPresenter) }
    }

    @ViewBuilder private var content: some View {
        switch model.phase {
        case .loading:
            ProgressView().controlSize(.small).padding(.horizontal, SettingsMetrics.inset)
        case .unavailable(let detail):
            SettingsSurface {
                SettingsLabelRow(anchor: "phone/unavailable", title: "Companion devices don’t answer", caption: detail) {
                    SettingsButton(label: "Retry") { Task { await model.load() } }
                }
            }
        case .ready:
            main
            if let error = model.error {
                SettingsCaption(error, tone: theme.dangerInk)
                    .textSelection(.enabled)
                    .padding(.horizontal, SettingsMetrics.inset)
            }
            devices
            PushToPhone()
            if let status = model.status, status.enabled, let tunnel = status.tunnel {
                RelayFold(relay: status.relay, tunnel: tunnel, model: model)
            }
        }
    }

    private var main: some View {
        SettingsSurface {
            let line = model.status.map(statusLine)
            NativeSettingRow(.allowDevices, caption: line.map { [SettingsText($0.text)] }, dot: line?.dot) {
                SettingsSwitch(title: "Allow companion devices", isOn: model.status?.enabled ?? false, safe: false) { on in Task { await model.setEnabled(on) } }
                    .disabled(model.busy || model.status == nil)
            }
            NativeSettingRow(.pairDevice) {
                SettingsButton(label: "Pair Device…") { Task { await model.pair() } }
                    .disabled(model.busy)
            }
            if let notice = model.notice {
                SettingsCaption(notice, tone: theme.successInk)
                    .padding(.horizontal, SettingsMetrics.inset)
                    .padding(.bottom, theme.spacing.m)
            }
        }
    }

    @ViewBuilder private var devices: some View {
        if !model.devices.isEmpty {
            SettingsRows {
                Text("Paired devices")
                    .font(theme.uiSmall)
                    .foregroundStyle(theme.muted)
                    .padding(.horizontal, SettingsMetrics.inset)
                    .frame(maxWidth: .infinity, minHeight: theme.control, alignment: .leading)
                    .settingsRowAnchor(NativeSetting.pairedDevices.anchor, title: "Paired devices")
                ForEach(model.devices) { device in
                    DeviceRow(device: device, busy: model.busy) { Task { await model.revoke(device) } }
                }
            }
        }
    }

    private var pairing: Binding<Bool> {
        Binding { model.presents(in: RemoteDevicesModel.settingsPresenter) } set: { if !$0 { Task { await model.done(in: RemoteDevicesModel.settingsPresenter) } } }
    }

    private func statusLine(_ status: RemoteStatus) -> (text: String, dot: Color) {
        guard let tailnet = status.tailnet else { return (status.summary, color(status.state)) }
        switch tailnet.severity {
        case .ok: return (tailnet.detail, theme.successInk)
        case .note: return (tailnet.detail, theme.faint)
        case .warn: return (tailnet.detail, theme.warningInk)
        case .error: return (tailnet.detail, theme.dangerInk)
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

private struct PushToPhone: View {
    @State private var rules = PushRules()
    @Environment(AppModel.self) private var app
    @Environment(\.appearsActive) private var appearsActive
    @Environment(\.theme) private var theme

    private struct Load: Equatable {
        let workspaces: [String]
        let active: Bool
    }

    var body: some View {
        let workspaces = (app.workspaceStore?.workspaces ?? []).sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
        if !workspaces.isEmpty {
            VStack(alignment: .leading, spacing: theme.spacing.s) {
                SettingsSectionTitle("Push to phone")
                SettingsSurface {
                    ForEach(workspaces, id: \.id) { workspace in
                        row(workspace, first: workspace.id == workspaces.first?.id)
                    }
                }
            }
            .task(id: Load(workspaces: workspaces.map(\.id), active: appearsActive)) {
                guard appearsActive || workspaces.contains(where: { rules.rule($0.id).on == nil }) else { return }
                await rules.load(workspaces.map(\.id), run: app.run(_:in:))
            }
        }
    }

    private func row(_ workspace: Workspace, first: Bool) -> some View {
        let rule = rules.rule(workspace.id)
        return SettingsLabelRow(anchor: "push/\(workspace.id)", title: workspace.name, caption: [SettingsText(first ? "Questions, finished turns and stopped runs" : "")], cut: true) {
            EmptyView()
        } control: {
            if let on = rule.on {
                SettingsSwitch(title: "Push to phone from \(workspace.name)", isOn: on, safe: false) { on in
                    Task { await rules.set(workspace.id, on, run: app.run(_:in:)) }
                }
                .disabled(rule.busy)
            } else if rule.error == nil {
                ProgressView().controlSize(.mini)
            }
        } below: {
            if let error = rule.error { SettingsCaption(error, tone: theme.dangerInk) }
        }
    }
}

private struct RelayFold: View {
    let relay: RemoteRelay?
    let tunnel: RemoteTunnel
    let model: RemoteDevicesModel

    @Environment(\.theme) private var theme

    var body: some View {
        SettingsFold(page: .phone, title: "Relay", summary: summary) {
            NativeSettingRow(.relay) {
                SettingsSwitch(title: "Connect through Clubmate relay", isOn: tunnel.on, safe: false) { on in Task { await model.setTunnel(on) } }
                    .disabled(model.busy)
            }
            if let relay, relay.mode == "manual", !relay.host.isEmpty {
                SettingsLabelRow(anchor: "relay/host", title: "Relay server") {
                    Text(relay.host)
                        .foregroundStyle(theme.text2)
                        .lineLimit(1)
                        .truncationMode(.label)
                        .help(relay.url)
                        .textSelection(.enabled)
                }
            }
            if let line {
                SettingsCaption([SettingsText(line.text)], dot: line.colour)
                    .textSelection(.enabled)
                    .padding(.horizontal, SettingsMetrics.inset)
                    .padding(.bottom, theme.spacing.m)
            }
            NativeSettingRow(.relayKey) {
                SettingsButton(label: "Make a new relay key", safe: false) { Task { await model.rotateRelayKey() } }
                    .disabled(model.busy)
            }
        }
    }

    private var failure: String? {
        if let relay, relay.state == "error", !relay.detail.isEmpty { return relay.detail }
        return tunnel.on && tunnel.state == "error" && !tunnel.detail.isEmpty ? tunnel.detail : nil
    }

    private var summary: String {
        failure ?? (tunnel.on ? "On, for when Tailscale can’t reach this Mac" : "Off")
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

private struct DeviceRow: View {
    let device: RemoteDevice
    let busy: Bool
    let revoke: () -> Void

    @Environment(\.theme) private var theme

    private var iconWidth: CGFloat { theme.uiSize + 4 }

    var body: some View {
        SettingsLabelRow(anchor: "devices/\(device.id)", title: device.title, tight: true, cut: true) {
            Image(systemName: "\(device.title) \(device.model)".localizedCaseInsensitiveContains("ipad") ? "ipad" : "iphone")
                .foregroundStyle(theme.muted)
                .frame(width: iconWidth)
        } control: {
            SettingsButton(label: "Revoke…", kind: .ghost, safe: false, last: true, action: revoke)
                .disabled(busy)
        } below: {
            TimelineView(.everyMinute) { context in
                SettingsCaption([SettingsText(detail(context.date))], dot: device.connected ? theme.successInk : theme.faint)
            }
            .padding(.leading, iconWidth + theme.spacing.l)
        }
    }

    private func detail(_ now: Date) -> String {
        let paired = "Paired \(device.pairedAt.formatted(date: .abbreviated, time: .omitted))"
        return [device.presence(now: now), device.model, paired].filter { !$0.isEmpty }.joined(separator: " · ")
    }
}

#endif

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
