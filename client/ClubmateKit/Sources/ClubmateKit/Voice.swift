import Foundation
import Observation

extension VoicePointer {
    /// Capture the drawn page once, before the audio source asks for permission.
    public static func mac(section: String, drawn: PageRoute?) -> VoicePointer {
        VoicePointer(section: section, page: drawn.map { Page(route: $0.route, params: $0.params) })
    }
}

@MainActor
public protocol VoiceAudioSource: AnyObject {
    var permissionPrompts: Bool { get }
    func permission() async -> Bool
    func select(_ microphone: String)
    func start(onChunk: @escaping @MainActor (Data) -> Void, onEnd: @escaping @MainActor (VoiceCaptureEnd) -> Void) throws
    func stop() async
    var echoActive: Bool { get }
    var echoReady: Bool { get }
    func allowEchoCancellation(_ on: Bool)
}

public extension VoiceAudioSource {
    var echoActive: Bool { false }
    var echoReady: Bool { false }
    func allowEchoCancellation(_ on: Bool) {}
}

@MainActor
@Observable
public final class VoiceController: VoiceStatus {
    public typealias Run = @MainActor (CommandInvocation) async -> Result<JSONValue, ClubmateError>

    public static let changedTopic = "voice.changed"
    public static let conversationTopic = "voice.conversation-changed"
    public static let micDeniedMessage = "Microphone access is off — System Settings → Privacy → Microphone"
    public static let tapLimit: TimeInterval = 0.6
    public static let sendGrace: TimeInterval = 1
    public static let undoGrace: TimeInterval = 1.5
    public static let confirmArmDelay: TimeInterval = 0.6
    public static let openingAfter: TimeInterval = 1
    public static let openingMessage = "Opening the microphone…"
    public static let cleaningUp = "Cleaning up"
    public static let escHint = "Esc to cancel"
    public static let fieldCheck = Duration.milliseconds(150)
    static let cleanupLimit = Duration.seconds(8)
    static let openingCheck = Duration.milliseconds(250)
    static let meterBars = 16
    static let logLimit = 60

    public private(set) var state: VoiceState?
    public private(set) var partial = ""
    public private(set) var active = false
    public private(set) var visible = false
    public private(set) var micDenied = false
    public private(set) var micOpening = false
    public private(set) var holding = false
    public private(set) var field: DictationTarget?
    public private(set) var fieldHeld = false
    public private(set) var replacing = false
    public private(set) var notInserted: String?
    public private(set) var levels: [Double] = Array(repeating: 0, count: VoiceController.meterBars)
    public private(set) var conversation: VoiceConversation?
    public let workspace: String
    public private(set) var failure: String?
    public private(set) var log: [VoiceLogEntry] = []
    private var firstRunDismissed = false
    private var confirming = false

    @ObservationIgnored private let run: Run
    @ObservationIgnored private let source: VoiceAudioSource
    @ObservationIgnored private let pointer: @MainActor () -> VoicePointer
    @ObservationIgnored private let fields: DictationFields?
    @ObservationIgnored private var inserted = false
    @ObservationIgnored public private(set) var inserting = false
    @ObservationIgnored private var listensAfterDictation = false
    @ObservationIgnored private var fieldWatch: Task<Void, Never>?
    @ObservationIgnored private let uptime: @MainActor () -> TimeInterval
    @ObservationIgnored private var confirmShownAt: TimeInterval = 0
    @ObservationIgnored private var chain: Task<Void, Never>?
    @ObservationIgnored private var utterance: String?
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var accepting = false
    @ObservationIgnored private var failed = false
    @ObservationIgnored private var capturing = false
    @ObservationIgnored private var pressedAt: TimeInterval?
    @ObservationIgnored private var swallowRelease = false
    @ObservationIgnored private let sink: VoiceAudioSink?
    @ObservationIgnored private let sound: @MainActor (VoiceSound) -> Void
    @ObservationIgnored private let appActive: @MainActor () -> Bool
    @ObservationIgnored private var playback: VoicePlayback?
    @ObservationIgnored private var playedSpeech: String?
    @ObservationIgnored private var conversationLoad = 0
    @ObservationIgnored private var mode: String?
    @ObservationIgnored private var busy = false
    @ObservationIgnored private var heldListening = false
    @ObservationIgnored private var startFailed = false
    @ObservationIgnored private var ending: Int?
    @ObservationIgnored private var gotChunk = false
    @ObservationIgnored private var lastChunk: TimeInterval = 0
    @ObservationIgnored private var openingWatch: Task<Void, Never>?
    @ObservationIgnored private var openTarget: String?
    @ObservationIgnored private var heldSpeech: String?
    @ObservationIgnored private let devices: VoiceDevices?
    @ObservationIgnored private var watching = false
    @ObservationIgnored private var reportedHeadphones: Bool?
    @ObservationIgnored private var reportedEcho: Bool?
    @ObservationIgnored private var cancelEcho = false
    @ObservationIgnored private var reportedMicBusy: Bool?
    @ObservationIgnored private var microphone = ""
    @ObservationIgnored private var reportedMicrophones: [VoiceMicrophone]?
    @ObservationIgnored private var microphonesUnsent = false
    @ObservationIgnored private var lastReport: Task<Void, Never>?
    @ObservationIgnored private let soundsOn: @MainActor () -> Bool
    @ObservationIgnored private var phrase = ""
    @ObservationIgnored private var logged: String?
    @ObservationIgnored private var logCount = 0

