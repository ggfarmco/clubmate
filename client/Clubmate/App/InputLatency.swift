import AppKit
import OSLog

import ClubmateKit

private let latencyLog = AppLogger("latency")

@MainActor
enum InputLatency {
    private static var monitor: Any?
    private static var observer: CFRunLoopObserver?

    private struct Seen: Equatable {
        let at: TimeInterval
        let type: NSEvent.EventType
        let key: UInt16
    }

    private static var last: Seen?

    static func start() {
        guard observer == nil else { return }
        monitor = LocalEvents.monitor([.leftMouseDown, .leftMouseUp, .rightMouseDown, .keyDown]) { _ in false }
        let activities: CFRunLoopActivity = [.afterWaiting, .beforeWaiting]
        observer = CFRunLoopObserverCreateWithHandler(nil, activities.rawValue, true, CFIndex.max) { _, activity in
            MainActor.assumeIsolated {
                let now = Interactions.clock()
                if activity.contains(.afterWaiting) {
                    Speed.woke(at: now)
                    return Interactions.trace.wake(at: now)
                }
                Speed.passEnded(at: now) { NSApp.windows.contains { $0.isVisible && $0.canBecomeMain } }
                if let done = Interactions.trace.sleep(at: now) { report(done) }
            }
        }
        CFRunLoopAddObserver(CFRunLoopGetMain(), observer, .commonModes)
    }

    static func seen(_ event: NSEvent) {
        guard let kind = kind(of: event) else { return }
        let next = Seen(at: event.timestamp, type: event.type, key: event.type == .keyDown ? event.keyCode : 0)
        guard next != last else { return }
        last = next
        began(name(of: event), at: event.timestamp)
        Speed.input(at: event.timestamp, kind: kind)
    }

    static func began(_ input: String, at time: Double? = nil) {
        Interactions.input(input, at: time)
    }

    static func take() -> [InteractionSample] {
        Interactions.trace.take()
    }

    private static func kind(of event: NSEvent) -> SpeedInput? {
        switch event.type {
        case .leftMouseDown, .rightMouseDown: .down
        case .leftMouseUp: .up
        case .keyDown: .key(typing: types(event))
        default: nil
        }
    }

    private static func types(_ event: NSEvent) -> Bool {
        guard event.modifierFlags.isDisjoint(with: [.command, .control]) else { return false }
        return (event.window?.firstResponder as? NSTextView)?.isEditable == true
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
        latencyLog.notice("slow \(sample.input): commit \(sample.commit ?? 0) ms, stalls [\(stalls)], marks [\(marks)]")
    }
}
