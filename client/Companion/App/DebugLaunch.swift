#if DEBUG
import Foundation
import SwiftUI
import UIKit
import UserNotifications

import ClubmateClient
import CompanionKit

@MainActor
enum DebugLaunch {
    static var gallery: String? {
        UserDefaults.standard.string(forKey: "sdui-gallery")
    }

    static var colorScheme: ColorScheme? {
        switch UserDefaults.standard.string(forKey: "appearance") {
        case "dark": .dark
        case "light": .light
        default: nil
        }
    }

    static var storeShots: Bool {
        UserDefaults.standard.bool(forKey: "storeShots")
    }

    static func prepareStoreShots() {
        guard storeShots else { return }
        UICollectionView.appearance().allowsFocus = false
        UICollectionViewCell.appearance().focusEffect = nil
    }

    static var demoFixtures: URL? {
        UserDefaults.standard.string(forKey: "demoFixtures").map { URL(filePath: $0, directoryHint: .isDirectory) }
    }

    static func dumpDelivered() {
        guard let path = UserDefaults.standard.string(forKey: "deliveredDump") else { return }
        Task { @MainActor in
            while true {
                let rows = await UNUserNotificationCenter.current().deliveredNotifications().map { note -> [String: Any] in
                    let content = note.request.content
                    let info = content.userInfo.reduce(into: [String: String]()) { out, entry in
                        if let key = entry.key as? String, let value = entry.value as? String { out[key] = value }
                    }
                    return ["identifier": note.request.identifier, "push": note.request.trigger is UNPushNotificationTrigger, "title": content.title, "subtitle": content.subtitle, "body": content.body, "userInfo": info]
                }
                let dump: [String: Any] = ["written": Date.now.timeIntervalSince1970, "active": UIApplication.shared.applicationState == .active, "notifications": rows]
                if let data = try? JSONSerialization.data(withJSONObject: dump) {
                    try? data.write(to: URL(filePath: path), options: .atomic)
                }
                try? await Task.sleep(for: .milliseconds(300))
            }
        }
    }

    static func forgetMacs(_ file: URL) {
        let defaults = UserDefaults.standard
        guard defaults.string(forKey: "fixtures") != nil, defaults.string(forKey: "pair") != nil || defaults.string(forKey: "scan") != nil || defaults.bool(forKey: "fresh") else { return }
        try? FileManager.default.removeItem(at: file)
        CaptureDraftStore.remove(from: defaults) { _ in true }
    }

    static func probe() -> (any NetworkProbe)? {
        guard let mode = UserDefaults.standard.string(forKey: "checkFixture") else { return nil }
        return FixtureProbe(failing: mode == "fail")
    }

    private static let server: SampleMacs? = UserDefaults.standard.string(forKey: "fixtures").map {
        SampleMacs(directory: URL(filePath: $0))
    }

    /// The answer of a sample Mac to an invitation, kept as the real one. `-pairFail` names the ends of the next tries: `offline,used`.
    static func exchange(_ store: ComputerStore) -> CompanionModel.Exchange? {
        guard server != nil else { return nil }
        var ends = (UserDefaults.standard.string(forKey: "pairFail") ?? "").split(separator: ",").map(String.init)
        return { link, recovering, pending in
            var computer = Computer(id: link.computerID, name: link.computerName, hosts: link.hosts, port: link.port, relay: link.relay)
            computer.key = link.publicKey.map(Tunnel.encodeKey)
            let attempt = try store.beginPairing(computer, recovering: recovering, superseding: pending)
            try await Task.sleep(for: .seconds(UserDefaults.standard.double(forKey: "pairDelay")))
            let end = ends.isEmpty ? nil : ends.removeFirst()
            if end == "silent" { throw AdmissionProblem.pending }
            if let end {
                try store.refused(attempt)
                throw end == "offline" ? LinkFailure.offline : AdmissionProblem(rawValue: end) ?? .denied
            }
            let proof = try JSONValue.object(["machineGeneration": .string("m1"), "deviceGeneration": .string("d1"), "operation": .string(attempt.operation.uuidString)]).decode(LineAdmission.self)
            try store.commit(attempt, proof: proof, hostKey: link.publicKey ?? Data(), token: "cmt_fixture", relayTicket: link.relay == nil ? nil : "rt_" + link.computerID)
            return computer
        }
    }

    static var dial: ClientHost.Dial? {
        let defaults = UserDefaults.standard
        let offline = defaults.object(forKey: "offline") == nil ? nil : Duration.seconds(defaults.double(forKey: "offline"))
        guard let directory = defaults.string(forKey: "fixtures") else { return nil }
        return { computer in
            let commands = server.map { DebugCommands(mac: $0.mac(computer.id)) }
            return FixtureLink(computer, docs: URL(filePath: directory), server: commands, offlineAfter: offline)
        }
    }

