import Foundation
import XCTest

import ClubmateProtocol

@testable import ClubmateKit

@MainActor
final class CaptureCallerTests: XCTestCase {
    private let thought = CaptureThought(text: "Look at the queue", kind: .session, worktree: "/repo")

    private func caller(connected: Bool = true, limit: Duration = .seconds(5), run: @escaping CaptureCaller.Run) -> CaptureCaller {
        CaptureCaller(run: run, connected: { connected }, worktree: { "/repo" }, limit: limit)
    }

    func testAnAnswerSaysWhetherTheThoughtIsThereRefusedOrUnknown() async {
        let answers: [(Result<JSONValue, ClubmateError>, CaptureOutcome)] = [
            (.success(.object(["session": .string("agt_1")])), .sent(.object(["session": .string("agt_1")]))),
            (.failure(.rpc(code: -32012, message: "plugin agents unavailable")), .refused("Agents is not running")),
            (.failure(.rpc(code: -32000, message: "the board has no agents")), .refused("the board has no agents")),
            (.failure(.outcomeUnknown("the plugin stopped")), .unknown),
            (.failure(.protocolError("connection closed")), .unknown),
        ]
        for (answer, outcome) in answers {
            var sent: [CommandInvocation] = []
            let got = await caller { sent.append($0); return answer }.deliver(thought)
            XCTAssertEqual(got, outcome)
            XCTAssertEqual(sent.map(\.id), ["agents.new"])
            XCTAssertEqual(sent.first?.args["session"], .string(thought.session))
        }
    }

    func testASessionSentBeforeTheRowsAnswerStartsOnTheScreenOrWhereAgentsSays() async throws {
        for (screen, asked, worktree) in [("/repo", ["agents.new"], "/repo"), (nil, ["agents.place", "agents.new"], "/selected")] as [(String?, [String], String)] {
            var sent: [CommandInvocation] = []
            let defaults = try XCTUnwrap(UserDefaults(suiteName: UUID().uuidString))
            let store = CaptureDraftStore(defaults: defaults, workspace: "ws_1")
            defer { store.remove() }
            let model = CaptureCaller(run: { call in
                guard call.id != CaptureAsk.propose else { return .success(.null) }
                sent.append(call)
                return .success(.object(["worktree": .string("/selected"), "session": .string("agt_1")]))
            }, connected: { true }, worktree: { screen }).model(store)
            model.opened()
            model.text = "Look at the queue"
            model.pick(.session)
            model.submit()
            for _ in 0..<2000 where model.sent.isEmpty { await Task.yield() }
            XCTAssertEqual(Array(sent.map(\.id).prefix(asked.count)), asked)
            XCTAssertEqual(sent.first { $0.id == "agents.new" }?.args["worktree"], .string(worktree))
        }
    }

    func testNoConnectionRefusesAndSendsNothing() async {
        let got = await caller(connected: false) { _ in XCTFail("sent"); return .success(.null) }.deliver(thought)
        XCTAssertEqual(got, .refused("core is not running"))
    }

    func testAnAnswerThatDoesNotComeIsUnknownAfterTheLimit() async {
        let got = await caller(limit: .milliseconds(50)) { _ in
            try? await Task.sleep(for: .seconds(60))
            return .success(.null)
        }.deliver(thought)
        XCTAssertEqual(got, .unknown)
    }

    func testADraftComesBackInItsWorkspaceOnly() throws {
        let suite = "captureCallerTests"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let store = CaptureDraftStore(defaults: defaults, workspace: "ws_1")
        var draft = CaptureDraft()
        draft.text = "Half a thought"
        draft.queue = [thought]
        store.save(draft)

        XCTAssertEqual(store.load(), draft)
        XCTAssertEqual(CaptureDraftStore(defaults: defaults, workspace: "ws_2").load(), CaptureDraft())
        store.remove()
        XCTAssertEqual(store.load(), CaptureDraft())
    }

    func testTheCoreSaysWhenAPluginStoppedDuringTheCall() async throws {
        let base = try TestCore.makeTempDir()
        defer { try? FileManager.default.removeItem(at: base) }
        let paths = ClubmatePaths(state: base.appending(path: "state"), runtime: base.appending(path: "run"))
        for dir in [paths.runtime, paths.sessionsSocketDir] {
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        }
        let core = try ScriptedCore(path: paths.coreSocket.path(percentEncoded: false)) { method in
            let data = method == "command.list" ? #","data":{"plugin":"agents","reason":"unknown"}"# : #","data":{"plugin":"agents"}"#
            return #""error":{"code":-32012,"message":"plugin agents unavailable"\#(data)}"#
        }
        defer { withExtendedLifetime(core) {} }
        let client = CoreClient(connection: try await RPCConnection.connect(paths: paths))

        await XCTAssertThrowsErrorAsync(try await client.commandList(), .outcomeUnknown("plugin agents unavailable"))
        await XCTAssertThrowsErrorAsync(try await client.pluginList(), .rpc(code: -32012, message: "plugin agents unavailable"))
        await client.close()
    }

    private func XCTAssertThrowsErrorAsync<T>(_ call: @autoclosure () async throws -> T, _ expected: ClubmateError) async {
        do {
            _ = try await call()
            XCTFail("no error")
        } catch {
            XCTAssertEqual(error as? ClubmateError, expected)
        }
    }
}
