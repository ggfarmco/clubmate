import AppKit
import Observation

import ClubmateClient
import ClubmateKit

/// The computers of the windows: this Mac and each one that it is paired with. The loss of one line changes nothing on the others.
/// The key of a workspace names its computer, so each call goes to the host that owns the workspace and never to another one.
@MainActor
@Observable
final class HostRegistry {
    let store: ComputerStore
    let identity: DeviceIdentity
    let policy: HostPolicy
    let joining: Joining
    let local: ClientHost
    let shelf: HostShelf
    private(set) var remotes: [ClientHost] = []
    /// Gives a new host its way to the windows.
    @ObservationIgnored var wire: ((ClientHost) -> Void)?
    /// The pairings of these are gone.
    @ObservationIgnored var gone: ((Set<String>) -> Void)?
    @ObservationIgnored private var started = false

    init(paths: ClubmatePaths) {
        let folder = paths.state.appending(path: "client")
        shelf = HostShelf(folder: folder)
        local = ClientHost(paths: paths, shelf: shelf)
        store = ComputerStore(file: folder.appending(path: "computers.json"), vault: Self.vault(paths, folder))
        identity = .stable(defaults: TestMode.defaults, name: ChannelWords.thisMac, model: "Mac")
        policy = TestMode.current ? .tailnetAndLoopback : .tailnet
        joining = Joining(store: store, identity: identity, device: .mac, policy: policy)
    }

    private static func vault(_ paths: ClubmatePaths, _ folder: URL) -> any TokenVault {
        #if DEBUG
        if TestMode.current { return TestTokenVault(file: folder.appending(path: "test-tokens.json")) }
        #endif
        // A nightly and a development build have pairings of their own.
        return KeychainTokenVault(service: "com.clubmate.app.token" + (paths.flavor == "release" ? "" : "." + paths.flavor))
    }

    var all: [ClientHost] { [local] + remotes }

    /// Nil when the pairing with the computer of the key is gone.
    func host(_ key: String) -> ClientHost? {
        guard let computer = WorkspaceKey(key).computer else { return local }
        return remotes.first { $0.remote == computer }
    }

    func screens(_ key: String) -> WorkspaceScreens? { host(key)?.screens(WorkspaceKey(key).workspace) }
    func queue(_ key: String) -> [QueuedAction] { host(key)?.queue(WorkspaceKey(key).workspace) ?? [] }

    /// A file of pairings that cannot be read says nothing: its windows stay.
    func knows(_ key: String) -> Bool { host(key) != nil || !store.isRead }

    func start() {
        shelf.warn()
        started = true
        for host in all { host.start() }
        joining.admitted = { [weak self] in self?.replace($0) }
        joining.resume()
        NotificationCenter.default.addObserver(forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main) { [joining] _ in
            MainActor.assumeIsolated { joining.resume() }
        }
        #if DEBUG
        TestPairing.run(self)
        #endif
    }

    /// Brings the hosts to the pairings that the store has now. Call it after a pairing, a new pairing or a removal.
    func sync() {
        guard store.isRead || store.read() else { return }
        let paired = store.computers
        let old = remotes.filter { host in !paired.contains { $0.id == host.remote } }
        remotes.removeAll { host in old.contains { $0 === host } }
        for host in old { host.end() }
        for computer in paired where !remotes.contains(where: { $0.remote == computer.id }) {
            // A Mac that is paired with itself has its workspaces already.
            guard computer.id != local.computer else { continue }
            let host = ClientHost(computer, store: store, identity: identity, policy: policy, shelf: shelf)
            wire?(host)
            remotes.append(host)
            if started { host.start() }
        }
        if !old.isEmpty { gone?(Set(old.compactMap(\.remote))) }
    }

    /// Ends the line and starts a new one with the pairing that the store has now.
    func replace(_ computer: String) {
        guard let index = remotes.firstIndex(where: { $0.remote == computer }) else { return sync() }
        remotes.remove(at: index).end()
        sync()
    }
}

#if DEBUG
/// A test run has no Keychain. Its tokens stay in the state folder of the test.
private struct TestTokenVault: TokenVault {
    let file: URL

    private var tokens: [String: String] { (try? JSONDecoder().decode([String: String].self, from: Data(contentsOf: file))) ?? [:] }

    func token(for computerID: String) -> String? { tokens[computerID] }
    func setToken(_ token: String, for computerID: String) throws { try save(tokens.merging([computerID: token]) { $1 }) }
    func removeToken(for computerID: String) throws { try save(tokens.filter { $0.key != computerID }) }

    private func save(_ tokens: [String: String]) throws {
        try JSONEncoder().encode(tokens).write(to: file, options: .atomic)
    }
}

/// A test run gets its pairings by links: Connections is another screen.
@MainActor
private enum TestPairing {
    static func run(_ hosts: HostRegistry) {
        guard TestMode.current, let links = ProcessInfo.processInfo.environment["CLUBMATE_TEST_PAIR"] else { return }
        Task {
            for text in links.split(separator: " ") {
                do {
                    guard let url = URL(string: String(text)) else { continue }
                    let link = try PairingLink.parse(url, policy: .tailnetAndLoopback)
                    guard hosts.store.trust(for: link.computerID) == nil else { continue }
                    if link.kind == .person {
                        if hosts.joining.wait(for: link) == nil { _ = try await hosts.joining.join(hosts.joining.look(link)) }
                        continue
                    }
                    _ = try await link.pair(in: hosts.store, identity: hosts.identity, device: .mac, policy: hosts.policy)
                    hosts.sync()
                } catch {
                    clientLog.error("the test pairing failed: \(error)")
                }
            }
        }
    }
}
#endif
