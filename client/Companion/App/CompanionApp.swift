import BackgroundTasks
import Network
import SwiftUI
import UIKit

import ClubmateDocument
import CompanionKit

@main
struct CompanionApp: App {
    static let refreshTask = "com.clubmate.companion.refresh"
    static let refreshEvery: TimeInterval = 15 * 60

    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var model: CompanionModel
    @State private var navigation: AppNavigation
    @State private var host: ClientHost
    @State private var pairing = PairingFlow()
    @State private var notifier: LocalNotifier
    @State private var voice: VoiceSession
    @State private var mode: VoiceMode
    @State private var demo: DemoMode
    @State private var launch: DecisionLaunch
    @Environment(\.scenePhase) private var scenePhase

    init() {
        BundledFonts.register()
        let support = URL.applicationSupportDirectory.appending(path: "Companion", directoryHint: .isDirectory)
        let device = DeviceIdentity.stable(defaults: .standard, name: UIDevice.current.name, model: UIDevice.current.model)
        #if DEBUG
        DebugLaunch.forgetMacs(support.appending(path: "computers.json"))
        FrameMonitor.startIfAsked()
        DebugLaunch.prepareStoreShots()
        #endif
        // The app also needs the tokens in the background, when the phone is locked.
        let vault = KeychainTokenVault(service: "com.clubmate.companion.token", accessible: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly as String)
        let store = ComputerStore(file: support.appending(path: "computers.json"), vault: vault)
        #if DEBUG
        let policy = HostPolicy.tailnetAndLoopback
        #else
        let policy = HostPolicy.tailnet
        #endif
        let queueFile = support.appending(path: "queue.json")
        #if DEBUG
        QueueFixture.seed(queueFile)
        #endif
        let model = CompanionModel(store: store, device: device, policy: policy, cursors: .standard, folds: AppNavigation.restores ? .standard : nil, queueFile: queueFile, reportsDir: support.appending(path: "reports", directoryHint: .isDirectory), listsDir: support.appending(path: "lists", directoryHint: .isDirectory))
        #if DEBUG
        model.exchange = DebugLaunch.exchange(store)
        #endif
        let navigation = AppNavigation()
        navigation.model = model
        #if DEBUG
        let dial = DebugLaunch.dial
        #else
        let dial: ClientHost.Dial? = nil
        #endif
        let host = ClientHost(model: model, folder: support, dial: dial)
        navigation.screens = host
        let notifier = LocalNotifier()
        let io = VoiceAudioIO()
        let voice = VoiceSession(runner: { model.connection($0) }, source: VoiceCapture(io: io), target: { navigation.voiceTarget(model) })
        let sounds = VoiceSounds()
        #if DEBUG
        let mode = UserDefaults.standard.string(forKey: "voiceModePhase") != nil
            ? VoiceMode(runner: { model.connection($0) }, capture: FakeVoiceCapture(), sink: FakeVoiceSink(), device: device.id, gate: { VoiceGate(model: FakeVoiceActivity()) }, sleep: UserDefaults.standard.bool(forKey: "voiceModeFastLoss") ? { @Sendable _ in } : { @Sendable in try await Task.sleep(for: $0) })
            : VoiceMode(runner: { model.connection($0) }, capture: VoiceCapture(io: io), sink: VoicePlayer(io: io), device: device.id, notify: { [weak notifier] in notifier?.voiceModeNotice($0) }, sound: { sounds.play($0) })
        #else
        let mode = VoiceMode(runner: { model.connection($0) }, capture: VoiceCapture(io: io), sink: VoicePlayer(io: io), device: device.id, notify: { [weak notifier] in notifier?.voiceModeNotice($0) }, sound: { sounds.play($0) })
        #endif
        VoiceActivityBridge.toggleMute = { [weak mode] in if let mode { mode.setMuted(!mode.muted) } }
        VoiceActivityBridge.end = { [weak mode] in Task { await mode?.stop() } }
        notifier.keepsConnection = { mode.running }
        host.isTalking = { [weak voice, weak mode] in voice?.isWorking == true || mode?.running == true }
        model.received = { [weak voice, weak mode] computer, signal in
            voice?.handle(signal, from: computer)
            mode?.handle(signal, from: computer)
        }
        _model = State(initialValue: model)
        _host = State(initialValue: host)
        _voice = State(initialValue: voice)
        _mode = State(initialValue: mode)
        _navigation = State(initialValue: navigation)
        _notifier = State(initialValue: notifier)
        #if DEBUG
        _demo = State(initialValue: DemoMode(device: device, fixtures: DebugLaunch.demoFixtures ?? Bundle.main.url(forResource: "Fixtures", withExtension: nil)))
        #else
        _demo = State(initialValue: DemoMode(device: device))
        #endif
        let demo = _demo.wrappedValue
        _launch = State(initialValue: DecisionLaunch(host: host, model: model, navigation: navigation) {
            if demo.session != nil { return "the demo is open" }
            return mode.running || voice.active ? "a voice conversation" : nil
        })
        BGTaskScheduler.shared.register(forTaskWithIdentifier: Self.refreshTask, using: .main) { task in
            MainActor.assumeIsolated {
                Self.scheduleRefresh(model)
                notifier.attach(model: model, navigation: navigation)
                let work = Task { @MainActor in
                    await model.catchUp()
                    if UIApplication.shared.applicationState == .background, !mode.running { model.disconnectAll() }
                    task.setTaskCompleted(success: !Task.isCancelled)
                }
                task.expirationHandler = { work.cancel() }
            }
        }
    }

