import SwiftUI
import SystemConfiguration

import ClubmateKit

struct ThisMacIdentity: Equatable {
    static let plugin = "remote"

    let name: String
    let systemName: String
    let colour: String?
    let titleBarColour: Bool
    let titleDot: Bool
    let otherMacs: [RemoteOtherMac]
    let blocked: String?
    let remoteInstalled: Bool

    @MainActor
    init(model: RemoteDevicesModel, remote: PluginStatus?, loaded: Bool) {
        let status = model.status
        let computer = status?.computer
        let system = status?.systemName.isEmpty == false ? status?.systemName ?? "" : Self.macOSName
        systemName = system
        name = computer?.name.isEmpty == false ? computer?.name ?? system : system
        colour = computer.flatMap { $0.colour.isEmpty ? nil : Theme.identities.contains($0.colour) ? $0.colour : "graphite" }
        titleBarColour = status?.titleBarColour ?? true
        titleDot = status?.titleDot ?? false
        otherMacs = status?.otherMacs ?? []
        remoteInstalled = !loaded || remote != nil
        blocked = Self.blocked(model: model, remote: remote, loaded: loaded)
    }

    var editable: Bool { blocked == nil }

    private static var macOSName: String {
        (SCDynamicStoreCopyComputerName(nil, nil) as String?) ?? "This Mac"
    }

    @MainActor
    private static func blocked(model: RemoteDevicesModel, remote: PluginStatus?, loaded: Bool) -> String? {
        let cannot = "so the name and colour can't change now."
        if loaded {
            guard let remote else { return "The Remote plugin is not installed, \(cannot)" }
            if !remote.isEnabled { return "Remote is off, \(cannot) Turn it on in Connections." }
            if remote.state == "failed" || remote.state == "backoff" { return "Remote has crashed, \(cannot) Restart it in Connections." }
            if !remote.healthy { return "Remote is starting, \(cannot)" }
        }
        switch model.phase {
        case .loading: return model.status == nil ? "Asking Remote for this Mac's name…" : nil
        case .unavailable(let detail): return "Remote doesn't answer (\(detail)), \(cannot)"
        case .ready:
            if model.access != .ready { return "This Mac is not confirmed, \(cannot) Confirm it or set it up as new in Connections." }
            return model.status?.computer == nil ? "Remote sent no name for this Mac, \(cannot)" : nil
        }
    }

    var nameCaption: String {
        let system = systemName.isEmpty ? "the macOS computer name" : "“\(systemName)”"
        return "Shown on your iPhone and iPad and in their notifications." + (name == systemName ? "" : " Empty uses \(system).")
    }

    var titleBarCaption: String {
        titleBarColour && !titleDot ? "Show the colour in the workspace pill once a phone has another Mac paired." : "Show the colour in the workspace pill."
    }

    var colourCaption: String {
        let others = Theme.identities.compactMap { token -> String? in
            let names = takenBy(token)
            guard !names.isEmpty else { return nil }
            return "\(Theme.identityName(token).lowercased()) is \(names.formatted(.list(type: .and)))"
        }
        guard !others.isEmpty else { return colour == nil ? "No colour yet." : "" }
        let line = others.joined(separator: ", ")
        return line.prefix(1).uppercased() + line.dropFirst() + " (marked •)."
    }

    func takenBy(_ token: String) -> [String] {
        otherMacs.filter { (Theme.identities.contains($0.colour) ? $0.colour : "graphite") == token }.map(\.name)
    }
}

struct ThisMacAvatar: View {
    let colour: String?
    var side: CGFloat = 28
    var icon: CGFloat = 16

    @Environment(\.theme) private var theme

    var body: some View {
        Image(systemName: "desktopcomputer")
            .font(.system(size: icon))
            .foregroundStyle(theme.identity(colour))
            .frame(width: side, height: side)
            .background(RoundedRectangle(cornerRadius: 7).fill(theme.identity(colour).opacity(0.18)))
            .accessibilityHidden(true)
    }
}

struct ThisMacSidebarRow: View {
    let mac: ThisMacIdentity
    let selected: Bool
    var idle = false
    let action: () -> Void

    @State private var hovering = false
    @Environment(\.theme) private var theme

    var body: some View {
        Button(action: action) {
            HStack(spacing: 10) {
                ThisMacAvatar(colour: mac.colour)
                VStack(alignment: .leading, spacing: 0) {
                    Text(mac.name)
                        .font(theme.ui)
                        .foregroundStyle(theme.foreground)
                        .lineLimit(1)
                        .truncationMode(.tail)
                    Text("This Mac")
                        .font(theme.uiSmall)
                        .foregroundStyle(theme.muted)
                        .lineLimit(1)
                }
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 8)
            .frame(height: theme.uiSize * 3.4 + 3)
            .background(SettingsSelection(selected: selected, hovering: hovering, idle: idle, radius: theme.radius.m))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help("\(mac.name) · This Mac")
        .accessibilityLabel("\(mac.name), This Mac")
        .accessibilityAddTraits(selected ? .isSelected : [])
        .testNode("settings.sidebar.thisMac", role: "row", label: selected ? "This Mac · selected" : "This Mac")
    }
}

struct ThisMacSettings: View {
    let mac: ThisMacIdentity
    let model: RemoteDevicesModel

