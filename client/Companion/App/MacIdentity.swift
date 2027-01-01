import SwiftUI

import ClubmateShared
import CompanionKit

extension MacColour {
    var color: Color { Color(light: light, dark: dark) }
}

extension MacTag {
    var color: Color { macColour.color }

    var dot: Text {
        Text(Image(systemName: "circle.fill")).font(.system(size: 8)).foregroundStyle(color)
    }

    func lead(_ rest: String) -> Text {
        rest.isEmpty ? Text("\(dot) \(name)") : Text("\(dot) \(name) · \(rest)")
    }
}

extension Optional where Wrapped == MacTag {
    func lead(_ rest: String) -> Text {
        map { $0.lead(rest) } ?? Text(rest)
    }
}

struct MacLine: View {
    let text: Text

    var body: some View {
        text
            .font(.subheadline)
            .foregroundStyle(Color.captionInk)
            .lineLimit(1)
            .textCase(nil)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityIdentifier("mac.line")
    }
}

struct MacLineSection: View {
    let text: Text

    var body: some View {
        Section {
        } header: {
            MacLine(text: text)
                .padding(.bottom, 8)
                .listRowInsets(EdgeInsets())
        }
        .listSectionSpacing(0)
    }
}

struct MacDetailsView: View {
    let computerID: String
    @Environment(CompanionModel.self) private var model
    @Environment(AppNavigation.self) private var navigation
    @State private var choosing: MacColour?
    @State private var failure: String?
    @State private var forgetting = false
    @State private var unsent = 0
    @Environment(ClientHost.self) private var host
    @State private var thisMacFailure: String?
    @State private var renaming = false
    @State private var verifying: CompanionModel.Proof?
    @State private var draft = ""

    var body: some View {
        if let connection = model.connection(computerID) {
            details(connection)
        } else {
            ContentUnavailableView("Computer Removed", systemImage: "desktopcomputer")
        }
    }

    private func details(_ connection: ComputerConnection) -> some View {
        let tag = connection.computer.tag
        let word = connection.computer.word
        let current = choosing ?? tag.macColour
        let others = model.computers.filter { $0.id != computerID }.map { model.connection($0.id)?.computer.tag ?? $0.tag }
        let reason = changeBlocked(connection)
        return List {
            MacLineSection(text: model.namesMacs ? Text("\(tag.dot) \(summary(connection))") : Text(summary(connection)))
            if connection.state != .unauthorized, let awake = connection.awake {
                AwakeSection(connection: connection, awake: awake)
            }
            Section {
                ForEach(MacColour.allCases) { colour in
                    Button {
                        choose(colour)
                    } label: {
                        HStack(spacing: 14) {
                            Circle()
                                .fill(colour.color)
                                .frame(width: 24, height: 24)
                            Text(colour.label)
                                .foregroundStyle(Color.primary)
                            Spacer(minLength: 8)
                            if colour == current {
                                Image(systemName: "checkmark")
                                    .font(.body.weight(.semibold))
                                    .foregroundStyle(.tint)
                            } else {
                                Text(others.filter { $0.macColour == colour }.map(\.name).joined(separator: ", "))
                                    .foregroundStyle(Color.captionInk)
                                    .lineLimit(1)
                                    .truncationMode(.tail)
                            }
                        }
                        .opacity(reason == nil ? 1 : 0.5)
                        .contentShape(.rect)
                    }
                    .listRowDensity(12)
                    .accessibilityAddTraits(colour == current ? .isSelected : [])
                    .accessibilityIdentifier("mac.colour." + colour.rawValue)
                }
            } header: {
                Text("Colour")
            } footer: {
                Text(failure ?? reason ?? "Shown next to this \(word)'s name on your iPhone and iPad, and in Clubmate's title bar. Changing it here changes it on the \(word).")
            }
            .disabled(reason != nil || choosing != nil)
            if pathChoices.isEmpty {
                Section {
                    nameRow(connection, name: tag.name)
                    connectionRows(connection)
                } header: {
                    Text("This \(word)")
                } footer: {
                    pathFooter(connection)
                }
            } else {
                Section {
                    nameRow(connection, name: tag.name)
                    PathPicker(connection: connection, choices: pathChoices) { choose(path: $0) }
                } header: {
                    Text("This \(word)")
                } footer: {
                    pathFooter(connection)
                }
                Section {
                    connectionRows(connection)
                }
            }
            Section {
                Button("Forget this \(word)", role: .destructive) {
                    Task {
                        unsent = await host.unsent(of: computerID)
                        forgetting = true
                    }
                }
            }
        }
        .formList()
        .environment(\.defaultMinListRowHeight, 44)
        .navigationTitle(tag.name)
        .confirmationDialog("Forget \(tag.name)?", isPresented: $forgetting, titleVisibility: .visible) {
            Button("Forget", role: .destructive) {
                if navigation.isTop(.macDetails(computer: computerID)) { navigation.pop() }
                Task {
                    if (try? await model.remove(computerID)) != nil, model.connection(computerID) == nil {
                        navigation.forget(computerID)
                    }
                    navigation.follow(model)
                }
            }
        } message: {
            Text(["This \(ClientHost.device.name) forgets the \(word) and its access token.", OutboxWords.forgetting(unsent), "Revoke the device in Clubmate on the \(word) to cut access there too."].compactMap(\.self).joined(separator: " "))
        }
        .sheet(item: $verifying) { VerifyComputerView(computer: connection.computer, proof: $0) }
        .alert("Rename \(connection.computer.titleWord)", isPresented: $renaming) {
            TextField("Name", text: $draft)
                .accessibilityIdentifier("mac.name.field")
            Button("Cancel", role: .cancel) {}
            Button("Save") { rename(draft) }
        } message: {
            Text("Shown on this iPhone and iPad and in their notifications. Leave it empty to use the \(word)'s own name.")
        }
    }