    public init(
        run: @escaping Run,
        source: VoiceAudioSource,
        workspace: String = "",
        sink: VoiceAudioSink? = nil,
        devices: VoiceDevices? = nil,
        sound: @escaping @MainActor (VoiceSound) -> Void = { _ in },
        soundsOn: @escaping @MainActor () -> Bool = { true },
        appActive: @escaping @MainActor () -> Bool = { true },
        uptime: @escaping @MainActor () -> TimeInterval = { ProcessInfo.processInfo.systemUptime },
        fields: DictationFields? = nil,
        pointer: @escaping @MainActor () -> VoicePointer
    ) {
        self.run = run
        self.source = source
        self.workspace = workspace
        self.sink = sink
        self.devices = devices
        self.sound = sound
        self.soundsOn = soundsOn
        self.appActive = appActive
        self.uptime = uptime
        self.fields = fields
        self.pointer = pointer
    }

    public var dictating: Bool {
        field != nil
    }

    public var target: String? {
        guard case .composer(let id) = field else { return nil }
        return id
    }

    public var dictationRuns: Bool {
        dictating && visible && failure == nil && state?.phase.finished != true
    }

    public var takesDictationCancel: Bool {
        dictationRuns && fields?.held == true
    }

    public var conversing: Bool {
        conversation?.on == true
    }

    public var ownsConversation: Bool {
        conversing && conversation?.workspace == workspace && conversation?.owner != .phone
    }

    public var inConversation: Bool {
        mode == VoiceConversation.mode
    }

    var confirmPending: Bool {
        inConversation && state?.phase == .confirm
    }

    public var acceptsConfirmKeys: Bool {
        state?.phase == .confirm && failure == nil && !confirming
    }

    public var acceptsCancelKey: Bool {
        !inConversation && state?.phase == .sending && failure == nil
    }

    public var face: VoiceFace {
        VoiceFace(conversation, hearing: active && !partial.isEmpty, dictating: active && dictating, opening: micOpening, failure: failure)
    }

    public var firstRunCard: Bool {
        ownsConversation && conversation?.firstRun == true && !firstRunDismissed
    }

    public func dismissFirstRun() {
        firstRunDismissed = true
    }

    public var asleep: Bool {
        conversing && conversation?.phase == .asleep
    }

    public var conversationListening: Bool {
        active && inConversation && (conversation?.phase == .listening || conversation?.undoWindow == true)
    }

    public var undoLength: TimeInterval {
        conversation?.undoSeconds ?? Self.undoGrace
    }

    public func undoRemaining(at now: Date) -> Double {
        guard conversation?.undoWindow == true, let sendDate = conversation?.sendDate else { return 0 }
        return min(max(sendDate.timeIntervalSince(now) / undoLength, 0), 1)
    }

    public var closeCancels: Bool {
        active || acceptsCancelKey || dictationRuns
    }

    public func sendRemaining(at now: Date) -> Double {
        guard acceptsCancelKey, let sendDate = state?.sendDate else { return 0 }
        return min(max(sendDate.timeIntervalSince(now) / Self.sendGrace, 0), 1)
    }

    public var sendHint: String? {
        guard active else { return nil }
        let act = dictating && state?.send != true ? (replacing ? "replace" : "insert") : "send"
        return holding ? "Release to \(act)" : "⌥Space to \(act)"
    }

