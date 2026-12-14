import Foundation
import WebKit

public enum BrowserLocalRules {
    private static let identifier = "clubmate.browser.local-addresses"

    static let hostPatterns: [String] = {
        func quad(_ octets: String...) -> String {
            let rest = Array(repeating: "[0-9]+", count: 4 - octets.count)
            return (octets + rest).joined(separator: "\\.") + "[:/]"
        }
        return [
            "localhost[:/]",
            "[^/?#:@]*\\.localhost[:/]",
            "local\\.?[:/]",
            "[^/?#:@]*\\.local\\.?[:/]",
            quad("0"), quad("10"), quad("127"), quad("169", "254"), quad("192", "168"), quad("192", "0", "0"),
            quad("172", "1[6-9]"), quad("172", "2[0-9]"), quad("172", "3[01]"),
            quad("198", "1[89]"),
            quad("100", "6[4-9]"), quad("100", "[7-9][0-9]"), quad("100", "1[01][0-9]"), quad("100", "12[0-7]"),
            quad("22[4-9]"), quad("2[3-5][0-9]"),
            "\\[::", "\\[f[cd]", "\\[fe[89ab]", "\\[ff", "\\[64:ff9b:", "\\[2002:",
        ]
    }()

    static var json: String {
        let rules: [[String: Any]] = hostPatterns.flatMap { pattern in
            ["^https?://", "^wss?://"].flatMap { [$0 + pattern, $0 + "[^/?#]*@" + pattern] }.map {
                ["trigger": ["url-filter": $0], "action": ["type": "block"]]
            }
        }
        let data = (try? JSONSerialization.data(withJSONObject: rules)) ?? Data("[]".utf8)
        return String(decoding: data, as: UTF8.self)
    }

    @MainActor
    public static func compile() async throws -> WKContentRuleList {
        guard let list = try await WKContentRuleListStore.default().compileContentRuleList(forIdentifier: identifier, encodedContentRuleList: json) else {
            throw BrowserError(message: "the address rules did not compile")
        }
        return list
    }
}
