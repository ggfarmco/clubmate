import Foundation
import SwiftUI

import CompanionKit

@MainActor
@Observable
final class DemoMode {
    static let suite = "com.clubmate.companion.demo"
    static let folderName = "Companion-demo"

    private(set) var session: DemoSession?
    private(set) var starting = false
    @ObservationIgnored let folder: URL
    @ObservationIgnored private let device: DeviceIdentity
    @ObservationIgnored private let fixtures: URL?

    init(support: URL = .applicationSupportDirectory, device: DeviceIdentity, fixtures: URL? = Bundle.main.url(forResource: "Fixtures", withExtension: nil)) {
        folder = support.appending(path: Self.folderName, directoryHint: .isDirectory)
        self.device = device
        self.fixtures = fixtures
        wipe()
    }

    var available: Bool {
        fixtures != nil
    }

    func enter() async {
        guard session == nil, !starting, let fixtures else { return }
        starting = true
        defer { starting = false }
        wipe()
        guard let defaults = UserDefaults(suiteName: Self.suite) else { return }
        let session = DemoSession(folder: folder.appending(path: UUID().uuidString, directoryHint: .isDirectory), defaults: defaults, device: device, fixtures: fixtures)
        await session.open()
        self.session = session
    }

    func exit() {
        session?.close()
        session = nil
        wipe()
    }

    private func wipe() {
        try? FileManager.default.removeItem(at: folder)
        UserDefaults.standard.removePersistentDomain(forName: Self.suite)
    }
}

@MainActor
final class DemoSession {
    let folder: URL
    let model: CompanionModel
    let navigation: AppNavigation
    let host: ClientHost
    let pairing = PairingFlow()
    let voice: VoiceSession
    let mode: VoiceMode

    init(folder: URL, defaults: UserDefaults, device: DeviceIdentity, fixtures: URL) {
        let store = ComputerStore(file: folder.appending(path: "computers.json"), vault: MemoryTokenVault())
        let mac = FixtureMac.studio
        let sample = Computer(id: mac.id, name: mac.name, hosts: [mac.host], port: 47622, colour: mac.colour, model: mac.model)
        try? store.save(sample, token: "demo")
        let model = CompanionModel(store: store, transport: NoNetwork(), device: device, policy: .tailnet, cursors: defaults, folds: defaults, queueFile: folder.appending(path: "queue.json"), reportsDir: folder.appending(path: "reports", directoryHint: .isDirectory), listsDir: folder.appending(path: "lists", directoryHint: .isDirectory))
        model.connection(mac.id)?.sample = true
        let navigation = AppNavigation(restore: false, fresh: true, defaults: defaults)
        navigation.model = model
        host = ClientHost(model: model, folder: folder, imports: false) { FixtureLink($0, docs: fixtures) }
        navigation.screens = host
        let io = VoiceAudioIO()
        let voice = VoiceSession(runner: { model.connection($0) }, source: VoiceCapture(io: io), target: { navigation.voiceTarget(model) })
        let mode = VoiceMode(runner: { model.connection($0) }, capture: VoiceCapture(io: io), sink: VoicePlayer(io: io), device: device.id, gate: { nil })
        model.received = { [weak voice] computer, signal in voice?.handle(signal, from: computer) }
        self.folder = folder
        self.model = model
        self.navigation = navigation
        self.voice = voice
        self.mode = mode
    }

    func open() async {
        let mac = FixtureMac.studio
        navigation.workspaces[mac.id] = mac.workspaces[0].id
        model.start()
    }

    func close() {
        voice.cancel()
        model.disconnectAll()
    }
}

extension EnvironmentValues {
    @Entry var demoMode = false
}

struct DemoBanner: View {
    let exit: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "play.rectangle")
                .foregroundStyle(Color.captionInk)
            Text("Demo · sample data, no Mac connected")
                .foregroundStyle(Color.captionInk)
                .lineLimit(1)
                .truncationMode(.tail)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button("Exit Demo", action: exit)
                .fontWeight(.semibold)
                .frame(minHeight: 44)
                .contentShape(.rect)
                .accessibilityIdentifier("demo.exit")
        }
        .font(.footnote)
        .padding(.horizontal, 20)
        .frame(minHeight: 44)
        .background(Color.surface1, ignoresSafeAreaEdges: .top)
        .overlay(alignment: .bottom) { Divider() }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("demo.banner")
    }
}

private struct NoNetwork: HTTPTransport {
    func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) { throw RemoteError.badResponse }
    func stream(_ request: URLRequest) async throws -> (HTTPURLResponse, AsyncThrowingStream<Data, any Error>) { throw RemoteError.badResponse }
}
