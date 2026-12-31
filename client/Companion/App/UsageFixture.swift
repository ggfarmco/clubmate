import Foundation

import CompanionKit

/// The answer of `agents.usage` for `-usage <state>`: normal, warning, reached, codex (one quiet account), accounts, empty, stale, guest or old (a Mac from before the quotas).
enum UsageFixture {
    private static let hour = 3_600.0, day = 86_400.0
    private static var now: Double { Date.now.timeIntervalSince1970.rounded() }

    static func state(_ mac: FixtureMac) -> JSONValue {
        let state = FixtureFlags.string(forKey: "usage") ?? "none"
        let nothing: [String: JSONValue] = ["windows": .object([:])]
        guard state != "none" else { return .object(nothing) }
        guard state != "guest" else { return .object(nothing.merging(["quotas": .array([])]) { $1 }) }
        let home = mac.id == FixtureMac.pro.id
        let before = claudeBefore(mac, state, home: home)
        guard state != "old" else { return .object(before) }
        let quotas = home ? [codex("home", used: 32, seen: 480)] : quotas(state, seen: mac.id == FixtureMac.studio.id ? 120 : 300)
        var out = before
        out["quotas"] = .array(quotas)
        // The plugin puts the nearest limit first.
        if let first = quotas.first, let window = first["windows"]?.arrayValue?.max(by: { ($0["used"]?.numberValue ?? -1) < ($1["used"]?.numberValue ?? -1) }), window["used"] != nil {
            out["worst"] = .object(["quota": first["id"] ?? .null, "provider": first["provider"] ?? .null, "minutes": window["minutes"] ?? .null, "label": window["label"] ?? .null])
        }
        return .object(out)
    }

    private static func quotas(_ state: String, seen: Double) -> [JSONValue] {
        switch state {
        case "codex": return [codex("work", used: 20, seen: 5)]
        case "accounts":
            return (0..<30).map { codex("alexandria.north+studio-\($0 + 1)", domain: "creative-cooperative.example", name: $0.isMultiple(of: 2) ? "Standard" : "Extended", used: 75 - $0, seen: Double($0 + 1) * 60) }
        case "empty":
            return [quota("claude", "alex@acme.example", [], state: "none"), quota("codex", "", [], state: "signedOut")]
        case "stale":
            return [
                quota("claude", "alex@acme.example", [window(300, "5h", nil, -hour), window(10_080, "7d", 81, 2 * day)], seen: day),
                quota("codex", "alex@work.example", [], state: "unavailable"),
            ]
        case "warning": return [codex("work", used: 84, seen: 5), claude(42, 51, seen: seen)]
        case "reached": return [claude(42, 100, seen: seen), codex("work", used: 64, seen: 5)]
        default: return [codex("work", used: 64, seen: 5), claude(42, 51, seen: seen)]
        }
    }

    private static func claude(_ five: Int, _ seven: Int, seen: Double) -> JSONValue {
        quota("claude", "alex@acme.example", [window(300, "5h", five, 2 * hour), window(10_080, "7d", seven, 2 * day)], seen: seen)
    }

    private static func codex(_ name: String, domain: String? = nil, name limit: String = "", used: Int, seen: Double) -> JSONValue {
        quota("codex", name + "@" + (domain ?? name + ".example"), [window(10_080, "7d", used, 5 * day)], name: limit, seen: seen)
    }

    private static func quota(_ provider: String, _ email: String, _ windows: [JSONValue], name: String = "", state: String = "ok", seen: Double? = nil) -> JSONValue {
        var out: [String: JSONValue] = [
            "id": .string(provider + email + name), "provider": .string(provider), "accountId": .string(email), "email": .string(email), "name": .string(name),
            "windows": .array(windows), "state": .string(state), "byTurn": .bool(provider == "claude"),
        ]
        if let seen { out["seenAt"] = time(-seen) }
        return .object(out)
    }

    private static func window(_ minutes: Double, _ label: String, _ used: Int?, _ resets: Double) -> JSONValue {
        var out: [String: JSONValue] = ["minutes": .number(minutes), "label": .string(label), "resetsAt": time(resets)]
        if let used {
            out["used"] = .number(Double(used))
            if used >= 75 { out["level"] = .string(used >= 100 ? "exhausted" : "warning") }
        }
        return .object(out)
    }

    private static func time(_ after: Double) -> JSONValue { .string(Date(timeIntervalSince1970: now + after).formatted(.iso8601)) }

    private static func claudeBefore(_ mac: FixtureMac, _ state: String, home: Bool) -> [String: JSONValue] {
        let window = { (used: Double, resets: Double) -> JSONValue in
            .object(["used": .number(used), "resetsAt": .number(now + resets), "status": .string(used >= 100 ? "rejected" : "allowed")])
        }
        return [
            "account": .string(home ? "fx-home" : "fx-acme"),
            "accountEmail": .string(home ? "alex@home.example" : "alex@acme.example"),
            "windows": .object(["five_hour": window(home ? 12 : 42, 2 * hour), "seven_day": window(home ? 30 : state == "reached" ? 100 : 81, 2 * day)]),
            "updatedAt": .number(now - (mac.id == FixtureMac.studio.id ? 120 : 300)),
        ]
    }
}
