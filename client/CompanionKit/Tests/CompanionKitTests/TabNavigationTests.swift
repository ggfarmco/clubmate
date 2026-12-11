import Foundation
import XCTest

import CompanionKit

final class TabNavigationTests: XCTestCase {
    private func stacks(_ tab: CompanionTab = .agents) -> TabStacks {
        var stacks = TabStacks()
        stacks.select(computer: "mac1", workspace: "shop")
        stacks.tab = tab
        return stacks
    }

    private func defaults() throws -> UserDefaults {
        try XCTUnwrap(UserDefaults(suiteName: UUID().uuidString))
    }

    func testDocsTabRestoresAsAgents() throws {
        let defaults = try defaults()
        let key = #"{"computer":"mac1","workspace":"shop","tab":"%@"}"#
        let saved = """
        {"version":1,"workspace":{"computer":"mac1","workspace":"shop"},"tabs":[{"workspace":{"computer":"mac1","workspace":"shop"},"tab":"docs"}],
         "stacks":[{"key":\(String(format: key, "docs")),"entries":[{"destination":{"doc":{"path":"/a.md"}}}]},
                   {"key":\(String(format: key, "agents")),"entries":[{"destination":{"session":{"_0":"a"}}},{"destination":{"future":{}}}]}],
         "columns":[]}
        """
        defaults.set(Data(saved.utf8), forKey: TabStacks.defaultsKey)
        let restored = TabStacks.restore(from: defaults)
        XCTAssertEqual(restored.tab, .agents)
        XCTAssertEqual(restored.path, [StackEntry(.session("a"))])
        defaults.set(Data(#"{"version":2}"#.utf8), forKey: TabStacks.defaultsKey)
        XCTAssertEqual(TabStacks.restore(from: defaults), TabStacks())
    }
}
