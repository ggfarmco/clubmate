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
    @State private var pairing = PairingFlow()
    @State private var notifier: LocalNotifier
    @State private var voice: VoiceSession
    @State private var demo: DemoMode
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
        let store = ComputerStore(file: support.appending(path: "computers.json"), vault: KeychainTokenVault())
        #if DEBUG
        let policy = HostPolicy.tailnetAndLoopback
        let transport: any HTTPTransport = DebugLaunch.transport() ?? URLSessionTransport()
        #else
        let policy = HostPolicy.tailnet
        let transport = URLSessionTransport()
        #endif
        let model = CompanionModel(store: store, transport: transport, device: device, policy: policy, cursors: .standard, queueFile: support.appending(path: "queue.json"), reportsDir: support.appending(path: "reports", directoryHint: .isDirectory), listsDir: support.appending(path: "lists", directoryHint: .isDirectory))
        let navigation = AppNavigation()
        navigation.model = model
        let notifier = LocalNotifier()
        let voice = VoiceSession(runner: { model.connection($0) }, source: VoiceCapture(), target: { navigation.voiceTarget(model) })
        model.received = { [weak voice] computer, signal in voice?.handle(signal, from: computer) }
        _model = State(initialValue: model)
        _voice = State(initialValue: voice)
        _navigation = State(initialValue: navigation)
        _notifier = State(initialValue: notifier)
        #if DEBUG
        _demo = State(initialValue: DemoMode(device: device, fixtures: DebugLaunch.demoFixtures ?? Bundle.main.url(forResource: "Fixtures", withExtension: nil)))
        #else
        _demo = State(initialValue: DemoMode(device: device))
        #endif
        BGTaskScheduler.shared.register(forTaskWithIdentifier: Self.refreshTask, using: .main) { task in
            MainActor.assumeIsolated {
                Self.scheduleRefresh(model)
                notifier.attach(model: model, navigation: navigation)
                let work = Task { @MainActor in
                    await model.catchUp()
                    if UIApplication.shared.applicationState == .background { model.disconnectAll() }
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
                model.reconnectAll()
            case .background:
                model.enteredBackground()
                voice.background(hold: BackgroundHold.begin)
                demo.session?.voice.background(hold: BackgroundHold.begin)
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
                    .environment(navigation)
                    .environment(pairing)
                    .environment(voice)
            }
        }
        .environment(demo)
        #if DEBUG
        .preferredColorScheme(DebugLaunch.colorScheme)
        #endif
        .onOpenURL { url in
            guard PairingLink.isPairingURL(url) else { return }
            if demo.session != nil { demo.exit() }
            pairing.received(url.absoluteString, from: .link, model: model, navigation: navigation)
        }
        .onChange(of: pairing.paired) { _, _ in notifier.requestAuthorization() }
        .task {
            delegate.registered = { model.registered($0) }
            notifier.attach(model: model, navigation: navigation)
            notifier.leaving = { if demo.session != nil { demo.exit() } }
            model.start()
            #if DEBUG
            await DebugLaunch.apply(model: model, navigation: navigation, pairing: pairing, voice: voice, notifier: notifier)
            #endif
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
        .environment(session.navigation)
        .environment(session.pairing)
        .environment(session.voice)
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
