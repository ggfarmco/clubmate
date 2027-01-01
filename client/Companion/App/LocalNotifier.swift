import UIKit
import UserNotifications

import ClubmateProtocol
import CompanionKit

@MainActor
final class LocalNotifier: NSObject, UNUserNotificationCenterDelegate {
    private let center = UNUserNotificationCenter.current()
    private var opened: ((_ tap: NoticeTap, _ active: Bool) -> Void)?
    private var background: UIBackgroundTaskIdentifier = .invalid
    private weak var model: CompanionModel?
    private var pending: NoticeTap?
    var leaving: (() -> Void)?
    var keepsConnection: (() -> Bool)?

    override init() {
        super.init()
        center.delegate = self
        #if DEBUG
        DebugLaunch.dumpDelivered()
        #endif
    }

    func attach(model: CompanionModel, navigation: AppNavigation) {
        self.model = model
        opened = { [weak navigation] tap, active in navigation?.notified(tap, active: active) }
        if let pending {
            self.pending = nil
            opened?(pending, false)
        }
        model.posted = { [weak self, weak model] item in
            guard let self, let model, UIApplication.shared.applicationState != .active else { return }
            let connection = model.connection(item.computerID)
            let name = connection?.computer.name ?? model.computers.first { $0.id == item.computerID }?.name ?? ""
            let workspace = connection?.workspaces.first { $0.id == item.workspace }?.name
            guard let alert = LocalAlert(item, computerName: name, workspaceName: workspace, now: .now) else { return }
            post(alert)
        }
        model.withdrawn = { ids in
            Task.detached { await UNUserNotificationCenter.withdraw(ids) }
        }
        if !model.computers.isEmpty { requestAuthorization() }
    }

    func requestAuthorization() {
        #if DEBUG
        if UserDefaults.standard.string(forKey: "fixtures") != nil { return }
        #endif
        Task {
            guard (try? await center.requestAuthorization(options: [.alert, .sound, .badge])) == true else { return }
            UIApplication.shared.registerForRemoteNotifications()
        }
    }

    func enteredBackground() {
        guard background == .invalid else { return }
        background = UIApplication.shared.beginBackgroundTask(withName: "Clubmate events") { [weak self] in
            MainActor.assumeIsolated { self?.expire() }
        }
    }

    func expire() {
        guard background != .invalid else { return }
        if keepsConnection?() != true { model?.disconnectAll() }
        endBackground()
    }

    func voiceModeNotice(_ notice: VoiceModeNotice) {
        switch notice {
        case .linkLost:
            let content = UNMutableNotificationContent()
            content.title = "Voice mode ended"
            content.body = "The link to your computer dropped and the microphone is closed. Tap to continue."
            content.interruptionLevel = .timeSensitive
            content.sound = .default
            center.add(UNNotificationRequest(identifier: "voice.linkLost", content: content, trigger: nil))
        }
    }

    func endBackground() {
        guard background != .invalid else { return }
        UIApplication.shared.endBackgroundTask(background)
        background = .invalid
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification, withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void) {
        let remote = notification.request.trigger is UNPushNotificationTrigger
        let quiet = notification.request.content.interruptionLevel == .passive
        nonisolated(unsafe) let done = completionHandler
        DispatchQueue.main.async {
            let active = MainActor.assumeIsolated { UIApplication.shared.applicationState == .active }
            done(remote && active ? [] : quiet ? [.list] : [.banner, .list, .sound])
        }
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse, withCompletionHandler completionHandler: @escaping () -> Void) {
        let tap = NoticeTap(userInfo: response.notification.request.content.userInfo)
        nonisolated(unsafe) let done = completionHandler
        DispatchQueue.main.async {
            MainActor.assumeIsolated {
                if let tap { self.open(tap, active: UIApplication.shared.applicationState == .active) }
            }
            done()
        }
    }

    func open(_ tap: NoticeTap, active: Bool) {
        leaving?()
        guard let opened else {
            pending = tap
            return
        }
        opened(tap, active)
    }

    private func post(_ alert: LocalAlert) {
        let content = UNMutableNotificationContent()
        content.title = alert.title
        content.subtitle = alert.subtitle
        content.body = alert.body
        content.sound = alert.quiet ? nil : .default
        content.interruptionLevel = alert.quiet ? .passive : .active
        content.threadIdentifier = alert.computerID
        content.userInfo = alert.userInfo
        center.add(UNNotificationRequest(identifier: alert.identifier, content: content, trigger: nil)) { _ in }
    }
}

extension UNUserNotificationCenter {
    nonisolated static func delivered() async -> [DeliveredNotice] {
        await current().deliveredNotifications().map { DeliveredNotice(identifier: $0.request.identifier, userInfo: $0.request.content.userInfo) }
    }

    nonisolated static func withdraw(_ ids: [String]) async {
        current().removePendingNotificationRequests(withIdentifiers: ids)
        current().removeDeliveredNotifications(withIdentifiers: DeliveredNotice.withdrawn(Set(ids), from: await delivered()))
    }
}