    @MainActor
    static func scheduleRefresh(_ model: CompanionModel) {
        guard !model.computers.isEmpty else { return }
        let request = BGAppRefreshTaskRequest(identifier: refreshTask)
        request.earliestBeginDate = Date(timeIntervalSinceNow: refreshEvery)
        try? BGTaskScheduler.shared.submit(request)
    }

    var body: some Scene {
        WindowGroup {
            #if DEBUG
            if let gallery = DebugLaunch.gallery {
                SDUIGalleryScreen(focus: gallery)
                    .task { DebugLaunch.markReady() }
            } else if UserDefaults.standard.bool(forKey: "accentProbe") {
                AccentProbeScreen()
            } else if UserDefaults.standard.bool(forKey: "perfBare") {
                PerfBareScreen()
            } else {
                root
            }
            #else
            root
            #endif
        }
        .commands {
            SessionCommands(menu: demo.session?.navigation.menu ?? navigation.menu)
            TabSearchCommands(navigation: demo.session?.navigation ?? navigation)
            AppCommands(model: demo.session?.model ?? model, navigation: demo.session?.navigation ?? navigation)
        }
        .onChange(of: scenePhase) { _, phase in
            switch phase {
            case .active:
                notifier.endBackground()
                launch.entered()
                model.reconnectAll()
            case .background:
                launch.left()
                model.enteredBackground()
                if !mode.running {
                    voice.background(hold: BackgroundHold.begin)
                    demo.session?.voice.background(hold: BackgroundHold.begin)
                }
                notifier.enteredBackground()
                Self.scheduleRefresh(model)
            default:
                break
            }
        }
    }

    private var root: some View {
        ZStack {
            if let session = demo.session {
                demoRoot(session)
            } else {
                RootView()
                    .environment(model)
                    .environment(host)
                    .environment(navigation)
                    .environment(pairing)
                    .environment(voice)
                    .environment(mode)
                    .background { TouchWatch(launch: launch).accessibilityHidden(true) }
            }
        }
        .environment(demo)
        #if DEBUG
        .preferredColorScheme(DebugLaunch.colorScheme)
        #endif
        .onOpenURL { url in
            launch.opened("a link")
            guard let invitation = PairingLink.invitation(in: url) else { return }
            if demo.session != nil { demo.exit() }
            pairing.received(invitation, model: model, navigation: navigation)
        }
        .onChange(of: pairing.paired) { _, _ in notifier.requestAuthorization() }
        .onChange(of: model.computers.isEmpty) { _, none in if !none { notifier.requestAuthorization() } }
        .task {
            delegate.finds = { demo.session?.navigation.finds ?? navigation.finds }
            delegate.registered = { model.registered($0) }
            notifier.attach(model: model, navigation: navigation)
            notifier.leaving = { if demo.session != nil { demo.exit() } }
            model.start()
            #if DEBUG
            await DebugLaunch.apply(model: model, navigation: navigation, pairing: pairing, voice: voice, mode: mode, notifier: notifier)
            #endif
        }
        .task {
            let linked = Observations { mode.computer.flatMap { model.connection($0) }?.link.state == .online }
            for await online in linked {
                mode.link(online: online)
            }
        }
        .task {
            let activity = VoiceActivity()
            let shown = Observations { VoiceActivityKey(running: mode.running, status: mode.status, phase: mode.conversation?.phase.rawValue, muted: mode.muted, partial: mode.partial.isEmpty, hold: mode.conversation?.hold == true, title: mode.conversation?.title ?? "Voice") }
            for await key in shown {
                activity.update(mode, title: key.title)
            }
        }
        .task {
            for await path in NWPathMonitor().dropFirst() where path.status == .satisfied {
                model.networkReturned()
            }
        }
    }

    private var storeShots: Bool {
        #if DEBUG
        DebugLaunch.storeShots
        #else
        false
        #endif
    }

    private func demoRoot(_ session: DemoSession) -> some View {
        VStack(spacing: 0) {
            if !storeShots {
                DemoBanner { demo.exit() }
            }
            RootView()
        }
        .environment(session.model)
        .environment(session.host)
        .environment(session.navigation)
        .environment(session.pairing)
        .environment(session.voice)
        .environment(session.mode)
        .environment(\.demoMode, true)
        .onChange(of: session.navigation.showingAddComputer) { _, shown in
            guard shown else { return }
            session.navigation.showingAddComputer = false
            demo.exit()
            navigation.scanOnPair = true
            navigation.showingAddComputer = true
        }
        .id(ObjectIdentifier(session))
    }
}

@MainActor
final class BackgroundHold {
    private var task = UIBackgroundTaskIdentifier.invalid

    static func begin() -> @MainActor () -> Void {
        let hold = BackgroundHold()
        hold.task = UIApplication.shared.beginBackgroundTask(withName: "voice.end") { MainActor.assumeIsolated { hold.end() } }
        return { hold.end() }
    }

    private func end() {
        guard task != .invalid else { return }
        UIApplication.shared.endBackgroundTask(task)
        task = .invalid
    }
}
