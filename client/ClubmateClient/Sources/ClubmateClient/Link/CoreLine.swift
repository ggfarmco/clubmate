import Foundation
import Synchronization

import ClubmateProtocol

public actor CoreLine: CoreChannel {
    public static let callTimeout: Duration = .seconds(20)
    static let pingMethod = "core.ping"
    static let signInMethod = "client.sign-in"
    static let deniedCode = -32014
    static let invalidCode = -32602
    static let updated = "updated"
    static let noMethodCode = -32601
    static let openMethod = "ui.open"
    static let closeMethod = "ui.close"
    private static let nap: TimeInterval = 3
    private static let batch = 64 << 10
    private static let slice = 128 << 10
    private static let clock = SuspendingClock()

    public nonisolated let notifications: AsyncStream<ChannelNotification>
    nonisolated let hostKey: Data?
    private nonisolated let heard = Mutex(Date.now)

    private struct Call {
        let method: String
        let answer: CheckedContinuation<JSONValue, any Error>
    }

    private struct Item {
        let id: Int?
        let bytes: Data
    }

    private let carrier: any LineCarrier
    private let notify: AsyncStream<ChannelNotification>.Continuation
    private let wakes: AsyncStream<Void>
    private let wake: AsyncStream<Void>.Continuation
    private var calls: [Int: Call] = [:]
    /// The opens that nobody waits for any more: the core can still answer them, and then this line closes what they opened.
    private var late: Set<Int> = []
    private var queue: [Item] = []
    private var last = 0
    private var ping: Int?
    private var closed = false
    private var lines = LineSplitter()
    private var liveness: Liveness
    private let born = ContinuousClock.now
    private var awakeAt = Date.now
    private var doubtful = false

    public typealias ConfirmationHandler = @Sendable (JSONValue) async throws -> Bool
    private let remote: Bool
    private var handler: ConfirmationHandler?
    private var signingIn = false
    private var advertised = false
    private enum Readiness { case waiting, admitted, retired }
    private nonisolated let readiness = Mutex(Readiness.waiting)

    nonisolated func admitConfirmation() {
        readiness.withLock { if $0 == .waiting { $0 = .admitted } }
    }

    nonisolated func retire() {
        readiness.withLock { $0 = .retired }
        Task { await close() }
    }

    private nonisolated var admitted: Bool { readiness.withLock { $0 == .admitted } }
    private var pending: (id: String, task: Task<Void, Never>, timer: Task<Void, Never>)?

    init(_ carrier: any LineCarrier, remote: Bool = false) {
        self.remote = remote
        self.carrier = carrier
        hostKey = carrier.hostKey
        liveness = Liveness(at: Self.clock.now)
        (notifications, notify) = AsyncStream.makeStream()
        (wakes, wake) = AsyncStream.makeStream(bufferingPolicy: .bufferingNewest(1))
    }

    public func call(_ method: String, _ params: JSONValue) async throws -> JSONValue {
        try await call(method, params, timeout: Self.callTimeout)
    }

    public func call(_ method: String, _ params: JSONValue, timeout: Duration) async throws -> JSONValue {
        guard !closed, !Task.isCancelled, let bytes = try? Self.encode(Request(id: last + 1, method: method, params: params)) else { throw ChannelError.notSent }
        last += 1
        let id = last
        let timer = Task {
            guard (try? await Task.sleep(for: timeout)) != nil else { return }
            giveUp(id)
        }
        defer { timer.cancel() }
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { answer in
                calls[id] = Call(method: method, answer: answer)
                put(Item(id: id, bytes: bytes))
            }
        } onCancel: {
            Task { await self.giveUp(id) }
        }
    }

    func settle() async {
        while !calls.isEmpty, (try? await Task.sleep(for: .milliseconds(50))) != nil {}
    }

    public func close() {
        carrier.close()
        finish()
    }

    public var readyForConfirmation: Bool { !closed && handler != nil }

    public func installConfirmationHandler(_ handler: @escaping @Sendable (JSONValue) async throws -> Bool) throws {
        guard remote, !closed, !signingIn, self.handler == nil else { throw AdmissionProblem.pending }
        self.handler = handler
    }

    func signIn(_ app: ClientApp, timeout: Duration) async throws -> ClientSignedIn {
        guard !signingIn, !closed else { throw AdmissionProblem.denied }
        signingIn = true
        guard !app.caps.contains(ClientProtocol.uiConfirm) || readyForConfirmation else { throw AdmissionProblem.pending }
        do {
            let answer = try await call(Self.signInMethod, .encoding(ClientSignIn(app: app)), timeout: timeout).decode(ClientSignedIn.self)
            advertised = readyForConfirmation && app.caps.contains(ClientProtocol.uiConfirm)
            return answer
        } catch ChannelError.refused(Self.deniedCode, let reason, _) {
            throw reason == Self.updated ? LinkFailure.appTooOld : .closed
        } catch ChannelError.refused(Self.noMethodCode, _, _) {
            throw LinkFailure.computerTooOld
        } catch ChannelError.refused(_, _, let message) {
            throw LinkFailure.other(message)
        } catch is ChannelError {
            throw closed ? LinkFailure.closed : .silent(Int(timeout.components.seconds))
        }
    }

    nonisolated var lastHeard: Date {
        heard.withLock { $0 }
    }

    func hurry() {
        liveness.hurry(at: Self.clock.now)
    }

    func run() async -> LinkFailure {
        let failure = await withTaskGroup(of: LinkFailure.self) { group in
            group.addTask { await self.read() }
            group.addTask { await self.write() }
            group.addTask { await self.watch() }
            let first = await group.next() ?? .closed
            carrier.close()
            group.cancelAll()
            return first
        }
        finish()
        return failure
    }

    private func read() async -> LinkFailure {
        do {
            for try await bytes in carrier.incoming {
                wakeUp()
                liveness.hear(at: Self.clock.now)
                if !doubtful { heard.withLock { $0 = .now } }
                for line in lines.feed(bytes) { receive(line) }
            }
            return .closed
        } catch {
            return error as? LinkFailure ?? .closed
        }
    }

    private func write() async -> LinkFailure {
        for await _ in wakes {
            while !queue.isEmpty {
                let (bytes, ids) = take()
                var rest = bytes[...]
                do {
                    while !rest.isEmpty {
                        let piece = rest.prefix(Self.slice)
                        rest = rest.dropFirst(piece.count)
                        liveness.startSending(at: Self.clock.now)
                        try await carrier.send(Data(piece))
                        liveness.finishSending(at: Self.clock.now, ping: rest.isEmpty && ping.map(ids.contains) ?? false)
                    }
                } catch {
                    return error as? LinkFailure ?? .closed
                }
            }
        }
        return .closed
    }

    private func watch() async -> LinkFailure {
        while !Task.isCancelled {
            if remote, ContinuousClock.now - born >= TunnelTransport.channelLifetime { return .closed }
            wakeUp()
            let now = Self.clock.now
            switch liveness.step(at: now) {
            case .dead:
                return .silent(Int(liveness.limit.components.seconds))
            case .ping:
                last += 1
                ping = last
                guard let bytes = try? Self.encode(Request(id: last, method: Self.pingMethod, params: .object([:]))) else { return .closed }
                put(Item(id: last, bytes: bytes))
            case .wait(let pause):
                try? await Task.sleep(for: pause, clock: Self.clock)
            }
        }
        return .closed
    }

    private func wakeUp() {
        defer { awakeAt = .now }
        guard Date.now.timeIntervalSince(awakeAt) > Self.nap else { return }
        doubtful = true
        ping = nil
        liveness.restart(at: Self.clock.now)
    }

    private func put(_ item: Item) {
        queue.append(item)
        wake.yield()
    }

    private func take() -> (Data, Set<Int>) {
        var bytes = Data()
        var count = 0
        for item in queue {
            guard count == 0 || bytes.count + item.bytes.count <= Self.batch else { break }
            bytes += item.bytes
            count += 1
        }
        let ids = Set(queue.prefix(count).compactMap(\.id))
        queue.removeFirst(count)
        return (bytes, ids)
    }

    private func giveUp(_ id: Int) {
        guard let call = calls.removeValue(forKey: id) else { return }
        guard let index = queue.firstIndex(where: { $0.id == id }) else {
            if call.method == Self.openMethod { late.insert(id) }
            call.answer.resume(throwing: ChannelError.lost)
            return
        }
        if call.method == Self.closeMethod { return call.answer.resume(throwing: ChannelError.lost) }
        queue.remove(at: index)
        call.answer.resume(throwing: ChannelError.notSent)
    }

    private func closeLate(_ opened: Any?) {
        guard let sub = (opened as? [String: Any])?["sub"] as? String, let bytes = try? Self.encode(Request(id: last + 1, method: Self.closeMethod, params: .object(["subscription": .string(sub)]))) else { return }
        last += 1
        put(Item(id: last, bytes: bytes))
    }

    private func finish() {
        guard !closed else { return }
        readiness.withLock { $0 = .retired }
        closed = true
        handler = nil
        cancelConfirmation()
        for id in calls.keys { giveUp(id) }
        queue = []
        notify.finish()
        wake.finish()
    }

    private func receive(_ line: Data) {
        guard let fields = (try? JSONSerialization.jsonObject(with: line)) as? [String: Any] else { return }
        let id = fields["id"] as? NSNumber
        if let id {
            guard CFGetTypeID(id) != CFBooleanGetTypeID(), NSNumber(value: id.intValue) == id else { return }
        } else if fields["id"] != nil { return }
        if let method = fields["method"] as? String {
            if let id {
                if method == ClientProtocol.uiConfirm, advertised, admitted, let handler,
                   let params = fields["params"] as? [String: Any],
                   let key = params["id"] as? String, !key.isEmpty,
                   let command = params["command"] as? String, !command.isEmpty,
                   params["args"] != nil, let ms = params["timeoutMs"] as? Int, (1...60000).contains(ms),
                   pending == nil {
                    confirm(id.intValue, key, JSONValue(plain: params), ms, handler)
                    return
                }
                guard let bytes = try? Self.encode(Refusal(id: id.intValue)) else { return }
                put(Item(id: nil, bytes: bytes))
            } else {
                if method == "ui.confirm.cancelled" {
                    if let key = (fields["params"] as? [String: Any])?["id"] as? String, key == pending?.id {
                        cancelConfirmation()
                    }
                    return
                }
                notify.yield(ChannelNotification(method: method, params: JSONValue(plain: fields["params"])))
            }
            return
        }
        guard let id = id?.intValue else { return }
        if id == ping {
            ping = nil
            doubtful = false
            heard.withLock { $0 = .now }
            liveness.answer()
            return
        }
        guard let answer = calls.removeValue(forKey: id)?.answer else {
            if late.remove(id) != nil { closeLate(fields["result"]) }
            return
        }
        guard let error = fields["error"] as? [String: Any] else {
            answer.resume(returning: JSONValue(plain: fields["result"]))
            return
        }
        let data = error["data"] as? [String: Any]
        answer.resume(throwing: ChannelError.refused(code: (error["code"] as? NSNumber)?.intValue ?? 0, reason: data?["reason"] as? String, message: (data?["message"] ?? error["message"]) as? String ?? ""))
    }

    private func cancelConfirmation() {
        pending?.task.cancel()
        pending?.timer.cancel()
        pending = nil
    }

    private func confirm(_ rpc: Int, _ key: String, _ params: JSONValue, _ ms: Int, _ handler: @escaping ConfirmationHandler) {
        let until = ContinuousClock.now + .milliseconds(ms)
        let task = Task { [weak self] in
            guard !Task.isCancelled else { return }
            guard self?.admitted == true else { return }
            let approved = try? await handler(params)
            guard !Task.isCancelled else { return }
            await self?.answer(rpc, approved, expired: .now >= until)
        }
        let timer = Task { [weak self] in
            do { try await Task.sleep(until: until, clock: .continuous) } catch { return }
            guard !Task.isCancelled else { return }
            await self?.answer(rpc, nil, expired: true)
        }
        pending = (key, task, timer)
    }

    private func answer(_ rpc: Int, _ approved: Bool?, expired: Bool) {
        guard !Task.isCancelled, admitted else { return }
        cancelConfirmation()
        let reason = expired ? "approval timed out" : approved == nil ? "no app to approve" : ""
        let result: JSONValue = .object(["approved": .bool(!expired && approved == true), "reason": .string(reason)])
        if !closed, let bytes = try? Self.encode(Reply(id: rpc, result: result)) {
            put(Item(id: nil, bytes: bytes))
        }
    }

    private struct Reply: Encodable {
        let jsonrpc = "2.0"
        let id: Int
        let result: JSONValue
    }

    private struct Request: Encodable {
        var jsonrpc = "2.0"
        let id: Int
        let method: String
        let params: JSONValue
    }

    private struct Refusal: Encodable {
        struct Reason: Encodable {
            var code = CoreLine.noMethodCode
            var message = "method not found"
        }

        var jsonrpc = "2.0"
        let id: Int
        var error = Reason()
    }

    private static func encode(_ value: some Encodable) throws -> Data {
        try JSONEncoder().encode(value) + [0x0A]
    }
}

struct LineSplitter: Sendable {
    private var rest = Data()

    mutating func feed(_ bytes: Data) -> [Data] {
        var pieces = bytes.split(separator: 0x0A, omittingEmptySubsequences: false)
        let tail = pieces.removeLast()
        guard !pieces.isEmpty else {
            rest += tail
            return []
        }
        let first = rest + pieces[0]
        rest = Data(tail)
        return ([first] + pieces.dropFirst().map { Data($0) }).filter { !$0.isEmpty }
    }
}

extension JSONValue {
    init(plain value: Any?) {
        switch value {
        case let text as String: self = .string(text)
        case let number as NSNumber: self = CFGetTypeID(number) == CFBooleanGetTypeID() ? .bool(number.boolValue) : .number(number.doubleValue)
        case let list as [Any]: self = .array(list.map { JSONValue(plain: $0) })
        case let fields as [String: Any]: self = .object(fields.mapValues { JSONValue(plain: $0) })
        default: self = .null
        }
    }
}