    static func apply(model: CompanionModel, navigation: AppNavigation, pairing: PairingFlow, voice: VoiceSession, mode: VoiceMode, notifier: LocalNotifier) async {
        let defaults = UserDefaults.standard
        if defaults.string(forKey: "orientation") == "landscape" {
            for case let scene as UIWindowScene in UIApplication.shared.connectedScenes {
                scene.requestGeometryUpdate(.iOS(interfaceOrientations: .landscapeRight))
            }
        }
        if defaults.string(forKey: "fixtures") != nil, navigation.workspace(FixtureMac.studio.id) == nil {
            navigation.workspaces[FixtureMac.studio.id] = FixtureMac.studio.workspaces[0].id
        }
        if let link = defaults.string(forKey: "pair") {
            pairing.received(FixtureMac.invitation(link), model: model, navigation: navigation)
        }
        for _ in 0..<50 where model.computers.isEmpty || pairing.isWorking {
            try? await Task.sleep(for: .milliseconds(100))
        }
        if defaults.integer(forKey: "macs") > 1, defaults.string(forKey: "fixtures") != nil {
            for mac in [FixtureMac.pro, FixtureMac.air].prefix(defaults.integer(forKey: "macs") - 1) where model.connection(mac.id) == nil {
                if let link = try? PairingLink.parse(mac.link, policy: model.policy) {
                    _ = try? await model.pair(link)
                }
            }
        }
        await navigate(model: model, navigation: navigation)
        if defaults.bool(forKey: "voice"), let computer = model.computers.first {
            for _ in 0..<50 where model.connection(computer.id)?.state != .online {
                try? await Task.sleep(for: .milliseconds(100))
            }
            try? await Task.sleep(for: .seconds(defaults.double(forKey: "voiceDelay")))
            voice.begin(into: defaults.bool(forKey: "voiceDictation") ? navigation.path.last.flatMap { AppNavigation.tag($0.destination) } : nil)
        }
        if defaults.bool(forKey: "voiceModeOpen"), let computer = model.computers.first, let id = defaults.string(forKey: "voiceModeSession") {
            for _ in 0..<50 where model.connection(computer.id)?.state != .online {
                try? await Task.sleep(for: .milliseconds(100))
            }
            try? await Task.sleep(for: .seconds(2))
            if let target = navigation.voiceTarget(model) {
                navigation.voiceCall = true
                await mode.start(computer: target.computer, workspace: target.workspace, session: id)
                if defaults.bool(forKey: "voiceModeMinimised") { navigation.voiceCall = false }
            }
        }
        if defaults.double(forKey: "screenshotAfter") > 0 {
            try? await Task.sleep(for: .seconds(defaults.double(forKey: "screenshotAfter")))
            NotificationCenter.default.post(name: UIApplication.userDidTakeScreenshotNotification, object: UIApplication.shared)
        }
        if let target = defaults.string(forKey: "notify"), let computer = model.computers.first {
            let parts = target.split(separator: "/", maxSplits: 1).map(String.init)
            try? await Task.sleep(for: .seconds(defaults.double(forKey: "notifyDelay")))
            let target = defaults.string(forKey: "notifyPage").map { NotifyOpen(section: defaults.string(forKey: "notifySection") ?? FactoryPluginInfo.id, page: $0) }
            // `notifyPlace` is a route with its params as a query: `factory.card?card=fc_1`.
            let place = defaults.string(forKey: "notifyPlace").flatMap(URLComponents.init).map { url -> [AnyHashable: Any] in
                ["workspace": parts[0], "route": url.path, "params": Dictionary((url.queryItems ?? []).map { ($0.name, $0.value ?? "") }) { $1 }]
            }
            notifier.open(NoticeTap(computer: computer.id, workspace: parts[0], session: parts.count > 1 ? parts[1] : nil, target: target, place: place), active: !defaults.bool(forKey: "notifyCold"))
        }
        if let path = defaults.string(forKey: "doc"), let computer = model.computers.first {
            for _ in 0..<50 where model.connection(computer.id)?.state != .online {
                try? await Task.sleep(for: .milliseconds(100))
            }
            if let connection = model.connection(computer.id), let workspace = defaults.string(forKey: "workspace") ?? navigation.workspace(for: connection)?.id {
                withTransaction(\.disablesAnimations, true) { navigation.push(.doc(path: path, anchor: nil), in: WorkspaceKey(computer: computer.id, workspace: workspace)) }
            }
        }
        await reportReady(model: model)
    }

