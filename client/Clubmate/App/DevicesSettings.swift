import SwiftUI

import ClubmateClient
import ClubmateKit

/// Connections: who can use this Mac, and the computers that this Mac uses. The second list is of this Mac alone, so it works with no core too.
struct DevicesSettings: View {
    let model: RemoteDevicesModel
    let connecting: Connecting
    let plugins: SettingsPlugins
    /// Why nothing can be changed on this Mac now.
    var blocked: String?

    @State private var query = ""
    @State private var rules = PushRules()
    @Environment(\.theme) private var theme

    private var remote: PluginStatus? { plugins.list?.first { $0.id == ThisMacIdentity.plugin } }
    private var isOff: Bool { remote.map { !plugins.isEnabled($0) || $0.state == "failed" || $0.state == "backoff" } ?? false }
    private var ready: Bool { !isOff && model.pairReady }

    var body: some View {
        let devices = ready ? model.devices : []
        let computers = connecting.source.used(), waits = connecting.source.joining?.waits ?? []
        SettingsPageView(title: SettingsPage.phone.title) {
            if connecting.isOpen {
                InvitationCard(connecting: connecting)
            } else {
                buttons
            }
            notes
            if isOff { off } else { access.opacity(dim) }
            if !connecting.isOpen { lists(devices, computers, waits) }
            if ready, let status = model.status {
                Rectangle().fill(theme.border).frame(height: 1)
                Group {
                    ThisMacFold(model: model, status: status)
                    PushToPhone(rules: rules)
                    if status.enabled, let tunnel = status.tunnel {
                        RelayFold(relay: status.relay, tunnel: tunnel, model: model)
                    }
                }
                .disabled(blocked != nil)
            }
        }
        .onDisappear { connecting.close() }
        .sheet(isPresented: showsCode) { CodeSheet(model: model, presenter: RemoteDevicesModel.settingsPresenter) }
    }

    /// The settings of this Mac step back while it can't change them. The computers that it uses do not.
    private var dim: Double { blocked == nil ? 1 : 0.55 }

    private var showsCode: Binding<Bool> {
        Binding { model.presents(in: RemoteDevicesModel.settingsPresenter) } set: { if !$0 { Task { await model.done(in: RemoteDevicesModel.settingsPresenter) } } }
    }

    private var buttons: some View {
        HStack {
            SettingsButton(label: "Open invitation", icon: "envelope", kind: .primary) { connecting.open() }
                .settingsRowAnchor(NativeSetting.openInvitation.anchor, title: NativeSetting.openInvitation.title)
            Spacer(minLength: theme.spacing.l)
            SettingsButton(label: "Invite my device", icon: "plus", safe: false) { Task { await model.pair() } }
                .disabled(!ready || model.busy || blocked != nil)
                .settingsRowAnchor(NativeSetting.pairDevice.anchor, title: NativeSetting.pairDevice.title)
        }
        .padding(.horizontal, SettingsMetrics.inset)
    }

    @ViewBuilder private var notes: some View {
        if let blocked {
            SettingsNotice(text: blocked).testNode("settings.offline.connections", role: "notice", label: blocked)
        }
        ForEach([connecting.notice, model.notice].compactMap(\.self), id: \.self) { note in
            SettingsCaption(note, tone: theme.successInk)
                .padding(.horizontal, SettingsMetrics.inset)
                .testNode("connections.notice", role: "notice", label: note)
        }
        if let error = model.error {
            SettingsCaption(error, tone: theme.dangerInk)
                .textSelection(.enabled)
                .padding(.horizontal, SettingsMetrics.inset)
                .testNode("connections.error", role: "notice", label: error)
        }
    }

    @ViewBuilder private var off: some View {
        if let remote {
            if plugins.isEnabled(remote) {
                PluginStoppedCard(plugin: remote, plugins: plugins)
                SettingsCaption("Your devices can connect again once \(remote.name) is running.")
                    .padding(.horizontal, SettingsMetrics.inset)
            } else {
                SettingsSurface { PluginOffRow(plugin: remote, plugins: plugins) }
            }
        }
    }