    @ViewBuilder
    private func nameRow(_ connection: ComputerConnection, name: String) -> some View {
        if connection.renames, connection.link.state == .online {
            Button {
                draft = name
                renaming = true
            } label: {
                LabeledContent("Name") {
                    HStack(spacing: 6) {
                        Text(name)
                            .lineLimit(1)
                            .truncationMode(.tail)
                        Image(systemName: "pencil")
                            .font(.footnote)
                            .accessibilityHidden(true)
                    }
                    .foregroundStyle(Color.captionInk)
                }
                .foregroundStyle(Color.primary)
                .contentShape(.rect)
            }
            .accessibilityIdentifier("mac.name")
            .accessibilityHint("Rename this \(connection.computer.word)")
        } else {
            LabeledContent("Name", value: name)
        }
    }

    private func rename(_ name: String) {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed != model.connection(computerID)?.computer.name else { return }
        thisMacFailure = nil
        Task {
            do {
                try await model.setName(trimmed, computer: computerID)
            } catch {
                thisMacFailure = "Couldn't rename it: " + ((error as? RemoteError)?.message ?? error.localizedDescription)
            }
        }
    }

    @ViewBuilder
    private func connectionRows(_ connection: ComputerConnection) -> some View {
        Button {
            navigation.connectionSheet = ConnectionSheet(computer: computerID)
        } label: {
            HStack(spacing: 8) {
                Text("Connection")
                    .foregroundStyle(Color.primary)
                Spacer(minLength: 8)
                Text(connectionValue(connection))
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
                    .accessibilityIdentifier("mac.connection.value")
                Image(systemName: "chevron.right")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.faint)
            }
            .contentShape(.rect)
        }
        .accessibilityIdentifier("mac.connection")
        if let proof = model.proof(of: computerID) {
            Button {
                verifying = proof
            } label: {
                Text(ConnectionWords.verify)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .contentShape(.rect)
            }
            .accessibilityIdentifier("mac.verify")
        }
        Button {
            navigation.reportSheet = ReportSheet(computer: computerID, about: nil)
        } label: {
            Text("Report a Problem")
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(.rect)
        }
        .accessibilityIdentifier("mac.report")
        Button {
            navigation.showingAddComputer = true
        } label: {
            Text("Pair a Computer")
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(.rect)
        }
        .accessibilityIdentifier("mac.pair")
    }

    @ViewBuilder
    private func pathFooter(_ connection: ComputerConnection) -> some View {
        if let note = thisMacFailure ?? (pathChoices.isEmpty ? nil : "Auto starts with the path that answered last and tries the other one when it can't connect.") {
            Text(note)
                .accessibilityIdentifier("mac.path.footer")
        }
    }

    private var pathChoices: [PathChoice] { host.computers[computerID]?.link.pathChoices ?? [] }

    private func summary(_ connection: ComputerConnection) -> String {
        let count = connection.workspaces.count
        let status = connection.link
        guard status.state == .online, count > 0 else { return status.presence }
        return status.presence + " · " + (count == 1 ? "1 workspace" : "\(count) workspaces")
    }

    private func connectionValue(_ connection: ComputerConnection) -> String {
        let status = connection.link
        guard status.state == .online, let path = host.computers[computerID]?.link.path else { return status.shortPresence }
        return status.shortPresence + " · " + path.label
    }

    private func choose(path: PathChoice) {
        do {
            try model.setPath(path, computer: computerID)
            thisMacFailure = nil
        } catch {
            thisMacFailure = "Couldn't save the path: " + error.localizedDescription
        }
    }

    private func changeBlocked(_ connection: ComputerConnection) -> String? {
        guard connection.link.state == .online else { return "Connect to change." }
        guard connection.computer.colour != nil else { return "Update Clubmate on this \(connection.computer.word) to change its colour." }
        return nil
    }

    private func choose(_ colour: MacColour) {
        guard colour != model.connection(computerID)?.computer.tag.macColour else { return }
        choosing = colour
        failure = nil
        Task {
            do {
                try await model.setColour(colour, computer: computerID)
            } catch {
                failure = "Couldn't change the colour: " + ((error as? RemoteError)?.message ?? error.localizedDescription)
            }
            choosing = nil
        }
    }
}

