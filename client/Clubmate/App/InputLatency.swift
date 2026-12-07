import AppKit
import OSLog

import ClubmateKit

private let latencyLog = Logger(subsystem: Diagnostics.logSubsystem, category: "latency")

@MainActor
enum InputLatency {
    private static var monitor: Any?
    private static var observer: CFRunLoopObserver?

    static func start() {
        guard observer == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.leftMouseDown, .leftMouseUp, .rightMouseDown, .keyDown]) { event in
            began(name(of: event), at: event.timestamp)
            return event
        }
        let activities: CFRunLoopActivity = [.afterWaiting, .beforeWaiting]
        observer = CFRunLoopObserverCreateWithHandler(nil, activities.rawValue, true, CFIndex.max) { _, activity in
            MainActor.assumeIsolated {
                let now = Interactions.clock()
                if activity.contains(.afterWaiting) { return Interactions.trace.wake(at: now) }
                if let done = Interactions.trace.sleep(at: now) { report(done) }
            }
        }
        CFRunLoopAddObserver(CFRunLoopGetMain(), observer, .commonModes)
    }

    static func began(_ input: String, at time: Double? = nil) {
        Interactions.input(input, at: time)
    }

    static func take() -> [InteractionSample] {
        Interactions.trace.take()
    }

    private static func name(of event: NSEvent) -> String {
        switch event.type {
        case .leftMouseDown: "mouseDown"
        case .leftMouseUp: "mouseUp"
        case .rightMouseDown: "rightMouseDown"
        default: "key \(event.keyCode)"
        }
    }

    private static func report(_ sample: InteractionSample) {
        guard sample.worst > InteractionTrace.budget else { return }
        let marks = sample.marks.map { "\($0.name)@\($0.at)" }.joined(separator: " ")
        let stalls = sample.stalls.map { "\($0.ms)@\($0.at)" }.joined(separator: " ")
        latencyLog.notice("slow \(sample.input, privacy: .public): commit \(sample.commit ?? 0) ms, stalls [\(stalls, privacy: .public)], marks [\(marks, privacy: .public)]")
    }
}
