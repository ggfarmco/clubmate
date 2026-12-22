import AppKit

@MainActor
enum LocalEvents {
    static func monitor(_ mask: NSEvent.EventTypeMask, _ takes: @escaping @MainActor (NSEvent) -> Bool) -> Any? {
        NSEvent.addLocalMonitorForEvents(matching: mask) { event in
            MainActor.assumeIsolated {
                InputLatency.seen(event)
                return takes(event)
            } ? nil : event
        }
    }
}