    public var speakHint: String {
        phase == .loading ? "Keep talking, nothing is lost" : micOpening ? "Wait for the microphone…" : "Speak…"
    }

    public var status: String {
        switch phase {
        case .loading: "Loading the speech model…"
        case .listening, nil: micOpening ? Self.openingMessage : "Listening"
        case .sending: "Sending"
        case .thinking: "Thinking"
        case .confirm: "Confirm"
        case .done: "Done"
        case .error: "Didn't work"
        case .cancelled: "Cancelled"
        case .other: "Working"
        }
    }

    public func press(at time: TimeInterval, into composer: String? = nil) {
        let target = composer.map(DictationTarget.composer) ?? fields?.focused ?? .assistant
        if acceptsCancelKey {
            swallowRelease = true
            pressedAt = nil
            holding = false
            cancel()
            return
        }
        if active, inConversation, ownsConversation, let phase = conversation?.phase, phase == .speaking || phase == .waiting {
            pressedAt = nil
            holding = false
            if phase == .speaking {
                swallowRelease = true
                stopSpeech()
                return
            }
            guard target.isField, target != .password else {
                swallowRelease = true
                return
            }
            cancel()
            heldListening = false
            swallowRelease = false
            pressedAt = time
            holding = true
            begin(into: target)
            return
        }
        if active {
            swallowRelease = true
            pressedAt = nil
            holding = false
            finish()
            return
        }
        if target == .password {
            swallowRelease = true
            return
        }
        if !target.isField, ownsConversation {
            swallowRelease = true
            pressedAt = nil
            holding = false
            if !confirmPending { conversationKey() }
            return
        }
        swallowRelease = false
        pressedAt = time
        holding = true
        begin(into: target)
    }

    public func release(at time: TimeInterval) {
        defer {
            pressedAt = nil
            swallowRelease = false
            holding = false
        }
        guard !swallowRelease, let pressedAt, time - pressedAt >= Self.tapLimit else { return }
        finish()
    }

    public func begin(into target: DictationTarget = .assistant, mode: String? = nil) {
        guard !active else { return }
        if acceptsCancelKey, let pending = utterance {
            enqueue { _ = await self.run(CommandInvocation(id: "voice.cancel", args: .object(["utterance": .string(pending)]))) }
        }
        let left = dictationRuns && !inserted ? heard : ""
        generation += 1
        state = nil
        partial = ""
        failure = nil
        micDenied = false
        confirming = false
        levels = Array(repeating: 0, count: Self.meterBars)
        utterance = nil
        field = target.isField ? target : nil
        if dictating || !left.isEmpty { notInserted = left.isEmpty ? nil : left }
        inserted = false
        failed = false
        accepting = true
        active = true
        let mode = mode ?? (dictating ? Dictation.mode : nil)
        self.mode = mode
        holdField(target)
        if inConversation { startFailed = false }
        busy = false
        visible = mode != VoiceConversation.mode
        openTarget = wantedMicrophone()
        let pointer = pointer()
        let generation = generation
        enqueue { await self.start(pointer, mode, generation) }
    }

    private func holdField(_ target: DictationTarget) {
        fieldWatch?.cancel()
        fieldWatch = nil
        guard dictating, let fields else { return }
        fields.hold(target)
        fieldHeld = true
        replacing = fields.replaces
        fieldWatch = Task { [weak self] in
            var missed = 0
            while true {
                try? await Task.sleep(for: Self.fieldCheck)
                guard !Task.isCancelled, let self, self.dictationRuns else { return }
                let held = fields.held
                missed = held ? 0 : missed + 1
                if self.fieldHeld != held { self.fieldHeld = held }
                if self.replacing != fields.replaces { self.replacing = fields.replaces }
                if missed == 2 { self.finish() }
            }
        }
    }

    private func send(_ pcm: Data) {
        guard accepting, !failed else { return }
        levels = Array((levels + [VoiceAudio.level(pcm)]).suffix(Self.meterBars))
        let generation = generation
        enqueue { await self.audio(pcm, generation) }
    }

    public func finish() {
        finish(micEnded: false)
    }

    private func finish(micEnded: Bool) {
        guard active else { return }
        let generation = generation
        if inConversation {
            heldListening = true
            ending = generation
        }
        active = false
        enqueue {
            await self.stopCapture()
            self.enqueue {
                await self.end(generation, micEnded)
                self.ended(generation)
            }
        }
    }

