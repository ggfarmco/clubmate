import Foundation

enum PaletteSide {
    static func text(_ thing: PaletteThing, exact: Bool, now: Date, zone: TimeZone = .current) -> String {
        switch thing.kind {
        case .session:
            let at = Date(timeIntervalSince1970: TimeInterval(thing.at))
            return "Session · " + (thing.ended ? "closed " : "") + (exact ? clock(at, now: now, zone: zone) : ago(at, now: now, zone: zone))
        case .card: return joined("Card", thing.state)
        case .task: return joined("Task", thing.state)
        case .wiki: return joined("Wiki", thing.state)
        case .doc: return joined("Doc", exact ? thing.state : thing.state.split(separator: "/").suffix(2).joined(separator: "/"))
        }
    }

    static func ago(_ at: Date, now: Date, zone: TimeZone = .current) -> String {
        let seconds = now.timeIntervalSince(at)
        switch seconds {
        case ..<60: return "just now"
        case ..<3600: return "\(Int(seconds / 60)) min ago"
        case ..<86400: return "\(Int(seconds / 3600)) h ago"
        case ..<172_800: return "yesterday"
        default: return format(at, "MMM d", zone)
        }
    }

    static func clock(_ at: Date, now: Date, zone: TimeZone = .current) -> String {
        let day = format(at, "MMM d", zone)
        return (day == format(now, "MMM d", zone) ? "today" : day) + " " + format(at, "HH:mm", zone)
    }

    private static func joined(_ kind: String, _ fact: String) -> String {
        fact.isEmpty ? kind : kind + " · " + fact
    }

    private static func format(_ date: Date, _ pattern: String, _ zone: TimeZone) -> String {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.timeZone = zone
        formatter.dateFormat = pattern
        return formatter.string(from: date)
    }
}
