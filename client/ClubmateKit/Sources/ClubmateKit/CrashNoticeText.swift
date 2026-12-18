import Foundation

public enum CrashNoticeText {
    public static let flag = "--show-crash-notice"

    public static func message(_ marker: AppRunLog.Marker, now: Date = Date(), calendar: Calendar = .current) -> String {
        let when = calendar.isDate(marker.heartbeat, inSameDayAs: now)
            ? marker.heartbeat.formatted(date: .omitted, time: .shortened)
            : marker.heartbeat.formatted(date: .abbreviated, time: .shortened)
        return "Clubmate quit unexpectedly last time, after \(when)\(marker.voice ? ", with voice capture on" : "")."
    }
}