    @ViewBuilder private var access: some View {
        switch model.phase {
        case .loading:
            ProgressView().controlSize(.small).padding(.horizontal, SettingsMetrics.inset)
        case .unavailable(let detail):
            SettingsSurface {
                SettingsLabelRow(anchor: "phone/unavailable", title: "Clubmate can’t read who uses this Mac", caption: detail) {
                    SettingsButton(label: "Retry") { Task { await model.load() } }
                }
            }
        case .ready:
            if let state = model.access, state != .ready {
                AccessCard(state: state, detail: model.status?.access?.detail ?? "", model: model).disabled(model.busy || blocked != nil)
            }
        }
    }

    @ViewBuilder private func lists(_ devices: [RemoteDevice], _ computers: [UsedComputer], _ waits: [JoinWait]) -> some View {
        let words = query.trimmingCharacters(in: .whitespaces)
        let mine = devices.filter { words.isEmpty || "\($0.owner) \($0.title) \($0.model)".localizedCaseInsensitiveContains(words) }
        let used = computers.filter { words.isEmpty || $0.name.localizedCaseInsensitiveContains(words) }
        let asked = waits.filter { words.isEmpty || "\($0.computer) \($0.workspace) \($0.from)".localizedCaseInsensitiveContains(words) }
        if devices.isEmpty, computers.isEmpty, waits.isEmpty {
            if ready { empty }
        } else {
            SettingsTextField(title: "Find", text: $query, prompt: "Find a person, device or computer", icon: "magnifyingglass", width: SettingsMetrics.width(theme) - SettingsMetrics.inset * 2)
                .settingsRowAnchor("connections/find", title: "Find")
                .padding(.horizontal, SettingsMetrics.inset)
            if mine.isEmpty, used.isEmpty, asked.isEmpty {
                SettingsNotice(text: "Nothing matches “\(words)”.")
            }
            if !mine.isEmpty {
                group(.pairedDevices) {
                    ForEach(mine) { device in
                        if device.id != mine.first?.id { line }
                        DeviceRow(device: device, mac: model.macName) { Task { await model.revoke(device) } }
                            .disabled(model.busy || blocked != nil)
                    }
                }
                .opacity(dim)
            }
            if !used.isEmpty || !asked.isEmpty {
                group(.usedComputers) {
                    ForEach(asked) { wait in
                        if wait.id != asked.first?.id { line }
                        WaitRow(wait: wait, again: openAnother) { cancel(wait) }
                    }
                    ForEach(used) { computer in
                        if !asked.isEmpty || computer.id != used.first?.id { line }
                        ComputerRow(computer: computer, open: { connecting.open(for: computer) }, disconnect: { Task { await connecting.source.disconnect(computer) } })
                    }
                }
            }
        }
    }

    private var line: some View {
        theme.border.frame(height: 1).padding(.horizontal, SettingsMetrics.inset)
    }

    private func openAnother(_ wait: JoinWait) {
        connecting.open(Clipboard.board.string(forType: .string)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "")
    }

    private func cancel(_ wait: JoinWait) {
        guard let joining = connecting.source.joining else { return }
        Task {
            if wait.failure == nil {
                guard await Confirmation.ask("Cancel your request to join \(wait.workspace)?", detail: InvitationWords.cancels(wait.from), action: "Cancel request", cancel: "Keep waiting", destructive: true) else { return }
            }
            do { try joining.cancel(wait.id) } catch {
                clientLog.error("cannot cancel a request to join: \(error)")
                AppAlert.inform("Can’t cancel the request", detail: "This Mac could not save the change. Check the free space, then try again.")
            }
        }
    }

    private func group(_ setting: NativeSetting, @ViewBuilder rows: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: theme.spacing.m) {
            SettingsSectionTitle(setting.title)
                .frame(maxWidth: .infinity, alignment: .leading)
                .settingsRowAnchor(setting.anchor, title: setting.title)
            SettingsSurface { rows() }
        }
    }

    private var empty: some View {
        SettingsSurface {
            VStack(alignment: .leading, spacing: theme.spacing.xs) {
                Text("No connections yet")
                    .font(theme.strong)
                    .foregroundStyle(theme.foreground)
                SettingsCaption("Open an invitation from your own computer, or invite your phone, iPad or another computer.")
            }
            .padding(.horizontal, SettingsMetrics.inset)
            .padding(.vertical, theme.spacing.m)
        }
        .testNode("connections.empty", role: "text", label: "No connections yet")
    }
}

