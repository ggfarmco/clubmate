import Foundation
import Observation

public enum VoiceModeEvent: Sendable, Equatable {
    case interrupted
    case inputMuted(Bool)
    case routeChanged
}

public enum VoiceModeNotice: Sendable, Equatable {
    case linkLost
}

public enum VoiceModeSound: Sendable, Equatable {
    case sent, replyReady, asleep, error
}

public struct VoiceModeLine: Sendable, Equatable, Identifiable {
    public enum Side: Sendable, Equatable {
        case user, agent
    }

    public let id: Int
    public let side: Side
    public let text: String
}

@MainActor
public protocol VoiceModeCapture: AnyObject {
    func permission() async -> VoicePermission
    func startConversation(onChunk: @escaping @MainActor (Data) -> Void, onEvent: @escaping @MainActor (VoiceModeEvent) -> Void) throws
    func stopConversation() async
    func setInputMuted(_ muted: Bool)
    func headphones() -> Bool
}

@MainActor
public protocol VoiceModeSink: AnyObject {
    func start(rate: Int)
    func play(_ pcm: Data)
    var positionMs: Int { get }
    func finish(onEnd: @escaping @MainActor () -> Void)
    func hold()
    func resume()
    func stop()
}

@MainActor
@Observable
public final class VoiceMode {
    public enum Status: Equatable, Sendable {
        case off, starting, on, linkLost
    }

    public typealias Runner = @MainActor (String) -> (any CommandRunner)?
    public typealias Sleep = @Sendable (Duration) async throws -> Void

    public static let conversationTopic = "voice.conversation-changed"
    public static let micDeniedMessage = "Microphone access is off — Settings → Privacy & Security → Microphone"
    public static let unavailableMessage = "Voice detection is not available on this phone"
    public static let linkGrace: Duration = .seconds(30)
    public static let holdGrace: TimeInterval = 3
    static let unknownUtterance = "unknown utterance"

    public private(set) var status: Status = .off
    public private(set) var conversation: VoiceConversation?
    public private(set) var muted = false
    public private(set) var failure: String?
    public private(set) var computer: String?
    public private(set) var workspace: String?
    public private(set) var log: [VoiceModeLine] = []
    public private(set) var partial = ""
    public private(set) var firstRunSeen = false

    @ObservationIgnored private let runner: Runner
    @ObservationIgnored private let capture: VoiceModeCapture
    @ObservationIgnored private let sink: VoiceModeSink
    @ObservationIgnored private let makeGate: @MainActor () -> VoiceGate?
    @ObservationIgnored private let makeEncoder: @MainActor () -> OpusEncoder?
    @ObservationIgnored private let device: String
    @ObservationIgnored private let sleep: Sleep
    @ObservationIgnored private let uptime: @MainActor () -> TimeInterval
    @ObservationIgnored private let notify: @MainActor (VoiceModeNotice) -> Void
    @ObservationIgnored private let sound: @MainActor (VoiceModeSound) -> Void
    @ObservationIgnored private var lines = 0
    @ObservationIgnored private var loggedSpeech: String?
    @ObservationIgnored private var gate: VoiceGate?
    @ObservationIgnored private var encoder: OpusEncoder?
    @ObservationIgnored private var chain: Task<Void, Never>?
    @ObservationIgnored private var linkTask: Task<Void, Never>?
    @ObservationIgnored private var holdTask: Task<Void, Never>?
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var session = 0
    @ObservationIgnored private var capturing = false
    @ObservationIgnored private var micOpen = false
    @ObservationIgnored private var utterance: String?
    @ObservationIgnored private var opening = false
    @ObservationIgnored private var packs = false
    @ObservationIgnored private var seq = 0
    @ObservationIgnored private var pending = Data()
    @ObservationIgnored private var playback: Playback?
    @ObservationIgnored private var reportedHeadphones: Bool?
    @ObservationIgnored private var heldAt: TimeInterval = 0
    @ObservationIgnored private var heldSeen = false
    @ObservationIgnored private var linkUp = true
    @ObservationIgnored private var finishedSpeech: String?