private struct PathPicker: View {
    let connection: ComputerConnection
    let choices: [PathChoice]
    let choose: (PathChoice) -> Void

    var body: some View {
        let current = connection.computer.path
        Menu {
            Picker("Connect through", selection: Binding(get: { current }, set: choose)) {
                ForEach(choices, id: \.self) { choice in
                    Text(choice.label)
                        .tag(choice)
                        .accessibilityIdentifier("mac.path." + choice.rawValue)
                }
            }
        } label: {
            HStack(spacing: 8) {
                Text("Connect through")
                    .foregroundStyle(Color.primary)
                Spacer(minLength: 8)
                Text(current.label)
                    .foregroundStyle(Color.captionInk)
                    .lineLimit(1)
                    .accessibilityIdentifier("mac.path.value")
                Image(systemName: "chevron.up.chevron.down")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Color.captionInk)
            }
            .contentShape(.rect)
        }
        .accessibilityIdentifier("mac.path")
    }
}

private struct AwakeSection: View {
    let connection: ComputerConnection
    let awake: AwakeState
    @Environment(AppNavigation.self) private var navigation
    @State private var sending = false
    @State private var failure: String?

    private var offline: Bool {
        connection.link.state != .online
    }

    var body: some View {
        Section {
            if offline {
                asleep
            } else {
                status
                ForEach(awake.agentHolds) { hold in
                    AwakeHoldRow(hold: hold) { open(hold) }
                }
            }
            picker
                .disabled(connection.link.state != .online || sending)
                .opacity(offline ? 0.45 : 1)
        } header: {
            Text(awake.labels?.section ?? "Keep Awake")
        } footer: {
            if let note = failure ?? (offline ? "The phone can't wake a sleeping \(connection.computer.word). Keep Awake can be changed again when it's back online." : awake.footnote) {
                Text(note)
                    .accessibilityIdentifier("mac.awake.footer")
            }
        }
    }

    private var status: some View {
        HStack(spacing: 12) {
            RowIcon(image: GourdGlyph.image(awake: awake.on, size: 16), tint: awake.on ? .accentColor : nil, fill: awake.on ? Color.accentWash : nil)
            Text(awake.headline)
                .fontWeight(awake.on ? .semibold : .regular)
                .foregroundStyle(awake.on ? Color.primary : Color.captionInk)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityIdentifier("mac.awake.state")
        }
        .listRowDensity()
        .listRowSeparator(awake.agentHolds.isEmpty ? .automatic : .hidden, edges: .bottom)
    }

