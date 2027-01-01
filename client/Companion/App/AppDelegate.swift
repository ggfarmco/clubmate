import OSLog
import UIKit
import UserNotifications

import CompanionKit

@MainActor
final class AppDelegate: UIResponder, UIApplicationDelegate {
    private static let log = Logger(subsystem: "com.clubmate.companion", category: "push")

    private var token: PushToken?
    /// ⌘F when no view is the first responder, as after a launch or a page change. The system's own Find ends its way here.
    var finds: () -> VisibleFinds? = { nil }

    override func canPerformAction(_ action: Selector, withSender sender: Any?) -> Bool {
        action == #selector(find(_:)) ? finds()?.front != nil : super.canPerformAction(action, withSender: sender)
    }

    override func find(_ sender: Any?) {
        finds()?.front?.show()
    }

    var registered: ((PushToken) -> Void)? {
        didSet { if let token { registered?(token) } }
    }

    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        let profile = Bundle.main.url(forResource: "embedded", withExtension: "mobileprovision").flatMap { try? Data(contentsOf: $0) }
        let token = PushToken(device: deviceToken, environment: PushToken.environment(profile: profile))
        self.token = token
        registered?(token)
    }

    func application(_ application: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: any Error) {
        Self.log.error("remote notifications unavailable: \(error.localizedDescription, privacy: .public)")
    }

    func application(_ application: UIApplication, didReceiveRemoteNotification userInfo: [AnyHashable: Any], fetchCompletionHandler completionHandler: @escaping (UIBackgroundFetchResult) -> Void) {
        let center = UNUserNotificationCenter.current()
        Task {
            guard let ids = DeliveredNotice.resolved(userInfo, from: await UNUserNotificationCenter.delivered()), !ids.isEmpty else { return completionHandler(.noData) }
            center.removeDeliveredNotifications(withIdentifiers: ids)
            completionHandler(.newData)
        }
    }
}