    public init(
        runner: @escaping Runner,
        capture: VoiceModeCapture,
        sink: VoiceModeSink,
        device: String,
        gate: @escaping @MainActor () -> VoiceGate? = { SileroVAD().map { VoiceGate(model: $0) } },
        encoder: @escaping @MainActor () -> OpusEncoder? = { OpusEncoder() },
        sleep: @escaping Sleep = { try await Task.sleep(for: $0) },
        uptime: @escaping @MainActor () -> TimeInterval = { ProcessInfo.processInfo.systemUptime },
        notify: @escaping @MainActor (VoiceModeNotice) -> Void = { _ in },
        sound: @escaping @MainActor (VoiceModeSound) -> Void = { _ in }
    ) {
        self.sound = sound
        self.runner = runner
        self.capture = capture
        self.sink = sink
        self.device = device
        makeGate = gate
        makeEncoder = encoder
        self.sleep = sleep
        self.uptime = uptime
        self.notify = notify
    }

    public var running: Bool {
        status == .on || status == .starting
    }

    public var speaking: Bool {
        playback != nil
    }

    public func start(computer: String, workspace: String, session: String) async {
        guard status == .off else { return }
        guard let gate = makeGate() else {
            failure = Self.unavailableMessage
            return
        }
        switch await capture.permission() {
        case .granted:
            break
        case .denied:
            failure = Self.micDeniedMessage
            return
        case .prompted:
            return
        }
        guard status == .off else { return }
        failure = nil
        self.gate = gate
        self.computer = computer
        self.workspace = workspace
        self.session += 1
        status = .starting
        let result = await call("voice.conversation-set", ["on": .bool(true), "workspace": .string(workspace), "session": .string(session), "device": .string(device)])
        guard status == .starting else { return }
        if case .failure(let error) = result {
            failure = Self.message(error)
            status = .off
            return
        }
        status = .on
        await refresh()
    }

    public func stop() async {
        guard status != .off else { return }
        if let target = workspace {
            _ = await call("voice.conversation-set", ["on": .bool(false), "workspace": .string(target), "device": .string(device)])
        }
        await end(.off)
    }

    public func handle(_ signal: ConnectionSignal, from computer: String) {
        guard computer == self.computer, status != .off else { return }
        switch signal {
        case .online:
            Task { await refresh() }
        case .event(let event):
            guard event.topic == Self.conversationTopic, event.payload["workspace"]?.stringValue == workspace else { return }
            Task { await refresh() }
        }
    }

    public func link(online: Bool) {
        guard status == .on || status == .linkLost else { return }
        linkUp = online
        linkTask?.cancel()
        linkTask = nil
        if online {
            Task { await refresh() }
            return
        }
        guard status == .on else { return }
        let id = session
        linkTask = Task { [weak self, sleep] in
            try? await sleep(Self.linkGrace)
            guard !Task.isCancelled, let self, self.session == id, self.status == .on, !self.linkUp else { return }
            await self.end(.linkLost)
            self.notify(.linkLost)
        }
    }

    public func continueAfterLoss() {
        guard status == .linkLost, let conversation else { return }
        status = .on
        apply(conversation)
        Task { await refresh() }
    }

    public func setMuted(_ value: Bool) {
        guard status == .on else { return }
        capture.setInputMuted(value)
        mute(value)
    }

    public var quiet: Bool {
        conversation?.quiet == true
    }

    public var quietAvailable: Bool {
        computer.flatMap(runner)?.supports(ComputerConnection.voiceQuietCommand) ?? false
    }

    public func setQuiet(_ value: Bool) {
        guard status == .on, quietAvailable else { return }
        enqueue { [weak self] in
            guard let self else { return }
            switch await self.call(ComputerConnection.voiceQuietCommand, ["quiet": .bool(value)]) {
            case .success(let state):
                if let next = try? state.decode(VoiceConversation.self) { self.apply(next) }
            case .failure(let error):
                self.failure = Self.message(error)
            }
        }
    }

    public func wake() {
        setMuted(false)
    }