    private func ended(_ generation: Int) {
        guard ending == generation else { return }
        ending = nil
        if ownsConversation, conversation?.listens == true, !(cancelEcho && playback != nil) { listen() }
    }

    private func captureEnded(_ end: VoiceCaptureEnd) {
        guard active else { return }
        switch end {
        case .finished:
            finish()
        case .lost:
            if inConversation, !gotChunk { startFailed = true }
            finish(micEnded: true)
        case .gone:
            reportMicrophones()
            if inConversation { return followMicrophone() }
            guard !gotChunk, let target = wantedMicrophone(), target != openTarget else { return finish(micEnded: true) }
            restartCapture()
        }
    }

    public func cancel() {
        if inConversation { heldListening = true }
        ending = nil
        let id = utterance
        let pending = active || dictationRuns || !(state?.phase.finished ?? true)
        inserted = true
        generation += 1
        active = false
        accepting = false
        visible = false
        enqueue {
            await self.stopCapture()
            if pending, let id { _ = await self.run(CommandInvocation(id: "voice.cancel", args: .object(["utterance": .string(id)]))) }
            self.listenAfterDictation()
        }
    }

    public func dismiss() {
        guard !active else { return }
        visible = false
    }

    public func dropNotInserted() {
        notInserted = nil
    }

    public func close() {
        if closeCancels {
            cancel()
        } else if state?.phase == .confirm {
            confirm(false)
        } else {
            dismiss()
        }
    }

    public func confirm(_ approve: Bool) {
        guard acceptsConfirmKeys, let id = utterance else { return }
        confirming = true
        var args: [String: JSONValue] = ["utterance": .string(id), "approve": .bool(approve)]
        if let shown = state?.confirm?.id { args["confirm"] = .number(Double(shown)) }
        Task {
            if case .failure(let error) = await run(CommandInvocation(id: "voice.confirm", args: .object(args))) {
                failure = error.commandText
            }
        }
    }

    public func confirmKey(_ approve: Bool, at time: TimeInterval) {
        if acceptsCancelKey {
            if !approve { cancel() }
            return
        }
        guard !approve || time - confirmShownAt >= Self.confirmArmDelay else { return }
        confirm(approve)
    }

    public func busEvent(_ event: BusEvent) {
        if event.topic == Self.changedTopic, busy, !active, ownsConversation, conversation?.listens == true {
            busy = false
            listen()
        }
        guard event.topic == Self.changedTopic, let id = utterance, !failed,
              event.payload["utterance"]?.stringValue == id,
              Int(event.payload["rev"]?.numberValue ?? 0) > state?.rev ?? -1 else { return }
        Task { await refresh(id) }
    }

    private func enqueue(_ operation: @escaping @MainActor () async -> Void) {
        let previous = chain
        chain = Task {
            await previous?.value
            await operation()
        }
    }

    private func start(_ pointer: VoicePointer, _ mode: String?, _ generation: Int) async {
        guard generation == self.generation else { return }
        let prompted = source.permissionPrompts
        let permitted = await source.permission()
        guard generation == self.generation else { return }
        guard permitted else {
            micDenied = true
            await fail(Self.micDeniedMessage)
            return
        }
        guard active || !prompted else {
            accepting = false
            visible = false
            return
        }
        do {
            try openSource()
        } catch {
            await fail(error.localizedDescription)
            return
        }
        var fields: [String: JSONValue] = ["pointer": (try? JSONValue.encoding(pointer)) ?? .null]
        if let mode { fields["mode"] = .string(mode) }
        if dictating, target == nil { fields["insertOnly"] = .bool(true) }
        let args: JSONValue = .object(fields)
        let started = await run(CommandInvocation(id: "voice.start", args: args))
        guard generation == self.generation else {
            if case .success(let value) = started, let id = value["utterance"]?.stringValue {
                _ = await run(CommandInvocation(id: "voice.cancel", args: .object(["utterance": .string(id)])))
            }
            return
        }
        switch started {
        case .success(let value):
            if value["busy"]?.boolValue == true {
                busy = true
                active = false
                accepting = false
                await stopCapture()
                return
            }
            guard let id = value["utterance"]?.stringValue else { return await fail("voice.start returned no utterance") }
            utterance = id
            await refresh(id)
        case .failure(let error):
            if inConversation, error.commandText.contains("voice mode is muted") {
                active = false
                accepting = false
                await stopCapture()
                return
            }
            await fail(error.commandText)
        }
    }

