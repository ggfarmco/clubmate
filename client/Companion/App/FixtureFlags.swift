import Foundation

import CompanionKit

enum FixtureFlags {
    #if DEBUG
    static func bool(forKey key: String) -> Bool { UserDefaults.standard.bool(forKey: key) }
    static func string(forKey key: String) -> String? { UserDefaults.standard.string(forKey: key) }
    static func double(forKey key: String) -> Double { UserDefaults.standard.double(forKey: key) }
    static func integer(forKey key: String) -> Int { UserDefaults.standard.integer(forKey: key) }
    static func object(forKey key: String) -> Any? { UserDefaults.standard.object(forKey: key) }
    #else
    static func bool(forKey key: String) -> Bool { false }
    static func string(forKey key: String) -> String? { nil }
    static func double(forKey key: String) -> Double { 0 }
    static func integer(forKey key: String) -> Int { 0 }
    static func object(forKey key: String) -> Any? { nil }
    #endif
}

struct FixtureProbe: NetworkProbe {
    let failing: Bool

    func tailnetAddresses() -> [String] {
        failing ? [] : ["100.101.1.9"]
    }

    func resolve(_ name: String) async -> ResolveResult {
        failing ? .failed("nodename nor servname provided, or not known") : .addresses(["100.101.1.2"])
    }

    func connect(host: String, port: Int, timeout: Duration) async -> ConnectResult {
        try? await Task.sleep(for: .milliseconds(400))
        return failing ? .timedOut : .open
    }
}
