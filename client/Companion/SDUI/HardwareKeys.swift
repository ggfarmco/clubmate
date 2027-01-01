import GameController

/// Whether a hardware keyboard is connected. Key hints show only then. The one place that asks the system.
@MainActor
@Observable
final class HardwareKeys {
    static let shared = HardwareKeys()

    private(set) var connected = GCKeyboard.coalesced != nil
    @ObservationIgnored private var watching: [Task<Void, Never>] = []

    private init() {
        watching = [Notification.Name.GCKeyboardDidConnect, .GCKeyboardDidDisconnect].map { name in
            Task { [weak self] in
                for await _ in NotificationCenter.default.notifications(named: name).map({ _ in () }) {
                    // At the connect note the system can still answer nil.
                    self?.connected = name == .GCKeyboardDidConnect || GCKeyboard.coalesced != nil
                }
            }
        }
    }
}