    private func audio(_ pcm: Data, _ generation: Int) async {
        guard generation == self.generation, !failed, let id = utterance else { return }
        switch await run(CommandInvocation(id: "voice.audio", args: .object(["utterance": .string(id), "pcm": .string(pcm.base64EncodedString())]))) {
        case .success(let value):
            if let text = value["partial"]?.stringValue, generation == self.generation { partial = text }
        case .failure(let error):
            guard generation == self.generation else { return }
            accepting = false
            if inConversation, error.commandText.contains("unknown utterance") {
                active = false
                await stopCapture()
                return
            }
            await refresh(id)
            if generation == self.generation, state?.phase.capturing ?? true { await fail(error.commandText) }
        }
    }

    private func end(_ generation: Int, _ micEnded: Bool) async {
        guard generation == self.generation else { return }
        accepting = false
        guard !failed, let id = utterance else { return }
        var args: [String: JSONValue] = ["utterance": .string(id)]
        if micEnded { args["micEnded"] = .bool(true) }
        switch await run(CommandInvocation(id: "voice.end", args: .object(args))) {
        case .success(let value):
            await refresh(id)
            if generation == self.generation, dictationRuns { watchCleanup(id, heard: value["heard"]?.stringValue ?? "") }
        case .failure(let error):
            if generation == self.generation { await fail(error.commandText) }
        }
    }

    private func watchCleanup(_ id: String, heard: String) {
        let generation = generation
        Task { [weak self] in
            try? await Task.sleep(for: Self.cleanupLimit)
            guard let self, generation == self.generation, self.dictationRuns else { return }
            await self.refresh(id)
            guard generation == self.generation, self.dictationRuns else { return }
            await self.insert(heard, send: false)
            guard generation == self.generation else { return }
            self.state = nil
            self.listenAfterDictation()
        }
    }

    private func refresh(_ id: String) async {
        guard case .success(let value) = await run(CommandInvocation(id: "voice.state", args: .object(["utterance": .string(id)]))),
              let next = try? value.decode(VoiceState.self),
              next.utterance == utterance, next.rev >= state?.rev ?? -1 else { return }
        if next.phase == .confirm, state?.phase != .confirm || state?.confirm != next.confirm {
            confirmShownAt = uptime()
            confirming = false
            visible = true
        }
        state = next
        if inConversation, let heard = next.heard, !heard.isEmpty { phrase = heard }
        let generation = generation
        if next.phase == .done, !inserted, dictating { await insert(next.text ?? "", send: next.sendsDictation) }
        guard generation == self.generation else { return }
        if next.phase == .cancelled, dictating { visible = false }
        if next.phase == .error, dictating, (next.heard ?? "").isEmpty, partial.isEmpty, fields?.held == false { visible = false }
        if active, !next.phase.capturing, !(inConversation && next.phase == .sending) {
            active = false
            accepting = false
            enqueue { await self.stopCapture() }
        }
        listenAfterDictation()
    }

    private func insert(_ text: String, send: Bool) async {
        inserted = true
        inserting = true
        let generation = generation
        let placed = text.isEmpty ? true : await fields?.insert(text, send: send && target != nil) == true
        inserting = false
        if !placed { notInserted = text }
        guard generation == self.generation else { return }
        visible = false
    }

    private func listenAfterDictation() {
        guard listensAfterDictation, !dictationRuns, !inserting else { return }
        listensAfterDictation = false
        if ownsConversation, conversation?.listens == true { listen() }
    }

    private func fail(_ message: String) async {
        if inConversation {
            heldListening = true
            startFailed = true
        }
        failed = true
        accepting = false
        active = false
        let generation = generation
        await stopCapture()
        guard generation == self.generation else { return }
        failure = message
        listenAfterDictation()
    }

    private func stopCapture() async {
        guard capturing else { return }
        capturing = false
        openingWatch?.cancel()
        openingWatch = nil
        if micOpening { micOpening = false }
        await source.stop()
        reportDevices()
    }

    public func conversationEvent(_ event: BusEvent) {
        guard event.topic == Self.conversationTopic else { return }
        Task { await loadConversation() }
    }

