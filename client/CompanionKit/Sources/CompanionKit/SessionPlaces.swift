import Foundation

public struct SessionPlaces: Decodable, Sendable, Equatable {
    public let repos: [PlaceRepo]
    public let worktrees: [PlaceWorktree]
    public let branches: [PlaceBranch]
    public let more: [String: Int]

    public init(repos: [PlaceRepo], worktrees: [PlaceWorktree], branches: [PlaceBranch], more: [String: Int] = [:]) {
        self.repos = repos
        self.worktrees = worktrees
        self.branches = branches
        self.more = more
    }

    enum CodingKeys: String, CodingKey { case repos, worktrees, branches, more }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            repos: try c.decodeIfPresent([PlaceRepo].self, forKey: .repos) ?? [],
            worktrees: try c.decodeIfPresent([PlaceWorktree].self, forKey: .worktrees) ?? [],
            branches: try c.decodeIfPresent([PlaceBranch].self, forKey: .branches) ?? [],
            more: try c.decodeIfPresent([String: Int].self, forKey: .more) ?? [:]
        )
    }

    public func worktrees(in repo: String) -> [PlaceWorktree] {
        worktrees.filter { $0.repo == repo }
    }

    public func branches(in repo: String) -> [PlaceBranch] {
        branches.filter { $0.repo == repo }
    }

    public func repo(_ id: String) -> PlaceRepo? {
        repos.first { $0.repo == id }
    }

    public func start(group: String?, path: String?) -> NewSessionPlace? {
        let usable = worktrees.filter { !$0.missing }
        let grouped = group.flatMap { key in usable.first { $0.listGroupKey == key } }
        let tree = grouped ?? usable.first { $0.path == path } ?? usable.first(where: \.current) ?? usable.first
        return tree.map(NewSessionPlace.init)
    }

    public func place(_ branch: PlaceBranch) -> NewSessionPlace? {
        let usable = worktrees(in: branch.repo).filter { !$0.missing }
        guard let tree = usable.first(where: \.current) ?? usable.first else { return nil }
        return NewSessionPlace(worktree: tree.path, branch: branch.name, label: branch.name, repo: branch.repo)
    }

    public func newBranch(_ name: String, in repo: String) -> NewSessionPlace? {
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        let usable = worktrees(in: repo).filter { !$0.missing }
        let taken = worktrees(in: repo).contains { $0.branch == name } || branches(in: repo).contains { $0.name == name }
        guard !name.isEmpty, !taken, let tree = usable.first(where: \.current) ?? usable.first else { return nil }
        return NewSessionPlace(worktree: tree.path, branch: name, label: name, repo: repo)
    }
}

public struct PlaceRepo: Decodable, Sendable, Equatable, Identifiable {
    public let repo: String
    public let name: String
    public let label: String
    public let phoneLabel: String
    public let gated: Bool
    public let reason: String?
    public let use: String?
    public let useLabel: String?

    public var id: String { repo }

    public init(repo: String, name: String, label: String, phoneLabel: String, gated: Bool = false, reason: String? = nil, use: String? = nil, useLabel: String? = nil) {
        self.repo = repo
        self.name = name
        self.label = label
        self.phoneLabel = phoneLabel
        self.gated = gated
        self.reason = reason
        self.use = use
        self.useLabel = useLabel
    }

    enum CodingKeys: String, CodingKey { case repo, name, label, phoneLabel, gated, reason, use, useLabel }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            repo: try c.decode(String.self, forKey: .repo),
            name: try c.decodeIfPresent(String.self, forKey: .name) ?? "",
            label: try c.decodeIfPresent(String.self, forKey: .label) ?? "",
            phoneLabel: try c.decodeIfPresent(String.self, forKey: .phoneLabel) ?? "",
            gated: try c.decodeIfPresent(Bool.self, forKey: .gated) ?? false,
            reason: try c.decodeIfPresent(String.self, forKey: .reason)?.nilIfEmpty,
            use: try c.decodeIfPresent(String.self, forKey: .use)?.nilIfEmpty,
            useLabel: try c.decodeIfPresent(String.self, forKey: .useLabel)?.nilIfEmpty
        )
    }
}

public struct PlaceWorktree: Decodable, Sendable, Equatable, Identifiable {
    public let path: String
    public let repo: String
    public let branch: String?
    public let label: String
    public let word: String?
    public let phoneWord: String?
    public let current: Bool
    public let detached: Bool
    public let missing: Bool
    public let reason: String?
    public let listGroupKey: String?

    public var id: String { path }

    public init(path: String, repo: String, branch: String? = nil, label: String, word: String? = nil, phoneWord: String? = nil, current: Bool = false, detached: Bool = false, missing: Bool = false, reason: String? = nil, listGroupKey: String? = nil) {
        self.path = path
        self.repo = repo
        self.branch = branch
        self.label = label
        self.word = word
        self.phoneWord = phoneWord
        self.current = current
        self.detached = detached
        self.missing = missing
        self.reason = reason
        self.listGroupKey = listGroupKey
    }

    enum CodingKeys: String, CodingKey { case path, repo, branch, label, word, phoneWord, current, detached, missing, reason, listGroupKey }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(
            path: try c.decode(String.self, forKey: .path),
            repo: try c.decodeIfPresent(String.self, forKey: .repo) ?? "",
            branch: try c.decodeIfPresent(String.self, forKey: .branch)?.nilIfEmpty,
            label: try c.decode(String.self, forKey: .label),
            word: try c.decodeIfPresent(String.self, forKey: .word)?.nilIfEmpty,
            phoneWord: try c.decodeIfPresent(String.self, forKey: .phoneWord)?.nilIfEmpty,
            current: try c.decodeIfPresent(Bool.self, forKey: .current) ?? false,
            detached: try c.decodeIfPresent(Bool.self, forKey: .detached) ?? false,
            missing: try c.decodeIfPresent(Bool.self, forKey: .missing) ?? false,
            reason: try c.decodeIfPresent(String.self, forKey: .reason)?.nilIfEmpty,
            listGroupKey: try c.decodeIfPresent(String.self, forKey: .listGroupKey)?.nilIfEmpty
        )
    }
}

public struct PlaceBranch: Decodable, Sendable, Equatable, Identifiable {
    public let repo: String
    public let name: String
    public let word: String

    public var id: String { repo + "\n" + name }

    public init(repo: String, name: String, word: String = "") {
        self.repo = repo
        self.name = name
        self.word = word
    }
}

public struct NewSessionPlace: Sendable, Equatable {
    public let worktree: String
    public let branch: String?
    public let label: String
    public let repo: String

    public init(worktree: String, branch: String? = nil, label: String, repo: String) {
        self.worktree = worktree
        self.branch = branch
        self.label = label
        self.repo = repo
    }

    public init(_ tree: PlaceWorktree) {
        self.init(worktree: tree.path, label: tree.label, repo: tree.repo)
    }

    public func picks(_ tree: PlaceWorktree) -> Bool {
        branch == nil && worktree == tree.path
    }

    public func picks(_ other: PlaceBranch) -> Bool {
        branch == other.name && repo == other.repo
    }
}