/// This Mac did not prove yet that it is the one that the pairings were made for.
private struct AccessCard: View {
    let state: RemoteAccess.State
    let detail: String
    let model: RemoteDevicesModel

    @Environment(\.theme) private var theme

    var body: some View {
        SettingsSurface {
            VStack(alignment: .leading, spacing: theme.spacing.l) {
                Text(title).font(theme.strong).foregroundStyle(theme.foreground)
                Text(words)
                    .font(theme.ui)
                    .foregroundStyle(theme.text2)
                    .fixedSize(horizontal: false, vertical: true)
                if !detail.isEmpty, state == .retry || state == .denied {
                    SettingsCaption(detail).textSelection(.enabled)
                }
                // Large text: the buttons go below each other.
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: theme.spacing.l) { actions }
                    VStack(alignment: .leading, spacing: theme.spacing.m) { actions }
                }
            }
            .padding(.horizontal, SettingsMetrics.inset)
            .padding(.vertical, theme.spacing.m)
        }
        .settingsRowAnchor("connections/access", title: title)
    }

    @ViewBuilder private var actions: some View {
        switch state {
        case .phone:
            SettingsButton(label: "Confirm with a phone", kind: .primary) { show() }
            reset
        case .waiting:
            SettingsButton(label: "Show code", kind: .primary) { show() }
            reset
        case .denied, .nokey:
            reset
            again
        case .retry, .ready:
            again
        }
    }

    private var reset: some View {
        SettingsButton(label: "Set up as a new computer", safe: false) { Task { await model.reset() } }
    }

    private var again: some View {
        SettingsButton(label: "Check again") { Task { await model.verify() } }
    }

    private func show() {
        Task { await model.show(.confirm) }
    }

    private var title: String {
        switch state {
        case .phone: "Confirm this Mac"
        case .waiting: "Waiting for your phone"
        case .denied: "This isn’t the Mac that your devices know"
        case .nokey: "Connect your devices again"
        case .retry, .ready: "Clubmate couldn’t verify this Mac"
        }
    }

    private var words: String {
        let until = "no device can connect to this Mac, its name and colour can’t change, and problem reports can’t be sent."
        return switch state {
        case .phone: "Clubmate needs a phone that was paired with this Mac before. Until you confirm this Mac or set it up as new, \(until)"
        case .waiting: "Scan the code with a phone that was paired with this Mac before. Until then \(until)"
        case .denied: "Its data may be a copy from another computer. Until you set it up as new, \(until)"
        case .nokey: "This Mac has no key that proves it is the one your devices were paired with: an older Clubmate kept none, the key was removed, or the data is a copy from another computer. Set it up as new, then invite each device again. Until then \(until)"
        case .retry, .ready: "Until the check succeeds, \(until)"
        }
    }
}

private struct ConnectionLine<Below: View>: View {
    let anchor: String
    let name: String
    var suffix: String?
    let caption: String
    let presence: String
    var tone: Color?
    let action: String
    let run: () -> Void
    @ViewBuilder let below: Below

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(alignment: .leading, spacing: theme.spacing.s) {
            TrailingOrBelow(spacing: SettingsMetrics.inset, head: {
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: theme.spacing.m) {
                        Text(name).font(theme.strong).foregroundStyle(theme.foreground)
                            .fixedSize(horizontal: suffix != nil, vertical: false)
                        if let suffix { Text(suffix).font(theme.ui).foregroundStyle(theme.text2) }
                    }
                    .lineLimit(1)
                    .truncationMode(.label)
                    .help([name, suffix].compactMap(\.self).joined(separator: " "))
                    Text(caption)
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .wholeText()
                }
            }, tail: {
                HStack(spacing: SettingsMetrics.inset) {
                    Text(presence)
                        .font(theme.uiSmall)
                        .foregroundStyle(tone ?? theme.muted)
                        .lineLimit(1)
                        .fixedSize()
                    SettingsButton(label: action, kind: .ghost, safe: false, last: true, action: run)
                }
            })
            below
        }
        .padding(.horizontal, SettingsMetrics.inset)
        .padding(.vertical, theme.spacing.m)
        .settingsRowAnchor(anchor, title: "\([name, suffix].compactMap(\.self).joined(separator: " ")) · \(presence)")
    }
}

