import AppKit

import ClubmateKit

private let speedLog = AppLogger("speed")

@MainActor
enum SpeedRun {
    private static var timer: Timer?
    private static var known: Task<Bool, Never>?
    private static var connected = false

    static func start() {
        guard timer == nil else { return }
        let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0.0.0"
        let recorder = SpeedRecorder(folder: ClubmatePaths.resolve().state.appending(path: "speed"), version: version, failed: { speedLog.warning($0) })
        let zero = ProcessStart.date()
        Speed.recorder = recorder
        Speed.launch = SpeedLaunch(zero: zero)
        if let ms = zero.flatMap({ ProcessStart.elapsed(since: $0, to: Date()) }) { speedLog.notice("launched \(Int(ms)) ms after the process start") }
        if TestMode.current, ProcessInfo.processInfo.environment[SpeedCost.variable] == "1" { Speed.cost = SpeedCost() }
        known = Task { await recorder.hasStart(of: version) }
        timer = Timer.scheduledTimer(withTimeInterval: SpeedRecorder.every, repeats: true) { _ in
            MainActor.assumeIsolated { recorder.drain() }
        }
        timer?.tolerance = SpeedRecorder.every / 6
    }

    static func connecting<Client>(_ connect: () async throws -> (Client, started: Bool)) async throws -> Client {
        do {
            let (client, started) = try await connect()
            opened(started ? .cold : .warm)
            return client
        } catch {
            opened(nil)
            throw error
        }
    }

    static func end() {
        Speed.recorder?.quit()
        if let line = Speed.cost?.line { speedLog.step(line) }
        Speed.cost = nil
    }

    private static func opened(_ kind: SpeedStart?) {
        guard !connected else { return }
        connected = true
        guard let kind, let known else {
            Speed.launch?.connected(nil)
            return
        }
        Task { Speed.launch?.connected(await known.value ? kind : .first) }
    }
}
