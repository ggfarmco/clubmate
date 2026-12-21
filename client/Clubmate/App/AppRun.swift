import AppKit
import Foundation
import Observation
import os

import ClubmateKit

enum AppRun {
    static let log = AppRunLog(dir: ClubmatePaths.resolve().state)
    @MainActor private static var heartbeat: Timer?

    @MainActor
    static func start() {
        let crashed = log.start(pid: getpid(), version: Bundle.main.clubmateVersion)
        if !TestMode.current || CommandLine.arguments.contains(CrashNoticeText.flag) {
            CrashNotice.shared.previous = crashed
        }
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

@MainActor
@Observable
final class CrashNotice {
    static let shared = CrashNotice()

    var previous: AppRunLog.Marker?

    func send(client: CoreClient?, workspaceID: String, report: @escaping (String) -> Void) {
        guard let previous, let client else { return }
        self.previous = nil
        let params: JSONValue = .object([
            "workspaceId": .string(workspaceID),
            "text": .string(CrashNoticeText.message(previous)),
        ])
        Task {
            do {
                _ = try await client.call(method: "report.send", params: params, timeout: .seconds(11 * 60))
            } catch {
                report((error as? ClubmateError)?.message ?? "\(error)")
            }
        }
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

    func step(_ message: String) {
        system.notice("\(message, privacy: .public)")
        AppRun.log.writeNow(category, message)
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