private struct DeviceRow: View {
    let device: RemoteDevice
    let mac: String
    let revoke: () -> Void

    var body: some View {
        TimelineView(.everyMinute) { context in
            ConnectionLine(anchor: "devices/\(device.id)", name: device.owner, suffix: "on \(device.title)", caption: device.access(to: mac), presence: device.presence(now: context.date), action: "Revoke", run: revoke) { EmptyView() }
        }
    }
}

private struct ComputerRow: View {
    let computer: UsedComputer
    let open: () -> Void
    let disconnect: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        ConnectionLine(anchor: "computers/\(computer.id)", name: computer.name, caption: computer.access, presence: computer.presence, tone: computer.tone == .bad ? theme.dangerInk : nil, action: "Disconnect", run: disconnect) {
            if let trouble = computer.trouble { SettingsCaption(trouble) }
            if computer.needsInvitation { SettingsButton(label: "Open new invitation", action: open) }
        }
    }
}

/// A request to join the workspace of another person.
private struct WaitRow: View {
    let wait: JoinWait
    let again: (JoinWait) -> Void
    let cancel: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        ConnectionLine(anchor: "joins/\(wait.id)", name: wait.computer, caption: "Requests access to \(wait.workspace) · \(wait.access)", presence: wait.failure == nil ? "Pending" : "Not joined", tone: wait.failure == nil ? nil : theme.dangerInk, action: wait.failure == nil ? "Cancel request" : "Remove", run: cancel) {
            if let failure = wait.failure {
                Text(failure.title).font(theme.strong).foregroundStyle(theme.foreground)
                SettingsCaption(failure.detail)
                SettingsButton(label: "Paste another invitation") { again(wait) }
            } else {
                Text(InvitationWords.waiting(wait.from)).font(theme.strong).foregroundStyle(theme.foreground).padding(.top, theme.spacing.s)
                if wait.code.isEmpty {
                    SettingsCaption("This Mac can’t read its key now, so it has no code to show. Unlock the Mac, then open Clubmate again.", tone: theme.warningInk)
                } else {
                    Text(wait.code.replacingOccurrences(of: "-", with: " "))
                        .font(theme.heading.monospaced())
                        .foregroundStyle(theme.foreground)
                        .fixedSize()
                        .accessibilityLabel("Your code: \(wait.code.filter { $0 != "-" }.map(String.init).joined(separator: " "))")
                        .testNode("connections.code.\(wait.computerID)", role: "text", label: wait.code)
                    SettingsCaption(InvitationWords.aloud(wait.from))
                }
                SettingsCaption(wait.trouble.map { "\($0). Your request stands." } ?? "Only \(wait.from) can approve your request.", tone: wait.trouble == nil ? nil : theme.warningInk)
            }
        }
    }
}

private struct ThisMacFold: View {
    let model: RemoteDevicesModel
    let status: RemoteStatus

    @Environment(SettingsNavigator.self) private var navigator
    @Environment(\.theme) private var theme

    private var tailscale: Bool { status.tailnet.map { $0.state == "ok" } ?? (status.state == .listening) }

    private var summary: String {
        guard status.enabled else { return "This Mac · Incoming connections off" }
        return "This Mac · Tailscale \(tailscale ? "on" : "off") · HTTPS \(status.https.isEmpty ? "off" : "on")"
    }