    public func loadConversation(connect: Bool = false) async {
        conversationLoad += 1
        let load = conversationLoad
        guard case .success(let value) = await run(CommandInvocation(id: "voice.conversation", args: .object([:]))),
              load == conversationLoad, let next = try? value.decode(VoiceConversation.self) else { return }
        apply(next)
        if connect { reportDevices(again: true) }
        if connect || microphonesUnsent || reportedMicrophones == nil { reportMicrophones(again: true) }
    }

    private func reportMicrophones(again: Bool = false) {
        guard let devices else { return }
        if reportedMicrophones == nil {
            devices.watchMicrophones { [weak self] in self?.reportMicrophones() }
        }
        let list = devices.microphones()
        guard again || list != reportedMicrophones, let value = try? JSONValue.encoding(list) else { return }
        reportedMicrophones = list
        microphonesUnsent = false
        Task {
            if case .failure = await run(CommandInvocation(id: "voice.microphones", args: .object(["devices": value]))) { microphonesUnsent = true }
        }
        followMicrophone()
    }

    private func wantedMicrophone() -> String? {
        guard let list = reportedMicrophones ?? devices?.microphones() else { return nil }
        return list.first { $0.id == microphone }?.id ?? list.first { $0.isDefault }?.id
    }

    private func followMicrophone() {
        guard ownsConversation, inConversation || !active else { return }
        guard let target = wantedMicrophone() else {
            openTarget = nil
            return
        }
        guard target != openTarget else { return }
        if active { return restartCapture() }
        openTarget = target
        guard startFailed, conversation?.listens == true else { return }
        startFailed = false
        heldListening = false
        listen()
    }

    public func toggleConversation(session: String?) async -> String? {
        if conversing, conversation?.owner != .phone, session == nil || conversation?.session == session {
            return await setConversation(session: conversation?.session, on: false)
        }
        guard let session else { return "Open an agent session to talk to it by voice" }
        return await setConversation(session: session, on: true)
    }

    public func setConversation(session: String?, on: Bool) async -> String? {
        var args: [String: JSONValue] = ["workspace": .string(workspace), "on": .bool(on)]
        if let session { args["session"] = .string(session) }
        conversationLoad += 1
        let load = conversationLoad
        switch await run(CommandInvocation(id: "voice.conversation-set", args: .object(args))) {
        case .success(let value):
            if load == conversationLoad, let next = try? value.decode(VoiceConversation.self) { apply(next) }
            return nil
        case .failure(let error):
            return error.commandText
        }
    }

    public var muted: Bool {
        ownsConversation && conversation?.muted == true
    }

    public func toggleMute() -> Bool {
        guard ownsConversation else { return false }
        setMuted(!muted)
        return true
    }

    public func setMuted(_ muted: Bool) {
        guard ownsConversation else { return }
        if muted, inConversation, active {
            if source.echoActive { stopSpeech() }
            heldListening = true
            endConversationCapture()
        }
        report("voice.conversation-mic", ["muted": .bool(muted)]) { [weak self] error in
            if let error { self?.muteFailed(error) }
        }
    }

    public var quiet: Bool {
        ownsConversation && conversation?.quiet == true
    }

    public var callQuiet: Bool {
        ownsConversation && conversation?.callQuiet == true && conversation?.quiet != true
    }

    public func toggleQuiet() -> Bool {
        guard ownsConversation else { return false }
        setQuiet(!quiet)
        return true
    }

    public func setQuiet(_ quiet: Bool) {
        guard ownsConversation else { return }
        report("voice.conversation-quiet", ["quiet": .bool(quiet)]) { [weak self] error in
            if let error { self?.failure = error.commandText }
        }
    }

    private func muteFailed(_ error: ClubmateError) {
        failure = error.commandText
        heldListening = false
        Task { await loadConversation() }
    }

    public func appActivity(_ active: Bool) {
        guard ownsConversation else { return }
        reportActivity(active)
    }

    private func reportActivity(_ active: Bool) {
        report("voice.conversation-active", ["active": .bool(active)])
    }

    private func report(_ command: String, _ args: [String: JSONValue], then done: @escaping @MainActor (ClubmateError?) -> Void = { _ in }) {
        let previous = lastReport
        lastReport = Task {
            await previous?.value
            conversationLoad += 1
            let load = conversationLoad
            switch await run(CommandInvocation(id: command, args: .object(args))) {
            case .success(let value):
                done(nil)
                if load == conversationLoad, let next = try? value.decode(VoiceConversation.self) { apply(next) }
            case .failure(let error):
                done(error)
            }
        }
    }