    private var asleep: some View {
        HStack(spacing: 12) {
            RowIcon(systemImage: "wifi.slash")
            VStack(alignment: .leading, spacing: 2) {
                Text("Asleep or offline")
                    .accessibilityIdentifier("mac.awake.state")
                Text(lastSeen)
                    .font(.footnote)
                    .foregroundStyle(Color.captionInk)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .listRowDensity()
        .accessibilityElement(children: .combine)
    }

    private var lastSeen: String {
        var parts: [String] = []
        if let seen = connection.lastSeen { parts.append("Last seen " + LinkStatus.clock(seen)) }
        if awake.on {
            parts.append(awake.ends.isEmpty ? "it was awake" : "it was awake " + awake.ends)
        }
        return parts.isEmpty ? "No news from the \(connection.computer.word) yet" : parts.joined(separator: " · ")
    }

    @ViewBuilder
    private var picker: some View {
        if let labels = awake.labels {
            Menu {
                Section(labels.hours.title) {
                    ControlGroup {
                        ForEach(labels.hours.options) { option in
                            Toggle(isOn: Binding(get: { awake.mode == "hours" && awake.hours == option.hours }, set: { _ in set("hours", hours: option.hours) })) {
                                Text(option.short ?? option.title)
                                    .accessibilityLabel(option.title)
                            }
                        }
                    }
                    .controlGroupStyle(.palette)
                }
                Toggle(isOn: Binding(get: { awake.mode == "agents" }, set: { _ in set("agents") })) {
                    Text(labels.agents.title)
                    if let subtitle = labels.agents.subtitle { Text(subtitle) }
                }
                .accessibilityIdentifier("mac.awake.agents")
                Toggle(labels.on.title, isOn: Binding(get: { awake.mode == "on" }, set: { _ in set("on") }))
                    .accessibilityIdentifier("mac.awake.on")
                if awake.chosen {
                    Divider()
                    Button(labels.off.title) { set("off") }
                        .accessibilityIdentifier("mac.awake.off")
                }
            } label: {
                HStack(spacing: 8) {
                    Text(labels.picker ?? labels.section)
                        .foregroundStyle(Color.primary)
                    Spacer(minLength: 8)
                    if sending {
                        ProgressView()
                    } else {
                        Text(awake.value)
                            .foregroundStyle(Color.captionInk)
                            .lineLimit(1)
                            .accessibilityIdentifier("mac.awake.value")
                        Image(systemName: "chevron.up.chevron.down")
                            .font(.footnote.weight(.semibold))
                            .foregroundStyle(Color.captionInk)
                    }
                }
                .padding(.leading, 40)
                .contentShape(.rect)
            }
            .accessibilityIdentifier("mac.awake.keep")
        }
    }

    private func open(_ hold: AwakeHold) {
        guard let session = hold.session else { return }
        let computer = connection.computer.id
        guard let workspace = hold.workspace ?? navigation.workspace(for: connection)?.id else { return }
        navigation.push(.session(session), from: navigation.origin(), in: WorkspaceKey(computer: computer, workspace: workspace))
    }

    private func set(_ mode: String, hours: Int? = nil) {
        sending = true
        failure = nil
        Task {
            do {
                try await connection.setAwake(mode: mode, hours: hours)
            } catch {
                failure = connection.failure(error, action: mode == "off" ? "turn it off" : "keep it awake")
            }
            sending = false
        }
    }
}

private struct AwakeHoldRow: View {
    let hold: AwakeHold
    let open: () -> Void

    var body: some View {
        if hold.session == nil {
            label
        } else {
            Button(action: open) { label }
                .buttonStyle(.plain)
                .accessibilityHint("Opens its session")
        }
    }

    private var label: some View {
        HStack(spacing: 10) {
            Image(systemName: "sparkle")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(Color.captionInk)
                .frame(width: 24, height: 24)
                .background(Color.chipFill, in: .circle)
            VStack(alignment: .leading, spacing: 1) {
                Text(hold.title)
                    .font(.subheadline)
                    .foregroundStyle(Color.primary)
                    .lineLimit(1)
                if !hold.trailing.isEmpty {
                    Text(hold.trailing)
                        .font(.footnote)
                        .foregroundStyle(Color.captionInk)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if hold.session != nil { RowChevron(always: true) }
        }
        .padding(.leading, 24)
        .listRowDensity(8)
        .contentShape(.rect)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("mac.awake.hold." + hold.id)
    }
}
