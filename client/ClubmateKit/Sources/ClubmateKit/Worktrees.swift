import Foundation
import Observation

public struct Worktree: Equatable, Sendable, Identifiable {
    public let repo: String
    public let path: String
    /// The workspace folder inside this checkout: what an editor opens.
    public let root: String
    public let branch: String
    public let head: String
    public let main: Bool
    public let current: Bool

    public var id: String { "\(repo)\u{0}\(path)" }

    public var detached: Bool { branch.isEmpty && !head.isEmpty }

    public var name: String { detached ? "detached · \(head)" : branch }

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let repo = fields["repo"]?.stringValue, let path = fields["path"]?.stringValue else { return nil }
        self.repo = repo
        self.path = path
        root = fields["root"]?.stringValue ?? path
        branch = fields["branch"]?.stringValue ?? ""
        head = fields["head"]?.stringValue ?? ""
        main = fields["main"]?.boolValue ?? false
        current = fields["current"]?.boolValue ?? false
    }
}

public struct Branch: Equatable, Sendable, Identifiable {
    public let repo: String
    public let name: String
    public let remote: Bool

    public var id: String { "branch:\(repo)\u{0}\(name)" }

    public init(repo: String, name: String, remote: Bool) {
        self.repo = repo
        self.name = name
        self.remote = remote
    }

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let repo = fields["repo"]?.stringValue, let name = fields["name"]?.stringValue else { return nil }
        self.repo = repo
        self.name = name
        remote = fields["remote"]?.boolValue ?? false
    }
}

public struct WorktreeGroup: Equatable, Sendable, Identifiable {
    public let repo: String
    public let trees: [Worktree]

    public var id: String { repo }

    public var name: String { URL(fileURLWithPath: repo).lastPathComponent }
}

public struct WorktreePrompt: Equatable, Sendable {
    public let title: String
    public let detail: String
    public let button: String
    public let command: String
    public let args: JSONValue

    init?(_ value: JSONValue) {
        guard let fields = value.objectValue, let title = fields["title"]?.stringValue, let command = fields["command"]?.stringValue else { return nil }
        self.title = title
        self.command = command
        detail = fields["detail"]?.stringValue ?? ""
        button = fields["button"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } ?? "Remove"
        args = fields["args"] ?? .object([:])
    }
}

@MainActor
@Observable
public final class WorktreeModel {
    public static let listCommand = "git.worktrees"
    public static let switchCommand = "git.worktree-switch"
    public static let newCommand = "git.worktree-new"
    public static let removeCommand = "git.worktree-remove"
    public static let removePromptCommand = "git.worktree-remove-prompt"
    public static let branchesCommand = "git.branches"
    public static let branchSwitchCommand = "git.branch-switch"
    static let statusCommand = "git.worktree-op-status"
    static let statusPoll = Duration.milliseconds(250)
    public static let codeRootCommand = "editor.code-root"
    public static let changedTopic = "git.changed"
    public static let outcomeTopic = "git.outcome"
    static let rootTopic = "editors.root"
    static let topics = "git.*," + rootTopic
    static let source = "plugin:git"
    static let maxBranchRows = 200
    public static let defaultRetryDelays: [Duration] = [.milliseconds(250), .milliseconds(500), .seconds(1), .seconds(2), .seconds(4)]

    public typealias Run = @MainActor (CommandInvocation) async -> Result<JSONValue, ClubmateError>

    public private(set) var worktrees: [Worktree] = []
    public private(set) var branches: [Branch] = []
    public private(set) var codeFolder = ""

    @ObservationIgnored private let run: Run
    @ObservationIgnored private let confirm: @MainActor (WorktreePrompt) async -> Bool
    @ObservationIgnored private let report: @MainActor (String) -> Void
    @ObservationIgnored private let retryDelays: [Duration]
    @ObservationIgnored private var generation = 0

    public init(
        run: @escaping Run,
        confirm: @escaping @MainActor (WorktreePrompt) async -> Bool,
        report: @escaping @MainActor (String) -> Void,
        retryDelays: [Duration] = WorktreeModel.defaultRetryDelays
    ) {
        self.run = run
        self.confirm = confirm
        self.report = report
        self.retryDelays = retryDelays
    }