    public func escape() -> Bool {
        guard ownsConversation, !confirmPending, conversation?.paused != true else { return false }
        switch conversation?.phase {
        case .speaking:
            stopSpeech()
            return true
        case .listening where active && inConversation, .sending where active && inConversation && conversation?.undoWindow == true:
            cancel()
            heldListening = false
            busy = false
            begin(mode: VoiceConversation.mode)
            return true
        default:
            return false
        }
    }

    public func allowSpeakerBarge() {
        Task {
            if case .failure(let error) = await run(CommandInvocation(id: "voice.settings-set", args: .object(["speakerBarge": .bool(true)]))) { failure = error.commandText }
        }
    }

    public func stopSpeech() {
        guard ownsConversation, conversation?.phase == .speaking, let speech = conversation?.speech?.id else { return }
        playedSpeech = speech
        let position = playback?.positionMs ?? 0
        dropPlayback()
        let args: JSONValue = .object(["speech": .string(speech), "stopped": .bool(true), "positionMs": .number(Double(position))])
        Task { _ = await run(CommandInvocation(id: "voice.spoken", args: args)) }
    }

    private func dropPlayback() {
        playback?.stop()
        playback = nil
        heldSpeech = nil
    }

    private func conversationKey() {
        guard conversation?.paused != true else { return }
        if muted, conversation?.phase != .speaking { return setMuted(false) }
        switch conversation?.phase {
        case .speaking:
            stopSpeech()
        case .waiting, .listening, .asleep:
            heldListening = false
            busy = false
            if ending != nil {
                startFailed = false
                return
            }
            begin(mode: VoiceConversation.mode)
        default:
            break
        }
    }

    private func record(_ side: VoiceLogEntry.Side, _ text: String) {
        guard !text.isEmpty else { return }
        logCount += 1
        log = Array((log + [VoiceLogEntry(id: logCount, side: side, text: text)]).suffix(Self.logLimit))
    }

    private func ring(_ kind: VoiceSound, during next: VoiceConversation) {
        guard soundsOn(), next.phase != .speaking, playback == nil else { return }
        sound(kind)
    }

    private func apply(_ next: VoiceConversation) {
        let previous = conversation
        conversation = next
        if !next.on || next.session != previous?.session {
            log = []
            phrase = ""
            logged = nil
        }
        if !next.on { firstRunDismissed = false }
        let microphoneChanged = next.microphone != microphone
        if microphoneChanged {
            microphone = next.microphone
            source.select(microphone)
        }
        let owner = next.on && next.workspace == workspace && next.owner == .mac
        if !next.listens || next.phase != previous?.phase {
            heldListening = false
            startFailed = false
            busy = false
        } else if (next.utterance ?? "").isEmpty, !startFailed {
            heldListening = false
        }
        if let playback, !(owner && !next.paused && next.phase == .speaking && next.speech?.id == playback.speech) {
            dropPlayback()
        }
        guard owner else {
            unwatchDevices()
            if inConversation, active { endConversationCapture() }
            return
        }
        if !(previous?.on == true && previous?.workspace == workspace && previous?.owner == .mac) {
            let active = appActive()
            reportActivity(active)
            watchDevices()
        } else if (next.route ?? "").isEmpty, !(previous?.route ?? "").isEmpty {
            reportDevices(again: true)
        }
        if microphoneChanged || next.cancelEcho != cancelEcho {
            let echoChanged = next.cancelEcho != cancelEcho
            cancelEcho = next.cancelEcho
            if echoChanged, inConversation, active {
                restartCapture()
            } else {
                if microphoneChanged { followMicrophone() }
                reportDevices()
            }
        }
        if let previous, previous.on, next.sent > previous.sent {
            record(.user, next.said ?? phrase)
            phrase = ""
        }
        if next.paused {
            playedSpeech = nil
            busy = false
            if inConversation, active { endConversationCapture() }
            return
        }
        if let previous, previous.on {
            if next.chime > previous.chime { ring(.replyReady, during: next) }
            if next.sent > previous.sent {
                ring(.sent, during: next)
                firstRunDismissed = true
            }
            if previous.phase != .asleep, next.phase == .asleep { ring(.asleep, during: next) }
            if (previous.error ?? "").isEmpty, !(next.error ?? "").isEmpty { ring(.error, during: next) }
        }
        if let speech = next.speech, speech.id != logged {
            logged = speech.id
            record(.claude, speech.text)
        }
        if next.phase == .speaking, let speech = next.speech?.id, speech != playedSpeech, let sink {
            playedSpeech = speech
            let playback = VoicePlayback(speech: speech, run: run, sink: sink)
            if next.listens, cancelEcho, !active {
                listen()
                self.playback = playback
                enqueue { if self.playback === playback { playback.begin() } }
            } else {
                self.playback = playback
                playback.begin()
            }
        }
        if let playback {
            if next.hold, heldSpeech != playback.speech {
                heldSpeech = playback.speech
                playback.hold()
                let args: JSONValue = .object(["speech": .string(playback.speech), "positionMs": .number(Double(playback.positionMs)), "held": .bool(true)])
                Task { _ = await run(CommandInvocation(id: "voice.spoken", args: args)) }
            } else if !next.hold, heldSpeech == playback.speech {
                heldSpeech = nil
                playback.resume()
            }
        }
        if next.listens {
            listen()
        } else if !next.keepsMic, inConversation, active {
            endConversationCapture()
        }
    }