    public func refresh() async {
        guard status != .off, status != .starting || computer != nil else { return }
        generation += 1
        let mine = generation
        let id = session
        guard case .success(let value) = await call("voice.conversation", [:]), mine == generation, id == session, status != .off,
              let next = try? value.decode(VoiceConversation.self) else { return }
        apply(next)
    }

    private func apply(_ next: VoiceConversation) {
        let owned = next.on && next.owner == .phone && next.ownerDevice == device && next.workspace == workspace
        let previous = conversation
        conversation = next
        if owned { record(next, after: previous) }
        guard owned else {
            Task { await end(.off) }
            return
        }
        guard status == .on else { return }
        muted = next.muted
        if next.phase == .asleep {
            Task { await release() }
            return
        }
        startCapture()
        applySpeech(next)
        applyMic(next)
    }

    private func record(_ next: VoiceConversation, after previous: VoiceConversation?) {
        if previous?.session != next.session {
            log = []
            loggedSpeech = nil
            partial = ""
        }
        if next.turn != previous?.turn { partial = "" }
        if let previous, previous.on, previous.session == next.session {
            let quiet = next.phase != .speaking && !speaking
            if next.sent > previous.sent {
                append(.user, next.said ?? partial)
                partial = ""
                firstRunSeen = true
                if quiet { sound(.sent) }
            }
            if next.chime > previous.chime, quiet { sound(.replyReady) }
            if previous.phase != .asleep, next.phase == .asleep, quiet { sound(.asleep) }
            if (previous.error ?? "").isEmpty, !(next.error ?? "").isEmpty, quiet { sound(.error) }
        }
        if let speech = next.speech, speech.id != loggedSpeech {
            loggedSpeech = speech.id
            append(.agent, speech.text)
        }
    }

    private func append(_ side: VoiceModeLine.Side, _ text: String) {
        guard !text.isEmpty else { return }
        lines += 1
        log = Array((log + [VoiceModeLine(id: lines, side: side, text: text)]).suffix(40))
    }

    private func applySpeech(_ next: VoiceConversation) {
        let wanted = next.phase == .speaking ? next.speech?.id : nil
        guard let playback else {
            if let wanted, wanted != finishedSpeech { begin(wanted) }
            return
        }
        guard playback.speech == wanted else {
            stopPlayback()
            if let wanted, wanted != finishedSpeech { begin(wanted) }
            return
        }
        if next.hold {
            heldSeen = true
            if !playback.held {
                heldAt = uptime()
                hold(playback)
            }
        } else if playback.held, heldSeen || uptime() - heldAt >= Self.holdGrace {
            playback.resume()
        }
    }

    private func applyMic(_ next: VoiceConversation) {
        let open = (next.mic ?? next.listens) && !next.muted
        guard open else {
            micOpen = false
            drop()
            return
        }
        micOpen = true
        openUtterance()
    }

    private func drop() {
        utterance = nil
        pending = Data()
        encoder = nil
        gate?.reset()
    }

    private func startCapture() {
        guard !capturing else { return }
        do {
            try capture.startConversation(onChunk: { [weak self] pcm in self?.chunk(pcm) }, onEvent: { [weak self] event in self?.event(event) })
            capturing = true
            reportRoute()
        } catch {
            failure = error.localizedDescription
            Task { await stop() }
        }
    }

    private func release() async {
        stopPlayback()
        micOpen = false
        drop()
        guard capturing else { return }
        capturing = false
        await capture.stopConversation()
    }

    private func end(_ next: Status) async {
        linkTask?.cancel()
        linkTask = nil
        holdTask?.cancel()
        holdTask = nil
        session += 1
        generation += 1
        let wasOn = status != .off
        finishedSpeech = nil
        status = next
        if next == .off {
            conversation = nil
            computer = nil
            workspace = nil
            muted = false
            log = []
            partial = ""
            loggedSpeech = nil
            firstRunSeen = false
        }
        await release()
        guard wasOn else { return }
        reportedHeadphones = nil
    }