    @State private var name = ""
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme

    var body: some View {
        SettingsPageView(title: SettingsPage.thisMac.title) {
            ThisMacPreview(mac: mac)
            SettingsSurface {
                NativeSettingRow(.name) {
                    if mac.editable {
                        SettingsTextField(title: "Name", text: $name, prompt: mac.systemName, width: 200, submit: commitName, left: commitName)
                            .accessibilityIdentifier("remote.name")
                            .onChange(of: mac.name, initial: true) { name = mac.name }
                    } else {
                        Text(mac.name)
                            .foregroundStyle(theme.text2)
                            .lineLimit(1)
                            .truncationMode(.tail)
                    }
                }
                NativeSettingRow(.colour) {
                    HStack(spacing: theme.spacing.xs) {
                        ForEach(Theme.identities, id: \.self) { token in
                            Swatch(token: token, selected: token == mac.colour, takenBy: mac.takenBy(token), busy: model.busy) {
                                Task { await model.setColour(token) }
                            }
                        }
                    }
                    .padding(.trailing, -Swatch.ring)
                }
                NativeSettingRow(.titleBar) {
                    SettingsSwitch(title: "Title bar", isOn: mac.titleBarColour) { on in Task { await model.setTitleBarColour(on) } }
                        .disabled(model.busy)
                }
                if let error = model.error {
                    SettingsCaption(error, tone: theme.dangerInk)
                        .textSelection(.enabled)
                        .padding(.horizontal, SettingsMetrics.inset)
                }
            }
            SettingsRows {
                NativeSettingRow(.notifications) {
                    SettingsButton(label: "Open System Settings…") { app.notifications.openSystemSettings() }
                }
            }
        }
    }

    private func commitName() {
        guard !model.busy else {
            name = mac.name
            return
        }
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed != mac.name, !(trimmed.isEmpty && mac.name == mac.systemName) else {
            name = mac.name
            return
        }
        let before = mac.name
        Task {
            if await !model.setName(trimmed) { name = before }
        }
    }
}

private struct ThisMacPreview: View {
    let mac: ThisMacIdentity

    @Environment(\.theme) private var theme
    @Environment(\.colorScheme) private var colorScheme

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: SettingsMetrics.inset) {
                pill
                notification.frame(minWidth: theme.uiSize * 22, idealWidth: theme.uiSize * 22)
            }
            VStack(alignment: .leading, spacing: theme.spacing.l) {
                pill
                notification
            }
        }
        .padding(.horizontal, SettingsMetrics.inset)
        .padding(.bottom, theme.spacing.m)
    }

    private var pill: some View {
        TitlePill {
            if mac.titleBarColour { MacDot(colour: mac.colour, dark: colorScheme == .dark) }
            Text("clubmate")
                .lineLimit(1)
            Text("/").foregroundStyle(theme.faint)
            Image(systemName: "arrow.triangle.branch").font(theme.uiSmall).foregroundStyle(theme.muted)
            Text("main").foregroundStyle(theme.foreground)
        }
        .fixedSize()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Workspace pill preview")
    }

    private var notification: some View {
        HStack(spacing: theme.spacing.m) {
            MacDot(colour: mac.colour, dark: colorScheme == .dark)
            Text(mac.name)
                .font(theme.strong)
                .foregroundStyle(theme.foreground)
                .lineLimit(1)
                .layoutPriority(1)
            Text("· clubmate · Run go test ./...?")
                .foregroundStyle(theme.text2)
                .lineLimit(1)
                .truncationMode(.tail)
        }
        .font(theme.ui)
        .padding(.horizontal, theme.spacing.xl)
        .frame(height: theme.control + theme.spacing.m)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: theme.radius.l).fill(theme.surface2))
        .overlay(RoundedRectangle(cornerRadius: theme.radius.l).strokeBorder(theme.border, lineWidth: 1))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Notification preview")
    }
}

private struct Swatch: View {
    let token: String
    let selected: Bool
    let takenBy: [String]
    let busy: Bool
    let choose: () -> Void

    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.theme) private var theme

    static let ring: CGFloat = 3
    private static let side: CGFloat = 20

    var body: some View {
        Button(action: choose) {
            Circle()
                .fill(colour)
                .frame(width: Self.side, height: Self.side)
                .overlay {
                    if selected {
                        Image(systemName: "checkmark")
                            .font(.system(size: Self.side / 2, weight: .bold))
                            .foregroundStyle(.white)
                    }
                }
                .padding(Self.ring)
                .overlay {
                    if selected { Circle().strokeBorder(colour, lineWidth: 2) }
                }
                .overlay(alignment: .bottomTrailing) {
                    if !takenBy.isEmpty {
                        Circle()
                            .fill(theme.muted)
                            .frame(width: 8, height: 8)
                            .overlay(Circle().stroke(theme.background, lineWidth: 1.5))
                    }
                }
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .settingsControl(token, radius: Self.side, run: choose)
        .disabled(busy)
        .help(help)
        .accessibilityLabel(help)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private var colour: Color {
        Theme.identity(token, dark: colorScheme == .dark)
    }

    private var help: String {
        let name = Theme.identityName(token)
        return takenBy.isEmpty ? name : "\(name) — \(takenBy.formatted(.list(type: .and)))"
    }
}