    private static func reportReady(model: CompanionModel) async {
        let defaults = UserDefaults.standard
        guard defaults.string(forKey: "ready") != nil else { return }
        if defaults.object(forKey: "offline") == nil, let computer = model.computers.first {
            while model.connection(computer.id)?.state != .online || model.connection(computer.id)?.workspaces.isEmpty != false {
                try? await Task.sleep(for: .milliseconds(100))
            }
        }
        try? await Task.sleep(for: .seconds(1.5))
        markReady()
    }

    static func markReady() {
        guard let path = UserDefaults.standard.string(forKey: "ready") else { return }
        try? Data().write(to: URL(filePath: path))
    }

    private static func navigate(model: CompanionModel, navigation: AppNavigation) async {
        let defaults = UserDefaults.standard
        guard let target = defaults.string(forKey: "open"), let computer = model.computers.first else { return }
        if target == "sidebar" || target == "mac" || target == "connection" || target == "report" || target == "pair" {
            try? await Task.sleep(for: .seconds(1))
            if target == "pair" { navigation.showingAddComputer = true }
            if target == "mac" || target == "connection" { navigation.push(.macDetails(computer: computer.id)) }
            if target == "connection" {
                try? await Task.sleep(for: .seconds(1))
                navigation.connectionSheet = ConnectionSheet(computer: computer.id)
            }
            if target == "report" {
                try? await Task.sleep(for: .seconds(1))
                navigation.reportSheet = ReportSheet(computer: computer.id, about: nil)
            }
            return
        }
        if target == "usage" {
            for _ in 0..<50 where model.connection(computer.id)?.usage == nil {
                try? await Task.sleep(for: .milliseconds(100))
            }
            navigation.switchTab(.agents)
            try? await Task.sleep(for: .seconds(1))
            navigation.usageSheet = UsageSheet(computer: computer.id)
            return
        }
        if let workspace = defaults.string(forKey: "workspace") {
            navigation.workspaces[computer.id] = workspace
        }
        for _ in 0..<200 where model.connection(computer.id)?.state != .online || model.connection(computer.id)?.workspaces.isEmpty != false {
            try? await Task.sleep(for: .milliseconds(100))
        }
        navigation.follow(model)
        guard let connection = model.connection(computer.id), navigation.workspace(for: connection) != nil else { return }
        if target == "capture" {
            navigation.switchTab(.agents)
            try? await Task.sleep(for: .seconds(1))
            navigation.capture(model)
            return
        }
        if target.hasPrefix("docs/") {
            withTransaction(\.disablesAnimations, true) {
                navigation.switchTab(.agents)
                navigation.push(.doc(path: String(target.dropFirst(5)), anchor: nil))
            }
            return
        }
        if target.hasPrefix("askdoc/") {
            let parts = target.split(separator: "/").map(String.init)
            guard parts.count >= 3 else { return }
            let doc = Destination.askDoc(session: parts[1], request: parts[2])
            withTransaction(\.disablesAnimations, true) {
                navigation.switchTab(.agents)
                navigation.showIn(.agents, .session(parts[1]))
            }
            try? await Task.sleep(for: .seconds(2))
            navigation.push(doc)
            if parts.count == 4 {
                try? await Task.sleep(for: .seconds(2))
                navigation.askAsideRequest = AskAsideSpot(doc: doc, aside: parts[3])
            }
            return
        }
        guard let route = route(target, navigation: navigation) else { return }
        withTransaction(\.disablesAnimations, true) {
            navigation.switchTab(route.tab)
            if let destination = route.destination {
                navigation.showIn(route.tab, destination)
            }
        }
    }

    private static func route(_ target: String, navigation: AppNavigation) -> (tab: CompanionTab, destination: Destination?)? {
        if target.hasPrefix("tab:") {
            return CompanionTab(rawValue: String(target.dropFirst(4))).map { ($0, nil) }
        }
        if target.hasPrefix("push:") {
            return destination(String(target.dropFirst(5)), computer: navigation.computer).map { destination in
                let tab = destination.tab ?? .agents
                return (tab == .factory && navigation.model.map { navigation.shows(tab, $0) } != true ? .more : tab, destination)
            }
        }
        let parts = target.split(separator: "/", maxSplits: 2).map(String.init)
        switch parts[0] {
        case InboxPluginInfo.id:
            return (.agents, .inbox)
        case DocsPluginInfo.id:
            return (.agents, nil)
        default:
            let tab = CompanionPlugins.plugin(parts[0])?.tab ?? .agents
            guard parts.count > 1 else { return (tab, nil) }
            navigation.sectionItem = parts.count > 2 ? parts[2] : nil
            if tab == .agents, GateEntry.matches(parts[1]) {
                navigation.sectionItem = parts[1]
                return (tab, .section(id: GateEntry.section, item: nil))
            }
            if parts.count > 2, case .screen = Destination.section(id: parts[1], item: parts[2]).moved { return (tab, Destination.section(id: parts[1], item: parts[2]).moved) }
            return (tab, AppNavigation.destination(parts[1], tab: tab))
        }
    }