    private func event(_ event: VoiceModeEvent) {
        guard status == .on else { return }
        switch event {
        case .interrupted:
            stopPlayback()
            micOpen = false
            drop()
            Task { _ = await call("voice.conversation-mic", ["busy": .bool(true)]) }
        case .inputMuted(let value):
            mute(value)
        case .routeChanged:
            reportRoute()
        }
    }

    private func mute(_ value: Bool) {
        guard value != muted else { return }
        muted = value
        if value {
            micOpen = false
            drop()
        }
        Task { _ = await call("voice.conversation-mic", ["muted": .bool(value)]) }
    }

    private func reportRoute() {
        let headphones = capture.headphones()
        guard headphones != reportedHeadphones else { return }
        reportedHeadphones = headphones
        Task { _ = await call("voice.conversation-route", ["headphones": .bool(headphones)]) }
    }

    private func chunk(_ pcm: Data) {
        guard status == .on, micOpen, let gate else { return }
        for output in gate.feed(pcm) {
            switch output {
            case .onset:
                bargeIn()
            case .speech(let data):
                pending.append(data)
                if pending.count >= VoiceAudio.chunkBytes { flush(final: false) }
            case .speechEnded:
                flush(final: true)
            case .silence(let ms):
                flush(final: true)
                enqueue { await self.sendSilence(ms) }
            }
        }
    }

    private func flush(final: Bool) {
        guard !pending.isEmpty || final else { return }
        let batch = pending
        pending = Data()
        let id = session
        enqueue { await self.sendSpeech(batch, final: final, id) }
    }

    private func openUtterance() {
        guard utterance == nil, !opening else { return }
        opening = true
        let id = session
        let offered = makeEncoder()
        enqueue {
            defer { self.opening = false }
            var args: [String: JSONValue] = ["mode": .string(VoiceConversation.mode), "gate": .string(VoiceAudio.clientGate)]
            if offered != nil { args["format"] = .string(VoiceAudio.opusFormat) }
            let result = await self.call("voice.start", args, requestId: UUID().uuidString)
            guard case .success(let value) = result, let started = value["utterance"]?.stringValue else {
                if case .failure(let error) = result, !Self.busy(error) { self.failure = Self.message(error) }
                return
            }
            guard id == self.session, self.micOpen, self.status == .on else {
                _ = await self.call("voice.cancel", ["utterance": .string(started)])
                return
            }
            self.utterance = started
            self.seq = 0
            self.packs = value["format"]?.stringValue == VoiceAudio.opusFormat && offered != nil
            self.encoder = self.packs ? offered : nil
        }
    }

    private func sendSpeech(_ batch: Data, final: Bool, _ id: Int) async {
        guard id == session, let utterance else { return }
        var audio: [String: JSONValue]
        if packs {
            var packets = encoder?.encode(batch) ?? []
            if final {
                packets += encoder?.finish() ?? []
                encoder = makeEncoder()
            }
            guard !packets.isEmpty else { return }
            audio = ["opus": .array(packets.map { .string($0.base64EncodedString()) })]
        } else {
            guard !batch.isEmpty else { return }
            audio = ["pcm": .string(batch.base64EncodedString())]
        }
        audio["speech"] = .bool(true)
        await sendAudio(utterance, audio)
    }

    private func sendSilence(_ ms: Int) async {
        guard let utterance else { return }
        await sendAudio(utterance, ["silenceMs": .number(Double(ms)), "speech": .bool(false)])
    }

    private func sendAudio(_ id: String, _ fields: [String: JSONValue]) async {
        seq += 1
        var args = fields
        args["utterance"] = .string(id)
        args["seq"] = .number(Double(seq))
        var result = await call("voice.audio", args)
        if case .failure(let error) = result, Self.transient(error) {
            result = await call("voice.audio", args)
        }
        if case .success(let value) = result, let text = value["partial"]?.stringValue, utterance == id { partial = text }
        guard case .failure(let error) = result else { return }
        if Self.message(error).contains(Self.unknownUtterance), utterance == id {
            utterance = nil
            await refresh()
        }
    }

