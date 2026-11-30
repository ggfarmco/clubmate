import Foundation

import CompanionKit

enum PlacesFixture {
    static let shop = "/Users/me/src/shop"
    static let ledger = "/Users/me/src/ledger"

    static func places(agent: String?, query: String?) -> JSONValue {
        let refused = agent == "codex"
        let ledgerRepo: [String: JSONValue] = [
            "repo": .string(ledger), "name": .string("ledger"), "label": .string("Worktrees · ledger · Tool call gates"), "phoneLabel": .string("In · ledger · Tool call gates"), "gated": .bool(true),
        ].merging(refused ? ["reason": .string("Codex can't run here: ledger has Tool call gates"), "use": .string("claude"), "useLabel": .string("Claude")] : [:]) { $1 }
        let repos: [JSONValue] = [
            .object(["repo": .string(shop), "name": .string("shop"), "label": .string("Worktrees · shop"), "phoneLabel": .string("In · shop")]),
            .object(ledgerRepo),
        ]
        let worktrees: [JSONValue] = [
            tree(shop, repo: shop, label: "main", current: true, group: "0"),
            tree(shop + "/.worktrees/chore/cart-store", repo: shop, label: "chore/cart-store", group: "1 " + shop + "/.worktrees/chore/cart-store"),
            tree(shop + "/.worktrees/fix/invoice-rounding", repo: shop, label: "fix/invoice-rounding"),
            tree(ledger, repo: ledger, label: "main"),
            .object(["path": .string(ledger + "/.worktrees/spike/ledger-v2"), "repo": .string(ledger), "branch": .string("spike/ledger-v2"), "label": .string("spike/ledger-v2"), "word": .string("missing"), "phoneWord": .string("missing"), "missing": .bool(true), "reason": .string("The folder .worktrees/spike/ledger-v2 is gone. Remove it from the title's switcher.")]),
        ]
        let all = [(shop, "release/2.4"), (shop, "release/2.3"), (shop, "feat/old-checkout"), (ledger, "fx-rates")]
        let typed = query?.lowercased() ?? ""
        let branches = all.filter { typed.isEmpty ? $0.1 != "release/2.3" && $0.1 != "feat/old-checkout" : $0.1.lowercased().contains(typed) }
        return .object([
            "repos": .array(repos),
            "worktrees": .array(worktrees),
            "branches": .array(branches.map { .object(["repo": .string($0.0), "name": .string($0.1), "word": .string("+ worktree")]) }),
            "more": typed.isEmpty ? .object([shop: .number(2)]) : .object([:]),
        ])
    }

    static func models(_ models: JSONValue, root: String?) -> JSONValue {
        guard root?.hasPrefix(ledger) == true, case .object(var fields) = models, let agents = fields["agents"]?.arrayValue else { return models }
        fields["agents"] = .array(agents.map { entry in
            guard case .object(var agent) = entry, agent["agent"] == .string("codex") else { return entry }
            agent["blocked"] = .string("Codex can't run here: this repo has Tool call gates")
            agent["word"] = .string("can't run here")
            return .object(agent)
        })
        return .object(fields)
    }

    static func worktree(_ args: JSONValue) -> String? {
        guard let worktree = args["worktree"]?.stringValue else { return nil }
        guard let branch = args["branch"]?.stringValue else { return worktree }
        let repo = worktree.components(separatedBy: "/.worktrees/").first ?? worktree
        return repo + "/.worktrees/" + branch
    }

    private static func tree(_ path: String, repo: String, label: String, current: Bool = false, group: String? = nil) -> JSONValue {
        var fields: [String: JSONValue] = ["path": .string(path), "repo": .string(repo), "branch": .string(label), "label": .string(label)]
        if let group { fields["listGroupKey"] = .string(group) }
        if current {
            fields["current"] = .bool(true)
            fields["word"] = .string("current")
            fields["phoneWord"] = .string("current on the Mac")
        }
        return .object(fields)
    }
}