    public var groups: [WorktreeGroup] {
        var order: [String] = []
        var trees: [String: [Worktree]] = [:]
        for tree in worktrees {
            if trees[tree.repo] == nil { order.append(tree.repo) }
            trees[tree.repo, default: []].append(tree)
        }
        return order.map { WorktreeGroup(repo: $0, trees: trees[$0] ?? []) }
    }

    public var linked: [Worktree] {
        worktrees.filter { !$0.main }
    }

    public func label(_ tree: Worktree) -> String {
        let groups = self.groups
        guard groups.count > 1, let group = groups.first(where: { $0.repo == tree.repo }) else { return tree.name }
        return "\(group.name) ▸ \(tree.name)"
    }

    public var current: Worktree? {
        let groups = groups
        guard let group = groups.first(where: { $0.repo == codeFolder }) ?? groups.first else { return nil }
        return group.trees.first { $0.current } ?? group.trees.first { $0.main }
    }

    public var currentFolder: String? {
        let groups = groups
        guard groups.count > 1 else { return nil }
        return current.flatMap { tree in groups.first { $0.repo == tree.repo }?.name }
    }

    public func branchItems(_ query: String, repo: String? = nil) -> [PickerItem] {
        let multi = repo == nil && groups.count > 1
        let names = branches.filter { repo == nil || $0.repo == repo }.map { branch in
            let name = multi ? "\(URL(fileURLWithPath: branch.repo).lastPathComponent) ▸ \(branch.name)" : branch.name
            return PickerItem(id: branch.id, label: name, detail: branch.remote ? "remote" : "")
        }
        return Array(FuzzyRank.rank(names, query: query, text: \.label).prefix(Self.maxBranchRows))
    }

    public func branchSource(repo: String? = nil) -> FuzzyPickerModel.Source {
        { [weak self] query in .success(self?.branchItems(query, repo: repo) ?? []) }
    }

    public func branch(_ item: PickerItem) -> Branch? {
        branches.first { $0.id == item.id }
    }

    public func open(repo: String, path: String) async {
        await switchTo(repo: repo, path: path)
        guard repo != codeFolder else { return }
        _ = await run(CommandInvocation(id: Self.codeRootCommand, args: .object(["folder": .string(repo)])))
        await load()
    }

    public func switchBranch(_ branch: Branch, at root: String) async -> Worktree? {
        guard let started = await send(Self.branchSwitchCommand, .object(["repo": .string(branch.repo), "root": .string(root), "branch": .string(branch.name)])) else { return nil }
        guard let path = await finished(started) else { return nil }
        await load()
        // A workspace folder below the top of its checkout gives a path below the tree, so the checkouts are compared.
        let tree = worktree(of: branch.repo, at: checkout(holding: path))
        return tree == worktree(of: branch.repo, at: checkout(holding: root)) ? nil : tree
    }

    /// Nil when the operation failed: git.outcome says why. The setup script of a repo may take minutes, so the wait has no end of its own.
    private func finished(_ started: JSONValue) async -> String? {
        guard let operation = started["id"]?.stringValue else { return nil }
        while !Task.isCancelled {
            guard case .success(let status) = await run(CommandInvocation(id: Self.statusCommand, args: .object(["id": .string(operation)]))) else { return nil }
            if status["done"]?.boolValue == true { return status["path"]?.stringValue }
            try? await Task.sleep(for: Self.statusPoll)
        }
        return nil
    }

    /// The deepest listed checkout that has the folder in it, since a worktree can stand inside the main checkout.
    public func checkout(holding folder: String) -> String? {
        worktrees.map(\.path).filter { ScreenRules.holds($0, folder) }.max { $0.count < $1.count }
    }

    /// Two folders of one repo are two rows with the same checkout.
    public func rows(at checkout: String) -> [Worktree] {
        worktrees.filter { ScreenRules.same($0.path, checkout) }
    }

    private func worktree(of repo: String, at checkout: String?) -> Worktree? {
        checkout.flatMap { rows(at: $0).first { $0.repo == repo } }
    }

