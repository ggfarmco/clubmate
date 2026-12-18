import AppKit
import Foundation
import os

import ClubmateKit

enum AppRun {
    static let log = AppRunLog(dir: ClubmatePaths.resolve().state)
    @MainActor private static var heartbeat: Timer?

    @MainActor
    static func start() {
        log.start(pid: getpid(), version: Bundle.main.clubmateVersion)
        NSSetUncaughtExceptionHandler { exception in
            AppRun.log.writeNow("crash", "uncaught exception \(exception.name.rawValue): \(exception.reason ?? "")\n\(exception.callStackSymbols.joined(separator: "\n"))")
        }
        heartbeat = Timer.scheduledTimer(withTimeInterval: AppRunLog.beat, repeats: true) { _ in AppRun.log.heartbeat() }
    }

    @MainActor
    static func end() {
        heartbeat?.invalidate()
        heartbeat = nil
        log.end()
    }
}

struct AppLogger: Sendable {
    let category: String
    private let system: Logger

    init(_ category: String) {
        self.category = category
        system = Logger(subsystem: Diagnostics.logSubsystem, category: category)
    }

    func notice(_ message: String) {
        system.notice("\(message, privacy: .public)")
        AppRun.log.write(category, message)
    }

    func warning(_ message: String) {
        system.warning("\(message, privacy: .public)")
        AppRun.log.write(category, "warning: \(message)")
    }

    func error(_ message: String) {
        system.error("\(message, privacy: .public)")
        AppRun.log.write(category, "error: \(message)")
    }
}
