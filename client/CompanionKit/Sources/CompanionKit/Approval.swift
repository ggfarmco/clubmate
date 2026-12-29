import Foundation
import Observation

/// A command that waits for the word of the owner, as the computer sent it. Nothing of it is cut: the person allows exactly what is shown.
public struct Approval: Identifiable, Sendable, Equatable {
    public struct Fact: Identifiable, Sendable, Equatable {
        public let id: String
        public let value: String
    }

    public let id: String
    public let computer: String
    public let until: Date
    public let question: String
    public let facts: [Fact]
    public let args: [Fact]
    public let body: String?

    public init(_ params: JSONValue, from computer: ComputerInfo, now: Date = .now) throws {
        let request = try params.decode(ConfirmRequest.self)
        guard let id = request.id, let timeout = request.timeoutMs, request.fitsDisplay else { throw AdmissionProblem.denied }
        self.id = computer.id + "/" + id
        self.computer = computer.name
        until = now.addingTimeInterval(Double(timeout) / 1000)
        question = request.question
        func session(_ name: String, _ value: ConfirmSession?) -> Fact? {
            value.map { Fact(id: name, value: ConfirmRequest.clean([$0.title.isEmpty ? "untitled" : $0.title, $0.workspaceName, $0.id].filter { !$0.isEmpty }.joined(separator: " · "))) }
        }
        facts = [
            Fact(id: "Computer", value: ConfirmRequest.clean(computer.name)),
            Fact(id: "Workspace", value: request.workspaceName.isEmpty ? "none" : ConfirmRequest.clean(request.workspaceName)),
            Fact(id: "Command", value: ConfirmRequest.clean(request.command)),
            session("Session", request.session), session("From", request.from),
        ].compactMap(\.self)
        args = request.arguments.map { Fact(id: $0.name, value: $0.value) }
        body = request.displayBody.flatMap { $0.isEmpty ? nil : $0 }
    }
}

/// The commands that wait for an answer on this device, from all computers. One is shown at a time.
@MainActor
@Observable
public final class Approvals {
    public private(set) var waiting: [Approval] = []
    @ObservationIgnored private var answers: [String: CheckedContinuation<Bool, any Error>] = [:]

    public init() {}

    /// Ends with an error when the computer takes the question back, or its line ends: then nobody said a word.
    public func ask(_ approval: Approval) async throws -> Bool {
        try await withTaskCancellationHandler {
            try Task.checkCancellation()
            guard answers[approval.id] == nil else { throw AdmissionProblem.pending }
            return try await withCheckedThrowingContinuation {
                answers[approval.id] = $0
                waiting.append(approval)
            }
        } onCancel: {
            Task { @MainActor in self.end(approval.id, .failure(CancellationError())) }
        }
    }

    public func answer(_ id: String, allow: Bool) { end(id, .success(allow)) }

    private func end(_ id: String, _ result: Result<Bool, any Error>) {
        waiting.removeAll { $0.id == id }
        answers.removeValue(forKey: id)?.resume(with: result)
    }
}