    private func bargeIn() {
        guard let playback, !playback.held, conversation?.barge == true else { return }
        heldAt = uptime()
        heldSeen = false
        hold(playback)
        let id = session
        holdTask?.cancel()
        holdTask = Task { [weak self, sleep] in
            try? await sleep(.seconds(Self.holdGrace))
            guard !Task.isCancelled, let self, self.session == id else { return }
            await self.refresh()
        }
    }

    private func hold(_ playback: Playback) {
        playback.hold()
        let position = playback.positionMs
        Task { _ = await call("voice.spoken", ["speech": .string(playback.speech), "positionMs": .number(Double(position)), "held": .bool(true)]) }
    }

    private func begin(_ speech: String) {
        let next = Playback(speech: speech, sink: sink, mode: self)
        playback = next
        heldSeen = false
        next.begin()
    }

    private func stopPlayback() {
        playback?.stop()
        playback = nil
    }

    fileprivate func finished(_ playback: Playback, position: Int, failed: Bool) async {
        guard self.playback === playback else { return }
        self.playback = nil
        finishedSpeech = playback.speech
        _ = await call("voice.spoken", ["speech": .string(playback.speech), "positionMs": .number(Double(position))])
    }

    fileprivate func pull(_ speech: String, offset: Int) async -> Result<JSONValue, any Error> {
        await call("voice.speech", ["speech": .string(speech), "offset": .number(Double(offset))])
    }

    private func enqueue(_ operation: @escaping @MainActor () async -> Void) {
        let previous = chain
        chain = Task {
            await previous?.value
            await operation()
        }
    }

    private func call(_ id: String, _ args: [String: JSONValue], requestId: String? = nil) async -> Result<JSONValue, any Error> {
        guard let computer, let runner = runner(computer) else { return .failure(RemoteError.unreachable("The Mac is no longer paired")) }
        do {
            return .success(try await runner.command(id, workspace: workspace, args: .object(args), requestId: requestId))
        } catch {
            return .failure(error)
        }
    }

    private static func message(_ error: any Error) -> String {
        (error as? RemoteError)?.message ?? error.localizedDescription
    }

    private static func busy(_ error: any Error) -> Bool {
        message(error).lowercased().contains("busy")
    }

    private static func transient(_ error: any Error) -> Bool {
        switch error as? RemoteError {
        case .unreachable, .notSent, .http: true
        default: false
        }
    }

    @MainActor
    fileprivate final class Playback {
        let speech: String
        private let sink: VoiceModeSink
        private weak var mode: VoiceMode?
        private var task: Task<Void, Never>?
        private var stopped = false
        private(set) var held = false

        init(speech: String, sink: VoiceModeSink, mode: VoiceMode) {
            self.speech = speech
            self.sink = sink
            self.mode = mode
        }

        var positionMs: Int { sink.positionMs }

        func begin() {
            sink.start(rate: VoiceSpeechAudio.sampleRate)
            task = Task { await pull() }
        }

        func hold() {
            guard !stopped, !held else { return }
            held = true
            sink.hold()
        }

        func resume() {
            guard !stopped, held else { return }
            held = false
            sink.resume()
        }

        func stop() {
            guard !stopped else { return }
            stopped = true
            task?.cancel()
            sink.stop()
        }

        private func pull() async {
            var offset = 0
            while !stopped, let mode {
                let result = await mode.pull(speech, offset: offset)
                guard !stopped else { return }
                guard case .success(let value) = result else {
                    let position = sink.positionMs
                    sink.stop()
                    stopped = true
                    await mode.finished(self, position: position, failed: true)
                    return
                }
                if let pcm = value["pcm"]?.stringValue.flatMap({ Data(base64Encoded: $0) }), !pcm.isEmpty { sink.play(pcm) }
                let next = Int(value["next"]?.numberValue ?? Double(offset))
                if value["done"]?.boolValue ?? false { break }
                offset = max(next, offset)
            }
            guard !stopped else { return }
            sink.finish { [weak self] in
                guard let self, !self.stopped, let mode = self.mode else { return }
                self.stopped = true
                let position = self.sink.positionMs
                Task { await mode.finished(self, position: position, failed: false) }
            }
        }
    }
}