    /// The checkout that the window shows wins over the one it showed before, and both over the home checkout.
    public func root(of repo: String, shown: String?, kept: String?) -> String {
        let trees = worktrees.filter { $0.repo == repo }
        return (worktree(of: repo, at: shown) ?? worktree(of: repo, at: kept) ?? trees.first(where: \.current) ?? trees.first(where: \.main))?.path ?? repo
    }

    public func worktree(id: String) -> Worktree? {
        worktrees.first { $0.id == id }
    }

    public func title(_ workspace: String) -> String {
        current.map { "\(workspace) ▸ \($0.name) ▾" } ?? workspace
    }

    public func load(retrying: Bool = false) async {
        generation += 1
        let mine = generation
        var delays = (retrying ? retryDelays : [])[...]
        while !(await fetch()) {
            guard let delay = delays.popFirst() else { return }
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled, mine == generation else { return }
        }
    }

    public func menuOpened() async {
        await load()
        await loadBranches()
    }

    public func loadBranches() async {
        if case .success(let value) = await run(CommandInvocation(id: Self.branchesCommand, args: .object([:]))) {
            branches = (value.arrayValue ?? []).compactMap(Branch.init)
        }
    }

    public func switchTo(repo: String, path: String) async {
        guard let tree = tree(repo: repo, path: path), !tree.current else { return }
        await send(Self.switchCommand, .object(["repo": .string(tree.repo), "path": .string(tree.path)]))
        await load()
    }

    public func create(_ branch: String, repo: String? = nil) async -> Worktree? {
        let branch = branch.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !branch.isEmpty else { return nil }
        var args: [String: JSONValue] = ["branch": .string(branch)]
        if let repo { args["repo"] = .string(repo) }
        guard let started = await send(Self.newCommand, .object(args)), let path = await finished(started) else { return nil }
        await load()
        return (repo ?? groups.first?.repo).flatMap { worktree(of: $0, at: checkout(holding: path)) }
    }

    public func remove(repo: String, path: String) async {
        switch await run(CommandInvocation(id: Self.removePromptCommand, args: .object(["repo": .string(repo), "path": .string(path)]))) {
        case .success(let value):
            guard let prompt = WorktreePrompt(value) else { return }
            await ask(prompt)
        case .failure(let failure):
            report(failure.commandText)
        }
    }

    public func receive(_ event: BusEvent) async {
        if event.topic == Self.outcomeTopic, event.source == Self.source {
            let fields = event.payload.objectValue ?? [:]
            if let message = fields["message"]?.stringValue, !message.isEmpty { report(message) }
            if let prompt = fields["confirm"].flatMap(WorktreePrompt.init) { await ask(prompt) }
        }
        await load()
    }

    private func ask(_ prompt: WorktreePrompt) async {
        guard prompt.command == Self.removeCommand, await confirm(prompt) else { return }
        await send(prompt.command, prompt.args)
    }

    private func tree(repo: String, path: String) -> Worktree? {
        worktrees.first { $0.repo == repo && $0.path == path }
    }

    @discardableResult
    private func fetch() async -> Bool {
        guard case .success(let value) = await run(CommandInvocation(id: Self.listCommand, args: .object([:]))) else { return false }
        worktrees = (value.arrayValue ?? []).compactMap(Worktree.init)
        await fetchCodeFolder()
        return true
    }

    private func fetchCodeFolder() async {
        if case .success(let value) = await run(CommandInvocation(id: Self.codeRootCommand, args: .object([:]))) {
            codeFolder = value.objectValue?["folder"]?.stringValue ?? ""
        }
    }

    @discardableResult
    private func send(_ id: String, _ args: JSONValue) async -> JSONValue? {
        switch await run(CommandInvocation(id: id, args: args)) {
        case .success(let reply): return reply
        case .failure(let failure):
            report(failure.commandText)
            return nil
        }
    }

    public static func follow(_ client: CoreClient, received: @escaping @MainActor (BusEvent) async -> Void) async {
        guard let events = try? await client.busEvents(pattern: topics) else { return }
        for await event in events where !event.workspace.isEmpty && [changedTopic, outcomeTopic, rootTopic].contains(event.topic) {
            await received(event)
        }
    }
}