    var body: some View {
        SettingsFold(page: .phone, title: model.macName, summary: summary, name: SettingsPage.thisMac.title, leads: true, openSummary: "This Mac", action: action) {
            SettingsSurface {
                NativeSettingRow(.allowDevices) {
                    SettingsSwitch(title: "Allow connections to this Mac", isOn: status.enabled, safe: false) { on in Task { await model.setEnabled(on) } }
                        .disabled(model.busy)
                }
                if status.enabled {
                    fact("Tailscale", status.tailnet?.detail ?? status.summary, dot: tailnetColour) { EmptyView() }
                    fact("HTTPS address", status.https.isEmpty ? "Not set. It lets your devices connect from outside your Tailscale network." : "For devices outside your Tailscale network") {
                        if !status.https.isEmpty {
                            Text(status.https)
                                .font(theme.ui)
                                .foregroundStyle(theme.text2)
                                .lineLimit(1)
                                .truncationMode(.middle)
                                .help(status.https)
                                .textSelection(.enabled)
                        }
                    }
                    if tailscale, !status.https.isEmpty {
                        SettingsCaption("Invitations include both. Clubmate uses the first one that answers.")
                            .padding(.horizontal, SettingsMetrics.inset)
                            .padding(.vertical, theme.spacing.m)
                    }
                    if !model.devices.isEmpty {
                        SettingsLabelRow(anchor: "connections/key", title: "A phone lost the key of this Mac", caption: "Shows a code that gives a paired phone the key again. It gives no access.") {
                            SettingsButton(label: "Show code") { Task { await model.show(.key) } }.disabled(model.busy)
                        }
                    }
                }
            }
        }
    }

    private func action(_ open: Bool) -> SettingsFoldAction? {
        open ? SettingsFoldAction(label: "Name and colour") { navigator.show(.name) } : SettingsFoldAction(label: "Edit") {
            navigator.toggle(SettingsNavigator.fold(.phone, SettingsPage.thisMac.title))
            if status.enabled { navigator.scroll(to: "connections/HTTPS address") }
        }
    }

    private func fact(_ title: String, _ caption: String, dot: Color? = nil, @ViewBuilder below: () -> some View) -> some View {
        SettingsLabelRow(anchor: "connections/\(title)", title: title, caption: [SettingsText(caption)], dot: dot) {
            EmptyView()
        } control: {
            EmptyView()
        } below: {
            below()
        }
    }

    private var tailnetColour: Color {
        switch status.tailnet?.severity {
        case .ok: theme.successInk
        case .warn: theme.warningInk
        case .error: theme.dangerInk
        case .note, nil: theme.faint
        }
    }
}

private struct PushToPhone: View {
    let rules: PushRules

    @Environment(AppModel.self) private var app
    @Environment(\.appearsActive) private var appearsActive
    @Environment(\.theme) private var theme

    private struct Load: Equatable {
        let workspaces: [String]
        let active: Bool
    }

    var body: some View {
        let workspaces = (app.workspaceStore?.workspaces ?? []).filter { WorkspaceKey($0.id).isLocal }.sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
        if !workspaces.isEmpty {
            SettingsFold(page: .phone, title: NativeSetting.push.title, summary: summary(workspaces), leads: true) {
                SettingsCaption(NativeSetting.push.caption)
                    .padding(.horizontal, SettingsMetrics.inset)
                    .padding(.bottom, theme.spacing.m)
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

    private func summary(_ workspaces: [Workspace]) -> String {
        workspaces.compactMap { workspace in rules.rule(workspace.id).on.map { "\(workspace.name) \($0 ? "on" : "off")" } }.joined(separator: " · ")
    }

    private func row(_ workspace: Workspace, first: Bool) -> some View {
        let rule = rules.rule(workspace.id)
        return SettingsLabelRow(anchor: first ? NativeSetting.push.anchor : "push/\(workspace.id)", title: workspace.name, cut: true) {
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

    /// While the switch is off nothing here is in use, so nothing here can fail.
    private var failure: String? {
        guard tunnel.on else { return nil }
        if let relay, relay.state == "error", !relay.detail.isEmpty { return relay.detail }
        return tunnel.state == "error" && !tunnel.detail.isEmpty ? tunnel.detail : nil
    }

    private var summary: String {
        failure ?? (tunnel.on ? "On, for when Tailscale can’t reach this Mac" : "Off")
    }

    private var line: (text: String, colour: Color)? {
        guard tunnel.on else { return nil }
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