    private func listen() {
        guard ending == nil, !heldListening, !busy, !active, !confirmPending, conversation?.paused != true else { return }
        if dictationRuns || inserting {
            listensAfterDictation = true
            return
        }
        if cancelEcho, playback != nil { stopSpeech() }
        begin(mode: VoiceConversation.mode)
    }

    private func openSource() throws {
        gotChunk = false
        source.select(microphone)
        source.allowEchoCancellation(inConversation && cancelEcho)
        let generation = generation
        let ifCurrent = { [weak self] in self.flatMap { $0.generation == generation ? $0 : nil } }
        try source.start(onChunk: { ifCurrent()?.captured($0) }, onEnd: { ifCurrent()?.captureEnded($0) })
        capturing = true
        watchOpening()
        reportDevices()
    }

    private func captured(_ pcm: Data) {
        gotChunk = true
        lastChunk = uptime()
        if micOpening { micOpening = false }
        send(pcm)
    }

    private func watchOpening() {
        lastChunk = uptime()
        openingWatch?.cancel()
        openingWatch = Task { [weak self] in
            while true {
                try? await Task.sleep(for: Self.openingCheck)
                guard !Task.isCancelled, let self else { return }
                let opening = self.uptime() - self.lastChunk >= Self.openingAfter
                if opening != self.micOpening { self.micOpening = opening }
            }
        }
    }

    private func restartCapture() {
        openTarget = wantedMicrophone()
        let generation = generation
        enqueue {
            guard generation == self.generation, self.capturing else { return }
            await self.stopCapture()
            guard generation == self.generation else { return }
            do {
                try self.openSource()
            } catch {
                await self.fail(error.localizedDescription)
            }
        }
    }

    private func watchDevices() {
        guard let devices, !watching else { return }
        watching = true
        devices.watch { [weak self] in self?.reportDevices() }
        reportDevices()
    }

    private func unwatchDevices() {
        guard watching else { return }
        watching = false
        devices?.unwatch()
        reportedHeadphones = nil
        reportedEcho = nil
        reportedMicBusy = nil
    }

    private func reportDevices(again: Bool = false) {
        guard watching, let devices else { return }
        if again {
            reportedHeadphones = nil
            reportedEcho = nil
            reportedMicBusy = nil
        }
        let headphones = devices.headphones()
        let echo = capturing ? source.echoActive : cancelEcho && source.echoReady && playback == nil
        if headphones != reportedHeadphones || echo != reportedEcho {
            reportedHeadphones = headphones
            reportedEcho = echo
            Task { _ = await run(CommandInvocation(id: "voice.conversation-route", args: .object(["headphones": .bool(headphones), "echo": .bool(echo)]))) }
        }
        let busy = devices.micBusy()
        if busy != reportedMicBusy {
            reportedMicBusy = busy
            Task { _ = await run(CommandInvocation(id: "voice.conversation-mic", args: .object(["busy": .bool(busy)]))) }
        }
    }

    private func endConversationCapture() {
        active = false
        accepting = false
        holding = false
        enqueue { await self.stopCapture() }
    }
}
