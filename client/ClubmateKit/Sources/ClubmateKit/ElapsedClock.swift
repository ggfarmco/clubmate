import Foundation

public enum ElapsedClock {
    public static func text(since milliseconds: Double, now: Date) -> String {
        let seconds = max(0, Int(now.timeIntervalSince1970 - milliseconds / 1000))
        return "\(seconds / 60):" + String(format: "%02d", seconds % 60)
    }
}