    private static func destination(_ text: String, computer: String?) -> Destination? {
        let parts = text.split(separator: "/", maxSplits: 1).map(String.init)
        let value = parts.count > 1 ? parts[1] : nil
        switch (parts.first, value) {
        case ("session", let id?): return .session(id)
        case ("run", let id?): return .run(id)
        case ("task", let number?): return Int(number).map(Destination.task)
        case ("doc", let path?): return .doc(path: path, anchor: nil)
        case ("section", let id?): return Destination.section(id: id, item: nil).moved
        case ("inbox", nil): return .inbox
        case ("decide", nil): return .decide
        case ("mac", nil): return computer.map { .macDetails(computer: $0) }
        default: return nil
        }
    }
}

/// The commands of the line, answered by the sample Mac that serves the native pages.
private struct DebugCommands: FixtureCommands {
    private static let own = ["remote.device-report": "report", "remote.device-name": "setIdentityName", "remote.device-colour": "setIdentityColour", "remote.macs": "macs", "remote.device-push-token": "pushToken"]
    let mac: FixtureServer

    func listen(_ feed: AsyncStream<ChannelNotification>.Continuation) async { await mac.listen(feed) }

    func run(_ call: JSONValue, method requested: String? = nil) async throws -> JSONValue {
        let id = call["id"]?.stringValue ?? ""
        let method = requested ?? Self.own[id]
        let body = try JSONEncoder().encode(JSONValue.object(["method": .string(method ?? "command"), "params": method == nil ? call : call["args"] ?? .null]))
        let (_, data) = await mac.handle(body: body)
        guard let answer = try? JSONDecoder().decode(JSONValue.self, from: data) else { throw ChannelError.lost }
        if let error = answer["error"] { throw ChannelError.refused(code: 0, reason: error["code"]?.stringValue ?? "", message: error["message"]?.stringValue ?? "") }
        return answer["result"] ?? .null
    }
}

private final class SampleMacs: Sendable {
    private let computers: [String: FixtureServer]
    private let studio: FixtureServer
    init(directory: URL) {
        studio = FixtureServer(directory: directory, mac: .studio)
        computers = Dictionary(uniqueKeysWithValues: [FixtureMac.pro, FixtureMac.air].map { ($0.id, FixtureServer(directory: directory, mac: $0)) })
    }
    func mac(_ id: String) -> FixtureServer { computers[id] ?? studio }
}

struct AccentProbeScreen: View {
    @State private var sheet = false

    var body: some View {
        if UserDefaults.standard.bool(forKey: "probeTint") {
            screen.tint(Color.warning)
        } else {
            screen
        }
    }

    private var screen: some View {
        page("content")
            .sheet(isPresented: $sheet) { page("sheet").presentationDetents(UserDefaults.standard.bool(forKey: "probeHalfSheet") ? [.medium] : [.large]) }
    }

    private func page(_ place: String) -> some View {
        NavigationStack {
            VStack(spacing: 20) {
                swatch(Color.accent, "probe.\(place).accent")
                swatch(Color.accentColor, "probe.\(place).accentColor")
                swatch(.tint, "probe.\(place).tint")
                swatch(Color.accentWash, "probe.\(place).accentWash")
                swatch(Color.accentWashSteady, "probe.\(place).accentWashSteady")
                Button("Open sheet") { sheet = true }
                List {
                    rowSwatch(.tertiary, "probe.\(place).tertiaryInRow")
                    rowSwatch(Color.rowFaint, "probe.\(place).rowFaint")
                }
            }
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) { swatch(Color.accentColor, "probe.\(place).bar") }
            }
        }
    }

    private func swatch(_ style: some ShapeStyle, _ id: String) -> some View {
        Rectangle().fill(style).frame(width: 36, height: 24).accessibilityElement().accessibilityIdentifier(id)
    }

    private func rowSwatch(_ style: some ShapeStyle, _ id: String) -> some View {
        Button {} label: { Rectangle().fill(style).frame(height: 44) }
            .buttonStyle(.plain)
            .listRowInsets(EdgeInsets())
            .accessibilityIdentifier(id)
    }
}
#endif
