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
            if !remote.isEnabled { return "Remote is off, \(cannot) Turn Remote on to change them." }
            if remote.state == "failed" || remote.state == "backoff" { return "Remote has crashed, \(cannot) Restart it in Remote." }
            if !remote.healthy { return "Remote is starting, \(cannot)" }
        }
        switch model.phase {
        case .loading: return model.status == nil ? "Asking Remote for this Mac's name…" : nil
        case .unavailable(let detail): return "Remote doesn't answer (\(detail)), \(cannot)"
        case .ready: return model.status?.computer == nil ? "Remote sent no name for this Mac, \(cannot)" : nil
        }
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
            .frame(height: 44)
            .background(SettingsSelection(selected: selected, hovering: hovering, radius: 6))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .focusable(false)
        .onHover { hovering = $0 }
        .help("\(mac.name) · This Mac")
        .accessibilityLabel("\(mac.name), This Mac")
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

struct ThisMacPointerRow: View {
    let mac: ThisMacIdentity
    let open: () -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        SettingsRow(title: "This Mac", detail: "Name and colour moved to the top of the sidebar.") {
            HStack(spacing: theme.spacing.m) {
                MacDot(colour: mac.colour)
                Text(mac.name)
                    .foregroundStyle(theme.foreground)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .help(mac.name)
            }
            Button(action: open) {
                Text("Change in This Mac ›")
            }
            .buttonStyle(SettingsButtonStyle(kind: .ghost))
        }
    }
}

struct ThisMacSettings: View {
    let mac: ThisMacIdentity
    let model: RemoteDevicesModel
    let select: (SettingsPage) -> Void

    @Environment(\.theme) private var theme

    var body: some View {
        VStack(spacing: 0) {
            SettingsPageHeader(title: mac.name, caption: "This Mac") {
                Image(systemName: "desktopcomputer")
                    .foregroundStyle(theme.identity(mac.colour))
            }
            SettingsPageBody {
                SettingsGroup(title: "Name and colour") {
                    if mac.editable {
                        ThisMacEditor(mac: mac, model: model)
                    } else {
                        SettingsRow(title: "Name", detail: mac.blocked ?? "") {
                            Text(mac.name)
                                .foregroundStyle(theme.text2)
                                .lineLimit(1)
                                .truncationMode(.tail)
                        }
                    }
                    if let error = model.error {
                        SettingsCaption(error, tone: theme.dangerInk)
                            .textSelection(.enabled)
                    }
                }
                SettingsGroup(title: "Where it shows") {
                    ThisMacPreview(mac: mac)
                }
                if mac.remoteInstalled {
                    SettingsGroup(title: "Devices") {
                        SettingsRow(title: "Pairing", detail: "Pair and remove iPhones and iPads in Remote.") {
                            Button("Open Remote ›") { select(.plugin(ThisMacIdentity.plugin)) }
                                .buttonStyle(SettingsButtonStyle(kind: .ghost))
                        }
                    }
                }
            }
        }
    }
}

private struct ThisMacEditor: View {
    let mac: ThisMacIdentity
    let model: RemoteDevicesModel

    @State private var name = ""

    var body: some View {
        SettingsRow(title: "Name", detail: nameCaption) {
            SettingsTextField(title: "Name", text: $name, prompt: mac.systemName, width: 240, commit: commitName)
                .accessibilityIdentifier("remote.name")
                .onChange(of: mac.name, initial: true) { name = mac.name }
        }
        SettingsRow(title: "Colour", detail: colourCaption) {
            HStack(spacing: 10) {
                ForEach(Theme.identities, id: \.self) { token in
                    Swatch(token: token, selected: token == mac.colour, takenBy: mac.takenBy(token), busy: model.busy) {
                        Task { await model.setColour(token) }
                    }
                }
            }
        }
        SettingsToggle(title: "Title bar", detail: titleBarCaption, isOn: Binding { mac.titleBarColour } set: { [model] on in
            guard !model.busy else { return }
            Task { await model.setTitleBarColour(on) }
        })
    }

    private var nameCaption: String {
        let system = mac.systemName.isEmpty ? "the macOS computer name" : "“\(mac.systemName)”"
        return "Shown on your iPhone and iPad and in their notifications. Empty uses \(system)."
    }

    private var titleBarCaption: String {
        mac.titleBarColour && !mac.titleDot ? "Show the colour in the workspace pill once a phone has another Mac paired." : "Show the colour in the workspace pill."
    }

    private var colourCaption: String {
        let own = mac.colour.map { "\(Theme.identityName($0))." } ?? "No colour yet."
        let others = Theme.identities.compactMap { token -> String? in
            let names = mac.takenBy(token)
            guard !names.isEmpty else { return nil }
            return "\(Theme.identityName(token).lowercased()) is \(names.formatted(.list(type: .and)))"
        }
        guard !others.isEmpty else { return own }
        let line = others.joined(separator: ", ")
        return own + " " + line.prefix(1).uppercased() + line.dropFirst() + " (marked •)."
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
        SettingsRow(title: "This Mac") {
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
        SettingsRow(title: "iPhone, iPad") {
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
            .frame(height: theme.control + 4)
            .background(RoundedRectangle(cornerRadius: theme.radius.l).fill(theme.surface2))
            .overlay(RoundedRectangle(cornerRadius: theme.radius.l).strokeBorder(theme.border, lineWidth: 1))
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("Notification preview")
        }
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
                .padding(3)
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
